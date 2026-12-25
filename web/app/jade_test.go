package app

import (
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"
)

func TestJadeAPI(t *testing.T) {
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
	user := post("login", "", object{}, 200)
	uid, token := user["uid"].(string), user["token"].(string)
	other := post("login", "", object{}, 200)["token"].(string)
	profileKey := "taf:jade:" + uid + ":profile"
	cached := func(key string) string {
		t.Helper()
		value, err := hub.cache.Get(ctx, key).Result()
		if err != nil || value == "" {
			t.Fatalf("empty cache for %s: %v", key, err)
		}
		return value
	}
	profile := func() object {
		t.Helper()
		return post("jade/profile", token, object{}, 200)
	}
	initial := post("jade/profile", token, object{"profile": object{"next": 42, "dust": 9999, "bag": []any{}}}, 200)
	fresh := initial["profile"].(map[string]any)
	if fresh["next"] != 4.0 || fresh["dust"] != 0.0 || len(fresh["bag"].([]any)) != 3 ||
		!reflect.DeepEqual(fresh["plans"], map[string]any{}) || !reflect.DeepEqual(fresh["best"], map[string]any{}) ||
		initial["battle"] != nil || initial["jade"] == nil || initial["abyss"] == nil {
		t.Fatal("unexpected starter ledger or missing tables", fresh)
	}
	stale := cached(profileKey)
	equip := object{"requestId": randomHex(16), "op": "equip", "uid": 1, "id": 10001}
	worn := post("jade/action", token, equip, 200)
	bonus := worn["bonuses"].(map[string]any)["10001"].(map[string]any)
	if !reflect.DeepEqual(bonus["effects"], []any{}) || cached(profileKey) == stale {
		t.Fatal("missing equip cache update or invalid effects")
	}
	post("jade/action", token, object{"requestId": equip["requestId"], "op": "remove", "id": 10001, "uid": 1}, 409)
	post("jade/action", token, object{"requestId": randomHex(16), "op": "recycle", "id": 10001, "uid": 1}, 400)
	post("jade/action", other, equip, 200) // same request and item numbers in a different account
	removed := post("jade/action", token, object{"requestId": randomHex(16), "op": "remove", "id": 10001, "uid": 1}, 200)
	if replay := post("jade/action", token, equip, 200); !reflect.DeepEqual(replay["profile"], removed["profile"]) ||
		!reflect.DeepEqual(removed["profile"], fresh) {
		t.Fatal("late action retry reapplied or returned stale data")
	}

	// Run independent HTTP servers against one database to exercise the player lock.
	race := func(path string, inputs []object) object {
		t.Helper()
		results := make([]object, len(inputs))
		if !t.Run(path, func(t *testing.T) {
			for i, in := range inputs {
				t.Run(fmt.Sprint(i), func(t *testing.T) {
					client := testPostClient(t, db, hub)
					t.Parallel()
					results[i] = client(path, token, in, 200)
					delete(results[i], "time")
				})
			}
		}) {
			t.FailNow()
		}
		for _, r := range results[1:] {
			if !reflect.DeepEqual(r, results[0]) {
				t.Fatalf("inconsistent concurrent %s responses", path)
			}
		}
		return results[0]
	}
	team := []int{10001, 10010, 10006, 10007}
	start := func(team []int, region, tier int) object {
		return object{"requestId": randomHex(16), "team": team, "region": region, "tier": tier}
	}
	for _, bad := range []object{
		start(team[:3], 0, 0), start([]int{10001, 10001, 10006, 10007}, 0, 0),
		start([]int{10001, 10005, 10006, 10007}, 0, 0), start(team, -1, 0), start(team, 5, 0),
		start(team, 0, -1), start(team, 0, 3),
	} {
		post("jade/start", token, bad, 400)
	}
	for _, cells := range []any{
		nil, []int{}, []int{1, 2, 3}, []int{-1, 2, 3, 4}, []int{1, 1, 2, 3}, []int{0, 1, 2, 9},
		[]any{nil, 1, 2, 3}, []any{0.5, 1, 2, 3}, []any{"0", 1, 2, 3},
	} {
		in := start(team, 0, 0)
		in["cells"] = cells
		post("jade/start", token, in, 400)
	}
	a, b := start(team, 0, 0), start(team, 0, 0)
	for _, in := range []object{a, b} {
		in["bonuses"] = object{"10001": object{"stats": object{"attack": 9999}}}
		in["hp"] = 1
	}
	battle := race("jade/start", []object{a, b, a, b})["battle"].(map[string]any)
	if battle["mode"] != "turn" || battle["roundLimit"] != 5.0 || !reflect.DeepEqual(battle["cells"], []any{2.0, 3.0, 6.0, 5.0}) || battle["win"] != true || battle["hp"] != 9000.0 || len(battle["events"].([]any)) == 0 ||
		battle["reason"] != "kill" || len(battle["units"].([]any)) != 5 ||
		battle["durationMs"] != 13500.0 {
		t.Fatal("invalid starter battle")
	}
	id := battle["id"].(string)
	battleKey := "taf:jade:" + uid + ":battle:" + id
	cached(battleKey)
	changed := start(team, 1, 0)
	changed["requestId"] = a["requestId"]
	post("jade/start", token, changed, 409)
	changed["region"], changed["cells"] = 0, []int{0, 1, 2, 4}
	post("jade/start", token, changed, 409)
	if !reflect.DeepEqual(post("jade/start", token, start(team, 2, 1), 200)["battle"], battle) {
		t.Fatal("new request replaced an active battle")
	}
	finish := object{"battleId": id}
	post("jade/finish", other, finish, 404)
	post("jade/finish", token, finish, 409)
	token = post("login", "", object{"guestKey": user["guestKey"]}, 200)["token"].(string)
	if err := hub.cache.Del(ctx, profileKey, battleKey).Err(); err != nil {
		t.Fatal(err)
	}
	for _, corrupt := range []bool{false, true} {
		if corrupt {
			for _, key := range []string{profileKey, battleKey} {
				if err := hub.cache.Set(ctx, key, "{}", time.Minute).Err(); err != nil {
					t.Fatal(err)
				}
			}
		}
		p := profile()
		if !reflect.DeepEqual(p["profile"], fresh) || !reflect.DeepEqual(p["battle"], battle) ||
			cached(profileKey) == "{}" || cached(battleKey) == "{}" {
			t.Fatalf("reconnect or cache refill failed (corrupt=%v)", corrupt)
		}
	}

	// Advance the deadline only for this disposable test player.
	ready := func() {
		t.Helper()
		if _, err := db.ExecContext(ctx, "UPDATE jade_battles SET ready_ms=0 WHERE uid=?", uid); err != nil {
			t.Fatal(err)
		}
	}
	ready()
	won := race("jade/finish", []object{finish, finish, finish, finish})
	ledger := won["profile"].(map[string]any)
	bag, loot := ledger["bag"].([]any), won["loot"].([]any)
	if won["win"] != true || won["dust"] != 3.0 || ledger["dust"] != 3.0 || ledger["next"] != 5.0 ||
		len(bag) != 4 || len(loot) != 1 || !reflect.DeepEqual(bag[3], loot[0]) || ledger["best"].(map[string]any)["0"] != 1.0 ||
		cached(profileKey) == stale {
		t.Fatal("settlement must grant the rolled jade and dust exactly once", won)
	}
	for _, in := range []object{a, b} {
		if !reflect.DeepEqual(post("jade/start", token, in, 200)["battle"], battle) || profile()["battle"] != nil {
			t.Fatal("settled start replay opened another battle")
		}
	}
	if err := hub.cache.Set(ctx, profileKey, stale, time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(profile()["profile"], ledger) || cached(profileKey) == stale {
		t.Fatal("stale but valid cache rolled back settlement")
	}
	hardStart := start(team, 0, 2)
	hardStart["cells"] = []int{8, 5, 7, 6}
	hard := post("jade/start", token, hardStart, 200)["battle"].(map[string]any)
	hero := hard["units"].([]any)[0].(map[string]any)
	first := hard["events"].([]any)[0].(map[string]any)
	if !reflect.DeepEqual(hard["cells"], []any{8.0, 5.0, 7.0, 6.0}) || hero["cell"] != 8.0 || first["round"] != 1.0 || first["at"] != 0.0 {
		t.Fatal("server ignored the requested formation", hero)
	}
	if !reflect.DeepEqual(profile()["battle"], hard) {
		t.Fatal("custom formation was not restored")
	}
	if hard["win"] != false || hard["id"] == id || hard["reason"] != "limit" || hard["durationMs"].(float64) <= 0 {
		t.Fatal("expected a new loss at the round limit")
	}
	ready()
	lost := post("jade/finish", token, object{"battleId": hard["id"], "win": true, "dust": 999, "loot": bag}, 200)
	if lost["win"] != false || lost["dust"] != 0.0 || !reflect.DeepEqual(lost["loot"], []any{}) || !reflect.DeepEqual(lost["profile"], ledger) {
		t.Fatal("loss should not alter ledger", lost)
	}
	upgrade := object{"requestId": randomHex(16), "id": 10001, "uid": 1, "op": "upgrade"}
	updated := race("jade/action", []object{upgrade, upgrade, upgrade})["profile"].(map[string]any)
	retry := post("jade/finish", token, finish, 200)
	if updated["dust"] != 2.0 || !reflect.DeepEqual(retry["profile"], updated) || !reflect.DeepEqual(retry["loot"], loot) {
		t.Fatal("late settlement retry must return original loot and current ledger")
	}
	peer := post("jade/profile", other, object{}, 200)["profile"].(map[string]any)
	if peer["dust"] != 0.0 || peer["next"] != 4.0 || peer["bag"].([]any)[0].(map[string]any)["owner"] != 10001.0 {
		t.Fatal("accounts share jade state", peer)
	}
}
