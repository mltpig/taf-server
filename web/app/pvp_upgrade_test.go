package app

import (
	"encoding/json"
	"reflect"
	"testing"

	"taf-server/internal/jade"
	"taf-server/internal/pvp"
	"taf-server/internal/roster"
)

func TestPVPTwelvePassiveRoomAfterUpgrade(t *testing.T) {
	db := testDatabase(t)
	post := testPostClient(t, db, nil)
	users := [2]object{post("login", "", object{}, 200), post("login", "", object{}, 200)}
	tokens := [2]string{users[0]["token"].(string), users[1]["token"].(string)}
	// Field all seven formerly unskilled heroes, including mirrored copies.
	teams := [2][]int{{10004, 10011, 10017, 10021, 10024}, {10004, 10011, 10017, 10025, 10029}}
	for side, token := range tokens {
		seedFullRoster(t, db, users[side]["uid"].(string))
		post("pvp/save", token, object{"requestId": randomHex(16), "team": teams[side], "cells": []int{2, 5, 8, 0, 6}, "spirit": 4}, 200)
	}

	// Build the previous 12-passive rules in a separate service instance.
	// These seven IDs used 110% of their common HP in the old scale table.
	base := map[int]int{10004: 1850, 10011: 1900, 10017: 1650, 10021: 1750, 10024: 1720, 10025: 1870, 10029: 1900}
	previous, err := pvp.Load()
	if err != nil {
		t.Fatal(err)
	}
	for id, hp := range base {
		h := previous.Heroes[id]
		h.Passive, h.Meter = nil, 0
		h.MaxHP, h.HP = hp*110/100, hp*110/100
		previous.Heroes[id] = h
	}
	tables, err := jade.Load()
	if err != nil {
		t.Fatal(err)
	}
	old := api{db: db, pvp: previous, jade: tables}
	before := func(side int, op string, input object) roomView {
		t.Helper()
		body, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		data, err := old.pvpRoute(op)(request{Context: t.Context(), uid: users[side]["uid"].(string), body: body})
		if err != nil {
			t.Fatal(err)
		}
		return roomFrom(t, data)
	}
	waiting := before(0, "create", object{"requestId": randomHex(16)})
	before(1, "join", object{"requestId": randomHex(16), "code": waiting.Code})
	before(0, "order", pvpOrder(waiting.ID, 1, 0, 0))
	played := before(1, "order", pvpOrder(waiting.ID, 1, 0, 0))
	before(0, "order", pvpOrder(waiting.ID, 2, 0, 0))

	// Only the current HTTP service handles requests from here onward.
	// The room must survive the upgrade with its first round and sealed order.
	check := func(data object, legacy bool) roomView {
		t.Helper()
		room := roomFrom(t, data)
		var table struct{ Heroes []pvp.Unit }
		raw, err := json.Marshal(data["rules"])
		want := len(roster.Config().Pool)
		if legacy {
			want = len(previous.Heroes)
		}
		if err != nil || json.Unmarshal(raw, &table) != nil || len(table.Heroes) != want || len(room.Battle.Units) != 10 ||
			(room.Battle.Tactics == nil) != legacy {
			t.Fatal("incomplete roster")
		}
		for _, u := range append(table.Heroes, room.Battle.Units...) {
			hp, changed := base[max(u.ID, -u.ID)]
			unskilled := changed && legacy
			if unskilled {
				hp = hp * 110 / 100
			}
			if (u.Passive == nil) != unskilled || unskilled && u.Meter != 0 || changed && u.MaxHP != hp {
				t.Fatalf("legacy=%v hero=%d maxHp=%d passive=%v meter=%d", legacy, u.ID, u.MaxHP, u.Passive, u.Meter)
			}
		}
		return room
	}
	resumed := check(post("pvp/profile", tokens[0], object{}, 200), true)
	if resumed.Mine == nil || !reflect.DeepEqual(resumed.Battle, played.Battle) {
		t.Fatal("upgrade rewrote the committed timeline or lost the pending order")
	}
	next := check(post("pvp/order", tokens[1], pvpOrder(waiting.ID, 2, 0, 0), 200), true)
	if len(next.Battle.Rounds) != 2 || !reflect.DeepEqual(next.Battle.Rounds[0], played.Battle.Rounds[0]) {
		t.Fatal("existing room did not continue from the old replay")
	}
	for _, event := range next.Battle.Rounds[1].Events {
		if event.HeroMeter != nil || event.TargetMeter != nil {
			t.Fatal("new passives triggered in an old room")
		}
	}

	post("pvp/leave", tokens[0], pvpLeave(waiting.ID, "playing"), 200)
	for _, token := range tokens {
		post("pvp/leave", token, pvpLeave(waiting.ID, "done"), 200)
	}
	fresh := roomFrom(t, post("pvp/create", tokens[0], object{"requestId": randomHex(16)}, 200))
	check(post("pvp/join", tokens[1], object{"requestId": randomHex(16), "code": fresh.Code}, 200), false)
	post("pvp/order", tokens[0], pvpOrder(fresh.ID, 1, 0, 0), 200)
	current := check(post("pvp/order", tokens[1], pvpOrder(fresh.ID, 1, 0, 0), 200), false)
	for _, event := range current.Battle.Rounds[0].Events {
		if event.HeroMeter != nil || event.TargetMeter != nil {
			return
		}
	}
	t.Fatal("new room never applied a new passive")
}
