package app

import (
	"bytes"
	"encoding/json"

	"taf-server/internal/jade"
)

var huntChanged = problem{409, "深渊布阵已更新，请确认最新阵容"}

// Read old profiles under the same player lock as equipment and settlement.
// A local lineup never becomes a migration source, even on first sign-in.
func (a *api) ensureHuntLoadout(j *jadeTx) error {
	if j.profile.Loadout != nil {
		return nil
	}
	j.profile.Loadout = a.jade.DefaultLoadout()
	return j.save()
}

func (a *api) jadeLoadout(r request) (object, error) {
	var in struct {
		RequestID string    `json:"requestId"`
		Rev       int       `json:"rev"`
		Team      []int     `json:"team"`
		Cells     jadeCells `json:"cells"`
	}
	dec := json.NewDecoder(bytes.NewReader(r.body))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || !requestID.MatchString(in.RequestID) || in.Rev < 1 ||
		!a.jade.ValidFiveTeam(in.Team, 0, 0) || in.Cells == nil || !a.jade.ValidFiveCells(in.Cells) {
		return nil, invalid
	}
	return a.withJade(r, func(j *jadeTx) (object, error) {
		_, retry, err := j.receipt(in.RequestID, in)
		if err != nil {
			return nil, err
		}
		if err = a.ensureHuntLoadout(j); err != nil {
			return nil, err
		}
		if !retry {
			if j.profile.Loadout.Rev != in.Rev {
				return nil, huntChanged
			}
			id, err := j.active()
			if err != nil {
				return nil, err
			}
			if id != "" {
				return nil, problem{409, "请先完成当前的深渊挑战"}
			}
			j.profile.Loadout = &jade.Loadout{Rev: in.Rev + 1, Team: in.Team, Cells: in.Cells}
			if err = j.save(); err != nil {
				return nil, err
			}
		}
		return a.jadeData(j), nil
	})
}
