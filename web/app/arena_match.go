package app

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"taf-server/internal/arena"
)

// Experience and match parameters are fixed on admission. Only visiting the
// queue refreshes presence, never the original deadline or search radius.
type arenaTicket struct {
	ID                      string
	Started, Last, Deadline int64
	Games, Wins             int
	Rules                   arena.MatchRules
}

func (q *arenaTicket) view() object {
	return object{"id": q.ID, "pollMs": q.Rules.PollMs, "deadline": q.Deadline, "suggestAt": q.Started + int64(q.Rules.SuggestSeconds)*1000}
}
func (q *arenaTicket) expired() bool { return q.Deadline <= time.Now().UnixMilli() }
func (q *arenaTicket) gap(now int64) int {
	return q.Rules.InitialGap + int(max(now-q.Started, 0)/(1000*int64(q.Rules.ExpandSeconds)))*q.Rules.ExpandGap
}

func (p *pvpTx) loadQueue(uid string, dst **arenaTicket) error {
	var q arenaTicket
	var raw []byte
	err := p.QueryRowContext(p, `SELECT ticket,started_ms,last_ms,deadline_ms,games,wins,rules FROM arena_queue WHERE uid=?`, uid).
		Scan(&q.ID, &q.Started, &q.Last, &q.Deadline, &q.Games, &q.Wins, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !q.expired() && (json.Unmarshal(raw, &q.Rules) != nil || q.Rules.Validate() != nil) {
		return problem{409, "快配规则不兼容"}
	}
	*dst = &q
	return nil
}

func (p *pvpTx) enqueue(r arena.MatchRules) error {
	if !p.rules.ValidFormation(p.formation) {
		return problem{409, "可用侠客已变化，请重新保存阵容"}
	}
	now := time.Now().UnixMilli()
	q := &arenaTicket{ID: randomHex(16), Started: now, Last: now, Deadline: now + int64(r.TimeoutSeconds)*1000, Rules: r}
	if err := p.QueryRowContext(p, `SELECT COUNT(*),COALESCE(SUM(outcome=1),0) FROM arena_results WHERE uid=?`, p.uid).Scan(&q.Games, &q.Wins); err != nil {
		return err
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = p.ExecContext(p, `INSERT INTO arena_queue(uid,ticket,started_ms,last_ms,deadline_ms,online_ms,games,wins,rules)
        VALUES(?,?,?,?,?,?,?,?,?)`, p.uid, q.ID, now, now, q.Deadline, r.OnlineSeconds*1000, q.Games, q.Wins, raw)
	if err != nil {
		return err
	}
	p.queue = q
	return p.pair()
}

func (p *pvpTx) dequeue() error {
	_, err := p.ExecContext(p, "DELETE FROM arena_queue WHERE uid=? AND ticket=?", p.uid, p.queue.ID)
	p.queue = nil
	return err
}

func (p *pvpTx) candidates(now int64) ([]string, error) {
	q := p.queue
	gap := q.gap(now)
	// Compare a smoothed win rate after the game-count distance. Do not
	// use any inventory, progression or client-supplied skill estimate.
	rows, err := p.QueryContext(p, `SELECT uid FROM arena_queue WHERE uid<>? AND deadline_ms>? AND last_ms+online_ms>?
        AND games BETWEEN ? AND ?
        ORDER BY ABS(games-?), ABS((wins+1)/(games+2)-?), started_ms,uid LIMIT 32`,
		p.uid, now, now, q.Games-gap, q.Games+gap, q.Games, float64(q.Wins+1)/float64(q.Games+2))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []string
	for rows.Next() {
		var uid string
		if err := rows.Scan(&uid); err != nil {
			return nil, err
		}
		result = append(result, uid)
	}
	return result, rows.Err()
}

// Never wait on a second player's lock. A busy peer will try again on
// their own poll. Re-read both occupancy and the ticket after locking.
// The transient six-digit invitation never commits as joinable.
func (p *pvpTx) pair() error {
	now := time.Now().UnixMilli()
	q := p.queue
	if _, err := p.ExecContext(p, "UPDATE arena_queue SET last_ms=? WHERE uid=?", now, p.uid); err != nil {
		return err
	}
	candidates, err := p.candidates(now)
	if err != nil {
		return err
	}
	for _, uid := range candidates {
		var locked string
		err = p.QueryRowContext(p, "SELECT uid FROM players WHERE uid=? FOR UPDATE SKIP LOCKED", uid).Scan(&locked)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		var other *arenaTicket
		if err = p.loadQueue(uid, &other); err != nil {
			return err
		}
		now = time.Now().UnixMilli()
		if other == nil || other.Deadline <= now || other.Last+1000*int64(other.Rules.OnlineSeconds) <= now {
			continue
		}
		delta := other.Games - q.Games
		if max(delta, -delta) > min(q.gap(now), other.gap(now)) {
			continue
		}
		peer := &pvpTx{request: p.request, Tx: p.Tx, snapshotCache: p.snapshotCache, rules: p.rules, queue: other}
		peer.uid = uid
		if err = peer.load(); err != nil {
			return err
		}
		if peer.room != nil || !p.rules.ValidFormation(peer.formation) {
			continue
		}
		if q.expired() {
			return p.dequeue()
		}
		if err = p.create(); err != nil {
			return err
		}
		if err = p.room.join(uid, peer.formation, time.Now().UnixMilli()); err != nil {
			return err
		}
		peer.room = p.room
		if err = p.saveRoom(); err != nil {
			return err
		}
		for _, seat := range []*pvpTx{p, peer} {
			if err = seat.saveProfile(); err != nil {
				return err
			}
			if err = seat.dequeue(); err != nil {
				return err
			}
		}
		break
	}
	return nil
}

// A completed room is immutable. A per-seat reference makes its public
// replay available after acknowledgement without copying private orders.
func (p *pvpTx) recordResult() error {
	m := p.room
	b := m.Battle
	for i, seat := range m.Seats {
		outcome := 0
		if b.Winner == i {
			outcome = 1
		} else if b.Winner != -1 {
			outcome = -1
		}
		if _, err := p.ExecContext(p, `INSERT INTO arena_results(uid,room_id,outcome,complete) VALUES(?,?,?,?)`,
			seat.UID, m.ID, outcome, b.Reason == "wipe" || b.Reason == "limit"); err != nil {
			return err
		}
	}
	return nil
}

func (p *pvpTx) lobby(data object, tables *arena.Tables) error {
	var first, id string
	var rev int
	err := p.QueryRowContext(p, "SELECT id,rev FROM arena_drills WHERE uid=?", p.uid).Scan(&id, &rev)
	if err == nil {
		data["hasDrill"] = true
		data["drillRef"] = object{"id": id, "rev": rev}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	err = p.QueryRowContext(p, "SELECT room_id FROM arena_results WHERE uid=? ORDER BY complete DESC,seq LIMIT 1", p.uid).Scan(&first)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	data["recordId"] = first
	if tables == nil {
		return nil
	}
	n := tables.Match.LossStreak
	rows, err := p.QueryContext(p, "SELECT room_id,outcome FROM arena_results WHERE uid=? ORDER BY seq DESC LIMIT ?", p.uid, n)
	if err != nil {
		return err
	}
	defer rows.Close()
	var losses int
	var latest string
	for rows.Next() {
		var outcome int
		var roomID string
		if err := rows.Scan(&roomID, &outcome); err != nil {
			return err
		}
		if outcome != -1 {
			return nil
		}
		if losses == 0 {
			latest = roomID
		}
		losses++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if losses == n {
		data["suggestPractice"] = true
		m, err := p.lockRoom(latest)
		if err != nil {
			return err
		}
		if m != nil && m.phase() == "done" && m.side(p.uid) >= 0 {
			data["suggestion"] = m.lessonFor(m.side(p.uid))
		}
	}
	return nil
}

// Only revealed orders can explain a mistake. A plain loss does not imply
// the player aimed at a protected target.
func (m *pvpRoom) lessonFor(side int) string {
	rounds := m.Battle.Rounds
	for i := len(rounds) - 1; i >= 0; i-- {
		r := rounds[i]
		for _, skill := range m.Battle.Skills {
			if skill.Mode != "focus" {
				continue
			}
			for _, u := range r.Start {
				mine, enemy := r.Orders[side], r.Orders[1-side]
				if mine.Skill == skill.ID && mine.Target == u.ID && u.Shield > 0 {
					return "blockedFocus"
				}
				if enemy.Skill == skill.ID && enemy.Target == u.ID && u.Shield == 0 {
					return "unprotected"
				}
			}
		}
	}
	return "loss"
}
