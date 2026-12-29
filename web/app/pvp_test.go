package app

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"taf-server/internal/jade"
	"taf-server/internal/pvp"
	"taf-server/internal/roster"
	"taf-server/internal/turn"
)

func TestPVPAuth(t *testing.T) {
	post := testPostClient(t, nil, nil)
	for _, action := range []string{"profile", "save", "create", "join", "order", "leave"} {
		post("pvp/"+action, "", object{}, 401)
	}
}

func TestPVPRollSeedRecovery(t *testing.T) {
	rules, err := pvp.Load()
	if err != nil {
		t.Fatal(err)
	}
	// A pre-spirit waiting room keeps its legacy combat rolls even when
	// the joining guest has since selected a spirit on a newer client.
	guest := rules.Default
	guest.Spirit = 3
	usePreSpiritRules(rules)
	m := pvpRoom{Rules: rules, Deadline: 1000, HostCells: rules.Default.Cells}
	m.Seats[0] = turn.Seat{UID: "player-left", Heroes: rules.Default.Team}
	if err := m.join("player-right", guest, 10); err != nil {
		t.Fatal(err)
	}
	if len(m.Battle.Spirits) != 0 {
		t.Fatal("new spirit rules leaked into a legacy match")
	}
	if m.RollSeed == [32]byte{} {
		t.Fatal("private match seed missing")
	}
	// All ten actors will cast an ultimate. Keep everyone alive for this
	// clock fixture, including through a critical hit.
	for i := range m.Battle.Units {
		u := &m.Battle.Units[i]
		u.Rage, u.MaxHP, u.HP = rules.RageMax, 100000, 100000
	}
	if err := m.order("player-left", 1, pvp.Order{}, 20); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	// Deadline lives in its own SQL column outside the compressed snapshot.
	restored := pvpRoom{Deadline: m.Deadline}
	if err := json.Unmarshal(raw, &restored); err != nil || restored.RollSeed != m.RollSeed {
		t.Fatal("room restart lost seed", err)
	}
	if err := m.order("player-right", 1, pvp.Order{}, 30); err != nil {
		t.Fatal(err)
	}
	if err := restored.order("player-right", 1, pvp.Order{}, 30); err != nil || !reflect.DeepEqual(m.Battle, restored.Battle) {
		t.Fatal("restart changed a combat roll", err)
	}
	log := m.Battle.Rounds[0]
	if log.DurationMs != 10*rules.UltimateMs || log.PlaybackMs != log.DurationMs+10*rules.UltimateHoldMs ||
		m.Deadline != 30+int64(rules.DecisionMs+log.PlaybackMs) {
		t.Fatalf("wrong ultimate time allowance %d / %d, deadline %d", log.DurationMs, log.PlaybackMs, m.Deadline)
	}
}

func TestPVPSealedOrdersAndClock(t *testing.T) {
	rules, err := pvp.Load()
	if err != nil {
		t.Fatal(err)
	}
	newMatch := func() *pvpRoom {
		m := &pvpRoom{Rules: rules, Deadline: 1000, HostCells: rules.Default.Cells, HostSpirit: rules.Default.Spirit}
		m.Seats[0] = turn.Seat{UID: "left", Heroes: rules.Default.Team}
		if m.join("left", rules.Default, 1) == nil || m.join("right", rules.Default, 1000) == nil {
			t.Fatal("self-join or expired invitation")
		}
		if err := m.join("right", rules.Default, 10); err != nil {
			t.Fatal(err)
		}
		if m.RollSeed != [32]byte{} {
			t.Fatal("new rooms should not roll a legacy seed")
		}
		return m
	}
	m := newMatch()
	pass := pvp.Order{}
	if m.Deadline != 10+int64(rules.FirstMs) || m.order("other", 1, pass, 100) != duelNotFound ||
		m.order("right", 1, pass, m.Deadline) != duelStale {
		t.Fatal("seat or deadline validation")
	}
	if err := m.order("left", 1, pass, 100); err != nil {
		t.Fatal(err)
	}
	deadline := m.Deadline
	if changed, err := m.advance(deadline - 1); changed || err != nil {
		t.Fatal("early timeout", err)
	}
	if changed, err := m.advance(deadline); !changed || err != nil {
		t.Fatal("missed timeout", err)
	}
	if m.Misses != [2]int{0, 1} || m.Battle.Rounds[0].Auto != [2]bool{false, true} ||
		m.Deadline != deadline+int64(rules.DecisionMs+m.Battle.Rounds[0].PlaybackMs) {
		t.Fatal("timeout must reveal only the missing side as auto and budget the actual playback")
	}
	if err := m.order("right", 2, pass, deadline+10); err != nil {
		t.Fatal(err)
	}
	if _, err := m.advance(m.Deadline); err != nil || m.Misses != [2]int{1, 0} {
		t.Fatal("timely order did not reset consecutive misses", err)
	}
	if err := m.order("right", 3, pass, m.Deadline-1); err != nil {
		t.Fatal(err)
	}
	if _, err := m.advance(m.Deadline); err != nil || m.Battle.Reason != "timeout" || m.Battle.Winner != 1 || m.Deadline != 0 {
		t.Fatal("one-sided timeout", err)
	}
	m = newMatch()
	if _, err := m.advance(m.Deadline + 1_000_000); err != nil || m.phase() != "done" ||
		m.Battle.Reason != "timeout" || m.Battle.Winner != -1 || len(m.Battle.Rounds) != rules.TimeoutLimit-1 {
		t.Fatal("simultaneous absence should catch up and draw", err)
	}
}

