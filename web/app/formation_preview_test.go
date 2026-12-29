package app

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"taf-server/internal/jade"
	"taf-server/internal/pvp"
)

const formationPath = "formation/preview"

func TestFormationPreviewAuthAndInput(t *testing.T) {
	post := testPostClient(t, nil, nil)
	post(formationPath, "", object{"source": "story"}, 401)
	a := &api{}
	for _, input := range []string{
		`{}`, `{"source":1}`, `{"source":null}`, `{"source":"arena"}`,
		`{"source":"story","uid":"other"}`, `{"source":"jade","team":[]}`, `{"source":"pvp","roomId":"other"}`,
	} {
		if _, err := a.formationPreview(request{body: []byte(input)}); err != invalid {
			t.Fatalf("input %s: %v", input, err)
		}
	}
}

func TestFormationPreviewProjection(t *testing.T) {
	rules, err := pvp.Load()
	if err != nil {
		t.Fatal(err)
	}
	tables, err := jade.Load()
	if err != nil {
		t.Fatal(err)
	}
	legacy := []byte(`{"team":[10001,10010,10006,10007,10002],"cells":[2,3,6,8,5],"rev":10,"uid":"hidden","orders":[1]}`)
	f, err := previewFormation(legacy, rules, true)
	if err != nil || f.Spirit != rules.Default.Spirit || f.Spirit == 0 || f.Cells[0] != 2 {
		t.Fatal("legacy spirit", f, err)
	}
	f, err = previewFormation(legacy, tables.Five, false)
	if err != nil || f.Spirit != 0 {
		t.Fatal("jade spirit", f, err)
	}
	raw, err := json.Marshal(f)
	if err != nil || string(raw) != `{"team":[10001,10010,10006,10007,10002],"cells":[2,3,6,8,5]}` {
		t.Fatal("unexpected fields", string(raw), err)
	}
	for _, raw := range [][]byte{nil, []byte("null")} {
		f, err := previewFormation(raw, rules, true)
		if err != nil || !reflect.DeepEqual(f, rules.Default) {
			t.Fatal("missing lineup", f, err)
		}
		f, err = previewFormation(raw, tables.Five, false)
		want := tables.DefaultLoadout()
		if err != nil || !reflect.DeepEqual(f, pvp.Formation{Team: want.Team, Cells: want.Cells}) {
			t.Fatal("missing jade loadout", f, err)
		}
	}
	if _, err = previewFormation([]byte(`{"team":[1]}`), rules, true); err == nil {
		t.Fatal("returned a stale lineup")
	}
}

func readPreview(t *testing.T, post func(string, string, object, int) object, token, source string) map[string]any {
	t.Helper()
	data := post(formationPath, token, object{"source": source}, 200)
	f := data["formation"].(map[string]any)
	expected := 3
	if source == "jade" {
		expected = 2
	} else if f["spirit"] == nil {
		t.Fatal("missing spirit")
	}
	if len(data) != 2 || len(f) != expected || len(f["team"].([]any)) != 5 || len(f["cells"].([]any)) != 5 {
		t.Fatalf("unexpected preview fields: %v", data)
	}
	return f
}

