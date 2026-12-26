package app

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"taf-server/internal/jade"
)

// Read and write under withJade's player lock. The grant survives recycling
// and is independent of both the active battle and the device that opened it.
type firstState struct {
	Rule   jade.FirstReward `json:"rule"`
	Status string           `json:"status"`
	Award  *jade.Supplement `json:"award,omitempty"`
}

func (a *api) firstStatus(j *jadeTx) (firstState, error) {
	f := a.jade.FirstReward
	s := firstState{Rule: f, Status: "locked"}
	var raw []byte
	var claimed bool
	err := j.QueryRowContext(j, "SELECT claimed,award FROM jade_first_rewards WHERE uid=? AND reward_key=?", j.uid, f.Key).Scan(&claimed, &raw)
	if err == nil {
		s.Status = "available"
		if claimed {
			s.Status = "claimed"
		}
		err = json.Unmarshal(raw, &s.Award)
		return s, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return s, err
	}
	// Old ledgers only keep the maximum won tier. A higher tier alone
	// cannot prove this specific victory because any tier can be selected.
	if best := j.profile.Best[f.Region]; best == f.Tier+1 {
		s.Status = "available"
	} else if best > f.Tier+1 {
		var won bool
		if err = j.QueryRowContext(j, `SELECT EXISTS(SELECT 1 FROM jade_battles
			WHERE uid=? AND region=? AND tier=? AND win=1 AND settled=1)`, j.uid, f.Region, f.Tier).Scan(&won); err != nil {
			return s, err
		}
		if won {
			s.Status = "available"
		}
	}
	return s, nil
}

