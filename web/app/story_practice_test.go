package app

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

func TestPracticeAuth(t *testing.T) {
	post := testPostClient(t, nil, nil)
	for _, op := range []string{"practice", "notebook", "puzzle"} {
		post("story/"+op, "", object{}, 401)
	}
}

func TestPracticeHTTP(t *testing.T) {
	db, hub := snapshotFixture(t)
	post := testPostClient(t, db, hub)
	user := post("login", "", object{}, 200)
	token, uid := user["token"].(string), user["uid"].(string)
	other := post("login", "", object{}, 200)["token"].(string)
	const path = "story/practice"
	read := func() []byte { return checkSnapshot(t, db, hub, "taf:story:"+uid+":profile", storyQuery, uid) }
	post("story/profile", token, object{}, 200)
	state := post("story/start", token, storyCommand(1, object{"stage": 0}), 200)
	id := state["room"].(map[string]any)["id"]
	rev := 2
	play := func(round, skill, target int) {
		state = post("story/order", token, storyCommand(rev, object{"id": id, "round": round, "skill": skill, "target": target}), 200)
		rev++
	}
	play(1, 0, 0)
	post(path, token, object{"rev": rev, "id": id, "round": 2}, 409)
	post(path, token, object{"rev": rev, "id": id, "round": 1, "enemy": 0}, 400)
	post(path, token, object{"rev": rev, "id": "123456", "round": 1}, 400)
	play(2, 0, 0)
	turn := object{"rev": rev, "id": id, "round": 2}
	post(path, other, turn, 409)
	post(path, token, object{"rev": rev - 1, "id": id, "round": 2}, 409)
	before := read()
	old := post(path, token, turn, 200)["comparison"].(map[string]any)
	if old["trial"] != nil || old["enemy"] != nil || old["rules"] != nil {
		t.Fatal("private match fields")
	}
	cmd := storyCommand(rev, object{"id": id, "round": 2, "skill": 2, "target": 10002})
	response := post(path, token, cmd, 200)["comparison"].(map[string]any)
	retry := post(path, token, cmd, 200)["comparison"]
	if response["projection"] != nil || response["result"] != nil || !reflect.DeepEqual(retry, response) || !reflect.DeepEqual(old["original"], response["original"]) ||
		response["trial"].(map[string]any)["seal"] == nil {
		t.Fatal("practice retry or incorrect seal")
	}
	cmd["target"] = 10006
	post(path, token, cmd, 409)
	post(path, token, storyCommand(rev, object{"id": id, "round": 2, "skill": 1, "target": 10002}), 400)
	post(path, token, storyCommand(rev, object{"id": id, "round": 2, "skill": 2, "target": 10002}), 200)
	if !bytes.Equal(before, read()) {
		t.Fatal("practice changed clock, progress or match")
	}
	for n := 3; state["room"].(map[string]any)["phase"] == "playing"; n++ {
		play(n, 0, 0)
	}
	if state["room"].(map[string]any)["review"].(map[string]any)["round"] != 2.0 {
		t.Fatal("missing highlight")
	}
	before = read()
	turn["rev"] = rev
	post(path, token, turn, 200)
	finishedOrder := storyCommand(rev, object{"id": id, "round": 2, "skill": 2, "target": 10002})
	result := post(path, token, finishedOrder, 200)["comparison"].(map[string]any)
	if result["result"] == nil || result["projection"] == nil || !reflect.DeepEqual(result["original"], old["original"]) {
		t.Fatal("missing finished projection")
	}
	if !bytes.Equal(before, read()) {
		t.Fatal("resettled match")
	}
	post("story/leave", token, storyCommand(rev, object{"id": id}), 200)
	rev++
	post("story/save", token, storyCommand(rev, object{"team": []int{10001, 10010, 10006, 10007, 10002}, "cells": []int{2, 3, 4, 8, 5}, "spirit": 4}), 200)
	rev++
	post = testPostClient(t, db, hub)
	before = read()
	if !reflect.DeepEqual(post(path, token, turn, 200)["comparison"], old) || !bytes.Equal(before, read()) {
		t.Fatal("party change altered report")
	}
	if !reflect.DeepEqual(post(path, token, finishedOrder, 200)["comparison"], result) || !bytes.Equal(before, read()) {
		t.Fatal("archived projection changed")
	}
	post(path, other, turn, 409)
	if len(post("story/notebook", other, object{}, 200)["entries"].([]any)) != 0 {
		t.Fatal("shared notebook")
	}
	entry := func() map[string]any {
		entries := post("story/notebook", token, object{}, 200)["entries"].([]any)
		if len(entries) != 1 {
			t.Fatal("duplicate mark")
		}
		return entries[0].(map[string]any)
	}
	first := entry()
	if first["official"] != nil || first["trial"] == nil || first["id"] != id {
		t.Fatal("practice credited as formal")
	}
	// Another run with a real ward replaces the recent report only.
	state = post("story/start", token, storyCommand(rev, object{"stage": 0}), 200)
	rev++
	id = state["room"].(map[string]any)["id"]
	play(1, 0, 0)
	play(2, 2, 10002)
	for n := 3; state["room"].(map[string]any)["phase"] == "playing"; n++ {
		play(n, 0, 0)
	}
	final := entry()
	if final["official"] == nil || !reflect.DeepEqual(first["trial"], final["trial"]) || final["id"] != id {
		t.Fatal("lost first proof")
	}
	post(path, token, turn, 409)
	// Simulate a pre-practice save. History remains readable, but it cannot be forked.
	var saved storyBook
	if err := json.Unmarshal(read(), &saved); err != nil {
		t.Fatal(err)
	}
	saved.Match.Practice, saved.Match.Review = nil, nil
	raw, _ := json.Marshal(saved)
	if _, err := db.Exec("UPDATE story_profiles SET snapshot=COMPRESS(?),snapshot_hash=? WHERE uid=?", raw, digest(string(raw)), uid); err != nil {
		t.Fatal(err)
	}
	ro := post(path, token, object{"id": id, "round": 2, "rev": rev}, 200)
	if ro["readOnly"] != true || ro["log"] == nil || ro["comparison"] != nil {
		t.Fatal("legacy fallback")
	}
	post(path, token, storyCommand(rev, object{"id": id, "round": 2, "skill": 0, "target": 0}), 409)
}
