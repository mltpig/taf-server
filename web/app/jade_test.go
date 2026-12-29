package app

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"taf-server/internal/jade"
)

// Compare the complete HTTP payload with a fresh simulation of the same
// server-issued battle ID. These test accounts have no equipped items.
func checkFiveReport(t *testing.T, tables *jade.Tables, got map[string]any, team, cells []int, region, tier int) {
	t.Helper()
	id, _ := got["id"].(string)
	if len(id) != 32 || got["mode"] != "turn" || got["roundLimit"] != 20.0 ||
		got["spiritMax"] != float64(tables.Five.SpiritMax) || got["reason"] == "pending" ||
		len(got["units"].([]any)) != 6 || len(got["events"].([]any)) == 0 {
		t.Fatal("incomplete five-hero report")
	}
	for _, field := range []string{"spirit", "spirits", "strategy", "decision", "mana", "loot", "dust"} {
		if _, ok := got[field]; ok {
			t.Fatalf("unexpected field in five-hero battle: %s", field)
		}
	}
	for _, raw := range got["events"].([]any) {
		event := raw.(map[string]any)
		if event["channel"] != nil || event["tactic"] != nil || event["heroBonus"] != nil || event["targetBonus"] != nil {
			t.Fatal("guardian or channel bonuses leaked into automatic combat")
		}
	}
	expected, err := json.Marshal(tables.SimulateFive(id, team, cells, region, tier, nil))
	var want map[string]any
	if err != nil || json.Unmarshal(expected, &want) != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("server ignored saved rules, stats or formation for region %d tier %d", region, tier)
	}
}

