package app

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"math/big"
	"strconv"
	"time"

	"taf-server/internal/arena"
	"taf-server/internal/jade"
	"taf-server/internal/pvp"
	"taf-server/internal/roster"
	"taf-server/internal/turn"

	"github.com/go-sql-driver/mysql"
)

// Lock order is always the caller's player row, then the shared room by PK.
// Quick matching tries the peer lock with SKIP LOCKED. Both seats see the same
// immutable replay prefix even when commands arrive on different servers.
type pvpTx struct {
	request
	*sql.Tx
	*snapshotCache
	api       *api
	roster    *roster.Profile
	rules     *pvp.Rules
	formation pvp.Formation
	room      *pvpRoom
	queue     *arenaTicket
	arena     *arena.Tables
}

// MySQL normalizes JSON. Fetch its canonical bytes after writing so the
// profile digest covers the exact formation and active room pointer on disk.
const pvpDocument = "CAST(JSON_OBJECT('formation',formation,'roomId',room_id) AS CHAR CHARACTER SET utf8mb4)"
const pvpDocumentQuery = "SELECT " + pvpDocument + " FROM pvp_profiles WHERE uid=?"

func (p *pvpTx) profileKey() string { return "taf:pvp:" + p.uid + ":profile" }
func pvpRoomKey(id string) string   { return "taf:pvp:room:" + id }

func (p *pvpTx) cacheProfile() error {
	if p.client == nil {
		return nil
	}
	var raw []byte
	if err := p.QueryRowContext(p, pvpDocumentQuery, p.uid).Scan(&raw); err != nil {
		return err
	}
	p.put(p.profileKey(), raw)
	return nil
}

func (p *pvpTx) load() error {
	// Initialize ownership before creating any PvP profile. Otherwise a
	// fresh guest can be mistaken for a pre-upgrade account.
	var err error
	p.roster, err = p.api.rosterFor(p.request, p.Tx)
	if err != nil {
		return err
	}
	raw, err := p.readSnapshot(p, p.Tx, p.profileKey(),
		"SELECT UNHEX(SHA2("+pvpDocument+",256)) FROM pvp_profiles WHERE uid=?",
		pvpDocumentQuery, p.uid)
	if errors.Is(err, sql.ErrNoRows) {
		p.formation = p.rules.Default
		team := p.roster.Team(p.formation.Team)
		if team == nil {
			// The default is a presentation-only preview for mirror practice.
			return nil
		}
		p.formation.Team = team
		if !p.eligible(p.formation) {
			return rosterChanged
		}
		return p.saveProfile()
	}
	if err != nil {
		return err
	}
	var profile struct {
		Formation pvp.Formation
		RoomID    string
	}
	if err = json.Unmarshal(raw, &profile); err != nil {
		return err
	}
	p.formation = profile.Formation
	// Backfill only the new field under the player lock. The active room
	// pointer and its original rules must survive the migration unchanged.
	if p.formation.Spirit == 0 && p.rules.SpiritMax > 0 {
		p.formation.Spirit = p.rules.Default.Spirit
		_, err = p.ExecContext(p, `UPDATE pvp_profiles SET formation=JSON_SET(formation,'$.spirit',CAST(? AS UNSIGNED))
			WHERE uid=?`, p.formation.Spirit, p.uid)
		if err != nil {
			return err
		}
		if err = p.cacheProfile(); err != nil {
			return err
		}
	}
	if profile.RoomID == "" {
		return nil
	}
	m, err := p.lockRoom(profile.RoomID)
	if err != nil {
		return err
	}
	if m == nil {
		// An expired waiting room can have its invitation reclaimed.
		return p.saveProfile()
	}
	if m.side(p.uid) == -1 {
		return duelNotFound
	}
	p.room = m
	now := time.Now().UnixMilli()
	if m.phase() == "waiting" && m.Deadline <= now {
		if err := p.cancel(); err != nil {
			return err
		}
		return p.saveProfile()
	}
	if m.phase() == "done" {
		if err = p.followRunback(now); err != nil {
			return err
		}
		m = p.room
	}
	advanced, err := m.advance(now)
	if err != nil || !advanced {
		return err
	}
	return p.saveRoom()
}

