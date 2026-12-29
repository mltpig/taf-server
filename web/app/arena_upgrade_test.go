package app

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"taf-server/internal/arena"
	"taf-server/internal/pvp"
)

// The v1 scripts were private and were selected when the account entered.
// Construct their exact JSON schema without shipping obsolete gameplay data.
func legacyDrill(t *testing.T) *arena.Drill {
	t.Helper()
	const raw = `{"Version":1,"History":[],"Scripts":[
		{"Stage":1,"Side":0,"Priority":1,"Attacker":0,"Actions":2,"Allowed":[0,1],"HintSkill":1,"HintTarget":-10010,"Visible":true,"Retry":true,"Enemy":{"skill":0,"target":0}},
		{"Stage":2,"Side":1,"Priority":0,"Attacker":0,"Actions":2,"Allowed":[0,2],"HintSkill":2,"HintTarget":-10010,"Visible":true,"Retry":true,"Enemy":{"skill":1,"target":-10010}},
		{"Stage":3,"Side":0,"Priority":1,"Attacker":0,"Actions":2,"Allowed":[0,1,2,3,4],"Visible":false,"Retry":true,"Enemy":{"skill":2,"target":-10006}}]}`
	var d arena.Drill
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		t.Fatal(err)
	}
	r, err := pvp.Load()
	if err != nil {
		t.Fatal(err)
	}
	d.Rules, d.Mirror = r, r.Default
	d.History = []arena.Summary{{
		Stage: 1, Side: 0, Attacker: 0, Orders: [2]pvp.Order{{Skill: 1, Target: -10010}, {}},
		Hits: []arena.Action{{Hero: 10007, Target: -10010}, {Hero: 10001, Target: -10010}},
	}}
	d.Battle, err = r.Start([2]pvp.Formation{d.Mirror, d.Mirror}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if d.Order(pvp.Order{Skill: 2, Target: -10010}) != nil {
		t.Fatal("could not create a completed second lesson")
	}
	return &d
}

func TestPVPArenaUpgrade(t *testing.T) {
	db := testDatabase(t)
	post := testPostClient(t, db, nil)
	user := post("login", "", object{}, 200)
	token, uid := user["token"].(string), user["uid"].(string)
	id := randomHex(16)
	legacy := legacyDrill(t)
	set := func(d *arena.Drill) {
		t.Helper()
		raw, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.ExecContext(t.Context(), "REPLACE INTO arena_drills(uid,id,rev,snapshot) VALUES(?,?,4,COMPRESS(?))", uid, id, raw); err != nil {
			t.Fatal(err)
		}
	}
	start := func() object { return object{"requestId": randomHex(16)} }
	read := func() object { return post("roster/profile", token, object{}, 200) }
	before := read()["profile"]
	set(&arena.Drill{Version: 1})
	post("pvp/drill", token, start(), 422)
	set(legacy)
	old := object{"id": id, "rev": 4, "requestId": randomHex(16)}
	post("pvp/drillNext", token, old, 409)
	open := start()
	current := readDrill(t, post("pvp/drill", token, open, 200))
	if current.ID != id || current.Rev != 5 || current.Stage != 2 || !current.Done ||
		!current.Result.Blocked || len(current.History) != 1 {
		t.Fatal("upgrade lost the two settled lessons")
	}
	post("pvp/drillNext", token, old, 409)
	// A v1 receipt has the older canonical pvpInput representation.
	// Replaying it after migration must only project the current revision.
	req := randomHex(16)
	body := fmt.Sprintf(`{"requestId":"%s","team":null,"cells":null,"code":"","id":"%s","rev":3,"phase":"","round":0,"skill":2,"target":-10010}`, req, id)
	if _, err := db.ExecContext(t.Context(), "INSERT INTO pvp_requests(uid,request_id,input_hash) VALUES(?,?,?)",
		uid, req, digest("drillOrder:"+body)); err != nil {
		t.Fatal(err)
	}
	order := object{"requestId": req, "id": id, "rev": 3, "skill": 2, "target": -10010}
	if !reflect.DeepEqual(readDrill(t, post("pvp/drillOrder", token, order, 200)), current) {
		t.Fatal("old receipt replayed a settled lesson")
	}
	post = testPostClient(t, db, nil)
	for _, input := range []object{open, start()} {
		if !reflect.DeepEqual(readDrill(t, post("pvp/drill", token, input, 200)), current) {
			t.Fatal("migration repeated after reconnect")
		}
	}
	retry := readDrill(t, post("pvp/drillRetry", token, current.command(), 200))
	cmd := retry.order(4, -10034)
	result := readDrill(t, post("pvp/drillOrder", token, cmd, 200))
	if result.Previous == nil || !reflect.DeepEqual(*result.Previous, *current.Result) ||
		!reflect.DeepEqual(result, readDrill(t, post("pvp/drillOrder", token, cmd, 200))) ||
		!reflect.DeepEqual(before, read()["profile"]) {
		t.Fatal("upgrade or lesson replay counted as a new weekly action")
	}
	blind := readDrill(t, post("pvp/drillNext", token, result.command(), 200))
	if blind.Stage != 3 || blind.Enemy != nil || blind.Hint != nil {
		t.Fatal("upgraded lesson exposed the new opponent")
	}
	post("pvp/drillOrder", token, blind.order(0, 0), 200)
	if p := rosterFromReply(t, read()); p.Tickets != 53 || p.TrainingShards != 2 {
		t.Fatal("unplayed lesson should grant normal weekly progress")
	}
}
