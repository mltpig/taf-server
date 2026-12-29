package app

import (
	"encoding/json"
	"reflect"
	"sync"
	"testing"
	"time"

	"taf-server/internal/roster"
)

func TestRosterAuthAndCommandShape(t *testing.T) {
	post := testPostClient(t, nil, nil)
	post("roster/profile", "", object{}, 401)
	post("roster/action", "", object{}, 401)
	for _, body := range []object{
		{"op": "signin", "uid": "other"}, {"op": "signin", "tickets": 10}, {"op": "signin", "stars": 6},
		{"op": "signin", "rev": 0}, {"op": "signin", "requestId": "short"}, {"op": "train", "id": 10001},
		{"op": "train", "id": 10001, "count": nil}, {"op": "train", "id": 10001, "count": 2},
		{"op": "choose", "id": 99999}, {"op": "draw", "count": 0}, {"op": "draw", "count": 11},
		{"op": "draw", "count": 10, "id": 10001}, {"op": "exchange", "from": 10001, "id": 10001, "count": 1},
	} {
		if _, ok := body["rev"]; !ok {
			body["rev"] = 1
		}
		if _, ok := body["requestId"]; !ok {
			body["requestId"] = randomHex(16)
		}
		raw, _ := json.Marshal(body)
		if _, err := parseRosterInput(raw); err != invalid {
			t.Fatal("malformed action", string(raw), err)
		}
	}
}

func rosterFromReply(t *testing.T, data object) roster.Profile {
	t.Helper()
	var p roster.Profile
	raw, err := json.Marshal(data["profile"])
	if err != nil || json.Unmarshal(raw, &p) != nil || p.Rev < 1 || data["rules"] == nil || data["weekRule"] == nil || data["weekTasks"] == nil {
		t.Fatal("invalid roster response", err)
	}
	return p
}

func TestRosterOwnershipIndependentOfModeSaves(t *testing.T) {
	db := testDatabase(t)
	post := testPostClient(t, db, nil)
	for _, entry := range []string{"story/profile", "jade/profile", "pvp/profile", "roster/profile"} {
		u := post("login", "", object{}, 200)
		token := u["token"].(string)
		data := post(entry, token, object{}, 200)
		var lineup any
		switch entry {
		case "story/profile", "pvp/profile":
			lineup = data["formation"]
		case "jade/profile":
			lineup = data["profile"].(map[string]any)["loadout"]
		}
		if lineup != nil {
			var f struct{ Team, Cells []int }
			raw, err := json.Marshal(lineup)
			if err != nil || json.Unmarshal(raw, &f) != nil || !reflect.DeepEqual(f.Team, roster.Config().Starters) ||
				!reflect.DeepEqual(f.Cells, []int{2, 3, 6, 8, 5}) {
				t.Fatal("wrong initial lineup", entry, lineup)
			}
		}
		post("roster/profile", token, object{"legacy": true}, 400)
		p := rosterFromReply(t, post("roster/profile", token, object{}, 200))
		if p.Count() != 5 || p.Signin != 0 || p.First || p.Tickets != 50 || p.Draws != 0 {
			t.Fatalf("wrong entitlement on first entry %s: %+v", entry, p)
		}
	}
	for _, name := range []string{"story", "jade", "pvp"} {
		u := post("login", "", object{}, 200)
		token := u["token"].(string)
		var err error
		switch name {
		case "story":
			raw := []byte(`{"Rev":8,"Best":[7,6]}`)
			_, err = db.ExecContext(t.Context(), "INSERT INTO story_profiles(uid,snapshot,snapshot_hash) VALUES(?,COMPRESS(?),?)", u["uid"], raw, digest(string(raw)))
		case "jade":
			_, err = db.ExecContext(t.Context(), "INSERT INTO jade_profiles(uid,snapshot,snapshot_hash) VALUES(?,?,?)", u["uid"], "{}", digest("{}"))
		case "pvp":
			_, err = db.ExecContext(t.Context(), "INSERT INTO pvp_profiles(uid,formation) VALUES(?,?)", u["uid"], "{}")
		}
		if err != nil {
			t.Fatal(err)
		}
		p := rosterFromReply(t, post("roster/profile", token, object{}, 200))
		if p.Count() != 5 || p.Signin != 0 || p.First != (name == "story") || p.Tickets != 50+map[string]int{"story": 10}[name] {
			t.Fatalf("wrong initial ownership or tickets for %s: %+v", name, p)
		}
		if again := rosterFromReply(t, post("roster/profile", token, object{}, 200)); !reflect.DeepEqual(again, p) {
			t.Fatal("unrelated save changed roster on re-read")
		}
		signed := rosterFromReply(t, post("roster/action", token, object{"op": "signin", "requestId": randomHex(16), "rev": p.Rev}, 200))
		if signed.Count() != 6 || p.Owns(signed.Signin) || signed.Tickets != p.Tickets {
			t.Fatal("fresh sign-in after unrelated save")
		}
	}
}

