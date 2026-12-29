package app

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"taf-server/internal/arena"
	gear "taf-server/internal/jade"
	"taf-server/internal/pvp"
)

func TestPVPArenaAuth(t *testing.T) {
	post := testPostClient(t, nil, nil)
	for _, op := range []string{"match", "cancel", "record", "again", "adjust"} {
		post("pvp/"+op, "", object{}, 401)
	}
}

func queueTicket(t *testing.T, data object) string {
	t.Helper()
	q, _ := data["queue"].(map[string]any)
	id, _ := q["id"].(string)
	suggest, _ := q["suggestAt"].(float64)
	deadline, _ := q["deadline"].(float64)
	if id == "" || data["room"] != nil || suggest <= 0 || suggest >= deadline || deadline <= data["time"].(float64) {
		t.Fatal("invalid queue or simultaneous room")
	}
	return id
}

func TestPVPArenaQueue(t *testing.T) {
	db := testDatabase(t)
	post := duelTestClient(t, db)
	u := post("login", "", object{}, 200)
	user := u["token"].(string)
	other := post("login", "", object{}, 200)["token"].(string)
	requestID := func() object { return object{"requestId": randomHex(16)} }
	cancel := func(id string) object { return object{"requestId": randomHex(16), "id": id} }
	post("pvp/match", user, object{}, 400)
	post("pvp/match", user, object{"requestId": randomHex(16), "uid": u["uid"]}, 400)
	invite := roomFrom(t, post("pvp/create", other, requestID(), 200))
	post("pvp/match", other, requestID(), 409)
	entry := requestID()
	first := post("pvp/match", user, entry, 200)
	id := queueTicket(t, first)
	post("pvp/match", user, requestID(), 409)
	post("pvp/cancel", user, object{"requestId": entry["requestId"], "id": id}, 409)
	post("pvp/create", user, requestID(), 409)
	post("pvp/join", user, object{"requestId": randomHex(16), "code": invite.Code}, 409)
	save := first["formation"].(map[string]any)
	save["requestId"] = randomHex(16)
	post("pvp/save", user, save, 409)
	post = testPostClient(t, db, nil)
	user = post("login", "", object{"guestKey": u["guestKey"]}, 200)["token"].(string)
	if queueTicket(t, post("pvp/match", user, entry, 200)) != id || queueTicket(t, post("pvp/profile", user, object{}, 200)) != id {
		t.Fatal("retry or restart replaced the ticket")
	}
	exit := cancel(id)
	if post("pvp/cancel", user, exit, 200)["queue"] != nil || post("pvp/match", user, entry, 200)["queue"] != nil {
		t.Fatal("old match receipt requeued after cancellation")
	}
	second := queueTicket(t, post("pvp/match", user, requestID(), 200))
	post("pvp/cancel", user, cancel(id), 409)
	if second == id || queueTicket(t, post("pvp/cancel", user, exit, 200)) != second {
		t.Fatal("stale cancellation removed a newer ticket")
	}
	if _, err := db.ExecContext(t.Context(), "UPDATE arena_queue SET deadline_ms=1 WHERE uid=?", u["uid"]); err != nil {
		t.Fatal(err)
	}
	if expired := post("pvp/profile", user, object{}, 200); expired["queue"] != nil || expired["room"] != nil || expired["queueExpired"] != true {
		t.Fatal("expiry must release the player without substituting an opponent")
	}
	joined := roomFrom(t, post("pvp/join", user, object{"requestId": randomHex(16), "code": invite.Code}, 200))
	if joined.ID != invite.ID || joined.Phase != "playing" {
		t.Fatal("legacy code did not join after expiry")
	}
	post("pvp/match", user, requestID(), 409)
	post("pvp/leave", user, pvpLeave(invite.ID, "playing"), 200)
	for _, token := range []string{user, other} {
		if p := post("pvp/leave", token, pvpLeave(invite.ID, "done"), 200); p["recordId"] != nil {
			t.Fatal("resign with no revealed rounds created an empty record")
		}
	}
}

