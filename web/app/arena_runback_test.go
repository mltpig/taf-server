package app

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"taf-server/internal/arena"
	"taf-server/internal/jade"
)

func TestPVPRatedAdmissionBands(t *testing.T) {
	game, err := jade.LoadGame()
	if err != nil {
		t.Fatal(err)
	}
	tables, err := arena.Load(game.Five)
	if err != nil {
		t.Fatal(err)
	}
	a := &arenaTicket{Started: 100}
	a.Rules = tables.Match
	a.Power, a.Health = 10000, 10000
	b := *a
	for _, tc := range []struct {
		wait int64
		pct  int
	}{{0, 5}, {4999, 5}, {5000, 8}, {14999, 8}, {15000, 12}, {44000, 12}} {
		now := a.Started + tc.wait
		b.Power, b.Health = 10000+tc.pct*100, 10000
		if a.buildGap(now) != tc.pct || !a.compatible(&b, now) || !b.compatible(a, now) {
			t.Fatal("inclusive lower boundary", tc)
		}
		b.Power++
		if a.compatible(&b, now) || b.compatible(a, now) {
			t.Fatal("above power threshold", tc)
		}
		b.Power, b.Health = 10000, b.Power
		if a.compatible(&b, now) {
			t.Fatal("above HP threshold", tc)
		}
	}
	b.Started = a.Started + 15000
	b.Health = 10600
	if a.compatible(&b, b.Started) {
		t.Fatal("newer player range ignored")
	}
}

func TestPVPRatedQueueBuildAndIsolation(t *testing.T) {
	db := testDatabase(t)
	post := duelTestClient(t, db)
	accounts := [2]object{post("login", "", object{}, 200), post("login", "", object{}, 200)}
	tokens := [2]string{accounts[0]["token"].(string), accounts[1]["token"].(string)}
	call := func(i int, op string) object {
		return post("pvp/"+op, tokens[i], object{"requestId": randomHex(16)}, 200)
	}
	// Queue two accounts whose actual growth differs. Both must wait
	// until the configured last band even though the win rates match.
	boost := func(star int) {
		t.Helper()
		var raw []byte
		if err := db.QueryRow("SELECT snapshot FROM roster_profiles WHERE uid=?", accounts[0]["uid"]).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var prof map[string]any
		if err := json.Unmarshal(raw, &prof); err != nil {
			t.Fatal(err)
		}
		for _, h := range prof["heroes"].(map[string]any) {
			h.(map[string]any)["stars"] = star
		}
		raw, err := json.Marshal(prof)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec("UPDATE roster_profiles SET snapshot=? WHERE uid=?", raw, accounts[0]["uid"]); err != nil {
			t.Fatal(err)
		}
	}
	boost(6)
	queueTicket(t, call(0, "match"))
	boost(1)
	queueTicket(t, call(1, "match"))
	wait := func(i int) {
		t.Helper()
		if _, err := db.Exec("UPDATE arena_queue SET started_ms=started_ms-16000 WHERE uid=?", accounts[i]["uid"]); err != nil {
			t.Fatal(err)
		}
	}
	wait(0)
	queueTicket(t, call(0, "profile"))
	wait(1)
	result := call(1, "profile")
	m := roomFrom(t, result)
	own := roomFrom(t, call(0, "profile"))
	for _, u := range m.Battle.Units {
		if (u.ID < 0) == (own.Side == 1) && result["room"].(map[string]any)["growth"].(map[string]any)[fmt.Sprint(u.ID)] != float64(1000) {
			t.Fatal("queue re-read a newer profile")
		}
	}
	rated := func(id string, want int) {
		t.Helper()
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM arena_rated_rooms WHERE room_id=?", id).Scan(&n); err != nil || n != want {
			t.Fatal(err, n, want)
		}
	}
	rated(m.ID, 1)
	leave := func(m roomView) {
		for _, token := range tokens {
			post("pvp/order", token, pvpOrder(m.ID, 1, 0, 0), 200)
		}
		post("pvp/leave", tokens[0], pvpLeave(m.ID, "playing"), 200)
		for _, token := range tokens {
			post("pvp/leave", token, pvpLeave(m.ID, "done"), 200)
		}
	}
	leave(m)
	host := roomFrom(t, call(0, "create"))
	post("pvp/join", tokens[1], object{"requestId": randomHex(16), "code": host.Code}, 200)
	leave(host)
	rated(host.ID, 0)
	id := queueTicket(t, call(0, "match"))
	var n int
	if err := db.QueryRow("SELECT games FROM arena_queue WHERE ticket=?", id).Scan(&n); err != nil || n != 1 {
		t.Fatal("private duel affected quick history", n, err)
	}
	post("pvp/cancel", tokens[0], object{"requestId": randomHex(16), "id": id}, 200)
}

