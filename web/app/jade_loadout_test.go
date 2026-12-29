package app

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"

	"taf-server/internal/jade"
)

func TestJadeLoadout(t *testing.T) {
	if os.Getenv("TAF_TEST_REDIS_ADDR") == "" {
		t.Skip("make integration starts MySQL and Redis")
	}
	ctx := t.Context()
	db := testDatabase(t)
	hub, err := OpenChat(ctx, db, os.Getenv("TAF_TEST_REDIS_ADDR"), os.Getenv("TAF_REDIS_PASSWORD"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(hub.Close)
	post := testPostClient(t, db, hub)
	login := post("login", "", object{}, 200)
	seedFullRoster(t, db, login["uid"].(string))
	uid, token := login["uid"].(string), login["token"].(string)
	other := post("login", "", object{}, 200)["token"].(string)
	key := "taf:jade:" + uid + ":profile"
	loadout := func(reply object) map[string]any {
		return reply["profile"].(map[string]any)["loadout"].(map[string]any)
	}
	initial := post("jade/profile", token, object{}, 200)
	defaults := loadout(initial)
	if defaults["rev"] != 1.0 || len(defaults["team"].([]any)) != 5 {
		t.Fatal(defaults)
	}
	stale, err := hub.cache.Get(ctx, key).Bytes()
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a real pre-migration ledger. Preserve the bag and reject local progress.
	var old jade.Ledger
	if err = json.Unmarshal(stale, &old); err != nil {
		t.Fatal(err)
	}
	old.Loadout = nil
	raw, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "UPDATE jade_profiles SET snapshot=?,snapshot_hash=? WHERE uid=?", raw, digest(string(raw)), uid); err != nil {
		t.Fatal(err)
	}
	migrated := post("jade/profile", token, object{"loadout": object{"rev": 999}, "dust": 999}, 200)
	if !reflect.DeepEqual(migrated["profile"], initial["profile"]) {
		t.Fatal("profile migration changed jade profile")
	}
	team := []int{10001, 10010, 10006, 10007, 10002}
	cells := []int{0, 1, 7, 8, 5}
	save := object{"requestId": randomHex(16), "team": team, "cells": cells, "rev": 1}
	post("jade/loadout", "", save, 401)
	for _, malformed := range []object{
		{"cells": []any{nil, 1, 2, 3, 4}}, {"cells": []int{0, 0, 1, 2, 3}}, {"cells": nil},
		{"team": []int{10001, 10001, 10002, 10006, 10007}}, {"team": []int{1, 2, 3, 4, 5}}, {"rev": 0}, {"dust": 999},
	} {
		request := object{"requestId": randomHex(16), "team": team, "cells": cells, "rev": 1}
		for k, v := range malformed {
			request[k] = v
		}
		post("jade/loadout", token, request, 400)
	}
	saved := post("jade/loadout", token, save, 200)
	if loadout(saved)["rev"] != 2.0 || !reflect.DeepEqual(loadout(saved)["cells"], []any{0., 1., 7., 8., 5.}) {
		t.Fatal("save failed")
	}
	checkBoth := func() {
		t.Helper()
		var mysql []byte
		if err = db.QueryRowContext(ctx, "SELECT snapshot FROM jade_profiles WHERE uid=?", uid).Scan(&mysql); err != nil {
			t.Fatal(err)
		}
		cached, err := hub.cache.Get(ctx, key).Bytes()
		if err != nil || bytes.Equal(stale, cached) || !bytes.Equal(mysql, cached) {
			t.Fatal("redis/mysql mismatch", err)
		}
	}
	checkBoth()
	post("jade/loadout", token, object{"requestId": randomHex(16), "team": team, "cells": cells, "rev": 1}, 409)
	post("jade/loadout", token, object{"requestId": save["requestId"], "team": team, "cells": cells, "rev": 2}, 409)
	if !reflect.DeepEqual(loadout(post("jade/profile", other, object{}, 200)), defaults) {
		t.Fatal("loadout leaked across players")
	}
	if err = hub.cache.Set(ctx, key, stale, time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	relog := post("login", "", object{"guestKey": login["guestKey"]}, 200)["token"].(string)
	if !reflect.DeepEqual(loadout(post("jade/profile", relog, object{}, 200)), loadout(saved)) {
		t.Fatal("stale cache restored")
	}
	checkBoth()
	post("jade/start", relog, object{"requestId": randomHex(16), "region": 0, "tier": 0, "loadoutRev": 1}, 409)
	post("jade/start", relog, object{"requestId": randomHex(16), "region": 0, "tier": 0, "team": team, "cells": cells}, 400)
	post("jade/start", relog, object{"requestId": randomHex(16), "region": 0, "tier": 0, "loadoutRev": 2, "team": team}, 400)
	start := object{"requestId": randomHex(16), "region": 0, "tier": 0, "loadoutRev": 2}
	battle := post("jade/start", relog, start, 200)["battle"].(map[string]any)
	if !reflect.DeepEqual(battle["team"], loadout(saved)["team"]) || !reflect.DeepEqual(battle["cells"], loadout(saved)["cells"]) {
		t.Fatal("battle ignored server formation")
	}
	post("jade/loadout", relog, object{"requestId": randomHex(16), "team": team, "cells": cells, "rev": 2}, 409)
	if !reflect.DeepEqual(post("jade/loadout", relog, save, 200)["profile"], saved["profile"]) {
		t.Fatal("replayed save changed formation")
	}
	if !reflect.DeepEqual(post("jade/start", relog, start, 200)["battle"], battle) {
		t.Fatal("retried start changed battle")
	}
}