func TestPVPArenaQueueSelection(t *testing.T) {
	db := testDatabase(t)
	post := duelTestClient(t, db)
	game, err := gear.LoadGame()
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := arena.Load(game.Five)
	if err != nil {
		t.Fatal(err)
	}
	players := [4]object{}
	for i := range players {
		players[i] = post("login", "", object{}, 200)
	}
	join := func(i int) object {
		return post("pvp/match", players[i]["token"].(string), object{"requestId": randomHex(16)}, 200)
	}
	profile := func(i int) object { return post("pvp/profile", players[i]["token"].(string), object{}, 200) }
	change := func(i int, set string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), "UPDATE arena_queue SET "+set+" WHERE uid=?", append(args, players[i]["uid"])...); err != nil {
			t.Fatal(err)
		}
	}
	// Simulate absence, then bring the older candidate back alongside
	// another closer to the new arrival's experience.
	queueTicket(t, join(0))
	change(0, "last_ms=1,games=1")
	queueTicket(t, join(1))
	change(0, "last_ms=?", time.Now().UnixMilli())
	if roomFrom(t, join(2)).ID != roomFrom(t, profile(1)).ID {
		t.Fatal("nearest player was skipped")
	}
	// Only one side has waited for expansion. The newer player's range
	// must be respected before the next poll opens both ranges.
	delta := cfg.Match.ExpandSeconds * 1000
	change(0, "games=?,started_ms=started_ms-?", cfg.Match.InitialGap+1, delta)
	queueTicket(t, join(3))
	queueTicket(t, profile(0))
	change(3, "started_ms=started_ms-?", delta)
	if roomFrom(t, profile(3)).ID != roomFrom(t, profile(0)).ID {
		t.Fatal("search did not expand on poll")
	}
}

