package app

import (
	"testing"
	"time"

	"taf-server/internal/roster"
)

func TestRosterWeeklyCutoffAndCap(t *testing.T) {
	a := &api{}
	p := roster.New()
	// Midnight in Shanghai on the first Monday of ISO 2027.
	monday := time.Date(2027, 1, 3, 16, 0, 0, 0, time.UTC)
	sunday := monday.Add(-time.Second)
	if !a.weeklyReset(p, sunday) || p.Week != "2026-W53" || applyWeekly(p, "unknown") {
		t.Fatal(p.Week)
	}
	for _, key := range []string{"channel", "arena", "puzzle"} {
		if !applyWeekly(p, key) || applyWeekly(p, key) {
			t.Fatal("unexpected goal transition", key)
		}
	}
	if !p.WeekDone || p.Tickets != 60 || p.TrainingShards != 6 || applyWeekly(p, "story") || a.weeklyReset(p, sunday) {
		t.Fatal("unexpected payout", p)
	}
	if !a.weeklyReset(p, monday) || p.Week != "2027-W01" || p.TrainingShards != 6 || p.WeekDone || a.weeklyReset(p, sunday) {
		t.Fatal("week reset", p)
	}
	for i := 0; i < 3; i++ {
		if !applyWeekly(p, "hunt") || p.Tickets != 60+3*((i+1)/3) || p.TrainingShards != 6+2*((i+1)/3) {
			t.Fatal("bad hunt payout", i, p)
		}
	}
	if applyWeekly(p, "hunt") || p.WeekDone || p.Tickets != 63 || p.TrainingShards != 8 {
		t.Fatal("extra credit", p)
	}
}

func TestRosterGuestsNeverGrantPersonalEntitlements(t *testing.T) {
	post := testPostClient(t, testDatabase(t), nil)
	token := post("login", "", object{}, 200)["token"].(string)
	post("story/profile", token, object{}, 200)
	post("pvp/profile", token, object{}, 200)
	j := post("jade/profile", token, object{}, 200)
	load := j["profile"].(map[string]any)["loadout"].(map[string]any)
	if j["canHunt"] != true {
		t.Fatal("starters should be playable immediately")
	}
	post("jade/loadout", token, object{"requestId": randomHex(16), "rev": load["rev"], "team": []int{10001, 10010, 10006, 10007, 10002}, "cells": load["cells"]}, 409)
	post("jade/action", token, object{"requestId": randomHex(16), "op": "equip", "uid": 1, "id": 10006}, 400)
	p := rosterFromReply(t, post("roster/profile", token, object{}, 200))
	if p.Count() != 5 || p.Owns(10006) || !storyOwned(&p, []int{10001, 10002, 10010, 10006, 10007}) || storyOwned(&p, []int{10001, 10002, 10010, 10003, 10004}) {
		t.Fatal("unexpected guest access", p)
	}
}

func TestRosterWeeklyAssignmentReceipt(t *testing.T) {
	post := testPostClient(t, testDatabase(t), nil)
	token := post("login", "", object{}, 200)["token"].(string)
	read := func() roster.Profile { return rosterFromReply(t, post("roster/profile", token, object{}, 200)) }
	// Complete a real goal, then replay its server receipt.
	d := readDrill(t, post("pvp/drill", token, object{"requestId": randomHex(16)}, 200))
	cmd := d.order(1, -10010)
	post("pvp/drillOrder", token, cmd, 200)
	post("pvp/drillOrder", token, cmd, 200)
	p := read()
	if p.TrainingShards != 2 || p.Tickets != 53 {
		t.Fatal("wrong weekly rewards", p)
	}
	const id = 10001
	for _, tc := range []struct{ id, count, status int }{
		{id, 0, 400}, {id, -1, 400}, {10006, 1, 409}, {id, 3, 409},
	} {
		post("roster/action", token, object{"op": "assign", "requestId": randomHex(16), "rev": p.Rev, "id": tc.id, "count": tc.count}, tc.status)
	}
	req := object{"op": "assign", "requestId": randomHex(16), "rev": p.Rev, "id": id, "count": 2}
	for range 2 {
		assigned := rosterFromReply(t, post("roster/action", token, req, 200))
		if assigned.Rev != p.Rev+1 || assigned.TrainingShards != 0 || assigned.Heroes[id].Shards != 2 || assigned.Tickets != 53 || assigned.Wishes != 0 {
			t.Fatal("duplicate assignment or incorrect balances", assigned)
		}
	}
	post("roster/action", token, object{"op": "assign", "requestId": req["requestId"], "rev": p.Rev, "id": id, "count": 1}, 409)
	post("roster/action", token, object{"op": "train", "requestId": randomHex(16), "rev": p.Rev + 1, "id": id, "count": 1}, 200)
	latest := rosterFromReply(t, post("roster/action", token, req, 200))
	if latest.Rev != p.Rev+2 || latest.Heroes[id].BonusBP != roster.Config().StepBP || latest.Heroes[id].Shards != 0 || latest.TrainingShards != 0 {
		t.Fatal("old receipt reverted training", latest)
	}
}
