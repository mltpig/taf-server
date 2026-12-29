package app

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"taf-server/internal/jade"
	"taf-server/internal/pvp"
)

const rematchPath = "jade/rematch/"

func TestJadeRematchAuth(t *testing.T) {
	post := testPostClient(t, nil, nil)
	for _, op := range []string{"profile", "start", "order", "leave"} {
		post(rematchPath+op, "", object{}, 401)
	}
}

func TestJadeRematchFrozen(t *testing.T) {
	tb, err := jade.Load()
	if err != nil {
		t.Fatal(err)
	}
	a := &api{jade: tb, pvp: tb.Five}
	r := a.pvp
	// The shared rules must give identical ordinary timelines even after
	// resolving an equipped round through the same rules instance.
	ordinary := func() [2]pvp.Battle {
		t.Helper()
		story, err := r.StartStory(0, r.Default)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.ResolveStory(0, &story, [2]pvp.Order{}, [2]bool{}); err != nil {
			t.Fatal(err)
		}
		duel, err := r.Start([2]pvp.Formation{r.Default, r.Default}, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Resolve(&duel, [2]pvp.Order{}, [2]bool{}, [32]byte{}); err != nil {
			t.Fatal(err)
		}
		return [2]pvp.Battle{story, duel}
	}
	before := ordinary()
	d, f := tb.Fresh(), tb.FirstReward
	d.Bag = nil
	for slot := range tb.Jade.Slots {
		d.Bag = append(d.Bag, jade.Jade{UID: slot + 1, Owner: f.Hero, Slot: slot, Grade: f.Grade, Set: f.Set, Sub: []int{0}, Roll: []int{1}})
	}
	var stage int
	start := rematchInput{Stage: &stage, LoadoutRev: d.Loadout.Rev}
	s := &rematchBook{Rev: 1, Best: []int{0}}
	if err := s.apply("start", start, a, d, 1); err != nil {
		t.Fatal(err)
	}
	d.Bag = nil
	d.Loadout.Cells[0], d.Loadout.Cells[1] = d.Loadout.Cells[1], d.Loadout.Cells[0]
	tb.FirstReward.RematchDust++
	tb.Battle.AttackScale = 0
	if err := s.resolve(pvp.Order{}, false, 10); err != nil {
		t.Fatal(err)
	}
	pieces := map[int]bool{}
	for _, event := range s.Match.Battle.Rounds[0].Events {
		for _, hit := range event.Hits {
			if hit.Kind == "jade" && event.Hero == f.Hero && hit.Damage > 0 {
				pieces[hit.Pieces] = true
			}
		}
	}
	if !pieces[4] || !pieces[6] || !reflect.DeepEqual(s.Match.Formation, r.Default) {
		t.Fatal("missing frozen effects or formation", pieces)
	}
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var restored rematchBook
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	for _, book := range []*rematchBook{s, &restored} {
		for book.Match.Battle.Reason == "pending" {
			if err := book.resolve(pvp.Order{}, false, 20); err != nil {
				t.Fatal(err)
			}
		}
		if book.Match.Battle.Winner != 0 || book.Match.Dust != f.RematchDust ||
			book.Best[0] != len(book.Match.Battle.Rounds) || book.Best[0] > 20 {
			t.Fatal("incorrect frozen reward or score", book.Match.Dust, book.Best)
		}
	}
	if !reflect.DeepEqual(s.Match.Battle, restored.Match.Battle) || !reflect.DeepEqual(ordinary(), before) {
		t.Fatal("resume changed combat or equipped play altered ordinary modes")
	}
	d.Loadout = tb.DefaultLoadout()
	if err := s.apply("start", start, a, d, 35); err != nil {
		t.Fatal(err)
	}
	if err := s.advance(1 << 50); err != nil {
		t.Fatal(err)
	}
	if s.Match.Battle.Reason != "timeout" || s.Match.Dust != 0 || s.Best[0] != restored.Best[0] {
		t.Fatal("abandoned attempt changed the previous best or reward")
	}
}

func TestJadeRematchAllStages(t *testing.T) {
	tb, err := jade.Load()
	if err != nil {
		t.Fatal(err)
	}
	a, d := &api{jade: tb, pvp: tb.Five}, tb.Fresh()
	for i := range d.Bag {
		d.Bag[i].Owner = tb.FirstReward.Hero
		d.Bag[i].Sub = []int{i % len(tb.Jade.Stats)}
	}
	stages := tb.Five.StoryStages()
	s := &rematchBook{Rev: 1, Best: make([]int, len(stages))}
	for stage := len(stages) - 1; stage >= 0; stage-- {
		if err := s.apply("start", rematchInput{Stage: &stage, LoadoutRev: d.Loadout.Rev}, a, d, 100); err != nil {
			t.Fatal(stage, err)
		}
		m := s.Match
		if m.Rules.Story == nil || m.Rules.Story.StoryStage != stages[stage] || len(m.Battle.Units) != 10 || m.Battle.RoundLimit != 20 {
			t.Fatal("wrong frozen encounter", stage)
		}
		for m.Battle.Reason == "pending" {
			public := s.view(a, d)
			hint := public["stages"].([]pvp.StoryStage)[stage].Hint
			room := public["room"].(object)
			forecast, _ := room["forecast"].(string)
			if hint != stages[stage].Hint || forecast != m.Rules.StoryForecast(stage, &m.Battle) || room["enemy"] != nil {
				t.Fatal("missing guidance or unsealed order", stage)
			}
			if err := s.resolve(pvp.Order{}, false, 200); err != nil {
				t.Fatal(stage, err)
			}
		}
		won := m.Battle.Winner == 0
		if len(m.Battle.Rounds) > 20 || (s.Best[stage] > 0) != won || (m.Dust > 0) != won {
			t.Fatal("mismatched score or grant", stage)
		}
	}
}

func TestJadeRematchIntegration(t *testing.T) {
	db, hub := snapshotFixture(t)
	ctx := t.Context()
	post := testPostClient(t, db, hub)
	login := post("login", "", object{}, 200)
	seedFullRoster(t, db, login["uid"].(string))
	uid, token := login["uid"].(string), login["token"].(string)
	other := post("login", "", object{}, 200)["token"].(string)
	profile := func() object { return post(rematchPath+"profile", token, object{}, 200) }
	p := profile()
	if len(p["stages"].([]any)) != 0 || len(p["best"].([]any)) != 0 {
		t.Fatal("new account has replayable stages")
	}
	start := func(stage int) object {
		return storyCommand(p["rev"], object{"stage": stage, "loadoutRev": p["loadoutRev"]})
	}
	post(rematchPath+"start", token, start(0), 409)
	post(rematchPath+"start", token, start(-1), 400)
	for _, key := range []string{"dust", "equipment", "team", "best", "win", "uid"} {
		body := start(0)
		body[key] = 1
		post(rematchPath+"start", token, body, 400)
	}

	// Clear a real stage. Keep the finished campaign room to check that
	// equipped requests never advance or replace the ordinary save.
	main := post("story/profile", token, object{}, 200)
	main = post("story/skip", token, storyCommand(main["rev"], nil), 200)
	main = post("story/start", token, storyCommand(main["rev"], object{"stage": 0}), 200)
	for n := 1; n <= 20; n++ {
		room := main["room"].(map[string]any)
		if room["phase"] == "done" {
			break
		}
		main = post("story/order", token, storyCommand(main["rev"], object{"id": room["id"], "round": n, "skill": 0, "target": 0}), 200)
	}
	original := checkSnapshot(t, db, hub, "taf:story:"+uid+":profile", storyQuery, uid)
	p = profile()
	if !reflect.DeepEqual(p["best"], []any{0.0}) || len(p["stages"].([]any)) != 1 {
		t.Fatal("rematch did not unlock exclusively after victory")
	}
	post(rematchPath+"start", token, start(1), 409)
	stale := start(0)
	stale["loadoutRev"] = 999
	post(rematchPath+"start", token, stale, 409)
	tb, err := jade.Load()
	if err != nil {
		t.Fatal(err)
	}
	a := api{db: db, chat: hub, jade: tb, pvp: tb.Five}
	before := post("jade/action", token, object{"op": "auto", "id": tb.FirstReward.Hero, "requestId": randomHex(16)}, 200)["profile"].(map[string]any)
	req := start(0)
	p = post(rematchPath+"start", token, req, 200)
	room := p["room"].(map[string]any)
	if room["enemy"] != nil || room["equipment"] != nil || room["phase"] != "playing" || p["dust"] != 0.0 ||
		!reflect.DeepEqual(room, post(rematchPath+"start", token, req, 200)["room"]) {
		t.Fatal("private state exposed or retry created a second battle")
	}
	post(rematchPath+"start", token, start(0), 409)
	post(rematchPath+"leave", other, storyCommand(1, object{"id": room["id"]}), 409)
	badOrder := storyCommand(p["rev"], object{"id": room["id"], "round": 1, "skill": 999, "target": -1})
	post(rematchPath+"order", token, badOrder, 400)
	// Change both the equipment and the next team on a second login.
	post = testPostClient(t, db, hub)
	token = post("login", "", object{"guestKey": login["guestKey"]}, 200)["token"].(string)
	post("jade/action", token, object{"op": "remove", "id": tb.FirstReward.Hero, "uid": 1, "requestId": randomHex(16)}, 200)
	next := tb.DefaultLoadout()
	next.Cells[0], next.Cells[1] = next.Cells[1], next.Cells[0]
	post("jade/loadout", token, storyCommand(p["loadoutRev"], object{"team": next.Team, "cells": next.Cells}), 200)
	key := "taf:jade:" + uid + ":rematch"
	if err := hub.cache.Set(ctx, key, "stale", 0).Err(); err != nil {
		t.Fatal(err)
	}
	p = profile()
	if !reflect.DeepEqual(room, p["room"]) || reflect.DeepEqual(p["formation"], p["nextFormation"]) {
		t.Fatal("stale Redis or changed loadout overwrote active match")
	}
	checkSnapshot(t, db, hub, key, "SELECT UNCOMPRESS(snapshot) FROM jade_rematches WHERE uid=?", uid)
	for attempt := range 2 {
		if attempt > 0 {
			p = post(rematchPath+"start", token, start(0), 200)
		}
		room = p["room"].(map[string]any)
		for n := 1; n <= 20 && room["phase"] == "playing"; n++ {
			in := storyCommand(p["rev"], object{"id": room["id"], "round": n, "skill": 0, "target": 0})
			body, err := json.Marshal(in)
			if err != nil {
				t.Fatal(err)
			}
			// Every order including the winning one is delivered concurrently.
			results := make(chan error, 4)
			for range cap(results) {
				go func() {
					_, err := a.rematchRoute("order")(request{Context: ctx, uid: uid, body: body})
					results <- err
				}()
			}
			for range cap(results) {
				if err := <-results; err != nil {
					t.Fatal(err)
				}
			}
			p = post(rematchPath+"order", token, in, 200)
			room = p["room"].(map[string]any)
			if len(room["battle"].(map[string]any)["rounds"].([]any)) != n {
				t.Fatal("order replayed")
			}
			in["skill"], in["target"] = 1, -1
			post(rematchPath+"order", token, in, 409)
		}
		if room["battle"].(map[string]any)["winner"] != 0.0 || p["best"].([]any)[0] == 0.0 ||
			(attempt == 0 && p["dust"] != p["rewardDust"]) || (attempt > 0 && p["dust"] != 0.0) {
			t.Fatal("incorrect reward or score", attempt, p["dust"], p["best"])
		}
	}
	left := post(rematchPath+"leave", token, storyCommand(p["rev"], object{"id": room["id"]}), 200)
	if left["room"] != nil || !reflect.DeepEqual(left["best"], p["best"]) {
		t.Fatal("leave reset the independent record")
	}
	after := post("jade/profile", token, object{}, 200)["profile"].(map[string]any)
	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM jade_rematch_rewards WHERE uid=?", uid).Scan(&count); err != nil ||
		count != 1 || after["dust"].(float64)-before["dust"].(float64) != float64(tb.FirstReward.RematchDust) ||
		!reflect.DeepEqual(after["best"], before["best"]) {
		t.Fatal("duplicate credit or changed abyss progress", count, err)
	}
	if !bytes.Equal(original, checkSnapshot(t, db, hub, "taf:story:"+uid+":profile", storyQuery, uid)) {
		t.Fatal("campaign snapshot overwritten by equipped run")
	}
}
