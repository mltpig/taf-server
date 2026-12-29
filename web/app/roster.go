package app

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"taf-server/internal/pvp"
	"taf-server/internal/roster"

	http "github.com/dobyte/due/component/http/v2"
)

func (a *api) registerRoster(v1 http.Router) error {
	if err := roster.Validate(slices.Collect(maps.Keys(a.pvp.Heroes)), len(a.pvp.Default.Team), len(pvp.StoryStages())); err != nil {
		return err
	}
	if a.pvp.Automatic() {
		mediums := roster.Config().Mediums
		for id := range a.pvp.Heroes {
			if slices.Contains(mediums, id) != (a.pvp.Lab.Fields[id].ID > 0) {
				return fmt.Errorf("roster: inconsistent medium %d", id)
			}
		}
	}
	v1.Post("/roster/profile", a.handle(true, a.rosterProfile))
	v1.Post("/roster/action", a.handle(true, a.rosterAction))
	return nil
}

func rosterView(p *roster.Profile) object {
	return object{"profile": p, "rules": roster.Config(), "weekTasks": weeklyTasks(), "weekRule": guidance.Week[0]}
}

func (a *api) rosterProfile(r request) (object, error) {
	var in map[string]json.RawMessage
	if json.Unmarshal(r.body, &in) != nil || len(in) != 0 {
		return nil, invalid
	}
	return a.withPlayer(r, func(tx *sql.Tx) (object, error) {
		p, err := a.rosterFor(r, tx)
		if err != nil {
			return nil, err
		}
		return rosterView(p), nil
	})
}

type rosterInput struct {
	RequestID string `json:"requestId"`
	Rev       int    `json:"rev"`
	roster.Action
}

func parseRosterInput(body []byte) (rosterInput, error) {
	var in rosterInput
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	if d.Decode(&in) != nil || in.Rev < 1 || !requestID.MatchString(in.RequestID) || !in.Valid() {
		return rosterInput{}, invalid
	}
	// Zero means "train all". Require it explicitly so a missing or null
	// field never silently consumes a player's remaining shards.
	if in.Op == "train" {
		var train struct {
			Count *int `json:"count"`
		}
		if json.Unmarshal(body, &train) != nil || train.Count == nil {
			return rosterInput{}, invalid
		}
	}
	return in, nil
}

func (a *api) rosterAction(r request) (object, error) {
	in, err := parseRosterInput(r.body)
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	hash := digest(string(payload))
	apply := func(tx *sql.Tx, p *roster.Profile, shop *jadeTx) (object, error) {
		var previous, raw []byte
		var results []roster.Result
		err := tx.QueryRowContext(r, "SELECT input_hash,results FROM roster_requests WHERE uid=? AND request_id=?", r.uid, in.RequestID).Scan(&previous, &raw)
		switch {
		case err == nil:
			// A retry after an intervening action still returns the original
			// rolls together with the latest authoritative account state.
			if !bytes.Equal(previous, hash) {
				return nil, problem{409, "请求编号已用于其他操作"}
			}
			if err = json.Unmarshal(raw, &results); err != nil {
				return nil, err
			}
		case errors.Is(err, sql.ErrNoRows):
			if in.Rev != p.Rev {
				return nil, problem{409, "侠客进度已更新，请同步后重试"}
			}
			if shop != nil {
				results, err = p.Buy(in.Action, &shop.profile.Dust)
				if err == nil {
					err = shop.save()
				}
			} else {
				results, err = p.Apply(in.Action)
			}
			if err != nil {
				var conflict roster.Conflict
				if errors.As(err, &conflict) {
					return nil, problem{409, conflict.Error()}
				}
				return nil, err
			}
			if err = saveRoster(r, tx, p); err != nil {
				return nil, err
			}
			raw, err = json.Marshal(results)
			if err != nil {
				return nil, err
			}
			_, err = tx.ExecContext(r, `INSERT INTO roster_requests(uid,request_id,input_hash,results)
				VALUES(?,?,?,?)`, r.uid, in.RequestID, hash, raw)
			if err != nil {
				return nil, err
			}
		default:
			return nil, err
		}
		data := rosterView(p)
		data["results"] = results
		if shop != nil {
			data["dust"] = shop.profile.Dust
		}
		return data, nil
	}
	// Only a purchase needs access to jade. Its debit, delivery and receipt
	// all commit under the same player lock, including on a cache miss.
	if in.Op == "buy" {
		return a.withJade(r, func(j *jadeTx) (object, error) {
			return apply(j.Tx, j.owner, j)
		})
	}
	return a.withPlayer(r, func(tx *sql.Tx) (object, error) {
		p, err := a.rosterFor(r, tx)
		if err != nil {
			return nil, err
		}
		return apply(tx, p, nil)
	})
}
