package app

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	http "github.com/dobyte/due/component/http/v2"
	"taf-server/internal/pvp"
)

func (a *api) registerPractice(v1 http.Router) error {
	if _, err := pvp.NewPractice(0, a.pvp.Default); err != nil {
		return err
	}
	if _, err := a.pvp.NewStoryPuzzle("daily", time.Now()); err != nil {
		return err
	}
	v1.Post("/story/practice", a.handle(true, a.storyPractice))
	v1.Post("/story/notebook", a.handle(true, a.storyNotebook))
	v1.Post("/story/puzzle", a.handle(true, a.storyPuzzle))
	return nil
}

var practiceReadOnly = problem{409, "该局无法还原，请查看原战报"}

type practiceReport struct {
	ID       string
	Stage    int
	Rules    *pvp.Rules
	Practice *pvp.Practice
	Battle   pvp.Battle
}

func (m *storyMatch) report() practiceReport {
	return practiceReport{m.ID, m.Stage, m.Rules, m.Practice, m.Battle}
}

// Award a proof only, never loot or attributes. Preserve the first round
// proving each stage's seal separately for official play and practice.
func (m practiceReport) saveProof(r request, tx *sql.Tx, trial bool, turn *pvp.PracticeTurn) error {
	if turn == nil || turn.Seal == nil {
		return nil
	}
	raw, err := json.Marshal(object{"id": m.ID, "name": m.Practice.Rule.Name, "next": m.Practice.Rule.Next,
		"turn": turn, "skills": m.Battle.Skills})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(r, `INSERT INTO story_marks(uid,stage,trial,proof) VALUES(?,?,?,COMPRESS(?))
        ON DUPLICATE KEY UPDATE proof=proof`, r.uid, m.Stage, trial, raw)
	return err
}

// Called under the existing player lock, once at settlement. The archive
// omits pending commands, timers and lesson state, and is bounded per stage.
func (s *storyBook) archivePractice(r request, tx *sql.Tx) error {
	m := s.Match
	if m == nil || m.Battle.Reason == "pending" || m.Review != nil || len(m.Battle.Rounds) == 0 {
		return nil
	}
	report := m.report()
	summary, proof := m.Practice.Summarize(m.Rules, m.Stage, &m.Battle)
	m.Review = summary
	raw, err := json.Marshal(report)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(r, `INSERT INTO story_reports(uid,stage,match_id,rev,snapshot) VALUES(?,?,?,?,COMPRESS(?)) AS new
        ON DUPLICATE KEY UPDATE match_id=new.match_id,rev=new.rev,snapshot=new.snapshot`, r.uid, m.Stage, m.ID, s.Rev, raw)
	if err != nil {
		return err
	}
	return report.saveProof(r, tx, false, proof)
}

func (a *api) practiceReport(r request, tx *sql.Tx, c *snapshotCache, in storyInput) (practiceReport, error) {
	// Deliberately do not call advance, apply or any settlement routine.
	var report practiceReport
	s, err := storyLoad(r, tx, c, "taf:story:"+r.uid+":profile", a.pvp)
	if err != nil {
		return report, err
	}
	if m := s.Match; m != nil && m.ID == in.ID {
		if in.Rev != s.Rev {
			return report, storyStale
		}
		return m.report(), nil
	}
	var raw []byte
	err = tx.QueryRowContext(r, "SELECT UNCOMPRESS(snapshot) FROM story_reports WHERE uid=? AND match_id=? AND rev=?",
		r.uid, in.ID, in.Rev).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return report, storyStale
	}
	if err != nil {
		return report, err
	}
	if json.Unmarshal(raw, &report) != nil || report.ID != in.ID || report.Battle.Reason == "pending" {
		return report, practiceReadOnly
	}
	return report, nil
}

func decodePractice(r request, dst any) error {
	d := json.NewDecoder(bytes.NewReader(r.body))
	d.DisallowUnknownFields()
	return d.Decode(dst)
}

func (a *api) storyPractice(r request) (object, error) {
	var in storyInput
	if decodePractice(r, &in) != nil || len(in.ID) != 32 || in.Round < 1 || in.Rev < 1 || in.Stage != nil ||
		in.Team != nil || in.Cells != nil || in.Spirit != 0 || (in.Target == nil) != (in.Skill == nil) ||
		(in.Skill == nil && in.RequestID != "") || (in.Skill != nil && !requestID.MatchString(in.RequestID)) {
		return nil, invalid
	}
	return a.withSnapshots(r, func(tx *sql.Tx, c *snapshotCache) (object, error) {
		m, err := a.practiceReport(r, tx, c, in)
		if err != nil {
			return nil, err
		}
		if in.Round > len(m.Battle.Rounds) {
			return nil, storyStale
		}
		var order *pvp.Order
		retry := false
		if in.Skill != nil {
			retry, err = storyReceipt(r, tx, "practice", in)
			if err != nil {
				return nil, err
			}
			order = &pvp.Order{Skill: *in.Skill, Target: *in.Target}
		}
		result, err := m.Practice.Compare(m.Rules, m.Stage, &m.Battle, in.Round, order)
		if errors.Is(err, pvp.ErrPracticeOrder) {
			return nil, problem{400, "灵令、目标或灵力无效"}
		}
		if err != nil {
			if order != nil {
				return nil, practiceReadOnly
			}
			return object{"id": m.ID, "readOnly": true, "log": m.Battle.Rounds[in.Round-1], "skills": m.Battle.Skills, "rounds": len(m.Battle.Rounds)}, nil
		}
		if !retry && result.Trial != nil && result.Trial.Log.Orders[0] != result.Original.Log.Orders[0] {
			if err = m.saveProof(r, tx, true, result.Trial); err != nil {
				return nil, err
			}
		}
		return object{"id": m.ID, "rounds": len(m.Battle.Rounds), "comparison": result}, nil
	})
}

func (a *api) storyNotebook(r request) (object, error) {
	if decodePractice(r, &struct{}{}) != nil {
		return nil, invalid
	}
	return a.withPlayer(r, func(tx *sql.Tx) (object, error) {
		rows, err := tx.QueryContext(r, "SELECT stage,match_id,rev FROM story_reports WHERE uid=? ORDER BY rev DESC", r.uid)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		entries := []object{}
		byStage := map[int]object{}
		for rows.Next() {
			var stage, rev int
			var id string
			if err = rows.Scan(&stage, &id, &rev); err != nil {
				return nil, err
			}
			entry := object{"id": id, "stage": stage, "rev": rev}
			byStage[stage] = entry
			entries = append(entries, entry)
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		marks, err := tx.QueryContext(r, "SELECT stage,trial,UNCOMPRESS(proof) FROM story_marks WHERE uid=?", r.uid)
		if err != nil {
			return nil, err
		}
		defer marks.Close()
		for marks.Next() {
			var stage int
			var trial bool
			var proof []byte
			if err = marks.Scan(&stage, &trial, &proof); err != nil {
				return nil, err
			}
			field := "official"
			if trial {
				field = "trial"
			}
			if byStage[stage] == nil {
				// A player may practise a revealed turn and then retreat.
				entry := object{"stage": stage}
				byStage[stage] = entry
				entries = append(entries, entry)
			}
			byStage[stage][field] = json.RawMessage(proof)
		}
		return object{"entries": entries}, marks.Err()
	})
}
