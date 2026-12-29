package app

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"taf-server/internal/pvp"
)

type puzzleState struct {
	Rev     int
	Game    *pvp.StoryPuzzle
	Openers []pvp.Order
}

type puzzleInput struct {
	Mode      string `json:"mode"`
	Action    string `json:"action"`
	Key       string `json:"key"`
	Rev       int    `json:"rev"`
	RequestID string `json:"requestId"`
	Round     int    `json:"round"`
	Skill     *int   `json:"skill"`
	Target    *int   `json:"target"`
}

func (in puzzleInput) valid() bool {
	if in.Mode != "daily" && in.Mode != "weekly" {
		return false
	}
	if in.Action == "order" {
		if in.Skill == nil || in.Target == nil || in.Round < 1 {
			return false
		}
	} else if in.Round != 0 || in.Skill != nil || in.Target != nil {
		return false
	}
	if in.Action == "profile" {
		return in.Rev == 0 && in.Key == "" && in.RequestID == ""
	}
	return (in.Action == "order" || in.Action == "restart" || in.Action == "current") &&
		requestID.MatchString(in.RequestID) && in.Rev > 0 && in.Key != ""
}

// A period change never discards a board mid-attempt. Switching explicitly
// starts the current puzzle. Restart always replays the saved opening.
func (a *api) storyPuzzle(r request) (object, error) {
	var in puzzleInput
	if decodePractice(r, &in) != nil || !in.valid() {
		return nil, invalid
	}
	return a.withSnapshots(r, func(tx *sql.Tx, c *snapshotCache) (object, error) {
		key := "taf:story:" + r.uid + ":puzzle:" + in.Mode
		raw, err := c.readSnapshot(r, tx, key, "SELECT snapshot_hash FROM story_puzzles WHERE uid=? AND mode=?",
			"SELECT UNCOMPRESS(snapshot) FROM story_puzzles WHERE uid=? AND mode=?", r.uid, in.Mode)
		fresh := errors.Is(err, sql.ErrNoRows)
		if !fresh && err != nil {
			return nil, err
		}
		current, err := a.pvp.NewStoryPuzzle(in.Mode, r.now)
		if err != nil {
			return nil, err
		}
		state := puzzleState{Rev: 1, Game: current, Openers: []pvp.Order{}}
		if !fresh {
			state = puzzleState{}
			if json.Unmarshal(raw, &state) != nil || state.Rev < 1 || state.Game == nil ||
				state.Game.Mode != in.Mode || state.Game.View().Key == "" {
				return nil, practiceReadOnly
			}
		} else if in.Action != "profile" {
			return nil, storyStale
		}
		changed := fresh
		if in.Action != "profile" {
			retry, err := storyReceipt(r, tx, "puzzle/"+in.Mode+"/"+in.Action, storyInput{
				RequestID: in.RequestID, ID: in.Key, Rev: in.Rev, Round: in.Round, Skill: in.Skill, Target: in.Target})
			if err != nil {
				return nil, err
			}
			if !retry {
				g := state.Game
				if in.Rev != state.Rev || in.Key != g.Key {
					return nil, storyStale
				}
				switch in.Action {
				case "restart":
					if err := g.Restart(); err != nil {
						return nil, practiceReadOnly
					}
				case "current":
					if current.Key == g.Key {
						return nil, storyStale
					}
					state.Game, state.Openers = current, []pvp.Order{}
				case "order":
					if g.Done || g.Battle.Round != in.Round {
						return nil, storyStale
					}
					if err := g.Play(in.Round, pvp.Order{Skill: *in.Skill, Target: *in.Target}); err != nil {
						return nil, problem{400, "灵令、目标或灵力无效"}
					}
					if g.Won {
						if err := a.countWeekly(r, tx, "puzzle"); err != nil {
							return nil, err
						}
						first := g.View().Battle.Rounds[0].Orders[0]
						if !slices.Contains(state.Openers, first) {
							state.Openers = append(state.Openers, first)
						}
					}
				}
				state.Rev++
				changed = true
			}
		}
		if changed {
			raw, err = json.Marshal(state)
			if err != nil {
				return nil, err
			}
			_, err = tx.ExecContext(r, `INSERT INTO story_puzzles(uid,mode,snapshot,snapshot_hash) VALUES(?,?,COMPRESS(?),?) AS new
                ON DUPLICATE KEY UPDATE snapshot=new.snapshot,snapshot_hash=new.snapshot_hash`, r.uid, in.Mode, raw, digest(string(raw)))
			if err != nil {
				return nil, err
			}
			c.put(key, raw)
		}
		return object{"rev": state.Rev, "puzzle": state.Game.View(), "newPeriod": state.Game.Key != current.Key, "openers": state.Openers}, nil
	})
}
