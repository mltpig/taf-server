package app

import (
	"encoding/json"
	"reflect"
	"testing"

	"taf-server/internal/pvp"
)

func TestPVPSpiritProfiles(t *testing.T) {
	db := testDatabase(t)
	post := testPostClient(t, db, nil)
	left := post("login", "", object{}, 200)
	host := left["token"].(string)
	right := post("login", "", object{}, 200)
	guest := right["token"].(string)
	for _, u := range []object{left, right} {
		seedFullRoster(t, db, u["uid"].(string))
	}
	profile := func(token string) object { return post("pvp/profile", token, object{}, 200) }
	spirit := func(data object) any { return data["formation"].(map[string]any)["spirit"] }
	if spirit(profile(host)) != 1.0 || spirit(profile(guest)) != 1.0 {
		t.Fatal("missing default spirit")
	}

	team, cells := []int{10001, 10002, 10003, 10004, 10006}, []int{0, 5, 7, 8, 3}
	save := object{"requestId": randomHex(16), "team": team, "cells": cells}
	for _, bad := range []any{nil, -1, 5, 1.5, "1"} {
		save["spirit"] = bad
		post("pvp/save", host, save, 400)
	}
	save["spirit"] = 2
	for range 2 {
		if spirit(post("pvp/save", host, save, 200)) != 2.0 {
			t.Fatal("save retry lost selection")
		}
	}
	save["spirit"] = 4
	post("pvp/save", host, save, 409)
	if spirit(post("pvp/save", guest, save, 200)) != 4.0 {
		t.Fatal("different accounts must have independent receipts and selections")
	}
	// The live client hides this legacy field and may send zero.
	save["spirit"], save["requestId"] = 0, randomHex(16)
	if spirit(post("pvp/save", host, save, 200)) != 2.0 {
		t.Fatal("zero spirit overwrote the player's selection")
	}
	delete(save, "spirit")
	save["requestId"] = randomHex(16)
	save["cells"] = []int{8, 7, 6, 5, 4}
	if spirit(post("pvp/save", host, save, 200)) != 2.0 {
		t.Fatal("older client cleared a selected spirit")
	}

	// Insert a receipt in the exact canonical format of the older service.
	// A retry should read the current profile without applying the old cells.
	legacy := `{"requestId":"legacy_save_0001","team":[10001,10002,10003,10004,10006],"cells":[0,5,7,8,3],"code":"","id":"","rev":0,"phase":"","round":0,"skill":null,"target":0}`
	if _, err := db.ExecContext(t.Context(), "INSERT INTO pvp_requests(uid,request_id,input_hash) VALUES(?,?,?)",
		left["uid"], "legacy_save_0001", digest("save:"+legacy)); err != nil {
		t.Fatal(err)
	}
	oldSave := object{"requestId": "legacy_save_0001", "team": team, "cells": cells}
	before := profile(host)
	if !reflect.DeepEqual(before["formation"], post("pvp/save", host, oldSave, 200)["formation"]) {
		t.Fatal("legacy request was reapplied")
	}
	w := roomFrom(t, post("pvp/create", host, object{"requestId": randomHex(16)}, 200))
	save["requestId"], save["spirit"] = randomHex(16), 3
	post("pvp/save", host, save, 409)
	post("pvp/join", guest, object{"requestId": randomHex(16), "code": w.Code, "spirit": 3}, 400)
	join := object{"requestId": randomHex(16), "code": w.Code}
	playing := roomFrom(t, post("pvp/join", guest, join, 200))
	if !reflect.DeepEqual(playing.Battle.Spirits, []int{2, 4}) {
		t.Fatalf("wrong seat assignment %v", playing.Battle.Spirits)
	}
	post("pvp/save", guest, save, 409)
	post("pvp/order", host, pvpOrder(w.ID, 1, 0, 0), 200)
	post = testPostClient(t, db, nil)
	post("pvp/order", guest, pvpOrder(w.ID, 1, 0, 0), 200)
	a, b := profile(host), post("pvp/join", guest, join, 200)
	first, second := roomFrom(t, a), roomFrom(t, b)
	if spirit(a) != 2.0 || spirit(b) != 4.0 || !reflect.DeepEqual(first.Battle.Spirits, playing.Battle.Spirits) ||
		!reflect.DeepEqual(first.Battle, second.Battle) || len(first.Battle.Rounds) != 1 {
		t.Fatal("restart or retry changed the spirits or their replay")
	}
	// Both copies of Qin attack slower targets. Only the guest selected
	// the spirit matching that hero's critical passive.
	var boosted bool
	for _, e := range first.Battle.Rounds[0].Events {
		if e.Hero == 10003 && e.HeroBonus != 0 {
			t.Fatal("guest spirit boosted the host's copy of the hero")
		}
		if e.Hero == -10003 {
			boosted = e.HeroBonus > 0 && e.HeroMeter != nil
		}
	}
	if !boosted {
		t.Fatal("guest spirit bonus missing from the resolved replay")
	}
}