func TestFormationPreviewIndependentSaves(t *testing.T) {
	db := testDatabase(t)
	post := duelTestClient(t, db)
	user := post("login", "", object{}, 200)
	token := user["token"].(string)
	other := post("login", "", object{}, 200)["token"].(string)
	post(formationPath, token, object{"source": "tower"}, 400)
	post(formationPath, other, object{"source": "pvp", "uid": user["uid"]}, 400)

	defaults := map[string]any{}
	for _, source := range []string{"story", "jade", "pvp"} {
		defaults[source] = readPreview(t, post, token, source)
	}
	var rows int
	uid := user["uid"]
	if err := db.QueryRowContext(t.Context(), `SELECT (SELECT COUNT(*) FROM story_profiles WHERE uid=?)
		+ (SELECT COUNT(*) FROM jade_profiles WHERE uid=?) + (SELECT COUNT(*) FROM pvp_profiles WHERE uid=?)`, uid, uid, uid).Scan(&rows); err != nil || rows != 0 {
		t.Fatal("preview created a save", rows, err)
	}

	s := post("story/profile", token, object{}, 200)
	j := post("jade/profile", token, object{}, 200)["profile"].(map[string]any)["loadout"].(map[string]any)
	p := post("pvp/profile", token, object{}, 200)
	delete(j, "rev")
	if !reflect.DeepEqual(defaults, map[string]any{"story": s["formation"], "jade": j, "pvp": p["formation"]}) {
		t.Fatal("preview defaults differ from profile defaults")
	}
	team := []int{10001, 10010, 10006, 10007, 10002}
	s = post("story/save", token, storyCommand(s["rev"], object{"team": team, "cells": []int{2, 3, 6, 8, 5}, "spirit": 4}), 200)
	hunt := post("jade/loadout", token, object{"requestId": randomHex(16), "rev": 1, "team": team, "cells": []int{0, 1, 7, 8, 5}}, 200)
	j = hunt["profile"].(map[string]any)["loadout"].(map[string]any)
	delete(j, "rev")
	p = post("pvp/save", token, object{"requestId": randomHex(16), "team": team, "cells": []int{8, 7, 6, 5, 4}, "spirit": 2}, 200)
	for source, want := range map[string]any{"story": s["formation"], "jade": j, "pvp": p["formation"]} {
		if got := readPreview(t, post, token, source); !reflect.DeepEqual(got, want) {
			t.Fatalf("wrong %s formation: %v, want %v", source, got, want)
		}
		if got := readPreview(t, post, other, source); !reflect.DeepEqual(got, defaults[source]) {
			t.Fatalf("%s formation crossed accounts", source)
		}
	}
}