type roomView struct {
	ID, Code, Phase string
	Side, Rev       int
	Names           []string
	Deadline        int64
	Locked          [2]bool
	Misses          [2]int
	Mine            *pvp.Order
	Battle          *pvp.Battle
}

func roomFrom(t *testing.T, data object) roomView {
	t.Helper()
	var room roomView
	raw, err := json.Marshal(data["room"])
	if err != nil || json.Unmarshal(raw, &room) != nil || len(room.ID) != 32 || !inviteCode.MatchString(room.Code) ||
		room.Rev < 1 || data["rules"] == nil || data["formation"] == nil {
		t.Fatal("malformed profile or room", err)
	}
	return room
}

func pvpOrder(id string, round, skill, target int) object {
	return object{"requestId": randomHex(16), "id": id, "round": round, "skill": skill, "target": target}
}

func pvpLeave(id, phase string) object {
	return object{"requestId": randomHex(16), "id": id, "phase": phase}
}

func TestPVPAPI(t *testing.T) {
	db := testDatabase(t)
	post := duelTestClient(t, db)
	u := post("login", "", object{}, 200)
	v := post("login", "", object{}, 200)
	left, right := u["token"].(string), v["token"].(string)
	other := post("login", "", object{}, 200)["token"].(string)
	profile := func(token string) object { return post("pvp/profile", token, object{}, 200) }
	fresh := profile(right)
	available := len(roster.Config().Pool)
	if fresh["room"] != nil || len(fresh["rules"].(map[string]any)["heroes"].([]any)) != available ||
		fresh["canDuel"] != true || len(fresh["owned"].([]any)) != available {
		t.Fatal("migrated account lost ownership or reference catalog")
	}
	team := []int{10001, 10002, 10007, 10010, 10006}
	save := object{"requestId": randomHex(16), "team": team, "cells": []any{nil, 5, 7, 8, 3}}
	post("pvp/save", left, save, 400)
	save["cells"] = []int{0, 5, 7, 8, 3}
	save["team"] = []int{10001, 10001, 10003, 10004, 10006}
	post("pvp/save", left, save, 400)
	save["team"] = team
	saved := post("pvp/save", left, save, 200)["formation"]
	if !reflect.DeepEqual(profile(left)["formation"], saved) || !reflect.DeepEqual(profile(right)["formation"], fresh["formation"]) ||
		reflect.DeepEqual(saved, fresh["formation"]) {
		t.Fatal("formation crossed account boundaries")
	}
	create := object{"requestId": randomHex(16)}
	post("pvp/create", left, object{"requestId": save["requestId"]}, 409)
	w := roomFrom(t, post("pvp/create", left, create, 200))
	if w.Phase != "waiting" || w.Side != 0 || w.Battle != nil ||
		!reflect.DeepEqual(w, roomFrom(t, post("pvp/create", left, create, 200))) {
		t.Fatal("duplicate room")
	}
	join := object{"requestId": randomHex(16), "code": w.Code}
	post("pvp/join", left, join, 409)
	post("pvp/create", left, object{"requestId": randomHex(16)}, 409)
	g := roomFrom(t, post("pvp/join", right, join, 200))
	post("pvp/leave", left, pvpLeave(w.ID, "waiting"), 409)
	post("pvp/join", other, join, 404)
	post("pvp/order", other, pvpOrder(w.ID, 1, 0, 0), 404)
	post("pvp/leave", other, pvpLeave(w.ID, "playing"), 404)
	save["requestId"] = randomHex(16)
	post("pvp/save", left, save, 409)
	if !reflect.DeepEqual(g, roomFrom(t, post("pvp/join", right, join, 200))) ||
		g.ID != w.ID || g.Phase != "playing" || g.Side != 1 || g.Names[0] == g.Names[1] ||
		g.Battle.Units[0].ID != 10001 || g.Battle.Units[0].Cell != 0 || g.Battle.Units[5].ID != -10001 {
		t.Fatal("seating or mirrored IDs")
	}
	poll := object{"id": w.ID, "rev": g.Rev}
	if post("pvp/profile", left, poll, 200)["unchanged"] != true ||
		post("pvp/profile", other, poll, 200)["room"] != nil {
		t.Fatal("conditional poll authorization")
	}
	badPass := pvpOrder(w.ID, 1, 0, 0)
	delete(badPass, "target")
	post("pvp/order", left, badPass, 400)
	badPass["target"] = nil
	post("pvp/order", left, badPass, 400)
	post("pvp/order", left, pvpOrder(w.ID, 1, 0, 10001), 400)
	forged := pvpOrder(w.ID, 1, 1, -10001)
	forged["side"] = 0
	post("pvp/order", right, forged, 400)
	forged = pvpOrder(w.ID, 1, 0, 0)
	forged["rollSeed"] = []int{1}
	post("pvp/order", right, forged, 400)
	focus := pvpOrder(w.ID, 1, 1, 10001)
	post("pvp/order", left, focus, 400)
	focus["target"] = -10001
	locked := roomFrom(t, post("pvp/order", left, focus, 200))
	if locked.Locked != [2]bool{true, false} || !reflect.DeepEqual(locked.Battle, g.Battle) ||
		!reflect.DeepEqual(locked, roomFrom(t, post("pvp/order", left, focus, 200))) {
		t.Fatal("first order changed public battle")
	}
	focus["target"] = -10002
	post("pvp/order", left, focus, 409)
	focus["target"] = -10001
	post("pvp/order", left, pvpOrder(w.ID, 1, 0, 0), 409)
	// Re-open the server and log back in with a new session while only one
	// player has locked. No uncommitted order or full UID may be disclosed.
	post = testPostClient(t, db, nil)
	restored := roomFrom(t, profile(left))
	if restored.Mine == nil || *restored.Mine != (pvp.Order{Skill: 1, Target: -10001}) {
		t.Fatal("sealed order missing on the owner's reconnect")
	}
	right = post("login", "", object{"guestKey": v["guestKey"]}, 200)["token"].(string)
	secret := post("pvp/profile", right, poll, 200)
	raw, _ := json.Marshal(secret)
	for _, hidden := range []string{u["uid"].(string), v["uid"].(string), `"target"`, `"mine"`, `"orders"`, `"Orders"`, `"Seats"`, `"RollSeed"`, `"rollSeed"`} {
		if bytes.Contains(raw, []byte(hidden)) {
			t.Fatal("leaked sealed orders or private snapshot")
		}
	}
	if !reflect.DeepEqual(roomFrom(t, secret).Battle, g.Battle) {
		t.Fatal("reconnect changed the opening board")
	}
	ward := pvpOrder(w.ID, 1, 2, -10001)
	next := roomFrom(t, post("pvp/order", right, ward, 200))
	if next.Battle.Round != 2 || next.Locked != [2]bool{} || next.Mine != nil || next.Battle.Rounds[0].Orders !=
		[2]pvp.Order{{Skill: 1, Target: -10001}, {Skill: 2, Target: -10001}} ||
		!reflect.DeepEqual(next.Battle, roomFrom(t, post("pvp/order", left, focus, 200)).Battle) {
		t.Fatal("sealed orders were not resolved once")
	}
	if r := next.Battle.Rounds[0]; r.Tactic == nil || r.Tactic.Blocked != [2]bool{true, false} || r.Tactic.After != next.Battle.Mana {
		t.Fatal("missing reveal or broken mana snapshot")
	}
	if late := roomFrom(t, post("pvp/order", right, pvpOrder(w.ID, 1, 0, 0), 200)); !reflect.DeepEqual(late, next) {
		t.Fatal("late request locked or advanced a different round")
	}
	post("pvp/order", left, pvpOrder(w.ID, 2, 1, -10001), 400) // cooldown
	for next.Phase == "playing" {
		round := next.Battle.Round
		if round > 20 {
			t.Fatal("round cap")
		}
		post("pvp/order", right, pvpOrder(w.ID, round, 0, 0), 200)
		a := roomFrom(t, post("pvp/order", left, pvpOrder(w.ID, round, 0, 0), 200))
		b := roomFrom(t, profile(right))
		if !reflect.DeepEqual(a.Battle, b.Battle) || len(a.Battle.Rounds) != round ||
			!reflect.DeepEqual(next.Battle.Rounds, a.Battle.Rounds[:round-1]) {
			t.Fatal("replay mismatch", round)
		}
		next = a
	}
	if next.Deadline != 0 || (next.Battle.Reason != "wipe" && next.Battle.Reason != "limit") {
		t.Fatal("unexpected terminal phase")
	}
	ack := pvpLeave(w.ID, "done")
	if post("pvp/leave", left, ack, 200)["room"] != nil ||
		post("pvp/create", left, create, 200)["room"] != nil ||
		!reflect.DeepEqual(roomFrom(t, profile(right)).Battle, next.Battle) {
		t.Fatal("acknowledgement must release only one seat and old create receipts cannot reopen")
	}
	later := roomFrom(t, post("pvp/create", left, object{"requestId": randomHex(16)}, 200))
	if later.ID == w.ID || roomFrom(t, post("pvp/leave", left, ack, 200)).ID != later.ID {
		t.Fatal("retry of old leave disturbed a new match")
	}
	if post("pvp/leave", left, pvpLeave(later.ID, "waiting"), 200)["room"] != nil {
		t.Fatal("cancel")
	}
}

