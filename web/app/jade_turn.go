package app

import (
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"time"

	"taf-server/internal/jade"
	"taf-server/internal/turn"
)

// This private snapshot is never returned to clients or stored in the public
// replay cache. Freeze equipment and rules once, even across config reloads.
type abyssSession struct {
	Match turn.Match[jade.Command]
	Rules *jade.Tables
	Kits  map[int]jade.Bonus
}

func (j *jadeTx) decisionKey(id string) string {
	return "taf:jade:" + j.uid + ":decision:" + id
}

func (j *jadeTx) openDecision(t *jade.Tables, b jade.Battle, kits map[int]jade.Bonus) error {
	s := abyssSession{Kits: kits, Rules: t, Match: turn.Match[jade.Command]{
		Seats:  [2]turn.Seat{{UID: j.uid, Heroes: b.Team}, {Heroes: []int{-1}}},
		Acting: turn.Left, After: len(b.Events),
	}}
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	j.put(j.decisionKey(b.ID), raw)
	_, err = j.ExecContext(j, "INSERT INTO turn_sessions(battle_id,mode,snapshot) VALUES(?,'abyss',COMPRESS(?))", b.ID, raw)
	return err
}

func (a *api) jadeCommand(r request) (object, error) {
	var in struct {
		RequestID string `json:"requestId"`
		BattleID  string `json:"battleId"`
		After     int    `json:"after"`
		Skill     *int   `json:"skill"`
		Target    int    `json:"target,omitempty"`
		Swap      int    `json:"swap,omitempty"`
		Auto      bool   `json:"auto,omitempty"`
	}
	if json.Unmarshal(r.body, &in) != nil || !requestID.MatchString(in.RequestID) || len(in.BattleID) != 32 || in.After < 1 || in.Skill == nil || *in.Skill < 0 || in.Target < 0 || in.Swap < 0 || in.Auto && *in.Skill != 0 {
		return nil, invalid
	}
	if _, err := hex.DecodeString(in.BattleID); err != nil {
		return nil, invalid
	}
	return a.withJade(r, func(j *jadeTx) (object, error) {
		id, retry, err := j.receipt(in.RequestID, in)
		if err != nil {
			return nil, err
		}
		if retry && id != in.BattleID {
			return nil, invalid
		}
		// A request can only read the authenticated user's timeline.
		raw, err := j.snapshot(in.BattleID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, problem{404, "战斗不存在"}
		}
		if err != nil {
			return nil, err
		}
		if retry {
			return object{"battle": json.RawMessage(raw)}, nil
		}
		var prev jade.Battle
		if err = json.Unmarshal(raw, &prev); err != nil {
			return nil, err
		}
		stale := problem{409, "战斗已推进，请同步当前回合"}
		if prev.Decision == nil || prev.Strategy == nil || len(prev.Events) != in.After {
			return nil, stale
		}
		snapshot, err := j.readSnapshot(j, j.Tx, j.decisionKey(in.BattleID),
			"SELECT UNHEX(SHA2(UNCOMPRESS(snapshot),256)) FROM turn_sessions WHERE battle_id=? AND mode='abyss' FOR UPDATE",
			"SELECT UNCOMPRESS(snapshot) FROM turn_sessions WHERE battle_id=? AND mode='abyss' FOR UPDATE", in.BattleID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, stale
		}
		if err != nil {
			return nil, err
		}
		var s abyssSession
		if err = json.Unmarshal(snapshot, &s); err != nil {
			return nil, err
		}
		if s.Rules == nil {
			return nil, errors.New("missing turn rules")
		}
		if err = s.Rules.Restore(); err != nil {
			return nil, err
		}
		choice := jade.Command{Skill: *in.Skill, Target: in.Target, Swap: in.Swap, Auto: in.Auto}
		if err = s.Match.Accept(r.uid, in.After, choice); err != nil {
			return nil, stale
		}
		cmds := make([]jade.Command, len(s.Match.Log))
		for k, v := range s.Match.Log {
			cmds[k] = v.Action
		}
		b, err := s.Rules.SimulateStrategy(prev.ID, prev.Team, prev.Cells, prev.Region, prev.Tier, s.Kits, prev.Spirit, *prev.Strategy, cmds)
		if err != nil {
			return nil, problem{400, "当前无法执行此通灵指令"}
		}
		if len(b.Events) <= in.After || !reflect.DeepEqual(prev.Events, b.Events[:in.After]) {
			return nil, errors.New("battle command changed a committed action")
		}
		if b.Decision != nil {
			s.Match.After = len(b.Events)
			snapshot, err = json.Marshal(s)
			if err == nil {
				j.put(j.decisionKey(b.ID), snapshot)
				_, err = j.ExecContext(j, "UPDATE turn_sessions SET snapshot=COMPRESS(?) WHERE battle_id=?", snapshot, b.ID)
			}
		} else {
			j.put(j.decisionKey(b.ID), nil)
			_, err = j.ExecContext(j, "DELETE FROM turn_sessions WHERE battle_id=?", b.ID)
		}
		if err != nil {
			return nil, err
		}
		raw, err = json.Marshal(b)
		if err != nil {
			return nil, err
		}
		// A reward is rolled exactly once at a terminal win, in the transaction
		// that consumes the final decision. A later finish still checks time.
		loot, dust := []jade.Jade{}, 0
		if b.Decision == nil && b.Win {
			loot, dust = s.Rules.Reward(b.Region, b.Tier)
		}
		items, err := json.Marshal(loot)
		if err != nil {
			return nil, err
		}
		_, err = j.ExecContext(j, `UPDATE jade_battles SET timeline=COMPRESS(?),timeline_hash=?,
   ready_ms=GREATEST(ready_ms,?)+?,win=?,loot=?,dust=? WHERE uid=? AND battle_id=? AND settled=FALSE`,
			raw, digest(string(raw)), time.Now().UnixMilli(), b.DurationMs-prev.DurationMs, b.Win, string(items), dust, r.uid, b.ID)
		if err != nil {
			return nil, err
		}
		_, err = j.ExecContext(j, "UPDATE jade_requests SET battle_id=? WHERE uid=? AND request_id=?", b.ID, r.uid, in.RequestID)
		if err != nil {
			return nil, err
		}
		j.put(j.key(b.ID), raw)
		if err = j.cacheSettlement(b.ID); err != nil {
			return nil, err
		}
		return object{"battle": json.RawMessage(raw)}, nil
	})
}
