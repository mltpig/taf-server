package app

import (
	"database/sql"
	"encoding/json"
	"errors"
)

func (j *jadeTx) rematchKey() string { return "taf:jade:" + j.uid + ":rematch" }

func (j *jadeTx) loadRematch(cleared int) (*rematchBook, error) {
	raw, err := j.readSnapshot(j, j.Tx, j.rematchKey(), "SELECT snapshot_hash FROM jade_rematches WHERE uid=?",
		"SELECT UNCOMPRESS(snapshot) FROM jade_rematches WHERE uid=?", j.uid)
	if errors.Is(err, sql.ErrNoRows) {
		return &rematchBook{Rev: 1, Best: make([]int, cleared)}, nil
	}
	if err != nil {
		return nil, err
	}
	var s rematchBook
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	if s.Rev < 1 || len(s.Best) > cleared || s.Stage < 0 || s.Stage >= len(s.Best) {
		return nil, errors.New("incompatible jade rematch progress")
	}
	if m := s.Match; m != nil {
		if m.Rules == nil || m.Rules.Story == nil || !m.Rules.ValidFormation(m.Formation) || m.RewardDust <= 0 ||
			len(m.Battle.Units) != 2*len(m.Formation.Team) || m.Battle.RoundLimit != m.Rules.RoundLimit {
			return nil, errors.New("incompatible jade rematch snapshot")
		}
		if m.Rules, err = m.Rules.RestoreStory(s.Stage); err != nil {
			return nil, err
		}
		for i, id := range m.Formation.Team {
			if m.Battle.Units[i].ID != id || m.Equipment[id] == nil {
				return nil, errors.New("incomplete jade rematch equipment")
			}
		}
	}
	s.Best = append(s.Best, make([]int, cleared-len(s.Best))...)
	return &s, nil
}

// Called on a new revision only. The transition to victory, account/stage
// receipt, inventory credit and retry receipt all share the same transaction.
func (j *jadeTx) saveRematch(s *rematchBook) error {
	if m := s.Match; m != nil && m.Dust > 0 {
		_, err := j.ExecContext(j, "INSERT INTO jade_rematch_rewards(uid,stage,battle_id,dust) VALUES(?,?,?,?)",
			j.uid, s.Stage, m.ID, m.Dust)
		if err != nil {
			return err
		}
		j.profile.Dust += m.Dust
		if err := j.save(); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = j.ExecContext(j, `INSERT INTO jade_rematches(uid,snapshot,snapshot_hash) VALUES(?,COMPRESS(?),?) AS new
		ON DUPLICATE KEY UPDATE snapshot=new.snapshot,snapshot_hash=new.snapshot_hash`, j.uid, raw, digest(string(raw)))
	if err == nil {
		j.put(j.rematchKey(), raw)
	}
	return err
}