func TestPVPRunbackSealedAndDurable(t *testing.T) {
	db := testDatabase(t)
	post := duelTestClient(t, db)
	left := post("login", "", object{}, 200)["token"].(string)
	right := post("login", "", object{}, 200)["token"].(string)
	host := roomFrom(t, post("pvp/create", left, object{"requestId": randomHex(16)}, 200))
	opened := roomFrom(t, post("pvp/join", right, object{"requestId": randomHex(16), "code": host.Code}, 200))
	profile := func(token string) object { return post("pvp/profile", token, object{}, 200) }
	play := func(m roomView) object {
		t.Helper()
		for m.Phase == "playing" {
			post("pvp/order", left, pvpOrder(m.ID, m.Battle.Round, 0, 0), 200)
			result := post("pvp/order", right, pvpOrder(m.ID, m.Battle.Round, 0, 0), 200)
			m = roomFrom(t, result)
			if m.Phase == "done" {
				return result
			}
		}
		t.Fatal("expected playing")
		return nil
	}
	state := func(out object) map[string]any { return out["room"].(map[string]any)["again"].(map[string]any) }
	first := play(opened)
	if state(first)["deadline"].(float64) <= first["time"].(float64) {
		t.Fatal("no consent time")
	}
	again := func(token, id string) object {
		return post("pvp/again", token, object{"requestId": randomHex(16), "id": id}, 200)
	}
	again(left, host.ID)
	if state(profile(right))["accepted"].([]any)[0] != true {
		t.Fatal("no invitation")
	}
	adjust := func(cells []int, spirit int) object {
		return object{"requestId": randomHex(16), "id": host.ID, "cells": cells, "spirit": spirit}
	}
	cells := []int{3, 2, 6, 8, 5}
	post("pvp/adjust", left, adjust(cells, 2), 409)
	again(right, host.ID)
	post("pvp/adjust", left, adjust([]int{3, 6, 2, 8, 5}, 2), 400)
	post("pvp/adjust", left, adjust([]int{1, 3, 6, 8, 5}, 2), 400)
	post("pvp/adjust", left, adjust(cells, 9999), 400)
	lock := adjust(cells, 2)
	post("pvp/adjust", left, lock, 200)
	post = testPostClient(t, db, nil)
	sealed := state(profile(right))
	if sealed["mine"] != nil || sealed["locked"].([]any)[0] != true || state(profile(left))["mine"] == nil {
		t.Fatal("sealed choice leaked or lost on reconnect")
	}
	post("pvp/adjust", left, adjust(cells, 2), 409)
	ready := roomFrom(t, post("pvp/adjust", right, adjust([]int{2, 3, 6, 8, 5}, 1), 200))
	retry := roomFrom(t, post("pvp/adjust", left, lock, 200))
	if ready.ID == host.ID || retry.ID != ready.ID || !reflect.DeepEqual(retry.Battle, ready.Battle) || ready.Battle.Priority == opened.Battle.Priority ||
		ready.Battle.Units[0].Cell != 3 || ready.Battle.Units[1].Cell != 2 || ready.Battle.Spirits[0] != 2 || ready.Battle.Spirits[1] != 1 {
		t.Fatal("broken runback snapshot or duplicate room")
	}
	post("pvp/leave", left, pvpLeave(host.ID, "done"), 404)
	second := play(ready)
	if second["room"].(map[string]any)["difference"] == nil {
		t.Fatal("missing change in replay")
	}
	expire := func(id string) {
		if _, err := db.Exec("UPDATE pvp_rooms SET deadline_ms=deadline_ms-20000 WHERE id=?", id); err != nil {
			t.Fatal(err)
		}
	}
	again(right, ready.ID)
	again(left, ready.ID)
	expire(ready.ID)
	third := roomFrom(t, profile(left))
	if third.ID == ready.ID || third.ID != roomFrom(t, profile(right)).ID || third.Battle.Spirits[0] != 2 || third.Battle.Units[0].Cell != 3 {
		t.Fatal("expired setup failed to keep the last legal seats")
	}
	play(third)
	again(left, third.ID)
	post("pvp/leave", right, pvpLeave(third.ID, "done"), 200)
	if profile(left)["room"].(map[string]any)["again"] != nil {
		t.Fatal("exit left a pending invite")
	}
	post("pvp/again", left, object{"requestId": randomHex(16), "id": third.ID}, 409)
	result := post("pvp/leave", left, pvpLeave(third.ID, "done"), 200)
	if result["recordId"] != host.ID {
		t.Fatal("original replay lost")
	}
	for _, id := range []string{host.ID, ready.ID, third.ID} {
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM arena_results WHERE room_id=?", id).Scan(&n); err != nil || n != 2 {
			t.Fatal("duplicate result", n, err)
		}
	}
}