func (a *api) saveFirst(j *jadeTx, key string, award *jade.Supplement, claim, reserved bool) error {
	if claim {
		if err := a.jade.Grant(j.profile, award); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(award)
	if err != nil {
		return err
	}
	if reserved {
		_, err = j.ExecContext(j, "UPDATE jade_first_rewards SET claimed=1,award=? WHERE uid=? AND reward_key=? AND claimed=0", raw, j.uid, key)
	} else {
		_, err = j.ExecContext(j, "INSERT INTO jade_first_rewards(uid,reward_key,claimed,award) VALUES(?,?,?,?)", j.uid, key, claim, raw)
	}
	return err
}

func (a *api) jadeClaim(r request) (object, error) {
	var in struct {
		RequestID string `json:"requestId"`
		Key       string `json:"key"`
	}
	dec := json.NewDecoder(bytes.NewReader(r.body))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || !requestID.MatchString(in.RequestID) || in.Key == "" {
		return nil, invalid
	}
	return a.withJade(r, func(j *jadeTx) (object, error) {
		_, retry, err := j.receipt(in.RequestID, in)
		if err != nil {
			return nil, err
		}
		s, err := a.firstStatus(j)
		if err != nil {
			return nil, err
		}
		if in.Key != s.Rule.Key || s.Status == "locked" || retry && s.Status != "claimed" {
			return nil, problem{409, "首胜资格已变化，请刷新"}
		}
		if s.Status == "available" {
			reserved := s.Award != nil
			if !reserved {
				award := s.Rule.Choose(j.profile, a.jade.RollFirst())
				s.Award = &award
			}
			if err = a.saveFirst(j, in.Key, s.Award, true, reserved); err != nil {
				return nil, err
			}
			s.Status = "claimed"
			if err = j.save(); err != nil {
				return nil, err
			}
		}
		data := a.jadeData(j)
		data["first"] = s
		return data, nil
	})
}

// Only Result is public. Roll, thresholds and comparison inputs are fixed at
// start. A later equipment edit or faster run cannot change this receipt.
type huntReview struct {
	Team, Cells []int
	Gear, Rules []byte
	Rule        *jade.FirstReward
	Roll        *jade.Jade
	Defer       bool
	Result      struct {
		PreviousMs int              `json:"previousMs"`
		DeltaMs    int              `json:"deltaMs"`
		Formation  bool             `json:"formationChanged"`
		Gear       bool             `json:"gearChanged"`
		Rules      bool             `json:"rulesChanged"`
		Extra      *jade.Supplement `json:"extra,omitempty"`
		Deferred   bool             `json:"deferred,omitempty"`
	}
}

func (a *api) openHuntReview(j *jadeTx, b jade.Battle, deferFirst bool) error {
	h := huntReview{Team: b.Team, Cells: b.Cells}
	var gear []jade.Jade
	for _, x := range j.profile.Bag {
		if slices.Contains(b.Team, x.Owner) {
			gear = append(gear, x)
		}
	}
	items, err := json.Marshal(gear)
	if err != nil {
		return err
	}
	rules, err := json.Marshal([]any{a.jade.Five.Public(), a.jade.Jade, a.jade.Hunts[b.Region], a.jade.Battle.Lords[b.Region], b.HP, a.jade.Battle.AttackScale, a.jade.Progression, a.jade.Effects})
	if err != nil {
		return err
	}
	h.Gear, h.Rules = digest(string(items)), digest(string(rules))
	f := a.jade.FirstReward
	if b.Win && f.Region == b.Region && f.Tier == b.Tier {
		rolled := a.jade.RollFirst()
		h.Rule, h.Roll, h.Defer = &f, &rolled, deferFirst
	}
	var raw []byte
	var ms int
	err = j.QueryRowContext(j, `SELECT h.snapshot,h.duration_ms FROM jade_hunt_reviews h
		JOIN jade_battles b ON b.uid=h.uid AND b.battle_id=h.battle_id
		WHERE h.uid=? AND h.boss=? AND h.region=? AND h.tier=? AND b.settled=1 AND b.win=1
		ORDER BY h.duration_ms,h.battle_id LIMIT 1`, j.uid, b.BossID, b.Region, b.Tier).Scan(&raw, &ms)
	if err == nil {
		var prior huntReview
		if err = json.Unmarshal(raw, &prior); err != nil {
			return err
		}
		h.Result.PreviousMs = ms
		if b.Win {
			h.Result.DeltaMs = b.DurationMs - ms
		}
		h.Result.Formation = !slices.Equal(prior.Team, b.Team) || !slices.Equal(prior.Cells, b.Cells)
		h.Result.Gear, h.Result.Rules = !bytes.Equal(h.Gear, prior.Gear), !bytes.Equal(h.Rules, prior.Rules)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	raw, err = json.Marshal(h)
	if err != nil {
		return err
	}
	_, err = j.ExecContext(j, `INSERT INTO jade_hunt_reviews(uid,battle_id,boss,region,tier,duration_ms,snapshot)
		VALUES(?,?,?,?,?,?,?)`, j.uid, b.ID, b.BossID, b.Region, b.Tier, b.DurationMs, raw)
	return err
}

func (j *jadeTx) huntReview(id string) (*huntReview, error) {
	var raw []byte
	err := j.QueryRowContext(j, "SELECT snapshot FROM jade_hunt_reviews WHERE uid=? AND battle_id=?", j.uid, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil // Pre-upgrade fights keep old loot and may claim via profile.
	}
	if err != nil {
		return nil, err
	}
	var h huntReview
	err = json.Unmarshal(raw, &h)
	return &h, err
}

func (a *api) settleHuntReview(j *jadeTx, id string, h *huntReview) error {
	if h.Rule == nil {
		return nil
	}
	var exists bool
	if err := j.QueryRowContext(j, "SELECT EXISTS(SELECT 1 FROM jade_first_rewards WHERE uid=? AND reward_key=?)", j.uid, h.Rule.Key).Scan(&exists); err != nil || exists {
		return err
	}
	if h.Roll == nil || h.Rule.Key != a.jade.FirstReward.Key {
		return problem{409, "首胜配置需要迁移"}
	}
	award := h.Rule.Choose(j.profile, *h.Roll)
	if err := a.saveFirst(j, h.Rule.Key, &award, !h.Defer, false); err != nil {
		return err
	}
	h.Result.Extra, h.Result.Deferred = &award, h.Defer
	raw, err := json.Marshal(h)
	if err != nil {
		return err
	}
	_, err = j.ExecContext(j, "UPDATE jade_hunt_reviews SET snapshot=? WHERE uid=? AND battle_id=?", raw, j.uid, id)
	return err
}