func TestFormationPreviewQueueAndRoomDeadline(t *testing.T) {
	db := testDatabase(t)
	post := duelTestClient(t, db)
	ctx := t.Context()
	left, right := post("login", "", object{}, 200), post("login", "", object{}, 200)
	token := left["token"].(string)
	enqueue := func(u object) string {
		return queueTicket(t, post("pvp/match", u["token"].(string), object{"requestId": randomHex(16)}, 200))
	}
	ticket := enqueue(left)
	// Make the first player momentarily absent so the second player can queue.
	if _, err := db.ExecContext(ctx, "UPDATE arena_queue SET last_ms=1 WHERE uid=?", left["uid"]); err != nil {
		t.Fatal(err)
	}
	enqueue(right)
	last := time.Now().UnixMilli() - 50
	if _, err := db.ExecContext(ctx, "UPDATE arena_queue SET last_ms=? WHERE uid=?", last, left["uid"]); err != nil {
		t.Fatal(err)
	}
	f := readPreview(t, post, token, "pvp")
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM arena_queue q JOIN pvp_profiles p ON p.uid=q.uid
		WHERE q.uid=? AND ticket=? AND last_ms=? AND p.room_id IS NULL`, left["uid"], ticket, last).Scan(&count); err != nil || count != 1 {
		t.Fatal("preview touched the heartbeat, ticket or room", count, err)
	}
	// A real lobby poll must still match the same two players.
	room := roomFrom(t, post("pvp/profile", token, object{}, 200))
	if room.Phase != "playing" || roomFrom(t, post("pvp/profile", right["token"].(string), object{}, 200)).ID != room.ID {
		t.Fatal("queue was not matchable")
	}
	locked := roomFrom(t, post("pvp/order", token, pvpOrder(room.ID, 1, 0, 0), 200))
	deadline := time.Now().UnixMilli() - 1
	if _, err := db.ExecContext(ctx, "UPDATE pvp_rooms SET deadline_ms=? WHERE id=?", deadline, room.ID); err != nil {
		t.Fatal(err)
	}
	if got := readPreview(t, post, token, "pvp"); !reflect.DeepEqual(got, f) {
		t.Fatal("playing room changed preview")
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pvp_rooms WHERE id=? AND rev=? AND deadline_ms=?", room.ID, locked.Rev, deadline).Scan(&count); err != nil || count != 1 {
		t.Fatal("preview advanced the expired room", count, err)
	}
	if next := roomFrom(t, post("pvp/profile", token, object{}, 200)); next.Rev <= locked.Rev {
		t.Fatal("real profile did not process the timeout")
	}
}

func TestFormationPreviewStoryDeadline(t *testing.T) {
	db := testDatabase(t)
	post := testPostClient(t, db, nil)
	ctx := t.Context()
	u := post("login", "", object{}, 200)
	token, uid := u["token"].(string), u["uid"].(string)
	initial := post("story/profile", token, object{}, 200)
	start := post("story/start", token, storyCommand(initial["rev"], object{"stage": 0}), 200)
	id := start["room"].(map[string]any)["id"]
	post("story/skip", token, storyCommand(start["rev"], object{"id": id}), 200)
	snapshot := func() []byte {
		t.Helper()
		var raw []byte
		if err := db.QueryRowContext(ctx, storyQuery, uid).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		return raw
	}
	var book storyBook
	if err := json.Unmarshal(snapshot(), &book); err != nil {
		t.Fatal(err)
	}
	book.Match.Deadline = time.Now().UnixMilli() - 1
	raw, err := json.Marshal(book)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "UPDATE story_profiles SET snapshot=COMPRESS(?),snapshot_hash=? WHERE uid=?", raw, digest(string(raw)), uid); err != nil {
		t.Fatal(err)
	}
	if got := readPreview(t, post, token, "story"); !reflect.DeepEqual(got, initial["formation"]) || !bytes.Equal(raw, snapshot()) {
		t.Fatal("preview advanced the expired story match")
	}
	if next := post("story/profile", token, object{}, 200); next["rev"].(float64) <= float64(book.Rev) {
		t.Fatal("real profile did not process the timeout")
	}
}

func TestFormationPreviewAfterRecruitment(t *testing.T) {
	db := testDatabase(t)
	post := testPostClient(t, db, nil)
	u := post("login", "", object{}, 200)
	token, uid := u["token"].(string), u["uid"].(string)
	ctx := t.Context()
	snapshot := func() string {
		t.Helper()
		var raw string
		if err := db.QueryRowContext(ctx, `SELECT JSON_ARRAY(r.snapshot,p.formation,CONVERT(j.snapshot USING utf8mb4))
			FROM players u LEFT JOIN roster_profiles r ON r.uid=u.uid LEFT JOIN pvp_profiles p ON p.uid=u.uid
			LEFT JOIN jade_profiles j ON j.uid=u.uid WHERE u.uid=?`, uid).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		return raw
	}
	before := snapshot()
	template := readPreview(t, post, token, "jade")
	readPreview(t, post, token, "pvp")
	story := readPreview(t, post, token, "story")
	if snapshot() != before {
		t.Fatal("preview created a roster or mode profile")
	}
	j := post("jade/profile", token, object{}, 200)
	if j["canHunt"] != true {
		t.Fatal("starter party should be ready without recruiting")
	}
	// Extra recruits must not displace the original five, even when the
	// PvP profile has never been created.
	if _, err := db.ExecContext(ctx, `UPDATE roster_profiles SET snapshot=JSON_SET(snapshot,
		'$.heroes."10003".stars',1,'$.heroes."10004".stars',1) WHERE uid=?`, uid); err != nil {
		t.Fatal(err)
	}
	before = snapshot()
	jadeTeam := readPreview(t, post, token, "jade")
	duelTeam := readPreview(t, post, token, "pvp")
	if !reflect.DeepEqual(jadeTeam, template) || !reflect.DeepEqual(jadeTeam["team"], duelTeam["team"]) ||
		!reflect.DeepEqual(story, readPreview(t, post, token, "story")) || snapshot() != before {
		t.Fatal("preview displaced owned starters or wrote a save")
	}
	actualJade := post("jade/profile", token, object{}, 200)["profile"].(map[string]any)["loadout"].(map[string]any)
	delete(actualJade, "rev")
	actualDuel := post("pvp/profile", token, object{}, 200)["formation"]
	if !reflect.DeepEqual(jadeTeam, actualJade) || !reflect.DeepEqual(duelTeam, actualDuel) {
		t.Fatal("preview disagrees with newly opened source profile")
	}
}
