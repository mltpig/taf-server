package app

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"taf-server/internal/arena"
	"taf-server/internal/pvp"
)

func TestPVPArenaDrillAuth(t *testing.T) {
	post := testPostClient(t, nil, nil)
	for _, op := range []string{"drill", "drillOrder", "drillNext", "drillRetry", "drillReset"} {
		post("pvp/"+op, "", object{}, 401)
	}
}

type drillHTTP struct {
	ID  string
	Rev int
	arena.View
}

func (v drillHTTP) command() object {
	return object{"requestId": randomHex(16), "id": v.ID, "rev": v.Rev}
}

func (v drillHTTP) order(skill, target int) object {
	in := v.command()
	in["skill"], in["target"] = skill, target
	return in
}

func readDrill(t *testing.T, data object) drillHTTP {
	t.Helper()
	// Decode the actual wire payload strictly so an accidental private
	// snapshot, future scripts or retry state cannot hitch a ride.
	raw, err := json.Marshal(data["drill"])
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var v drillHTTP
	if err = dec.Decode(&v); err != nil || len(v.ID) != 32 || v.Rev < 1 || data["room"] != nil || data["queue"] != nil ||
		data["rules"] == nil || len(v.Battle.Units) != 10 || len(v.Battle.Spirits) != 2 || v.Side < 0 || v.Side > 1 ||
		v.Battle.RoundLimit != 20 || len(v.History) != v.Stage-1 {
		t.Fatal("invalid drill projection", err)
	}
	rules := data["rules"].(map[string]any)
	if rules["automatic"] != true || rules["tactics"] == nil || v.Battle.Tactics == nil ||
		!slices.Equal(v.Allowed, []int{0, 1, 2, 3, 4}) || len(v.Battle.Skills) != 4 ||
		!slices.ContainsFunc(v.Battle.Units, func(u pvp.Unit) bool { return u.ID == 10034 && u.Profession == "medium" }) {
		t.Fatal("lesson is not using the live tactic roster")
	}
	if v.Stage == 3 && !slices.Equal(v.Candidates, []int{-10010, -10034}) || v.Stage != 3 && len(v.Candidates) != 0 {
		t.Fatal("incorrect blind lesson candidates")
	}
	if v.Done {
		if v.Enemy == nil || v.Result == nil || len(v.Battle.Rounds) != 1 || len(v.Result.Hits) != 2 ||
			v.Battle.Rounds[0].Tactic == nil || len(v.Battle.Rounds[0].Actions) == 0 ||
			!reflect.DeepEqual(v.Battle.Rounds[0].Tactic, v.Result.Tactic) ||
			v.Battle.Rounds[0].Queue[0] != v.Result.First || v.Result.Blocked != v.Result.Tactic.Blocked[v.Result.Attacker] ||
			v.Battle.Rounds[0].Orders != v.Result.Orders || *v.Enemy != v.Result.Orders[1-v.Side] {
			t.Fatal("inconsistent single-round report")
		}
	} else if v.Result != nil || v.Previous != nil || len(v.Battle.Rounds) != 0 || v.Battle.Round != 1 ||
		(v.Stage == 3 && (v.Hint != nil || v.Enemy != nil)) {
		t.Fatal("decision exposed an unrevealed result")
	}
	return v
}