func usePreSpiritRules(r *pvp.Rules) {
	r.Lab = nil
	r.SpiritMax, r.Spirits, r.Default.Spirit = 0, nil, 0
	for id, hero := range r.Heroes {
		hero.Passive, hero.Meter = nil, 0
		hero.CritPct, hero.BlockPct = 35, 25
		r.Heroes[id] = hero
	}
}

func TestPVPLegacyInvitationMigration(t *testing.T) {
	db := testDatabase(t)
	post := duelTestClient(t, db)
	left := post("login", "", object{}, 200)
	host := left["token"].(string)
	guest := post("login", "", object{}, 200)["token"].(string)
	team, cells := []int{10001, 10002, 10010, 10007, 10006}, []int{0, 5, 7, 8, 3}
	save := object{"requestId": randomHex(16), "team": team, "cells": cells}
	expected := post("pvp/save", host, save, 200)["formation"]
	save["spirit"] = 4
	post("pvp/save", guest, save, 200)
	w := roomFrom(t, post("pvp/create", host, object{"requestId": randomHex(16)}, 200))

	// Reproduce an account whose invitation and formation predate spirits.
	var raw []byte
	if err := db.QueryRowContext(t.Context(), "SELECT UNCOMPRESS(snapshot) FROM pvp_rooms WHERE id=?", w.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var legacy pvpRoom
	if err := json.Unmarshal(raw, &legacy); err != nil {
		t.Fatal(err)
	}
	legacy.HostSpirit = 0
	legacy.Build = nil
	usePreSpiritRules(legacy.Rules)
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(t.Context(), "UPDATE pvp_rooms SET snapshot=COMPRESS(?) WHERE id=?", raw, w.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(t.Context(), "UPDATE pvp_profiles SET formation=JSON_REMOVE(formation,'$.spirit') WHERE uid=?", left["uid"]); err != nil {
		t.Fatal(err)
	}
	data := post("pvp/profile", host, object{}, 200)
	if !reflect.DeepEqual(data["formation"], expected) || roomFrom(t, data).ID != w.ID || data["rules"].(map[string]any)["spirits"] != nil {
		t.Fatal("migration changed formation, room pointer or frozen rules")
	}
	var n int
	if err := db.QueryRowContext(t.Context(), "SELECT JSON_EXTRACT(formation,'$.spirit') FROM pvp_profiles WHERE uid=? AND room_id=?", left["uid"], w.ID).Scan(&n); err != nil || n != 1 {
		t.Fatal("default spirit was not persisted", err)
	}
	playing := roomFrom(t, post("pvp/join", guest, object{"requestId": randomHex(16), "code": w.Code}, 200))
	if len(playing.Battle.Spirits) != 0 {
		t.Fatal("old invitation acquired new spirit rules")
	}
	post("pvp/order", host, pvpOrder(w.ID, 1, 0, 0), 200)
	next := roomFrom(t, post("pvp/order", guest, pvpOrder(w.ID, 1, 0, 0), 200))
	if !reflect.DeepEqual(next.Battle, roomFrom(t, post("pvp/profile", host, object{}, 200)).Battle) {
		t.Fatal("legacy room failed to resolve consistently")
	}
	post("pvp/leave", host, pvpLeave(w.ID, "playing"), 200)
	back := post("pvp/leave", guest, pvpLeave(w.ID, "done"), 200)
	if back["formation"].(map[string]any)["spirit"] != 4.0 || back["rules"].(map[string]any)["spirits"] == nil {
		t.Fatal("old match changed the guest's selection for new rooms")
	}
}
