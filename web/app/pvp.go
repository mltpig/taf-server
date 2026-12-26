package app

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"math/big"
	"regexp"
	"time"

	"taf-server/internal/arena"
	"taf-server/internal/pvp"
	"taf-server/internal/turn"
)

var inviteCode = regexp.MustCompile(`^[0-9]{6}$`)
var duelNotFound = problem{404, "房间不存在或已失效"}
var duelStale = problem{409, "房间已变化，请同步最新进度"}

// This is a private snapshot. Only view() may project it onto the wire. The
// ordered, single-actor turn.Match log cannot represent simultaneous orders,
// so each authenticated turn.Seat has its own one-use slot for this round.
type pvpRoom struct {
	ID         string `json:"-"`
	Rev        int    `json:"-"`
	Deadline   int64  `json:"-"`
	Code       string
	Rules      *pvp.Rules
	Seats      [2]turn.Seat
	HostCells  []int
	HostSpirit int `json:",omitempty"`
	Battle     *pvp.Battle
	RollSeed   [32]byte `json:",omitzero"`
	Orders     [2]*pvp.Order
	Misses     [2]int
}

func (m *pvpRoom) phase() string {
	if m.Battle == nil {
		return "waiting"
	}
	if m.Battle.Reason == "pending" {
		return "playing"
	}
	return "done"
}

func (m *pvpRoom) side(uid string) int {
	for i, seat := range m.Seats {
		if uid != "" && uid == seat.UID {
			return i
		}
	}
	return -1
}

func (m *pvpRoom) view(uid string) object {
	side := m.side(uid)
	var names []string
	for _, seat := range m.Seats {
		if seat.UID != "" {
			names = append(names, "墨客·"+seat.UID[len(seat.UID)-6:])
		}
	}
	if len(names) == 2 && names[0] == names[1] {
		names[1] = "侠客·" + m.Seats[1].UID[len(m.Seats[1].UID)-6:]
	}
	out := object{
		"id": m.ID, "rev": m.Rev, "code": m.Code, "phase": m.phase(),
		"side": side, "names": names, "deadline": m.Deadline,
		"locked": [2]bool{m.Orders[0] != nil, m.Orders[1] != nil}, "misses": m.Misses,
	}
	if m.Battle != nil {
		out["battle"] = m.Battle
	}
	if side >= 0 && m.Orders[side] != nil {
		out["mine"] = *m.Orders[side]
	}
	return out
}

func (m *pvpRoom) join(uid string, f pvp.Formation, now int64) error {
	if m.phase() != "waiting" || now >= m.Deadline || m.side(uid) != -1 {
		return duelNotFound
	}
	host := pvp.Formation{Team: m.Seats[0].Heroes, Cells: m.HostCells, Spirit: m.HostSpirit}
	if m.Rules.SpiritMax == 0 {
		// An invitation created before spirits must still use its frozen
		// rules. Only strip the guest's choice from this copy, not the profile.
		host.Spirit, f.Spirit = 0, 0
	}
	if !m.Rules.ValidFormation(f) || !m.Rules.ValidFormation(host) {
		return problem{409, "双方规则版本不同，请重新建房"}
	}
	priority, err := rand.Int(rand.Reader, big.NewInt(2))
	if err != nil {
		return err
	}
	battle, err := m.Rules.Start([2]pvp.Formation{host, f}, int(priority.Int64()))
	if err != nil {
		return err
	}
	if m.Rules.SpiritMax == 0 {
		rand.Read(m.RollSeed[:])
	}
	m.Seats[1] = turn.Seat{UID: uid, Heroes: f.Team}
	m.Battle = &battle
	m.Deadline = now + int64(m.Rules.FirstMs)
	return nil
}

func (m *pvpRoom) finish(winner int, reason string) {
	m.Battle.Winner, m.Battle.Reason = winner, reason
	m.Orders = [2]*pvp.Order{}
	m.Deadline = 0
}

func (m *pvpRoom) order(uid string, round int, order pvp.Order, now int64) error {
	side := m.side(uid)
	if side == -1 {
		return duelNotFound
	}
	if m.phase() != "playing" || now >= m.Deadline || round != m.Battle.Round || m.Orders[side] != nil {
		return duelStale
	}
	if !m.Rules.ValidOrder(m.Battle, side, order) {
		return problem{400, "通灵指令、目标或灵力无效"}
	}
	m.Orders[side] = &order
	if m.Orders[1-side] != nil {
		return m.resolve(now)
	}
	return nil
}

// Deadlines advance from the previous deadline on a timeout. Neither a paused
// browser nor a server restart buys more decision time. If both players are
// absent, their next request catches up every elapsed deadline in order.
func (m *pvpRoom) advance(now int64) (bool, error) {
	changed := false
	for m.phase() == "playing" && now >= m.Deadline {
		if err := m.resolve(m.Deadline); err != nil {
			return false, err
		}
		changed = true
	}
	return changed, nil
}