func TestPVPArenaMatchReplay(t *testing.T) {
	db := testDatabase(t)
	post := duelTestClient(t, db)
	accounts := [2]object{post("login", "", object{}, 200), post("login", "", object{}, 200)}
	tokens := [2]string{accounts[0]["token"].(string), accounts[1]["token"].(string)}
	other := post("login", "", object{}, 200)["token"].(string)
	profile := func(i int) object { return post("pvp/profile", tokens[i], object{}, 200) }
	tb, err := gear.LoadGame()
	if err != nil {
		t.Fatal(err)
	}
	rules := tb.Five

	// Give only one account an attack bonus. Build a parallel reference
	// timeline from its actual inventory and freeze it at match formation.
	for i := 1; i <= 3; i++ {
		post("jade/action", tokens[0], object{"requestId": randomHex(16), "op": "equip", "id": 10001, "uid": i}, 200)
	}
	jade := func(i int) object { return post("jade/profile", tokens[i], object{}, 200) }
	equipped, bare := jade(0), jade(1)
	bonus := equipped["bonuses"].(map[string]any)["10001"].(map[string]any)
	if bonus["stats"].(map[string]any)["attack"].(float64) <= 0 || bare["bonuses"].(map[string]any)["10001"] != nil {
		t.Fatal("missing asymmetric jade bonus")
	}
	entry := object{"requestId": randomHex(16)}
	id := queueTicket(t, post("pvp/match", tokens[0], entry, 200))
	post("pvp/cancel", other, object{"requestId": randomHex(16), "id": id}, 409)
	found := post("pvp/match", tokens[1], object{"requestId": randomHex(16)}, 200)
	b := roomFrom(t, found)
	retry := post("pvp/match", tokens[0], entry, 200)
	a := roomFrom(t, retry)
	if a.ID != b.ID || a.Side == b.Side || a.Phase != "playing" || retry["queue"] != nil || found["queue"] != nil || !reflect.DeepEqual(a.Battle, b.Battle) {
		t.Fatal("match did not atomically occupy one room")
	}
	post("pvp/match", tokens[1], object{"requestId": randomHex(16)}, 409)
	post("pvp/join", other, object{"requestId": randomHex(16), "code": a.Code}, 404)
	post("pvp/cancel", tokens[0], object{"requestId": randomHex(16), "id": id}, 409)
	want, err := rules.Start([2]pvp.Formation{rules.Default, rules.Default}, a.Battle.Priority)
	if err != nil || want.RoundLimit != 20 || !reflect.DeepEqual(a.Battle, &want) {
		t.Fatal("jade must not change opening HP", err)
	}
	var ledger gear.Ledger
	raw, err := json.Marshal(equipped["profile"])
	if err != nil || json.Unmarshal(raw, &ledger) != nil {
		t.Fatal("unreadable jade ledger")
	}
	kit := tb.FreezeDuel(rules.Default.Team, tb.Bonuses(&ledger), a.Side == 1)
	for id, h := range tb.FreezeDuel(rules.Default.Team, nil, b.Side == 1) {
		kit[id] = h
	}
	growth := pvp.DuelGrowth{}
	for _, u := range want.Units {
		growth[u.ID] = 0
	}
	for want.Reason == "pending" {
		round := want.Round
		if round > 20 {
			t.Fatal("round cap")
		}
		var orders [2]pvp.Order
		if round == 1 {
			target := -10001
			if a.Side == 1 {
				target = -target
			}
			orders[a.Side] = pvp.Order{Skill: 1, Target: target}
			orders[b.Side] = pvp.Order{Skill: 2, Target: target}
		}
		mine, theirs := orders[a.Side], orders[b.Side]
		input := pvpOrder(a.ID, round, mine.Skill, mine.Target)
		post("pvp/order", tokens[0], input, 200)
		if round == 1 {
			post = testPostClient(t, db, nil)
			tokens[1] = post("login", "", object{"guestKey": accounts[1]["guestKey"]}, 200)["token"].(string)
			owner := roomFrom(t, profile(0))
			secret := profile(1)
			opponent := roomFrom(t, secret)
			raw, _ := json.Marshal(secret)
			if owner.Mine == nil || *owner.Mine != mine || !opponent.Locked[a.Side] || opponent.Mine != nil ||
				!reflect.DeepEqual(opponent.Battle, &want) || bytes.Contains(raw, []byte(`"target"`)) {
				t.Fatal("reconnect lost or exposed a sealed order")
			}
		}
		got := roomFrom(t, post("pvp/order", tokens[1], pvpOrder(a.ID, round, theirs.Skill, theirs.Target), 200))
		if err := rules.ResolveDuel(&want, orders, [2]bool{}, [32]byte{}, growth, kit.Move); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Battle, &want) || !reflect.DeepEqual(roomFrom(t, post("pvp/order", tokens[0], input, 200)).Battle, &want) {
			t.Fatalf("round %d diverged from frozen personal rules or retry changed replay", round)
		}
	}

	for _, token := range tokens {
		post("pvp/leave", token, pvpLeave(a.ID, "done"), 200)
	}
	post = testPostClient(t, db, nil)
	for i, token := range tokens {
		if p := profile(i); p["recordId"] != a.ID || p["room"] != nil {
			t.Fatal("missing first completed record after acknowledgement")
		}
		sheet := post("pvp/record", token, object{}, 200)
		if sheet["archive"] != true {
			t.Fatal("missing archive marker")
		}
		record := roomFrom(t, sheet)
		if record.ID != a.ID || record.Phase != "done" || record.Side != []int{a.Side, b.Side}[i] || record.Mine != nil ||
			!reflect.DeepEqual(record.Battle, &want) || profile(i)["room"] != nil {
			t.Fatal("record changed result, took a seat or returned another player's perspective")
		}
	}
	post("pvp/record", other, object{}, 404)
	// Two later losses with revealed orders should offer optional practice
	// without replacing either player's first complete game.
	for range 2 {
		queueTicket(t, post("pvp/match", tokens[0], object{"requestId": randomHex(16)}, 200))
		next := roomFrom(t, post("pvp/match", tokens[1], object{"requestId": randomHex(16)}, 200))
		// The focus of the losing seat was warded in the revealed round.
		target := 10010
		if next.Side == 1 {
			target = -target
		}
		post("pvp/order", tokens[0], pvpOrder(next.ID, 1, 1, target), 200)
		post("pvp/order", tokens[1], pvpOrder(next.ID, 1, 2, target), 200)
		post("pvp/leave", tokens[0], pvpLeave(next.ID, "playing"), 200)
		for _, token := range tokens {
			post("pvp/leave", token, pvpLeave(next.ID, "done"), 200)
		}
	}
	if profile(0)["suggestPractice"] != true || profile(0)["suggestion"] != "blockedFocus" || profile(1)["suggestPractice"] == true || profile(0)["recordId"] != a.ID || profile(1)["recordId"] != a.ID {
		t.Fatal("losing streak or first complete record lost")
	}
	if !reflect.DeepEqual(jade(0)["profile"], equipped["profile"]) || !reflect.DeepEqual(jade(1)["profile"], bare["profile"]) {
		t.Fatal("PvP or playback mutated a jade account")
	}
}