func TestRosterReceiptAndRace(t *testing.T) {
	db := testDatabase(t)
	post := testPostClient(t, db, nil)
	u := post("login", "", object{}, 200)
	token, uid := u["token"].(string), u["uid"].(string)
	other := post("login", "", object{}, 200)["token"].(string)
	read := func() roster.Profile { return rosterFromReply(t, post("roster/profile", token, object{}, 200)) }
	initial := read()
	if initial.Tickets != 50 || initial.Draws != 0 {
		t.Fatal("wrong starter balance", initial)
	}
	post("roster/action", token, object{"op": "draw", "count": 10, "rev": initial.Rev + 1, "requestId": randomHex(16)}, 409)
	raw := []byte(`{"Rev":7,"Best":[7,6]}`)
	if _, err := db.ExecContext(t.Context(), "INSERT INTO story_profiles(uid,snapshot,snapshot_hash) VALUES(?,COMPRESS(?),?)", uid, raw, digest(string(raw))); err != nil {
		t.Fatal(err)
	}
	earned := read()
	if earned.Tickets != 60 || earned.Count() != 5 || read().Rev != earned.Rev {
		t.Fatal("wrong first reward", earned)
	}
	id := randomHex(16)
	cmd := object{"op": "draw", "count": 10, "requestId": id, "rev": earned.Rev}
	body, _ := json.Marshal(cmd)
	a := api{db: db}
	// Same UID and request ID arriving simultaneously must commit one set
	// of random rolls. Both readers observe the exact same outcome.
	var wg sync.WaitGroup
	var replies [2]object
	var errs [2]error
	for i := range replies {
		wg.Go(func() {
			replies[i], errs[i] = a.rosterAction(request{Context: t.Context(), uid: uid, body: body, now: time.Now()})
		})
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil || !reflect.DeepEqual(replies[0], replies[1]) {
		t.Fatal("duplicate draw race", errs)
	}
	drawn := read()
	if drawn.Rev != earned.Rev+1 || drawn.Choices != 1 || drawn.Wishes != 1 || drawn.Tickets != 50 || drawn.Draws != 10 {
		t.Fatal(drawn)
	}
	post("roster/action", token, object{"op": "signin", "requestId": id, "rev": drawn.Rev}, 409)
	post("roster/action", token, object{"op": "signin", "requestId": randomHex(16), "rev": earned.Rev}, 409)
	post("roster/action", token, object{"op": "choose", "id": 10001, "requestId": randomHex(16), "rev": drawn.Rev}, 409)
	sign := object{"op": "signin", "requestId": randomHex(16), "rev": drawn.Rev}
	signed := rosterFromReply(t, post("roster/action", token, sign, 200))
	if drawn.Owns(signed.Signin) || !signed.Owns(signed.Signin) || signed.Count() != drawn.Count()+1 {
		t.Fatal("signup did not add a new hero")
	}
	post("roster/action", token, object{"op": "signin", "requestId": randomHex(16), "rev": signed.Rev}, 409)
	// The same receipt namespace on another account is independent.
	second := rosterFromReply(t, post("roster/action", other, object{"op": "signin", "requestId": id, "rev": 1}, 200))
	if second.Count() != 6 || second.Draws != 0 || second.Tickets != 50 || second.First {
		t.Fatal("receipt or rewards crossed accounts")
	}
	post = testPostClient(t, db, nil)
	token = post("login", "", object{"guestKey": u["guestKey"]}, 200)["token"].(string)
	again := post("roster/action", token, cmd, 200)
	replayed, _ := json.Marshal(again["results"])
	var results []roster.Result
	if json.Unmarshal(replayed, &results) != nil || !reflect.DeepEqual(results, replies[0]["results"]) || !reflect.DeepEqual(signed, rosterFromReply(t, again)) {
		t.Fatal("reconnect changed rolls or rolled back current state")
	}
	var count int
	if err := db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM roster_requests WHERE uid=?", uid).Scan(&count); err != nil || count != 2 {
		t.Fatal("stale/failed commands wrote receipts", count, err)
	}
}

func TestRosterFirstEntryDirectDrill(t *testing.T) {
	db := testDatabase(t)
	post := testPostClient(t, db, nil)
	user := post("login", "", object{}, 200)
	token := user["token"].(string)
	// No prior story, roster or PvP profile call. A stale order cannot
	// create a drill, and a completed drill cannot grant permanent ownership.
	post("pvp/drillOrder", token, object{"requestId": randomHex(16), "id": randomHex(16), "rev": 1, "skill": 1, "target": -10010}, 409)
	d := readDrill(t, post("pvp/drill", token, object{"requestId": randomHex(16)}, 200))
	cmd := d.order(1, -10010)
	post("pvp/drillOrder", token, cmd, 200)
	post("pvp/drillOrder", token, cmd, 200)
	p := rosterFromReply(t, post("roster/profile", token, object{}, 200))
	if p.Count() != 5 || p.Signin != 0 || p.Tickets != 53 || p.First {
		t.Fatal("drill gave the wrong roster or repeated weekly award", p)
	}
}
