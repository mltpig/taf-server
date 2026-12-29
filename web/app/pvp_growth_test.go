package app

import (
	"database/sql"
	"encoding/json"
	"reflect"
	"testing"

	"taf-server/internal/jade"
	"taf-server/internal/pvp"
	"taf-server/internal/roster"
)

// Seed only the test roster. The profile under test must
// still be created by its real handler, including default formation selection.
func seedFullRoster(t *testing.T, db *sql.DB, uid string) {
	t.Helper()
	p := roster.New()
	for id, h := range p.Heroes {
		h.Stars = 1
		p.Heroes[id] = h
	}
	p.Counted = p.Count()
	p.Signin = -1
	seedDuelRoster(t, db, uid, p)
}

func seedDuelRoster(t *testing.T, db *sql.DB, uid string, p *roster.Profile) {
	t.Helper()
	p.Rev = 1
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(t.Context(), "INSERT INTO roster_profiles(uid,snapshot) VALUES(?,?)", uid, raw); err != nil {
		t.Fatal(err)
	}
}

// Use unlocked accounts for the tests specifically about match and room
// mechanics. A real fresh account is covered by TestPVPRosterGate.
func duelTestClient(t *testing.T, db *sql.DB) func(string, string, object, int) object {
	t.Helper()
	post := testPostClient(t, db, nil)
	return func(path, token string, in object, want int) object {
		t.Helper()
		out := post(path, token, in, want)
		if path == "login" && in["guestKey"] == nil && want == 200 {
			seedFullRoster(t, db, out["uid"].(string))
		}
		return out
	}
}

func TestPVPRosterGate(t *testing.T) {
	db := testDatabase(t)
	post := testPostClient(t, db, nil)
	me := post("login", "", object{}, 200)
	token := me["token"].(string)
	first := post("pvp/profile", token, object{}, 200)
	if first["canDuel"] != true || len(first["owned"].([]any)) != 5 {
		t.Fatal("fresh account should be able to duel")
	}
	for i, id := range first["formation"].(map[string]any)["team"].([]any) {
		if int(id.(float64)) != roster.Config().Starters[i] {
			t.Fatal("unexpected starting formation")
		}
	}
	post("pvp/save", token, object{"requestId": randomHex(16), "team": []int{10001, 10010, 10006, 10007, 10002}, "cells": []int{2, 3, 6, 8, 5}}, 409)
	d := readDrill(t, post("pvp/drill", token, object{"requestId": randomHex(16)}, 200))
	order := d.order(1, -10010)
	post("pvp/drillOrder", token, order, 200)
	awards := func() float64 {
		return post("roster/profile", token, object{}, 200)["profile"].(map[string]any)["tickets"].(float64)
	}
	tickets := awards()
	post("pvp/drillOrder", token, order, 200)
	if tickets != 53 || awards() != tickets {
		t.Fatal("weekly drill award missing or duplicated")
	}
	if len(post("pvp/profile", token, object{}, 200)["owned"].([]any)) != 5 {
		t.Fatal("practice granted permanent ownership")
	}
	// Five owned, with a hole in the preferred lineup. The server must
	// choose a valid substitute and continue rejecting a sixth unowned ID.
	next := post("login", "", object{}, 200)
	p := roster.New()
	p.Heroes[10007] = roster.Hero{ID: 10007}
	p.Heroes[10003] = roster.Hero{ID: 10003, Stars: 1}
	seedDuelRoster(t, db, next["uid"].(string), p)
	token = next["token"].(string)
	current := post("pvp/profile", token, object{}, 200)
	if current["canDuel"] != true || len(current["owned"].([]any)) != 5 {
		t.Fatal("five legitimate heroes did not unlock duels")
	}
	for _, id := range current["formation"].(map[string]any)["team"].([]any) {
		if !p.Owns(int(id.(float64))) {
			t.Fatal("unowned team member")
		}
	}
	post("pvp/save", token, object{"requestId": randomHex(16), "team": []int{10001, 10010, 10006, 10007, 10002}, "cells": []int{2, 3, 6, 8, 5}}, 409)
	post("pvp/create", token, object{"requestId": randomHex(16)}, 200)
}

