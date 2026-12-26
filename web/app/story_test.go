package app

import (
	"bytes"
	"encoding/json"
	"maps"
	"reflect"
	"testing"
	"time"

	"taf-server/internal/pvp"
)

const storyQuery = "SELECT UNCOMPRESS(snapshot) FROM story_profiles WHERE uid=?"

func TestStoryAuth(t *testing.T) {
	post := testPostClient(t, nil, nil)
	for _, op := range []string{"profile", "save", "select", "start", "order", "leave", "ack", "skip"} {
		post("story/"+op, "", object{}, 401)
	}
}

func storyCommand(rev any, fields object) object {
	in := object{"rev": rev, "requestId": randomHex(16)}
	maps.Copy(in, fields)
	return in
}

func TestStoryAuthority(t *testing.T) {
	db, hub := snapshotFixture(t)
	post := testPostClient(t, db, hub)
	user := post("login", "", object{}, 200)
	token, uid := user["token"].(string), user["uid"].(string)
	key := "taf:story:" + uid + ":profile"
	snapshot := func() []byte {
		t.Helper()
		return checkSnapshot(t, db, hub, key, storyQuery, uid)
	}
	first := post("story/profile", token, object{}, 200)
	if first["rev"] != 1.0 || first["stage"] != 0.0 || len(first["best"].([]any)) != 0 ||
		len(first["stages"].([]any)) != 30 || len(first["beasts"].([]any)) != 30 || first["room"] != nil {
		t.Fatal("invalid starting profile")
	}
	before := snapshot()
	post("story/profile", token, object{"best": []int{1, 1}, "uid": "other"}, 400)
	post("story/start", token, object{"rev": 1, "stage": 0}, 400)
	post("story/start", token, storyCommand(1, object{"stage": 0, "winner": 0}), 400)
	post("story/start", token, storyCommand(1, object{"stage": 0, "team": []int{10001}}), 400)
	for _, op := range []string{"select", "start"} {
		post("story/"+op, token, storyCommand(1, object{"stage": -1}), 400)
		post("story/"+op, token, storyCommand(1, object{"stage": 30}), 400)
		post("story/"+op, token, storyCommand(1, object{"stage": 29}), 409)
	}
	party := object{"team": []int{10001, 10010, 10006, 10007, 10002}, "cells": []int{2, 3, 6, 8, 5}, "spirit": 4}
	for _, bad := range []object{
		{"team": []int{10001, 10001, 10006, 10007, 10002}}, {"team": []int{-1, 10010, 10006, 10007, 10002}},
		{"team": []int{10001, 10010, 10006, 10007}}, {"cells": []int{1, 2, 3, 4, 4}}, {"cells": []int{1, 2, 3, 4, 9}},
		{"cells": []any{nil, 2, 3, 4, 5}}, {"spirit": 0}, {"spirit": 42}, {"spirit": nil}, {"hp": 90000},
	} {
		in := storyCommand(1, party)
		maps.Copy(in, bad)
		post("story/save", token, in, 400)
	}
	if !bytes.Equal(before, snapshot()) {
		t.Fatal("rejected input changed the save")
	}
	var receipts int
	if err := db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM story_requests WHERE uid=?", uid).Scan(&receipts); err != nil || receipts != 0 {
		t.Fatal("rejected commands left receipts", err, receipts)
	}
	saved := post("story/save", token, storyCommand(1, party), 200)
	if saved["rev"] != 2.0 || saved["formation"].(map[string]any)["spirit"] != 4.0 || bytes.Equal(before, snapshot()) {
		t.Fatal("save not committed")
	}
	post("story/start", token, storyCommand(1, object{"stage": 0}), 409)
	request := storyCommand(2, object{"stage": 0})
	active := post("story/start", token, request, 200)
	room := active["room"].(map[string]any)
	battle := room["battle"].(map[string]any)
	if room["phase"] != "playing" || room["deadline"] != 0.0 || room["lesson"].(map[string]any)["paused"] != true || len(battle["units"].([]any)) != 10 ||
		battle["spirits"].([]any)[0] != 4.0 || len(battle["rounds"].([]any)) != 0 || room["enemy"] != nil || room["Enemy"] != nil || room["rules"] != nil {
		t.Fatal("bad public battle state or leaked private order")
	}
	if retry := post("story/start", token, request, 200); retry["rev"] != 3.0 || !reflect.DeepEqual(room, retry["room"]) {
		t.Fatal("retry restarted battle")
	}
	post("story/start", token, storyCommand(3, object{"stage": 0}), 409)
	post("story/save", token, storyCommand(3, party), 409)
	post("story/select", token, storyCommand(3, object{"stage": 0}), 409)
	post("story/order", token, storyCommand(3, object{"id": room["id"], "round": 1, "skill": 1, "target": 10001}), 400)
	post("story/order", token, storyCommand(3, object{"id": room["id"], "round": 1, "skill": 1, "target": -30}), 400)
	post("story/order", token, storyCommand(3, object{"id": room["id"], "round": 1, "skill": 1, "target": -1, "enemy": object{}}), 400)
	post("story/order", token, storyCommand(3, object{"id": room["id"], "round": 2, "skill": 0, "target": 0}), 409)
	other := post("login", "", object{}, 200)["token"].(string)
	second := post("story/profile", other, object{}, 200)
	if second["room"] != nil || !reflect.DeepEqual(first["formation"], second["formation"]) {
		t.Fatal("cross-account read")
	}
	post("story/leave", other, storyCommand(1, object{"id": room["id"]}), 409)
	post("story/order", other, storyCommand(1, object{"id": room["id"], "round": 1, "skill": 0, "target": 0}), 409)
	state := snapshot()
	// Reopen the HTTP service and log in again. A stale snapshot, a forged
	// snapshot or a missing key must all restore exactly the sealed match.
	post = testPostClient(t, db, hub)
	token = post("login", "", object{"guestKey": user["guestKey"]}, 200)["token"].(string)
	for _, corrupt := range [][]byte{before, []byte(`{"Rev":999,"Best":[1,1],"Stage":2}`), nil} {
		var err error
		if corrupt == nil {
			err = hub.cache.Del(t.Context(), key).Err()
		} else {
			err = hub.cache.Set(t.Context(), key, corrupt, time.Minute).Err()
		}
		if err != nil {
			t.Fatal(err)
		}
		restored := post("story/profile", token, object{}, 200)
		if restored["rev"] != 3.0 || !reflect.DeepEqual(room, restored["room"]) || !bytes.Equal(state, snapshot()) {
			t.Fatal("incorrect restore")
		}
	}
	left := post("story/leave", token, storyCommand(3, object{"id": room["id"]}), 200)
	if left["room"] != nil || len(left["best"].([]any)) != 0 || bytes.Equal(snapshot(), state) {
		t.Fatal("retreat advanced campaign or retained match")
	}
}