func TestPVPArenaDrillHTTP(t *testing.T) {
	db := testDatabase(t)
	post := duelTestClient(t, db)
	account := post("login", "", object{}, 200)
	me := account["token"].(string)
	other := post("login", "", object{}, 200)["token"].(string)
	run := func(op string, in object) drillHTTP {
		t.Helper()
		return readDrill(t, post("pvp/"+op, me, in, 200))
	}
	start := func() object { return object{"requestId": randomHex(16)} }
	saved := post("pvp/save", me, object{
		"requestId": randomHex(16), "team": []int{10010, 10002, 10001, 10007, 10006}, "cells": []int{0, 5, 7, 8, 3}, "spirit": 4,
	}, 200)["formation"]
	post("pvp/drill", me, object{}, 400)
	begin := start()
	first := run("drill", begin)
	foreign := readDrill(t, post("pvp/drill", other, begin, 200))
	if first.ID == foreign.ID || first.Stage != 1 || first.Rev != 1 || first.Side != 0 || first.Battle.Priority != 1 ||
		first.Enemy == nil || *first.Enemy != (pvp.Order{}) || first.Hint == nil ||
		*first.Hint != (pvp.Order{Skill: 1, Target: -10010}) || first.Battle.Spirits[0] == 4 {
		t.Fatal("wrong mirror, ownership or opening order")
	}
	post("pvp/drillOrder", other, first.order(1, -10010), 409)
	post("pvp/drillNext", me, first.command(), 409)
	post("pvp/drillRetry", me, first.command(), 409)
	post("pvp/drillOrder", me, first.command(), 400)
	post("pvp/drillOrder", me, first.order(2, -10010), 400)
	unset := first.order(0, 0)
	delete(unset, "target")
	post("pvp/drillOrder", me, unset, 400)
	bad := first.order(1, 10010)
	post("pvp/drillOrder", me, bad, 400)
	// Invalid inputs roll back their receipts. A successful one permanently
	// binds operation and parameters, including across PvP and drill writes.
	bad["target"] = -10010
	focused := run("drillOrder", bad)
	if !focused.Done || focused.Rev != 2 || focused.Result.Blocked || focused.Result.Hits[0].Target != -10010 ||
		!reflect.DeepEqual(run("drillOrder", bad), focused) {
		t.Fatal("focus or duplicate trial produced a second result")
	}
	post("pvp/create", me, object{"requestId": bad["requestId"]}, 409)
	post("pvp/drillOrder", me, first.order(0, 0), 409)
	post("pvp/drillOrder", me, focused.order(0, 0), 409)
	second := run("drillNext", focused.command())
	if second.Stage != 2 || second.Side != 1 || second.Enemy == nil || *second.Enemy != focused.Result.Orders[0] ||
		second.Hint == nil || *second.Hint != (pvp.Order{Skill: 2, Target: -10010}) ||
		!reflect.DeepEqual(second.History[0], *focused.Result) {
		t.Fatal("second lesson lost first record or viewpoint")
	}
	protected := run("drillOrder", second.order(2, -10010))
	if !protected.Done || !protected.Result.Blocked || !protected.Battle.Rounds[0].Tactic.Blocked[0] ||
		protected.Result.Hits[0].Target != -10002 ||
		protected.Result.Hits[1].Target != -10002 {
		t.Fatal("ward did not redirect both attacks")
	}
	blind := run("drillNext", protected.command())
	if blind.Stage != 3 || blind.Side != 0 || blind.Done || blind.HasNext || !reflect.DeepEqual(blind.History[1], *protected.Result) {
		t.Fatal("third lesson must publish only the two prior rounds")
	}
	forged := blind.order(1, -10010)
	forged["enemy"] = pvp.Order{}
	post("pvp/drillOrder", me, forged, 400)
	post = testPostClient(t, db, nil)
	me = post("login", "", object{"guestKey": account["guestKey"]}, 200)["token"].(string)
	if !reflect.DeepEqual(run("drill", start()), blind) || !reflect.DeepEqual(run("drillOrder", bad), blind) {
		t.Fatal("restart or old receipt changed the blind opening")
	}
	guess := run("drillOrder", blind.order(3, -10010))
	if !guess.Done || !guess.CanRetry || guess.Enemy.Skill != 4 ||
		(guess.Enemy.Target != -10010 && guess.Enemy.Target != -10034) ||
		guess.Battle.Rounds[0].Tactic.Blocked[1] != (guess.Enemy.Target == -10010) {
		t.Fatal("missing charge target or incorrect counter")
	}
	post("pvp/drillNext", me, guess.command(), 409)
	retry := guess.command()
	again := run("drillRetry", retry)
	if again.Rev != guess.Rev+1 || !reflect.DeepEqual(again.View, blind.View) || !reflect.DeepEqual(run("drillRetry", retry), again) {
		t.Fatal("retry exposed the previous decision or redrew the opening")
	}
	changed := run("drillOrder", again.order(3, -10034))
	if !changed.Done || *changed.Enemy != *guess.Enemy || !reflect.DeepEqual(changed.Previous, guess.Result) ||
		changed.Battle.Rounds[0].Tactic.Blocked[1] == guess.Battle.Rounds[0].Tactic.Blocked[1] {
		t.Fatal("comparison did not keep the same sealed charge")
	}
	if !reflect.DeepEqual(readDrill(t, post("pvp/drill", other, start(), 200)), foreign) {
		t.Fatal("another player's lesson advanced")
	}
	lobby := post("pvp/profile", me, object{}, 200)
	if lobby["hasDrill"] != true || lobby["room"] != nil || lobby["recordId"] != nil || lobby["drill"] != nil ||
		!reflect.DeepEqual(lobby["formation"], saved) {
		t.Fatal("practice changed competitive data")
	}
	var results int
	if err := db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM arena_results WHERE uid=?", account["uid"]).Scan(&results); err != nil || results != 0 {
		t.Fatal("practice affected real match history", err)
	}

	// The other player can go directly from an unfinished lesson to a room.
	// An old practice receipt must reconcile to the live room, never advance
	// practice, reveal an opposing order or replace the player's real team.
	waiting := roomFrom(t, post("pvp/create", me, start(), 200))
	post("pvp/drillReset", me, changed.command(), 409)
	battle := roomFrom(t, post("pvp/join", other, object{"requestId": randomHex(16), "code": waiting.Code}, 200))
	if battle.Battle.Units[0].ID != 10010 || battle.Battle.Spirits[0] != 4 {
		t.Fatal("practice overrode the saved team")
	}
	post("pvp/order", me, pvpOrder(waiting.ID, 1, 1, -10010), 200)
	post("pvp/drill", other, start(), 409)
	latest := post("pvp/drill", other, begin, 200)
	peer := roomFrom(t, latest)
	if latest["drill"] != nil || peer.ID != waiting.ID || !peer.Locked[0] || peer.Mine != nil || !reflect.DeepEqual(peer.Battle, battle.Battle) {
		t.Fatal("old drill receipt disturbed live room isolation")
	}
	post("pvp/leave", me, pvpLeave(waiting.ID, "playing"), 200)
	post("pvp/leave", me, pvpLeave(waiting.ID, "done"), 200)
	if !reflect.DeepEqual(run("drill", start()), changed) {
		t.Fatal("real game rewrote the drill")
	}
	reset := changed.command()
	fresh := run("drillReset", reset)
	if fresh.ID == changed.ID || fresh.Rev != 1 || fresh.Stage != 1 || !reflect.DeepEqual(run("drillReset", reset), fresh) {
		t.Fatal("reset was not a distinct, idempotent session")
	}
	post("pvp/drillReset", me, changed.command(), 409)

	// Turning to practice is an explicit choice after cancelling matchmaking.
	ticket := queueTicket(t, post("pvp/match", me, start(), 200))
	post("pvp/drill", me, start(), 409)
	post("pvp/cancel", me, object{"requestId": randomHex(16), "id": ticket}, 200)
	if !reflect.DeepEqual(run("drill", start()), fresh) {
		t.Fatal("queue cancellation changed unfinished practice")
	}

	// An unsupported private snapshot can only be discarded explicitly
	// using the owner's current lobby reference. Other modes still work.
	if _, err := db.ExecContext(t.Context(), `UPDATE arena_drills SET snapshot=COMPRESS('{"Version":999}') WHERE uid=?`, account["uid"]); err != nil {
		t.Fatal(err)
	}
	post("pvp/drill", me, start(), 422)
	recovered := post("pvp/profile", me, object{}, 200)
	ref := recovered["drillRef"].(map[string]any)
	if ref["id"] != fresh.ID || int(ref["rev"].(float64)) != fresh.Rev || !reflect.DeepEqual(recovered["formation"], saved) {
		t.Fatal("no safe reset path")
	}
	ref["requestId"] = randomHex(16)
	if v := run("drillReset", ref); v.ID == fresh.ID || v.Stage != 1 || v.Done {
		t.Fatal("incompatible snapshot was not replaced")
	}

}
