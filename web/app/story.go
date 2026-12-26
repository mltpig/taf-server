package app

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"taf-server/internal/pvp"
)

// The only exception to sealed orders is an explicitly configured lesson
// preview. Private rules and the match itself never go on the wire.
type storyMatch struct {
	ID       string
	Stage    int
	Rules    *pvp.Rules
	Battle   pvp.Battle
	Enemy    pvp.Order
	Deadline int64
	Misses   int
	Guide    *storyGuide          `json:",omitempty"`
	Practice *pvp.Practice        `json:",omitempty"`
	Review   *pvp.PracticeSummary `json:",omitempty"`
}

type storyBook struct {
	Rev       int
	Formation pvp.Formation
	Stage     int
	Best      []int
	Match     *storyMatch
	Skipped   bool            `json:",omitempty"`
	Seen      map[string]bool `json:",omitempty"`
}

var storyStale = problem{409, "主线进度已更新，请同步后重试"}

func (s *storyBook) view(current *pvp.Rules) object {
	stages, beasts := pvp.StoryStages(), pvp.StoryBeasts()
	result := object{"rev": s.Rev, "formation": s.Formation, "stage": s.Stage, "best": s.Best, "stages": stages, "beasts": beasts}
	if m := s.Match; m != nil {
		current = m.Rules
		if saved := current.Story; saved != nil {
			stages[m.Stage] = saved.StoryStage
			for _, beast := range saved.Beasts {
				beasts[beast.ID] = beast.Name
			}
		}
		done := m.Battle.Reason != "pending"
		phase := "playing"
		if done {
			phase = "done"
		}
		result["room"] = object{"id": m.ID, "stage": m.Stage, "rev": s.Rev, "phase": phase, "side": 0,
			"names": []string{"我方", stages[m.Stage].Name}, "deadline": m.Deadline,
			"locked": [2]bool{done, true}, "misses": [2]int{m.Misses, 0}, "battle": m.Battle}
		if hint := current.StoryForecast(m.Stage, &m.Battle); hint != "" {
			result["room"].(object)["forecast"] = hint
		}
		if done && m.Review != nil {
			result["room"].(object)["review"] = m.Review
		}
	}
	s.showGuidance(result)
	result["rules"] = current.Public()
	return result
}

func (s *storyBook) resolve(order pvp.Order, late bool, base int64) error {
	m := s.Match
	b := &m.Battle
	if late {
		m.Misses++
		if m.Misses >= m.Rules.TimeoutLimit {
			b.Winner, b.Reason, m.Deadline = 1, "timeout", 0
			m.Guide = nil
			return nil
		}
	} else {
		m.Misses = 0
	}
	if err := m.Rules.ResolveStory(m.Stage, b, [2]pvp.Order{order, m.Enemy}, [2]bool{late, false}); err != nil {
		return err
	}
	turns := len(b.Rounds)
	m.recordLesson(b.Rounds[turns-1])
	m.Deadline = 0
	if b.Reason == "pending" {
		m.Enemy = m.Rules.StoryOrder(m.Stage, b)
		m.Deadline = base + int64(m.Rules.DecisionMs) + int64(b.Rounds[turns-1].PlaybackMs)
		s.beginLesson()
	} else if b.Winner == 0 {
		if m.Stage == len(s.Best) {
			s.Best = append(s.Best, turns)
		} else {
			s.Best[m.Stage] = min(s.Best[m.Stage], turns)
		}
		s.Stage = min(m.Stage+1, len(pvp.StoryStages())-1)
	}
	return nil
}

// Resolve overdue choices from their original deadlines, even after a restart.
// An order arriving late must never be applied to the following turn.
func (s *storyBook) advance(now int64) error {
	for m := s.Match; m != nil && m.Battle.Reason == "pending" && !m.paused() && now >= m.Deadline; {
		if err := s.resolve(pvp.Order{}, true, m.Deadline); err != nil {
			return err
		}
		s.Rev++
	}
	return nil
}

type storyInput struct {
	RequestID string    `json:"requestId"`
	Rev       int       `json:"rev"`
	Stage     *int      `json:"stage"`
	Team      []int     `json:"team"`
	Cells     jadeCells `json:"cells"`
	Spirit    pvpSpirit `json:"spirit"`
	ID        string    `json:"id"`
	Round     int       `json:"round"`
	Skill     *int      `json:"skill"`
	Target    *int      `json:"target"`
}

func (in storyInput) validFor(op string) bool {
	if op != "profile" && (!requestID.MatchString(in.RequestID) || in.Rev <= 0) {
		return false
	}
	if op != "save" && (in.Team != nil || in.Cells != nil || in.Spirit != 0) {
		return false
	}
	if op != "order" && (in.Skill != nil || in.Target != nil || in.Round != 0) {
		return false
	}
	if (op == "select" || op == "start") != (in.Stage != nil) {
		return false
	}
	if op == "order" || op == "leave" {
		return len(in.ID) == 32
	}
	if op == "ack" || op == "skip" {
		return len(in.ID) == 32 || op == "skip" && in.ID == ""
	}
	return in.ID == ""
}

