package app

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"taf-server/internal/jade"
)

// Reproduce the last four-seat writer, including the exact pre-loadout
// receipt layout. Only this test fixture can create a legacy battle.
func seedLegacyHunt(t *testing.T, a *api, uid string, start object) string {
	t.Helper()
	var in struct {
		RequestID string         `json:"requestId"`
		Team      []int          `json:"team"`
		Region    int            `json:"region"`
		Tier      int            `json:"tier"`
		Spirit    int            `json:"spirit,omitempty"`
		Cells     []int          `json:"cells,omitempty"`
		Strategy  *jade.Strategy `json:"strategy,omitempty"`
	}
	body, err := json.Marshal(start)
	if err != nil || json.Unmarshal(body, &in) != nil || len(in.Team) != 4 {
		t.Fatal("invalid four-seat fixture")
	}
	id := randomHex(16)
	r := request{Context: t.Context(), uid: uid, now: time.Now()}
	_, err = a.withJade(r, func(j *jadeTx) (object, error) {
		if _, retry, err := j.receipt(in.RequestID, in); err != nil || retry {
			return nil, fmt.Errorf("expected an unused legacy request ID, retry=%v err=%v", retry, err)
		}
		kits := a.jade.Bonuses(j.profile)
		var b jade.Battle
		if in.Strategy == nil {
			b = a.jade.SimulateWithSpirit(id, in.Team, in.Cells, in.Region, in.Tier, kits, in.Spirit)
		} else {
			b, err = a.jade.SimulateStrategy(id, in.Team, in.Cells, in.Region, in.Tier, kits, in.Spirit, *in.Strategy, nil)
			if err != nil {
				return nil, err
			}
			if b.Decision != nil {
				if err := j.openDecision(a.jade, b, kits); err != nil {
					return nil, err
				}
			}
		}
		raw, err := json.Marshal(b)
		if err != nil {
			return nil, err
		}
		loot, dust := []jade.Jade{}, 0
		if b.Win && b.Decision == nil {
			loot, dust = a.jade.Reward(b.Region, b.Tier)
		}
		items, err := json.Marshal(loot)
		if err != nil {
			return nil, err
		}
		_, err = j.ExecContext(j, `INSERT INTO jade_battles(uid,battle_id,timeline,timeline_hash,ready_ms,region,tier,win,loot,dust)
			VALUES(?,?,COMPRESS(?),?,?,?,?,?,?,?)`, uid, id, raw, digest(string(raw)), r.now.UnixMilli()+int64(b.DurationMs),
			b.Region, b.Tier, b.Win, string(items), dust)
		if err != nil {
			return nil, err
		}
		j.put(j.key(id), raw)
		_, err = j.ExecContext(j, "UPDATE jade_requests SET battle_id=? WHERE uid=? AND request_id=?", id, uid, in.RequestID)
		return nil, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestManualTurns(t *testing.T) {
	db := testDatabase(t)
	tables, err := jade.Load()
	if err != nil {
		t.Fatal(err)
	}
	server := &api{db: db, jade: tables}
	post := testPostClient(t, db, nil)
	user := post("login", "", object{}, 200)
	seedFullRoster(t, db, user["uid"].(string))
	token := user["token"].(string)
	other := post("login", "", object{}, 200)["token"].(string)
	makeStart := func(mode string) object {
		return object{"requestId": randomHex(16), "team": []int{10002, 10007, 10001, 10017}, "cells": []int{5, 1, 3, 6}, "region": 0, "tier": 0, "spirit": 1, "strategy": object{"mode": mode, "skills": []int{7, 4, 8}, "rules": []string{"always", "open", "ultimate"}}}
	}
	bad := makeStart("manual")
	bad["strategy"].(object)["skills"] = []int{7, 7, 9}
	post("jade/start", token, bad, 400)
	post("jade/start", token, makeStart("proxy"), 400)
	start := makeStart("manual")
	post("jade/start", token, start, 400)
	id := seedLegacyHunt(t, server, user["uid"].(string), start)
	battle := post("jade/profile", token, object{}, 200)["battle"].(map[string]any)
	if battle["id"] != id || !reflect.DeepEqual(battle, post("jade/start", token, start, 200)["battle"]) {
		t.Fatal("legacy receipt failed to restore the original pending battle")
	}
	post("jade/start", other, start, 400)
	start["spirit"] = 2
	post("jade/start", token, start, 409)
	start["spirit"] = 1
	resume := object{"requestId": randomHex(16), "loadoutRev": 1, "region": 0, "tier": 0}
	if !reflect.DeepEqual(post("jade/start", token, resume, 200)["battle"], battle) {
		t.Fatal("a five-hero request replaced an active four-hero decision")
	}
	events := func(b map[string]any) []any { return b["events"].([]any) }
	if len(events(battle)) != 1 || battle["reason"] != "pending" || battle["decision"].(map[string]any)["mana"] != 30.0 {
		t.Fatal("missing opening decision")
	}
	ready := func() {
		if _, err := db.ExecContext(t.Context(), "UPDATE jade_battles SET ready_ms=1 WHERE battle_id=?", id); err != nil {
			t.Fatal(err)
		}
	}
	ready()
	post("jade/finish", token, object{"battleId": id}, 409)
	cast := object{"requestId": randomHex(16), "battleId": id, "after": 1, "skill": 7, "target": 10001}
	post("jade/command", other, cast, 404)
	cast["target"] = 10027
	post("jade/command", token, cast, 400)
	cast["target"] = 10001
	b := post("jade/command", token, cast, 200)["battle"].(map[string]any)
	if len(events(b)) <= 1 || !reflect.DeepEqual(events(b)[0], events(battle)[0]) ||
		events(b)[1].(map[string]any)["channel"].(map[string]any)["cast"].(map[string]any)["target"] != 10001.0 {
		t.Fatal("cast or prefix missing")
	}
	if !reflect.DeepEqual(b, post("jade/command", token, cast, 200)["battle"]) || !reflect.DeepEqual(b, post("jade/profile", token, object{}, 200)["battle"]) {
		t.Fatal("retry advanced battle twice")
	}
	cast["target"] = 10002
	post("jade/command", token, cast, 409)
	cast["requestId"] = randomHex(16)
	post("jade/command", token, cast, 409)
	// Newly equipped jade cannot retroactively change a saved timeline.
	post("jade/action", token, object{"requestId": randomHex(16), "op": "equip", "uid": 1, "id": 10007}, 200)
	skip := object{"requestId": randomHex(16), "battleId": id, "after": len(events(b)), "skill": 0}
	c := post("jade/command", token, skip, 200)["battle"].(map[string]any)
	if len(events(c)) <= len(events(b)) || c["decision"] == nil {
		t.Fatal("pass failed")
	}
	auto := object{"requestId": randomHex(16), "battleId": id, "after": len(events(c)), "skill": 0, "auto": true}
	final := post("jade/command", token, auto, 200)["battle"].(map[string]any)
	if final["decision"] != nil || final["reason"] == "pending" || !reflect.DeepEqual(final, post("jade/start", token, start, 200)["battle"]) {
		t.Fatal("auto did not finish or changed on retry")
	}
	post("jade/finish", token, object{"battleId": id}, 409)
	ready()
	first := post("jade/finish", token, object{"battleId": id}, 200)
	again := post("jade/finish", token, object{"battleId": id}, 200)
	if first["win"] != true || !reflect.DeepEqual(first["profile"], again["profile"]) || len(first["loot"].([]any)) != 1 {
		t.Fatal("settlement not idempotent")
	}
	if !reflect.DeepEqual(post("jade/start", token, resume, 200)["battle"], final) || post("jade/profile", token, object{}, 200)["battle"] != nil {
		t.Fatal("settled legacy battle was reopened")
	}
	previousAuto := makeStart("auto")
	post("jade/start", token, previousAuto, 400)
	autoID := seedLegacyHunt(t, server, user["uid"].(string), previousAuto)
	if got := post("jade/start", token, previousAuto, 200)["battle"].(map[string]any); got["decision"] != nil || got["id"] != autoID || got["strategy"] == nil ||
		!reflect.DeepEqual(got, post("jade/profile", token, object{}, 200)["battle"]) {
		t.Fatal("legacy automatic battle failed to resume")
	}
}