// Race independent HTTP requests. A loser of the cancellation race must
// observe the new room, never turn a stale cancel into a resignation.
func TestPVPArenaMatchRace(t *testing.T) {
	db := testDatabase(t)
	post := duelTestClient(t, db)
	server, err := NewServer(db, Config{Addr: "127.0.0.1:19105"})
	if err != nil {
		t.Fatal(err)
	}
	type call struct {
		token, path string
		input       object
	}
	race := func(calls ...call) []int {
		t.Helper()
		ready := make(chan struct{})
		done := make(chan int, len(calls))
		codes := make([]int, len(calls))
		for i, c := range calls {
			body, _ := json.Marshal(c.input)
			req := httptest.NewRequest("POST", "/api/v1/pvp/"+c.path, bytes.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+c.token)
			go func() {
				<-ready
				res, err := server.Proxy().App().Test(req)
				if err != nil {
					t.Error("concurrent request:", err)
				} else {
					codes[i] = res.StatusCode
					res.Body.Close()
				}
				done <- i
			}()
		}
		close(ready)
		for range calls {
			<-done
		}
		return codes
	}
	match := func(token string) call { return call{token, "match", object{"requestId": randomHex(16)}} }
	profile := func(token string) object { return post("pvp/profile", token, object{}, 200) }
	player := func() string { return post("login", "", object{}, 200)["token"].(string) }

	for range 5 {
		a, b := player(), player()
		entry := match(a)
		id := queueTicket(t, post("pvp/match", a, entry.input, 200))
		codes := race(call{a, "cancel", object{"requestId": randomHex(16), "id": id}}, match(b))
		if codes[1] != 200 {
			t.Fatal("match failed", codes)
		}
		left, right := profile(a), profile(b)
		switch codes[0] {
		case 200:
			if left["queue"] != nil || left["room"] != nil {
				t.Fatal("cancel won but player still matched")
			}
			post("pvp/cancel", b, object{"requestId": randomHex(16), "id": queueTicket(t, right)}, 200)
		case 409:
			x, y := roomFrom(t, left), roomFrom(t, right)
			if x.ID != y.ID || x.Side == y.Side || x.Phase != "playing" || x.Battle.Reason != "pending" {
				t.Fatal("stale cancellation changed a match")
			}
		default:
			t.Fatal("cancel or match deadlocked", codes)
		}
	}

	// Concurrent retries on both seats must leave one physical room for
	// each pair, including when all enqueues happen before any poll.
	var players []object
	var calls []call
	for range 6 {
		p := post("login", "", object{}, 200)
		players = append(players, p)
		c := match(p["token"].(string))
		calls = append(calls, c, c)
	}
	for _, code := range race(calls...) {
		if code != 200 {
			t.Fatal("concurrent duplicate was not idempotent", code)
		}
	}
	for _, p := range players {
		profile(p["token"].(string))
	}
	rooms := map[string]int{}
	for _, p := range players {
		data := profile(p["token"].(string))
		r := roomFrom(t, data)
		if data["queue"] != nil || r.Phase != "playing" {
			t.Fatal("matched player still in queue")
		}
		rooms[r.ID] |= 1 << r.Side
		var count int
		if err := db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM pvp_rooms WHERE LOCATE(?,UNCOMPRESS(snapshot))>0", p["uid"]).Scan(&count); err != nil || count != 1 {
			t.Fatal("expected exactly one persistent room per player", count, err)
		}
	}
	if len(rooms) != 3 {
		t.Fatal("incorrect number of matches")
	}
	for _, mask := range rooms {
		if mask != 3 {
			t.Fatal("unpaired seats")
		}
	}
}