func (p *pvpTx) lockRoom(id string) (*pvpRoom, error) {
	m := &pvpRoom{ID: id}
	var hash []byte
	err := p.QueryRowContext(p, `SELECT rev,deadline_ms,UNHEX(SHA2(UNCOMPRESS(snapshot),256))
		FROM pvp_rooms WHERE id=? FOR UPDATE`, id).Scan(&m.Rev, &m.Deadline, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	key := pvpRoomKey(id)
	raw, hit := p.get(p, key, hash)
	if !hit {
		if err = p.QueryRowContext(p, "SELECT UNCOMPRESS(snapshot) FROM pvp_rooms WHERE id=?", id).Scan(&raw); err != nil {
			return nil, err
		}
		p.put(key, raw)
	}
	if err = json.Unmarshal(raw, m); err != nil {
		return nil, err
	}
	if m.Rules == nil || len(m.Seats[0].UID) != 32 || m.Battle != nil && (len(m.Seats[1].UID) != 32 || m.Seats[0].UID == m.Seats[1].UID) {
		return nil, errors.New("invalid pvp room snapshot")
	}
	if m.Battle != nil && m.Rules.SpiritMax > 0 && len(m.Battle.Spirits) != len(m.Seats) {
		return nil, errors.New("incomplete pvp spirit snapshot")
	}
	if m.Build != nil && !m.Build.valid([2][]int{m.Seats[0].Heroes, m.Seats[1].Heroes}) {
		return nil, errors.New("incomplete duel equipment snapshot")
	}
	return m, nil
}

func (p *pvpTx) saveProfile() error {
	raw, err := json.Marshal(p.formation)
	if err != nil {
		return err
	}
	var id sql.NullString
	if p.room != nil {
		id = sql.NullString{String: p.room.ID, Valid: true}
	}
	_, err = p.ExecContext(p, `INSERT INTO pvp_profiles(uid,formation,room_id) VALUES(?,?,?) AS new
		ON DUPLICATE KEY UPDATE formation=new.formation,room_id=new.room_id`, p.uid, string(raw), id)
	if err != nil {
		return err
	}
	return p.cacheProfile()
}

func (p *pvpTx) create() error {
	build := &duelBuild{Growth: make(pvp.DuelGrowth), Equipment: make(jade.Equipment)}
	if err := p.freeze(build, false); err != nil {
		return err
	}
	m := &pvpRoom{
		Build: build,
		ID:    randomHex(16), Rev: 1, Rules: p.rules,
		Seats:      [2]turn.Seat{{UID: p.uid, Heroes: p.formation.Team}},
		HostCells:  p.formation.Cells,
		HostSpirit: p.formation.Spirit,
	}
	for range 12 {
		n, err := rand.Int(rand.Reader, big.NewInt(900000))
		if err != nil {
			return err
		}
		m.Code = strconv.Itoa(100000 + int(n.Int64()))
		raw, err := json.Marshal(m)
		if err != nil {
			return err
		}
		now := time.Now().UnixMilli()
		m.Deadline = now + int64(m.Rules.RoomMs)
		// Reclaim an abandoned invite only on collision. A join or cancel
		// changes/deletes the row, so the expiry predicate must hold on write.
		var expired string
		err = p.QueryRowContext(p, "SELECT id FROM pvp_rooms WHERE invite_code=? AND deadline_ms<=? FOR UPDATE", m.Code, now).Scan(&expired)
		if err == nil {
			if _, err = p.ExecContext(p, "DELETE FROM pvp_rooms WHERE id=?", expired); err != nil {
				return err
			}
			p.put(pvpRoomKey(expired), nil)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		_, err = p.ExecContext(p, `INSERT INTO pvp_rooms(id,invite_code,rev,deadline_ms,snapshot)
			VALUES(?,?,?,?,COMPRESS(?))`, m.ID, m.Code, m.Rev, m.Deadline, raw)
		var dbErr *mysql.MySQLError
		if errors.As(err, &dbErr) && dbErr.Number == 1062 {
			continue
		}
		if err != nil {
			return err
		}
		p.room = m
		p.put(pvpRoomKey(m.ID), raw)
		return nil
	}
	return problem{503, "约战人数过多，请稍后再试"}
}

// The first successful join consumes the short code in the same transaction.
// Clients use the unambiguous full ID for all later operations.
func (p *pvpTx) saveRoom() error {
	m := p.room
	if m.phase() == "done" && len(m.Battle.Rounds) > 0 {
		if err := p.recordResult(); err != nil {
			return err
		}
		if err := p.offerRunback(); err != nil {
			return err
		}
	}
	return p.persistRoom()
}

// Poll and consent updates never record a second victory.
func (p *pvpTx) persistRoom() error {
	m := p.room
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	m.Rev++
	p.put(pvpRoomKey(m.ID), raw)
	_, err = p.ExecContext(p, `UPDATE pvp_rooms SET rev=?,invite_code=NULL,deadline_ms=?,snapshot=COMPRESS(?)
		WHERE id=?`, m.Rev, m.Deadline, raw, m.ID)
	return err
}

func (p *pvpTx) cancel() error {
	p.put(pvpRoomKey(p.room.ID), nil)
	_, err := p.ExecContext(p, "DELETE FROM pvp_rooms WHERE id=? AND invite_code IS NOT NULL", p.room.ID)
	p.room = nil
	return err
}

// A receipt and its effect commit atomically. A successful retry returns the
// latest profile, even when the original room has since been acknowledged.
func (p *pvpTx) receipt(op string, in pvpInput) (bool, error) {
	raw, err := json.Marshal(in)
	if err != nil {
		return false, err
	}
	hash := digest(op + ":" + string(raw))
	var prev []byte
	err = p.QueryRowContext(p, "SELECT input_hash FROM pvp_requests WHERE uid=? AND request_id=?", p.uid, in.RequestID).Scan(&prev)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = p.ExecContext(p, "INSERT INTO pvp_requests(uid,request_id,input_hash) VALUES(?,?,?)", p.uid, in.RequestID, hash)
		return false, err
	}
	if err != nil {
		return false, err
	}
	if !bytes.Equal(prev, hash) {
		return false, problem{409, "请求编号已用于其他操作"}
	}
	return true, nil
}
