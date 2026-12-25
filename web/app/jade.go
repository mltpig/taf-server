package app

import (
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"taf-server/internal/jade"
)

func (a *api) jadeData(j *jadeTx) object {
	return object{"profile": j.profile, "bonuses": a.jade.Bonuses(j.profile)}
}

func (a *api) jadeProfile(r request) (object, error) {
	return a.withJade(r, func(j *jadeTx) (object, error) {
		data := a.jadeData(j)
		data["jade"], data["abyss"] = a.jade.JadeJSON, a.jade.AbyssJSON
		id, err := j.active()
		if err != nil {
			return nil, err
		}
		if id != "" {
			raw, err := j.snapshot(id)
			if err != nil {
				return nil, err
			}
			timeline, err := a.jade.Replay(raw)
			if err != nil {
				return nil, err
			}
			data["battle"] = timeline
		}
		return data, nil
	})
}

func (a *api) jadeAction(r request) (object, error) {
	var in jade.Action
	if json.Unmarshal(r.body, &in) != nil || !requestID.MatchString(in.RequestID) {
		return nil, invalid
	}
	return a.withJade(r, func(j *jadeTx) (object, error) {
		_, retry, err := j.receipt(in.RequestID, in)
		if err != nil {
			return nil, err
		}
		if !retry {
			if !a.jade.Apply(j.profile, in) {
				return nil, problem{400, "魂玉操作无效或材料不足"}
			}
			if err = j.save(); err != nil {
				return nil, err
			}
		}
		return a.jadeData(j), nil
	})
}

// A missing formation selects the configured cells. An explicit null or a
// null element must not be silently decoded as an empty formation or cell zero.
type jadeCells []int

func (c *jadeCells) UnmarshalJSON(raw []byte) error {
	var cells []*int
	if err := json.Unmarshal(raw, &cells); err != nil || cells == nil {
		return invalid
	}
	*c = make(jadeCells, len(cells))
	for i, cell := range cells {
		if cell == nil {
			return invalid
		}
		(*c)[i] = *cell
	}
	return nil
}

func (a *api) jadeStart(r request) (object, error) {
	var in struct {
		RequestID string    `json:"requestId"`
		Team      []int     `json:"team"`
		Region    *int      `json:"region"`
		Tier      *int      `json:"tier"`
		Cells     jadeCells `json:"cells,omitempty"`
	}
	if json.Unmarshal(r.body, &in) != nil || !requestID.MatchString(in.RequestID) || in.Region == nil || in.Tier == nil ||
		!a.jade.ValidTeam(in.Team, *in.Region, *in.Tier) || !a.jade.ValidCells(in.Cells) {
		return nil, invalid
	}
	return a.withJade(r, func(j *jadeTx) (object, error) {
		id, retry, err := j.receipt(in.RequestID, in)
		if err != nil {
			return nil, err
		}
		if !retry {
			id, err = j.active()
			if err != nil {
				return nil, err
			}
		}
		var raw []byte
		if id == "" {
			id = randomHex(16)
			b := a.jade.Simulate(id, in.Team, in.Cells, *in.Region, *in.Tier, a.jade.Bonuses(j.profile))
			raw, err = json.Marshal(b)
			if err != nil {
				return nil, err
			}
			// Freeze the roll in MySQL without disclosing or assigning it until finish.
			loot, dust := []jade.Jade{}, 0
			if b.Win {
				loot, dust = a.jade.Reward(b.Region, b.Tier)
			}
			items, err := json.Marshal(loot)
			if err != nil {
				return nil, err
			}
			ready := time.Now().UnixMilli() + int64(b.DurationMs)
			_, err = j.ExecContext(r, `INSERT INTO jade_battles(uid,battle_id,timeline,timeline_hash,ready_ms,region,tier,win,loot,dust)
    VALUES(?,?,COMPRESS(?),?,?,?,?,?,?,?)`, r.uid, id, raw, digest(string(raw)), ready, b.Region, b.Tier, b.Win, string(items), dust)
			if err != nil {
				return nil, err
			}
			j.writes[j.key(id)] = raw
		} else {
			raw, err = j.snapshot(id)
			if err != nil {
				return nil, err
			}
			raw, err = a.jade.Replay(raw)
			if err != nil {
				return nil, err
			}
		}
		if !retry {
			_, err = j.ExecContext(r, "UPDATE jade_requests SET battle_id=? WHERE uid=? AND request_id=?", id, r.uid, in.RequestID)
			if err != nil {
				return nil, err
			}
		}
		return object{"battle": json.RawMessage(raw)}, nil
	})
}

func (a *api) jadeFinish(r request) (object, error) {
	var in struct {
		ID string `json:"battleId"`
	}
	if json.Unmarshal(r.body, &in) != nil || len(in.ID) != 32 {
		return nil, invalid
	}
	if _, err := hex.DecodeString(in.ID); err != nil {
		return nil, invalid
	}
	return a.withJade(r, func(j *jadeTx) (object, error) {
		var ready int64
		var region, tier, dust int
		var win, settled bool
		var raw []byte
		err := j.QueryRowContext(r, `SELECT ready_ms,region,tier,win,loot,dust,settled FROM jade_battles
   WHERE uid=? AND battle_id=?`, r.uid, in.ID).Scan(&ready, &region, &tier, &win, &raw, &dust, &settled)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, problem{404, "战斗不存在"}
		}
		if err != nil {
			return nil, err
		}
		if !settled && time.Now().UnixMilli() < ready {
			return nil, problem{409, "战斗尚未结束"}
		}
		var loot []jade.Jade
		if err = json.Unmarshal(raw, &loot); err != nil {
			return nil, err
		}
		if !settled {
			if win {
				if err = a.jade.CheckItems(loot); err != nil {
					return nil, err
				}
				j.profile.Deposit(loot, dust, region, tier)
				if err = j.save(); err != nil {
					return nil, err
				}
				raw, err = json.Marshal(loot)
				if err != nil {
					return nil, err
				}
			}
			_, err = j.ExecContext(r, "UPDATE jade_battles SET settled=TRUE,loot=? WHERE uid=? AND battle_id=?", string(raw), r.uid, in.ID)
			if err != nil {
				return nil, err
			}
		}
		data := a.jadeData(j)
		data["win"], data["loot"], data["dust"] = win, loot, dust
		return data, nil
	})
}
