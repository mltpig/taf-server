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
	return object{"profile": j.profile, "bonuses": a.jade.Bonuses(j.profile), "canHunt": j.profile.Loadout != nil && requirePersonalTeam(j.owner, j.profile.Loadout.Team) == nil}
}

func (a *api) jadeProfile(r request) (object, error) {
	return a.withJade(r, func(j *jadeTx) (object, error) {
		if err := a.ensureHuntLoadout(j); err != nil {
			return nil, err
		}
		data := a.jadeData(j)
		first, err := a.firstStatus(j)
		if err != nil {
			return nil, err
		}
		data["first"] = first
		data["jade"], data["abyss"] = a.jade.JadeJSON, a.jade.AbyssJSON
		data["five"] = a.jade.FivePublic()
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
			if in.Op != "craft" && !j.owner.Owns(in.ID) {
				return nil, problem{400, "仅已招募的侠客可以操作魂玉"}
			}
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

// Omission keeps the legacy request hash. Explicit null and zero are invalid.
type jadeSpirit int

func (s *jadeSpirit) UnmarshalJSON(raw []byte) error {
	var id int
	if err := json.Unmarshal(raw, &id); err != nil || id <= 0 {
		return invalid
	}
	*s = jadeSpirit(id)
	return nil
}

// Retain the old JSON field order for request receipts created before the
// five-hero migration. An existing receipt can replay, never open a new fight.
type huntStartInput struct {
	RequestID  string         `json:"requestId"`
	Team       []int          `json:"team"`
	Region     *int           `json:"region"`
	Tier       *int           `json:"tier"`
	Spirit     jadeSpirit     `json:"spirit,omitempty"`
	Cells      jadeCells      `json:"cells,omitempty"`
	Strategy   *jade.Strategy `json:"strategy,omitempty"`
	LoadoutRev *int           `json:"loadoutRev,omitempty"`
	DeferFirst bool           `json:"deferFirst,omitempty"`
}

func (a *api) jadeStart(r request) (object, error) {
	var in huntStartInput
	if json.Unmarshal(r.body, &in) != nil || !requestID.MatchString(in.RequestID) || in.Region == nil || in.Tier == nil {
		return nil, invalid
	}
	return a.withJade(r, func(j *jadeTx) (object, error) {
		id, retry, err := j.receipt(in.RequestID, in)
		if err != nil {
			return nil, err
		}
		if !retry {
			// The new client sends only its observed revision, region and tier.
			// Resolve it under the player lock before snapshotting jade bonuses.
			if in.LoadoutRev == nil || in.Team != nil || in.Cells != nil || in.Spirit != 0 || in.Strategy != nil {
				return nil, invalid
			}
			if err = a.ensureHuntLoadout(j); err != nil {
				return nil, err
			}
			saved := j.profile.Loadout
			if err := requirePersonalTeam(j.owner, saved.Team); err != nil {
				return nil, err
			}
			if *in.LoadoutRev != saved.Rev {
				return nil, huntChanged
			}
			if !a.jade.ValidFiveTeam(saved.Team, *in.Region, *in.Tier) || saved.Cells == nil || !a.jade.ValidFiveCells(saved.Cells) {
				return nil, invalid
			}
			id, err = j.active()
			if err != nil {
				return nil, err
			}
		}
		var raw []byte
		if id == "" {
			if retry {
				return nil, invalid
			}
			id = randomHex(16)
			saved := j.profile.Loadout
			battleTables := *a.jade
			battleTables.Five = a.jade.Five.WithProgress(saved.Team, j.owner.BonusBP, j.owner.TalentRage)
			b := battleTables.SimulateFive(id, saved.Team, saved.Cells, *in.Region, *in.Tier, a.jade.Bonuses(j.profile))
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
			j.put(j.key(id), raw)
			if err = a.openHuntReview(j, b, in.DeferFirst); err != nil {
				return nil, err
			}
			if err = j.cacheSettlement(id); err != nil {
				return nil, err
			}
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
		state, err := j.settlement(in.ID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, problem{404, "战斗不存在"}
		}
		if err != nil {
			return nil, err
		}
		if state.Pending {
			return nil, problem{409, "请先完成通灵决策"}
		}
		if !state.Settled && time.Now().UnixMilli() < state.Ready {
			return nil, problem{409, "战斗尚未结束"}
		}
		review, err := j.huntReview(in.ID)
		if err != nil {
			return nil, err
		}
		if !state.Settled {
			if state.Win {
				if err = a.jade.CheckItems(state.Loot); err != nil {
					return nil, err
				}
				if err := a.countWeekly(r, j.Tx, "hunt"); err != nil {
					return nil, err
				}
				j.profile.Deposit(state.Loot, state.Dust, state.Region, state.Tier)
				if review != nil {
					if err = a.settleHuntReview(j, in.ID, review); err != nil {
						return nil, err
					}
				}
				if err = j.save(); err != nil {
					return nil, err
				}
			}
			raw, err := json.Marshal(state.Loot)
			if err != nil {
				return nil, err
			}
			_, err = j.ExecContext(r, "UPDATE jade_battles SET settled=TRUE,loot=? WHERE uid=? AND battle_id=?", string(raw), r.uid, in.ID)
			if err != nil {
				return nil, err
			}
			if err = j.cacheSettlement(in.ID); err != nil {
				return nil, err
			}
		}
		data := a.jadeData(j)
		first, err := a.firstStatus(j)
		if err != nil {
			return nil, err
		}
		data["first"] = first
		if review != nil {
			data["review"] = review.Result
		}
		data["win"], data["loot"], data["dust"] = state.Win, state.Loot, state.Dust
		return data, nil
	})
}