func TestStoryConcurrentSettlement(t *testing.T) {
	db, hub := snapshotFixture(t)
	post := testPostClient(t, db, hub)
	login := post("login", "", object{}, 200)
	uid, token := login["uid"].(string), login["token"].(string)
	post("story/profile", token, object{}, 200)
	first := post("story/start", token, storyCommand(1, object{"stage": 0}), 200)
	id := first["room"].(map[string]any)["id"]
	rules, err := pvp.Load()
	if err != nil {
		t.Fatal(err)
	}
	a := api{db: db, chat: hub, pvp: rules}
	// Race six identical deliveries through the same transaction handler.
	// Repeat this for every round, including the one that unlocks stage two.
	rev := 2
	for round := 1; round <= rules.RoundLimit; round++ {
		in := storyCommand(rev, object{"id": id, "round": round, "skill": 0, "target": 0})
		body, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		results := make(chan error, 6)
		for range cap(results) {
			go func() {
				<-start
				_, err := a.storyRoute("order")(request{Context: t.Context(), uid: uid, body: body})
				results <- err
			}()
		}
		close(start)
		for range cap(results) {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		rev++
		state := post("story/order", token, in, 200)
		room := state["room"].(map[string]any)
		rounds := room["battle"].(map[string]any)["rounds"].([]any)
		if state["rev"] != float64(rev) || len(rounds) != round {
			t.Fatal("duplicate round", round, state["rev"], len(rounds))
		}
		raw := checkSnapshot(t, db, hub, "taf:story:"+uid+":profile", storyQuery, uid)
		var stored storyBook
		if err = json.Unmarshal(raw, &stored); err != nil || stored.Rev != rev || len(stored.Match.Battle.Rounds) != round {
			t.Fatal("unexpected version persisted", err)
		}
		in["skill"], in["target"] = 1, -1
		post("story/order", token, in, 409)
		if room["phase"] != "done" {
			continue
		}
		if stored.Match.Battle.Winner != 0 || stored.Stage != 1 || !reflect.DeepEqual(stored.Best, []int{round}) || state["stage"] != 1.0 || !reflect.DeepEqual(state["best"], []any{float64(round)}) {
			t.Fatal("wrong settlement")
		}
		post("story/order", token, storyCommand(rev, object{"id": id, "round": round, "skill": 0, "target": 0}), 409)
		post("story/leave", token, storyCommand(rev, object{"id": id}), 200)
		next := post("story/select", token, storyCommand(rev+1, object{"stage": 1}), 200)
		if next["stage"] != 1.0 || next["room"] != nil {
			t.Fatal("stage two not unlocked")
		}
		post("story/start", token, storyCommand(rev+2, object{"stage": 2}), 409)
		return
	}
	t.Fatal("opening stage never settled")
}

func TestStoryTimeout(t *testing.T) {
	db, hub := snapshotFixture(t)
	ctx := t.Context()
	post := testPostClient(t, db, hub)
	login := post("login", "", object{}, 200)
	uid, token := login["uid"].(string), login["token"].(string)
	key := "taf:story:" + uid + ":profile"
	post("story/profile", token, object{}, 200)
	first := post("story/start", token, storyCommand(1, object{"stage": 0}), 200)
	id := first["room"].(map[string]any)["id"]
	post("story/skip", token, storyCommand(2, object{"id": id}), 200)
	snapshot := func() storyBook {
		t.Helper()
		raw := checkSnapshot(t, db, hub, key, storyQuery, uid)
		var s storyBook
		if err := json.Unmarshal(raw, &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	// Advance the test player's SQL deadline only. Redis still holds the
	// original deadline and must never extend the decision window.
	expire := func() {
		t.Helper()
		s := snapshot()
		s.Match.Deadline = time.Now().UnixMilli() - 1
		raw, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.ExecContext(ctx, "UPDATE story_profiles SET snapshot=COMPRESS(?),snapshot_hash=? WHERE uid=?", raw, digest(string(raw)), uid); err != nil {
			t.Fatal(err)
		}
	}
	expire()
	in := storyCommand(3, object{"id": id, "round": 1, "skill": 1, "target": -1})
	post("story/order", token, in, 200)
	post("story/order", token, in, 200)
	one := snapshot()
	b := one.Match.Battle
	if one.Rev != 4 || one.Match.Misses != 1 || b.Round != 2 || len(b.Rounds) != 1 || !b.Rounds[0].Auto[0] || b.Rounds[0].Orders[0] != (pvp.Order{}) {
		t.Fatal("late command not replaced exactly once")
	}
	expire()
	post = testPostClient(t, db, hub)
	state := post("story/profile", token, object{}, 200)
	final := snapshot()
	if final.Rev != 5 || final.Match.Misses != 2 || final.Match.Battle.Reason != "timeout" || final.Match.Battle.Winner != 1 ||
		len(final.Best) != 0 || final.Stage != 0 || state["room"].(map[string]any)["phase"] != "done" {
		t.Fatal("timeout did not settle as a loss")
	}
	retry := post("story/start", token, storyCommand(5, object{"stage": 0}), 200)
	if retry["room"].(map[string]any)["id"] == id || snapshot().Match.Misses != 0 {
		t.Fatal("new run inherited old match")
	}
}
