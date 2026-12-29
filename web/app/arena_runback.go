package app

import (
	"encoding/json"
	"errors"
	"slices"
	"time"

	"taf-server/internal/pvp"
)

// Keep the old battle immutable. The pointer to its successor is sealed
// under this room's lock; each player acknowledges under their own lock.
type runback struct {
	WindowMs int64
	Accepted [2]bool
	Locked   [2]*pvp.Formation
	NextID   string
}

func (r *runback) adjusting() bool { return r.Accepted[0] && r.Accepted[1] }

func (r *runback) view(side int, deadline int64) object {
	v := object{"deadline": deadline, "accepted": r.Accepted, "locked": [2]bool{r.Locked[0] != nil, r.Locked[1] != nil}}
	if f := r.Locked[side]; f != nil {
		v["mine"] = f
	}
	return v
}

type actionSummary struct {
	Hero   int `json:"hero"`
	Target int `json:"target"`
	Damage int `json:"damage"`
}

type attackDifference struct {
	Round  int           `json:"round"`
	Before actionSummary `json:"before"`
	After  actionSummary `json:"after"`
}

func firstChange(before, after *pvp.Battle) *attackDifference {
	summarize := func(a pvp.Attack) actionSummary {
		s := actionSummary{Hero: a.Hero, Target: a.Target}
		for _, h := range a.Hits {
			s.Damage += h.Damage
		}
		return s
	}
	for i := range min(len(before.Rounds), len(after.Rounds)) {
		left, right := before.Rounds[i].Events, after.Rounds[i].Events
		for j := range min(len(left), len(right)) {
			a, b := summarize(left[j]), summarize(right[j])
			if a != b {
				return &attackDifference{Round: i + 1, Before: a, After: b}
			}
		}
	}
	return nil
}

func (p *pvpTx) offerRunback() error {
	m := p.room
	b := m.Battle
	if p.arena == nil || m.Build == nil || m.Rules.SpiritMax == 0 || (b.Reason != "wipe" && b.Reason != "limit") {
		return nil
	}
	if m.PreviousID != "" {
		// This predecessor has already closed. Never take a backwards
		// FOR UPDATE lock while another seat can be following its link.
		var raw []byte
		if err := p.QueryRowContext(p, "SELECT UNCOMPRESS(snapshot) FROM pvp_rooms WHERE id=?", m.PreviousID).Scan(&raw); err != nil {
			return err
		}
		var old struct{ Battle *pvp.Battle }
		if err := json.Unmarshal(raw, &old); err != nil {
			return err
		}
		if old.Battle != nil {
			m.Difference = firstChange(old.Battle, b)
		}
	}
	cfg := p.arena.Match
	m.Runback = &runback{WindowMs: int64(cfg.AdjustSeconds) * 1000}
	// A normal ending is revealed by the client before showing consent.
	m.Deadline = time.Now().UnixMilli() + int64(b.Rounds[len(b.Rounds)-1].PlaybackMs) + int64(cfg.InviteSeconds)*1000
	return nil
}

func (m *pvpRoom) previousFormation(side int) pvp.Formation {
	f := pvp.Formation{Team: m.Seats[side].Heroes, Spirit: m.Battle.Spirits[side]}
	for _, u := range m.Battle.Units {
		if (u.ID < 0) == (side == 1) {
			f.Cells = append(f.Cells, u.Cell)
		}
	}
	return f
}

// Exactly zero or one exchange of occupied cells. Hero substitutions,
// relocating to an empty cell, rotations and duplicate cells are rejected.
func (m *pvpRoom) adjustment(side int, in pvpInput) (*pvp.Formation, error) {
	f := m.previousFormation(side)
	if m.Rules.Automatic() && in.Spirit == 0 {
		in.Spirit = pvpSpirit(f.Spirit)
	}
	if len(in.Team) != 0 || len(in.Cells) != len(f.Cells) || in.Spirit <= 0 {
		return nil, invalid
	}
	f.Spirit = int(in.Spirit)
	diff := 0
	for i, cell := range in.Cells {
		if cell == nil || !slices.Contains(f.Cells, *cell) {
			return nil, invalid
		}
		if *cell != f.Cells[i] {
			diff++
		}
	}
	if diff > 2 {
		return nil, invalid
	}
	for i, cell := range in.Cells {
		f.Cells[i] = *cell
	}
	if !m.Rules.ValidFormation(f) {
		return nil, invalid
	}
	return &f, nil
}