func TestPVPExpiryAndResign(t *testing.T) {
	db := testDatabase(t)
	post := duelTestClient(t, db)
	left := post("login", "", object{}, 200)["token"].(string)
	right := post("login", "", object{}, 200)["token"].(string)
	expire := func(id string, deadline int64) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), "UPDATE pvp_rooms SET deadline_ms=? WHERE id=?", deadline, id); err != nil {
			t.Fatal(err)
		}
	}
	create := func() roomView {
		return roomFrom(t, post("pvp/create", left, object{"requestId": randomHex(16)}, 200))
	}
	w := create()
	expire(w.ID, 1)
	post("pvp/join", right, object{"requestId": randomHex(16), "code": w.Code}, 404)
	if post("pvp/profile", left, object{"id": w.ID, "rev": w.Rev}, 200)["room"] != nil {
		t.Fatal("stale waiting room")
	}
	for _, reason := range []string{"timeout", "resign"} {
		w = create()
		post("pvp/join", right, object{"requestId": randomHex(16), "code": w.Code}, 200)
		locked := roomFrom(t, post("pvp/order", left, pvpOrder(w.ID, 1, 0, 0), 200))
		if reason == "timeout" {
			expire(w.ID, time.Now().UnixMilli()-1)
			late := roomFrom(t, post("pvp/order", right, pvpOrder(w.ID, 1, 1, 10001), 200))
			poll := object{"id": w.ID, "rev": locked.Rev}
			resumed := roomFrom(t, post("pvp/profile", left, poll, 200))
			if resumed.Misses != [2]int{0, 1} || resumed.Battle.Round != 2 || !reflect.DeepEqual(late.Battle, resumed.Battle) ||
				resumed.Locked != [2]bool{} || resumed.Battle.Rounds[0].Auto != [2]bool{false, true} ||
				resumed.Battle.Rounds[0].Orders != [2]pvp.Order{} || resumed.Battle.Mana[0] <= resumed.Battle.Mana[1] {
				t.Fatal("late order changed a forced pass or received the voluntary rest bonus")
			}
			post("pvp/order", left, pvpOrder(w.ID, 2, 0, 0), 200)
			expire(w.ID, 1)
		} else {
			leave := pvpLeave(w.ID, "playing")
			once := roomFrom(t, post("pvp/leave", right, leave, 200))
			if !reflect.DeepEqual(once, roomFrom(t, post("pvp/leave", right, leave, 200))) {
				t.Fatal("resign receipt")
			}
		}
		a := roomFrom(t, post("pvp/profile", left, object{}, 200))
		b := roomFrom(t, post("pvp/profile", right, object{}, 200))
		if a.Phase != "done" || a.Deadline != 0 || a.Locked != [2]bool{} || a.Mine != nil || b.Mine != nil ||
			!reflect.DeepEqual(a.Battle, b.Battle) {
			t.Fatal("inconsistent result", reason)
		}
		if reason == "timeout" {
			if a.Battle.Reason != "wipe" && a.Battle.Reason != "limit" || len(a.Battle.Rounds) <= 2 {
				t.Fatal("absent players must reach a natural ending without forfeiting")
			}
		} else if a.Battle.Reason != reason || a.Battle.Winner != 0 || len(a.Battle.Rounds) != 0 {
			t.Fatal("resignation should discard both sealed orders")
		}
		for _, token := range []string{left, right} {
			post("pvp/leave", token, pvpLeave(w.ID, "playing"), 409)
			post("pvp/leave", token, pvpLeave(w.ID, "done"), 200)
		}
	}
}