func TestJadeAPI(t *testing.T) {
	if os.Getenv("TAF_TEST_REDIS_ADDR") == "" {
		t.Skip("make integration starts MySQL and Redis")
	}
	ctx := t.Context()
	db := testDatabase(t)
	hub, err := OpenChat(ctx, db, os.Getenv("TAF_TEST_REDIS_ADDR"), os.Getenv("TAF_REDIS_PASSWORD"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(hub.Close)
	tables, err := jade.Load()
	if err != nil {
		t.Fatal(err)
	}
	post := testPostClient(t, db, hub)
	user := post("login", "", object{}, 200)
	seedFullRoster(t, db, user["uid"].(string))
	uid, token := user["uid"].(string), user["token"].(string)
	other := post("login", "", object{}, 200)["token"].(string)
	profileKey := "taf:jade:" + uid + ":profile"
	cached := func(key string) string {
		t.Helper()
		value, err := hub.cache.Get(ctx, key).Result()
		if err != nil || value == "" {
			t.Fatalf("empty cache for %s: %v", key, err)
		}
		return value
	}
	profile := func() object {
		t.Helper()
		return post("jade/profile", token, object{}, 200)
	}
	initial := post("jade/profile", token, object{"profile": object{"next": 42, "dust": 9999, "bag": []any{}}}, 200)
	fresh := initial["profile"].(map[string]any)
	if fresh["next"] != 4.0 || fresh["dust"] != 0.0 || len(fresh["bag"].([]any)) != 3 ||
		!reflect.DeepEqual(fresh["plans"], map[string]any{}) || !reflect.DeepEqual(fresh["best"], map[string]any{}) ||
		initial["battle"] != nil || initial["jade"] == nil || initial["abyss"] == nil {
		t.Fatal("unexpected starter ledger or missing tables", fresh)
	}
	five := initial["five"].(map[string]any)
	loadout := fresh["loadout"].(map[string]any)
	if len(five["heroes"].([]any)) != 19 || len(five["regions"].([]any)) != 5 ||
		len(five["team"].([]any)) != 5 || len(five["cells"].([]any)) != 5 ||
		!reflect.DeepEqual(five["team"], loadout["team"]) || !reflect.DeepEqual(five["cells"], loadout["cells"]) ||
		five["skills"] != nil || five["spirits"] != nil || five["manaMax"] != nil || five["defaultSpirit"] != nil {
		t.Fatal("invalid five-hero profile")
	}
	stale := cached(profileKey)
	equip := object{"requestId": randomHex(16), "op": "equip", "uid": 1, "id": 10001}
	worn := post("jade/action", token, equip, 200)
	bonus := worn["bonuses"].(map[string]any)["10001"].(map[string]any)
	if !reflect.DeepEqual(bonus["effects"], []any{}) || cached(profileKey) == stale {
		t.Fatal("missing equip cache update or invalid effects")
	}
	post("jade/action", token, object{"requestId": equip["requestId"], "op": "remove", "id": 10001, "uid": 1}, 409)
	post("jade/action", token, object{"requestId": randomHex(16), "op": "recycle", "id": 10001, "uid": 1}, 400)
	post("jade/action", other, equip, 200) // same request and item numbers in a different account
	removed := post("jade/action", token, object{"requestId": randomHex(16), "op": "remove", "id": 10001, "uid": 1}, 200)
	if replay := post("jade/action", token, equip, 200); !reflect.DeepEqual(replay["profile"], removed["profile"]) ||
		!reflect.DeepEqual(removed["profile"], fresh) {
		t.Fatal("late action retry reapplied or returned stale data")
	}

	// Run independent HTTP servers against one database to exercise the player lock.
	race := func(path string, inputs []object) object {
		t.Helper()
		results := make([]object, len(inputs))
		if !t.Run(path, func(t *testing.T) {
			for i, in := range inputs {
				t.Run(fmt.Sprint(i), func(t *testing.T) {
					client := testPostClient(t, db, hub)
					t.Parallel()
					results[i] = client(path, token, in, 200)
					delete(results[i], "time")
				})
			}
		}) {
			t.FailNow()
		}
		for _, r := range results[1:] {
			if !reflect.DeepEqual(r, results[0]) {
				t.Fatalf("inconsistent concurrent %s responses", path)
			}
		}
		return results[0]
	}
	team := tables.Five.Default.Team
	start := func(team []int, region, tier int) object {
		return object{"requestId": randomHex(16), "team": team, "region": region, "tier": tier}
	}
	for _, bad := range []object{
		start(team[:3], 0, 0), start(team[:4], 0, 0), start(append([]int{10003}, team...), 0, 0),
		start([]int{10001, 10001, 10006, 10007, 10002}, 0, 0),
		start([]int{10001, 10005, 10006, 10007, 10002}, 0, 0), start(team, -1, 0), start(team, 5, 0),
		start(team, 0, -1), start(team, 0, 3),
	} {
		post("jade/start", token, bad, 400)
	}
	for _, cells := range []any{
		nil, []int{}, []int{1, 2, 3, 4}, []int{-1, 2, 3, 4, 5}, []int{1, 1, 2, 3, 4}, []int{0, 1, 2, 3, 9},
		[]any{nil, 1, 2, 3, 4}, []any{0.5, 1, 2, 3, 4}, []any{"0", 1, 2, 3, 4},
	} {
		in := start(team, 0, 0)
		in["cells"] = cells
		post("jade/start", token, in, 400)
	}
	for _, spirit := range []any{nil, -1, 0, 1, 2, 3, 4, 1.5, "1", true} {
		in := start(team, 0, 0)
		in["spirit"] = spirit
		post("jade/start", token, in, 400)
	}
	for _, mode := range []string{"manual", "auto"} {
		in := start(team, 0, 0)
		in["strategy"] = object{"mode": mode, "skills": []int{7, 4, 8}, "rules": []string{"always", "open", "ultimate"}}
		post("jade/start", token, in, 400)
	}
	launch := func(region, tier int) object {
		return object{"requestId": randomHex(16), "loadoutRev": loadout["rev"], "region": region, "tier": tier}
	}
	for _, in := range []object{launch(-1, 0), launch(5, 0), launch(0, -1), launch(0, 3), start(team, 0, 0)} {
		post("jade/start", token, in, 400)
	}
	saveTeam := func(team, cells []int) map[string]any {
		d := post("jade/loadout", token, object{"requestId": randomHex(16), "team": team, "cells": cells, "rev": loadout["rev"]}, 200)["profile"].(map[string]any)
		loadout = d["loadout"].(map[string]any)
		return d
	}
	a, b := launch(0, 0), launch(0, 0)
	for _, in := range []object{a, b} {
		in["bonuses"] = object{"10001": object{"stats": object{"attack": 9999}}}
		in["hp"] = 1
		in["tactic"] = object{"armorBreak": 100, "weaken": 100}
	}
	battle := race("jade/start", []object{a, b, a, b})["battle"].(map[string]any)
	checkFiveReport(t, tables, battle, team, nil, 0, 0)
	if !reflect.DeepEqual(battle["cells"], five["cells"]) || battle["win"] != true || battle["hp"] != 9000.0 ||
		battle["reason"] != "kill" || battle["durationMs"].(float64) <= 0 {
		t.Fatal("invalid starter battle")
	}
	guard := battle["units"].([]any)[4].(map[string]any)
	passive := guard["passive"].(map[string]any)
	if guard["guard"] != true || passive["condition"] != "guard" ||
		guard["meter"] != passive["initial"] {
		t.Fatal("default guard or initial passive meter missing", guard)
	}
	intercepted := false
	for _, raw := range battle["events"].([]any) {
		e := raw.(map[string]any)
		if e["hero"] == -1.0 {
			intercepted = e["guard"] == true && e["target"] == guard["id"] &&
				e["targetMeter"] == passive["initial"].(float64)+passive["gain"].(float64)
			break
		}
	}
	if !intercepted {
		t.Fatal("expected first interception to earn exactly the unboosted passive gain")
	}
	id := battle["id"].(string)
	post("jade/command", token, object{"requestId": randomHex(16), "battleId": id, "after": len(battle["events"].([]any)), "skill": 0}, 409)
	var sessions int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM turn_sessions WHERE battle_id=?", id).Scan(&sessions); err != nil || sessions != 0 {
		t.Fatal("automatic encounter unexpectedly created a decision session", err)
	}
	battleKey := "taf:jade:" + uid + ":battle:" + id
	cached(battleKey)
	changed := launch(1, 0)
	changed["requestId"] = a["requestId"]
	post("jade/start", token, changed, 409)
	changed["region"], changed["cells"] = 0, []int{0, 1, 2, 4, 5}
	post("jade/start", token, changed, 409)
	delete(changed, "cells")
	changed["spirit"] = 2
	post("jade/start", token, changed, 409)
	later := launch(2, 1)
	if !reflect.DeepEqual(post("jade/start", token, later, 200)["battle"], battle) {
		t.Fatal("new request replaced an active battle")
	}
	finish := object{"battleId": id}
	post("jade/finish", other, finish, 404)
	post("jade/finish", token, finish, 409)
	token = post("login", "", object{"guestKey": user["guestKey"]}, 200)["token"].(string)
	if err := hub.cache.Del(ctx, profileKey, battleKey).Err(); err != nil {
		t.Fatal(err)
	}
	for _, corrupt := range []bool{false, true} {
		if corrupt {
			for _, key := range []string{profileKey, battleKey} {
				if err := hub.cache.Set(ctx, key, "{}", time.Minute).Err(); err != nil {
					t.Fatal(err)
				}
			}
		}
		p := profile()
		if !reflect.DeepEqual(p["profile"], fresh) || !reflect.DeepEqual(p["battle"], battle) ||
			cached(profileKey) == "{}" || cached(battleKey) == "{}" {
			t.Fatalf("reconnect or cache refill failed (corrupt=%v)", corrupt)
		}
	}

	// Advance the deadline only for this disposable test player.
	ready := func() {
		t.Helper()
		if _, err := db.ExecContext(ctx, "UPDATE jade_battles SET ready_ms=0 WHERE uid=?", uid); err != nil {
			t.Fatal(err)
		}
	}
	ready()
	won := race("jade/finish", []object{finish, finish, finish, finish})
	ledger := won["profile"].(map[string]any)
	bag, loot := ledger["bag"].([]any), won["loot"].([]any)
	extra := won["review"].(map[string]any)["extra"].(map[string]any)
	if won["win"] != true || won["dust"] != 3.0 || ledger["dust"] != 3.0 || ledger["next"] != 6.0 ||
		len(bag) != 5 || len(loot) != 1 || !reflect.DeepEqual(bag[3], loot[0]) || !reflect.DeepEqual(bag[4], extra["item"]) ||
		ledger["best"].(map[string]any)["0"] != 1.0 ||
		cached(profileKey) == stale {
		t.Fatal("settlement must grant the rolled jade and dust exactly once", won)
	}
	for _, in := range []object{a, b} {
		if !reflect.DeepEqual(post("jade/start", token, in, 200)["battle"], battle) || profile()["battle"] != nil {
			t.Fatal("settled start replay opened another battle")
		}
	}
	if err := hub.cache.Set(ctx, profileKey, stale, time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(profile()["profile"], ledger) || cached(profileKey) == stale {
		t.Fatal("stale but valid cache rolled back settlement")
	}
	hardCells := []int{8, 5, 7, 6, 0}
	ledger = saveTeam(team, hardCells)
	hardStart := launch(0, 2)
	hard := post("jade/start", token, hardStart, 200)["battle"].(map[string]any)
	checkFiveReport(t, tables, hard, team, hardCells, 0, 2)
	hero := hard["units"].([]any)[0].(map[string]any)
	first := hard["events"].([]any)[0].(map[string]any)
	if !reflect.DeepEqual(hard["cells"], []any{8.0, 5.0, 7.0, 6.0, 0.0}) || hero["cell"] != 8.0 || first["round"] != 1.0 || first["at"] != 0.0 {
		t.Fatal("server ignored the requested formation", hero)
	}
	if hard["units"].([]any)[4].(map[string]any)["guard"] == true {
		t.Fatal("a back-row hero cannot intercept attacks")
	}
	hardStart["cells"] = tables.Five.Default.Cells
	post("jade/start", token, hardStart, 409)
	delete(hardStart, "cells")
	if !reflect.DeepEqual(profile()["battle"], hard) || !reflect.DeepEqual(post("jade/start", token, hardStart, 200)["battle"], hard) {
		t.Fatal("custom formation was not restored")
	}
	if hard["win"] != false || hard["id"] == id || hard["reason"] != "wipe" || hard["durationMs"].(float64) <= 0 {
		t.Fatal("expected the unguarded party to be wiped out")
	}
	ready()
	lost := post("jade/finish", token, object{"battleId": hard["id"], "win": true, "dust": 999, "loot": bag}, 200)
	if lost["win"] != false || lost["dust"] != 0.0 || !reflect.DeepEqual(lost["loot"], []any{}) || !reflect.DeepEqual(lost["profile"], ledger) {
		t.Fatal("loss should not alter ledger", lost)
	}
	upgrade := object{"requestId": randomHex(16), "id": 10001, "uid": 1, "op": "upgrade"}
	updated := race("jade/action", []object{upgrade, upgrade, upgrade})["profile"].(map[string]any)
	retry := post("jade/finish", token, finish, 200)
	if updated["dust"] != 2.0 || !reflect.DeepEqual(retry["profile"], updated) || !reflect.DeepEqual(retry["loot"], loot) {
		t.Fatal("late settlement retry must return original loot and current ledger")
	}
	peer := post("jade/profile", other, object{}, 200)["profile"].(map[string]any)
	if peer["dust"] != 0.0 || peer["next"] != 4.0 || peer["bag"].([]any)[0].(map[string]any)["owner"] != 10001.0 {
		t.Fatal("accounts share jade state", peer)
	}

	// Use each five-hero recommendation, retaining one regional opponent.
	for region, name := range []string{"共工", "毕方", "夔牛", "刑天", "九尾狐"} {
		hunt := tables.Hunts[region]
		saveTeam(hunt.Team, hunt.Cells)
		in := launch(region, 0)
		in["skin"] = "lord"
		b := post("jade/start", token, in, 200)["battle"].(map[string]any)
		checkFiveReport(t, tables, b, hunt.Team, hunt.Cells, region, 0)
		boss := b["units"].([]any)[5].(map[string]any)
		if boss["id"] != -1.0 || boss["name"] != name || b["region"] != float64(region) || b["win"] != true {
			t.Fatal("wrong regional opponent or outcome", region, boss)
		}
		if !reflect.DeepEqual(profile()["battle"], b) || !reflect.DeepEqual(post("jade/start", token, in, 200)["battle"], b) {
			t.Fatal("regional battle changed on resume", region)
		}
		ready()
		done := post("jade/finish", token, object{"battleId": b["id"]}, 200)
		if done["win"] != true || done["dust"] != 3.0 || len(done["loot"].([]any)) != 1 {
			t.Fatal("wrong regional rewards", region)
		}
	}

	// Only four-person snapshots are eligible for historical boss-art
	// migration. Keep the old outcome, receipt and reward while refreshing
	// the obsolete Xing Tian skin used for the Nine-Tailed Fox.
	ward := tables.Battle.Wards[4]
	oldStart := start(ward.Team, 4, 0)
	oldStart["cells"], oldStart["spirit"] = ward.Cells, ward.Spirit
	oldID := seedLegacyHunt(t, &api{db: db, chat: hub, jade: tables}, uid, oldStart)
	original := post("jade/start", token, oldStart, 200)["battle"].(map[string]any)
	legacy := profile()["battle"].(map[string]any)
	if len(legacy["units"].([]any)) != 5 || legacy["id"] != oldID || legacy["spirit"] != float64(ward.Spirit) {
		t.Fatal("missing four-person legacy battle")
	}
	u := legacy["units"].([]any)[4].(map[string]any)
	u["skin"], u["name"], u["ultimate"], u["ranged"] = "lord", "刑天", "干戚裂岳", false
	for _, event := range legacy["events"].([]any) {
		action := event.(map[string]any)
		if action["hero"] == -1.0 {
			for _, hit := range action["hits"].([]any) {
				hit.(map[string]any)["fx"] = "venom"
			}
		}
	}
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "UPDATE jade_battles SET timeline=COMPRESS(?),timeline_hash=? WHERE uid=? AND battle_id=?", raw, digest(string(raw)), uid, oldID); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(profile()["battle"], original) || !reflect.DeepEqual(post("jade/start", token, oldStart, 200)["battle"], original) {
		t.Fatal("historical battle changed after boss migration")
	}
	ready()
	done := post("jade/finish", token, object{"battleId": oldID}, 200)
	if done["win"] != true || done["dust"] != 3.0 || len(done["loot"].([]any)) != 1 {
		t.Fatal("legacy migration changed settlement")
	}
}