func (m *pvpRoom) resolve(base int64) error {
	var orders [2]pvp.Order
	var auto, lost [2]bool
	for i, o := range m.Orders {
		if o == nil {
			auto[i] = true
			m.Misses[i]++
			lost[i] = m.Misses[i] >= m.Rules.TimeoutLimit
		} else {
			orders[i] = *o
			m.Misses[i] = 0
		}
	}
	if lost[0] || lost[1] {
		winner := -1
		if !lost[0] {
			winner = 0
		} else if !lost[1] {
			winner = 1
		}
		m.finish(winner, "timeout")
		return nil
	}
	if err := m.Rules.Resolve(m.Battle, orders, auto, m.RollSeed); err != nil {
		return err
	}
	m.Orders = [2]*pvp.Order{}
	m.Deadline = 0
	if m.phase() == "playing" {
		rounds := m.Battle.Rounds
		m.Deadline = base + int64(m.Rules.DecisionMs) + int64(rounds[len(rounds)-1].PlaybackMs)
	}
	return nil
}

// Omission preserves a returning player's selection and the exact bytes of
// pre-spirit receipts. Explicit zero and null are not valid selections.
type pvpSpirit int

func (s *pvpSpirit) UnmarshalJSON(raw []byte) error {
	var id int
	if json.Unmarshal(raw, &id) != nil || id <= 0 {
		return invalid
	}
	*s = pvpSpirit(id)
	return nil
}

type pvpInput struct {
	RequestID string    `json:"requestId"`
	Team      []int     `json:"team"`
	Cells     []*int    `json:"cells"`
	Code      string    `json:"code"`
	ID        string    `json:"id"`
	Rev       int       `json:"rev"`
	Phase     string    `json:"phase"`
	Round     int       `json:"round"`
	Skill     *int      `json:"skill"`
	Target    int       `json:"target"`
	Spirit    pvpSpirit `json:"spirit,omitempty"`
}

func (a *api) pvpRoute(op string) func(request) (object, error) {
	return a.duelRoute(op, nil)
}

func (a *api) duelRoute(op string, tables *arena.Tables) func(request) (object, error) {
	return func(r request) (object, error) {
		var in pvpInput
		dec := json.NewDecoder(bytes.NewReader(r.body))
		dec.DisallowUnknownFields()
		if dec.Decode(&in) != nil || (op != "profile" && op != "record" && !requestID.MatchString(in.RequestID)) || (op != "save" && in.Spirit != 0) {
			return nil, invalid
		}
		if op == "profile" && in.ID != "" && in.Rev > 0 {
			// Avoid loading the full replay on every poll. Never shortcut past
			// a deadline or use a room ID as a substitute for authentication.
			var unchanged bool
			err := a.db.QueryRowContext(r, `SELECT EXISTS(
				SELECT 1 FROM pvp_profiles p JOIN pvp_rooms m ON p.room_id=m.id
				WHERE p.uid=? AND m.id=? AND m.rev=? AND (m.deadline_ms=0 OR m.deadline_ms>?))`,
				r.uid, in.ID, in.Rev, time.Now().UnixMilli()).Scan(&unchanged)
			if err != nil {
				return nil, err
			}
			if unchanged {
				return object{"unchanged": true}, nil
			}
		}
		return a.withSnapshots(r, func(tx *sql.Tx, c *snapshotCache) (object, error) {
			p := &pvpTx{request: r, Tx: tx, rules: a.pvp, snapshotCache: c}
			if err := p.load(); err != nil {
				return nil, err
			}
			return p.command(op, in, tables)
		})
	}
}

func (p *pvpTx) apply(op string, in pvpInput) error {
	switch op {
	case "save", "create", "join":
		if p.room != nil {
			return problem{409, "请先退出当前房间"}
		}
	case "leave", "order":
		if p.room == nil || p.room.ID != in.ID {
			return duelNotFound
		}
	default:
		return invalid
	}
	switch op {
	case "save":
		f := pvp.Formation{Team: in.Team, Spirit: p.formation.Spirit}
		if in.Spirit != 0 {
			f.Spirit = int(in.Spirit)
		}
		for _, cell := range in.Cells {
			if cell == nil {
				return invalid
			}
			f.Cells = append(f.Cells, *cell)
		}
		if !p.rules.ValidFormation(f) {
			return problem{400, "请检查五名侠客、阵位及通灵选择"}
		}
		p.formation = f
	case "create":
		if !p.rules.ValidFormation(p.formation) {
			return problem{409, "可用侠客已变化，请重新保存阵容"}
		}
		if err := p.create(); err != nil {
			return err
		}
	case "join":
		if !inviteCode.MatchString(in.Code) {
			return invalid
		}
		var id string
		err := p.QueryRowContext(p, "SELECT id FROM pvp_rooms WHERE invite_code=?", in.Code).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return duelNotFound
		}
		if err != nil {
			return err
		}
		m, err := p.lockRoom(id)
		if err != nil {
			return err
		}
		if m == nil || m.Code != in.Code {
			return duelNotFound
		}
		if err := m.join(p.uid, p.formation, time.Now().UnixMilli()); err != nil {
			return err
		}
		p.room = m
		if err := p.saveRoom(); err != nil {
			return err
		}
	case "order":
		if in.Skill == nil {
			return invalid
		}
		order := pvp.Order{Skill: *in.Skill, Target: in.Target}
		if err := p.room.order(p.uid, in.Round, order, time.Now().UnixMilli()); err != nil {
			return err
		}
		return p.saveRoom()
	case "leave":
		if in.Phase != p.room.phase() {
			return duelStale
		}
		switch in.Phase {
		case "playing":
			p.room.finish(1-p.room.side(p.uid), "resign")
			return p.saveRoom()
		case "waiting":
			if err := p.cancel(); err != nil {
				return err
			}
		case "done":
			p.room = nil
		}
	}
	return p.saveProfile()
}