func TestPVPConcurrentJoinAndLock(t *testing.T) {
	db := testDatabase(t)
	tb, err := jade.LoadGame()
	if err != nil {
		t.Fatal(err)
	}
	a := api{db: db, pvp: tb.Five, jade: tb}
	post := duelTestClient(t, db)
	host := post("login", "", object{}, 200)
	left := host["uid"].(string)
	token := host["token"].(string)
	w := roomFrom(t, post("pvp/create", token, object{"requestId": randomHex(16)}, 200))
	type result struct {
		uid string
		err error
	}
	ch := make(chan result, 12)
	invoke := func(uid, op string, in object) {
		raw, _ := json.Marshal(in)
		_, err := a.pvpRoute(op)(request{Context: t.Context(), uid: uid, now: time.Now(), body: raw})
		ch <- result{uid, err}
	}
	var candidates []string
	for range 6 {
		candidates = append(candidates, post("login", "", object{}, 200)["uid"].(string))
	}
	for _, uid := range candidates {
		go invoke(uid, "join", object{"requestId": randomHex(16), "code": w.Code})
	}
	var right string
	for range candidates {
		r := <-ch
		if r.err == nil && right == "" {
			right = r.uid
		} else if r.err != duelNotFound {
			t.Errorf("join race: %v", r.err)
		}
	}
	if right == "" {
		t.Fatal("no winning joiner")
	}
	opened := roomFrom(t, post("pvp/profile", token, object{}, 200))
	for range 6 {
		go invoke(left, "order", pvpOrder(w.ID, 1, 4, 10001))
		go invoke(right, "order", pvpOrder(w.ID, 1, 3, 10001))
	}
	wins := map[string]int{}
	for range 12 {
		r := <-ch
		if r.err == nil {
			wins[r.uid]++
		} else if r.err != duelStale {
			t.Errorf("order race: %v", r.err)
		}
	}
	next := roomFrom(t, post("pvp/profile", token, object{}, 200))
	// Late callers can read the committed round. Only two requests may
	// have written a revision, the initial lock and the simultaneous reveal.
	if wins[left] == 0 || wins[right] == 0 || next.Rev != opened.Rev+2 || next.Battle.Round != 2 ||
		len(next.Battle.Rounds) != 1 || next.Locked != [2]bool{} || next.Battle.Rounds[0].Tactic == nil ||
		next.Battle.Rounds[0].Tactic.Blocked != [2]bool{true, false} {
		t.Fatal("missing lock or multiple resolutions", wins)
	}
}