func (s *storyBook) apply(op string, in storyInput, rules *pvp.Rules, now int64) error {
	m := s.Match
	if op == "ack" || op == "skip" {
		return s.dismissLesson(in.ID, op == "skip", now)
	}
	if op == "leave" || op == "order" {
		if m == nil || in.ID != m.ID {
			return storyStale
		}
		if op == "leave" {
			s.Match = nil
			return nil
		}
		if m.Battle.Reason != "pending" || in.Round != m.Battle.Round {
			return storyStale
		}
		if in.Skill == nil || in.Target == nil {
			return invalid
		}
		order := pvp.Order{Skill: *in.Skill, Target: *in.Target}
		if !m.Rules.ValidOrder(&m.Battle, 0, order) {
			return problem{400, "灵令、目标或灵力无效"}
		}
		return s.resolve(order, false, now)
	}
	if m != nil && (op != "start" || m.Battle.Reason == "pending") {
		return storyStale
	}
	if op == "save" {
		f := pvp.Formation{Team: in.Team, Cells: in.Cells, Spirit: int(in.Spirit)}
		if f.Spirit == 0 || !rules.ValidFormation(f) {
			return problem{400, "布阵或守护无效"}
		}
		s.Formation = f
		return nil
	}
	if in.Stage == nil || *in.Stage < 0 || *in.Stage >= len(pvp.StoryStages()) {
		return invalid
	}
	if *in.Stage > len(s.Best) {
		return problem{409, "请先通过前一关"}
	}
	s.Stage = *in.Stage
	if op == "select" {
		return nil
	}
	if op != "start" {
		return invalid
	}
	rules, err := rules.ForStory(s.Stage)
	if err != nil {
		return err
	}
	b, err := rules.StartStory(s.Stage, s.Formation)
	if err != nil {
		return err
	}
	s.Match = &storyMatch{ID: randomHex(16), Rules: rules, Stage: s.Stage, Battle: b,
		Deadline: now + int64(rules.FirstMs), Enemy: rules.StoryOrder(s.Stage, &b)}
	s.Match.Practice, err = pvp.NewPractice(s.Stage, s.Formation)
	if err != nil {
		return err
	}
	s.startGuide()
	return nil
}

func storyLoad(r request, tx *sql.Tx, c *snapshotCache, key string, rules *pvp.Rules) (*storyBook, error) {
	raw, err := c.readSnapshot(r, tx, key, "SELECT snapshot_hash FROM story_profiles WHERE uid=?",
		"SELECT UNCOMPRESS(snapshot) FROM story_profiles WHERE uid=?", r.uid)
	if errors.Is(err, sql.ErrNoRows) {
		return &storyBook{Formation: rules.Default, Best: []int{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var s storyBook
	if err = json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	n := len(pvp.StoryStages())
	if s.Rev < 1 || s.Best == nil || len(s.Best) > n || s.Stage < 0 || s.Stage >= n || s.Stage > len(s.Best) || !s.validClock() ||
		s.Match != nil && (s.Match.Stage < 0 || s.Match.Stage >= n || s.Match.Stage > len(s.Best) || s.Match.Rules == nil || len(s.Match.Battle.Units) != 10) {
		return nil, errors.New("invalid story snapshot")
	}
	if m := s.Match; m != nil {
		if m.Rules, err = m.Rules.RestoreStory(m.Stage); err != nil {
			return nil, err
		}
	}
	return &s, nil
}

func storyReceipt(r request, tx *sql.Tx, op string, in storyInput) (bool, error) {
	raw, err := json.Marshal(in)
	if err != nil {
		return false, err
	}
	hash := digest(op + ":" + string(raw))
	var prior []byte
	err = tx.QueryRowContext(r, "SELECT input_hash FROM story_requests WHERE uid=? AND request_id=?", r.uid, in.RequestID).Scan(&prior)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = tx.ExecContext(r, "INSERT INTO story_requests(uid,request_id,input_hash) VALUES(?,?,?)", r.uid, in.RequestID, hash)
		return false, err
	}
	if err != nil {
		return false, err
	}
	if !bytes.Equal(hash, prior) {
		return false, problem{409, "请求编号已用于其他操作"}
	}
	return true, nil
}

func (a *api) storyRoute(op string) func(request) (object, error) {
	return func(r request) (object, error) {
		var in storyInput
		d := json.NewDecoder(bytes.NewReader(r.body))
		d.DisallowUnknownFields()
		if d.Decode(&in) != nil || !in.validFor(op) {
			return nil, invalid
		}
		return a.withSnapshots(r, func(tx *sql.Tx, c *snapshotCache) (object, error) {
			key := "taf:story:" + r.uid + ":profile"
			s, err := storyLoad(r, tx, c, key, a.pvp)
			if err != nil {
				return nil, err
			}
			rev := s.Rev
			if rev == 0 {
				s.Rev = 1
			}
			now := time.Now().UnixMilli()
			if err = s.advance(now); err != nil {
				return nil, err
			}
			if op != "profile" {
				retry, err := storyReceipt(r, tx, op, in)
				if err != nil {
					return nil, err
				}
				if !retry {
					if in.Rev != rev {
						return nil, storyStale
					}
					// Return the timed-out round instead of rolling the
					// automatic action back or charging an extra command.
					if s.Rev == rev {
						if err = s.apply(op, in, a.pvp, now); err != nil {
							return nil, err
						}
						s.Rev++
					}
				}
			}
			if s.Rev != rev {
				if err := s.archivePractice(r, tx); err != nil {
					return nil, err
				}
				raw, err := json.Marshal(s)
				if err != nil {
					return nil, err
				}
				_, err = tx.ExecContext(r, `INSERT INTO story_profiles(uid,snapshot,snapshot_hash) VALUES(?,COMPRESS(?),?) AS new
                    ON DUPLICATE KEY UPDATE snapshot=new.snapshot,snapshot_hash=new.snapshot_hash`, r.uid, raw, digest(string(raw)))
				if err != nil {
					return nil, err
				}
				c.put(key, raw)
			}
			return s.view(a.pvp), nil
		})
	}
}