func TestPVPTrainedGuestFrozenJade(t *testing.T) {
	db := testDatabase(t)
	post := duelTestClient(t, db)
	players := []object{post("login", "", object{}, 200), post("login", "", object{}, 200)}
	host, guest := players[0]["token"].(string), players[1]["token"].(string)
	command := func() object { return object{"requestId": randomHex(16)} }
	train := func(i int) {
		t.Helper()
		token := players[i]["token"].(string)
		profile := post("roster/profile", token, object{}, 200)["profile"].(map[string]any)
		if _, err := db.Exec("UPDATE roster_profiles SET snapshot=JSON_SET(snapshot, '$.heroes.\"10001\".shards',160) WHERE uid=?", players[i]["uid"]); err != nil {
			t.Fatal(err)
		}
		post("roster/action", token, object{"op": "train", "id": 10001, "count": 0, "rev": profile["rev"], "requestId": randomHex(16)}, 200)
	}
	train(1)
	tb, err := jade.Load()
	if err != nil {
		t.Fatal(err)
	}
	g := journeyGuest{t: t, server: &api{db: db, jade: tb}, uid: players[1]["uid"].(string)}
	g.edit(func(d *jade.Ledger) { d.Dust = tb.Jade.Grades[0].Price })
	post("jade/action", guest, object{"requestId": randomHex(16), "op": "craft", "set": 0, "slot": 3, "grade": 0}, 200)
	post("jade/action", guest, object{"requestId": randomHex(16), "op": "fit", "id": 10001, "set": 0}, 200)
	waiting := roomFrom(t, post("pvp/create", host, command(), 200))
	train(0) // immediately after sitting down. Applies only to future rooms.
	joined := post("pvp/join", guest, object{"requestId": randomHex(16), "code": waiting.Code}, 200)
	open := roomFrom(t, joined)
	check := func(data object) {
		t.Helper()
		pub := data["room"].(map[string]any)
		bp := pub["growth"].(map[string]any)
		if len(bp) != 10 || bp["10001"] != 0.0 || bp["-10001"] != 1000.0 || pub["Equipment"] != nil || pub["Build"] != nil {
			t.Fatal("bad public frozen growth", bp)
		}
	}
	check(joined)
	base := tb.Five.Heroes[10001].MaxHP
	if open.Battle.Units[0].MaxHP != base || open.Battle.Units[5].MaxHP != pvp.GrowthValue(base, 1000) {
		t.Fatal("mirrored hero HP leaked")
	}
	post("jade/action", guest, object{"requestId": randomHex(16), "id": 10001, "op": "remove", "uid": 4}, 200)
	post = testPostClient(t, db, nil)
	curr := open
	for curr.Phase == "playing" {
		round := curr.Battle.Round
		left, right := pvpOrder(open.ID, round, 0, 0), pvpOrder(open.ID, round, 0, 0)
		if round == 1 {
			left = pvpOrder(open.ID, round, 1, -10010)
			right = pvpOrder(open.ID, round, 1, 10010)
		}
		post("pvp/order", host, left, 200)
		curr = roomFrom(t, post("pvp/order", guest, right, 200))
	}
	damage := map[int]int{}
	extra := map[int]int{}
	for _, e := range curr.Battle.Rounds[0].Events {
		for _, h := range e.Hits {
			if h.Kind == "jade" {
				extra[e.Hero] += h.Damage
			} else {
				damage[e.Hero] += h.Damage
			}
		}
	}
	if extra[-10001] <= 0 || extra[10001] != 0 || damage[-10001] <= damage[10001] || damage[10001] == 0 {
		t.Fatalf("training/gear failed to affect negative seat %v / %v", damage, extra)
	}
	t.Logf("HP %d vs %d, direct %d vs %d, extra %d vs %d", base, open.Battle.Units[5].MaxHP, damage[10001], damage[-10001], extra[10001], extra[-10001])
	for _, token := range []string{host, guest} {
		leave := pvpLeave(open.ID, "done")
		post("pvp/leave", token, leave, 200)
		post("pvp/leave", token, leave, 200)
		archive := post("pvp/record", token, object{}, 200)
		check(archive)
		if !reflect.DeepEqual(roomFrom(t, archive).Battle, curr.Battle) {
			t.Fatal("archive changed after unequip or reconnect")
		}
		p := post("roster/profile", token, object{}, 200)["profile"].(map[string]any)
		if p["tickets"].(float64) <= 0 {
			t.Fatal("missing completed match weekly credit")
		}
	}
}