func (p *pvpTx) runback(op string, in pvpInput) error {
	m := p.room
	now := time.Now().UnixMilli()
	if m == nil || m.ID != in.ID || m.phase() != "done" || m.Runback == nil || m.Deadline <= now {
		return duelStale
	}
	r, side := m.Runback, m.side(p.uid)
	if op == "again" {
		if r.Accepted[side] {
			return duelStale
		}
		if len(in.Team) != 0 || len(in.Cells) != 0 {
			return invalid
		}
		r.Accepted[side] = true
		if r.adjusting() {
			m.Deadline = now + r.WindowMs
		}
	} else {
		if !r.adjusting() || r.Locked[side] != nil {
			return duelStale
		}
		f, err := m.adjustment(side, in)
		if err != nil {
			return err
		}
		r.Locked[side] = f
		if r.Locked[1-side] != nil {
			return p.followRunback(now)
		}
	}
	return p.persistRoom()
}

func (m *pvpRoom) nextDuel(start int64) (*pvpRoom, error) {
	var teams [2]pvp.Formation
	for i, f := range m.Runback.Locked {
		if f == nil {
			teams[i] = m.previousFormation(i)
		} else {
			teams[i] = *f
		}
	}
	// Priority only changes after non-final rounds.
	first := m.Battle.Priority ^ ((m.Battle.Round - 1) & 1)
	b, err := m.Rules.Start(teams, 1-first)
	if err != nil {
		return nil, err
	}
	build := &duelBuild{Growth: m.Build.Growth, TalentRage: m.Build.TalentRage, Equipment: m.Build.Equipment.FreshDuel()}
	if err = build.applyOpening(m.Rules, &b); err != nil {
		return nil, err
	}
	next := &pvpRoom{
		ID: randomHex(16), Rev: 1, Code: m.Code, PreviousID: m.ID, Build: build,
		Rules: m.Rules, Seats: m.Seats, HostCells: teams[0].Cells, HostSpirit: teams[0].Spirit,
		Battle: &b,
	}
	next.openRound(start)
	return next, nil
}

// New matches need no invitation. Profile links are advanced lazily, so
// concurrent locks, exits and timeout polls never need the other player lock.
func (p *pvpTx) followRunback(now int64) error {
	m := p.room
	r := m.Runback
	if r == nil {
		return nil
	}
	if r.NextID == "" {
		if !r.adjusting() {
			if now < m.Deadline {
				return nil
			}
			m.Runback = nil
			m.Deadline = 0
			return p.persistRoom()
		}
		if now < m.Deadline && (r.Locked[0] == nil || r.Locked[1] == nil) {
			return nil
		}
		next, err := m.nextDuel(min(now, m.Deadline))
		if err != nil {
			return err
		}
		raw, err := json.Marshal(next)
		if err != nil {
			return err
		}
		if _, err = p.ExecContext(p, `INSERT INTO pvp_rooms(id,rev,deadline_ms,snapshot) VALUES(?,?,?,COMPRESS(?))`,
			next.ID, next.Rev, next.Deadline, raw); err != nil {
			return err
		}
		p.put(pvpRoomKey(next.ID), raw)
		r.NextID = next.ID
		r.Locked = [2]*pvp.Formation{}
		m.Deadline = 0
		if err = p.persistRoom(); err != nil {
			return err
		}
	}
	next, err := p.lockRoom(r.NextID)
	if err != nil {
		return err
	}
	if next == nil || next.PreviousID != m.ID || next.side(p.uid) != m.side(p.uid) {
		return errors.New("invalid runback link")
	}
	if err = p.api.countWeekly(p.request, p.Tx, "arena"); err != nil {
		return err
	}
	p.room = next
	return p.saveProfile()
}
