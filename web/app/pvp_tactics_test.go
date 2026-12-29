package app

import (
	"encoding/json"
	"reflect"
	"testing"

	"taf-server/internal/jade"
	"taf-server/internal/pvp"
	"taf-server/internal/turn"
)

func TestPVPTacticsSealedClockAndRunback(t *testing.T) {
	tables, err := jade.LoadGame()
	if err != nil {
		t.Fatal(err)
	}
	rules := tables.Five
	f := rules.Default
	build := &duelBuild{Growth: make(pvp.DuelGrowth), Equipment: make(jade.Equipment)}
	for _, guest := range []bool{false, true} {
		for id, kit := range tables.FreezeDuel(f.Team, nil, guest) {
			build.Equipment[id] = kit
			build.Growth[id] = 0
		}
	}
	const host, guest = "player-left", "player-right"
	m := pvpRoom{ID: "opening", Rules: rules, Deadline: 1000, HostCells: f.Cells, HostSpirit: f.Spirit, Build: build}
	m.Seats[0] = turn.Seat{UID: host, Heroes: f.Team}
	if err = m.join(guest, f, 10); err != nil {
		t.Fatal(err)
	}
	cfg := m.Battle.Tactics
	if cfg == nil || m.Deadline != 10+int64(cfg.FirstMs) {
		t.Fatal("not using the tactical opening clock")
	}
	first := pvp.Order{Skill: 4, Target: f.Team[0]}
	counter := pvp.Order{Skill: 3, Target: f.Team[0]}
	if m.order(host, 1, counter, 20) == nil || m.order(host, 1, first, m.Deadline) != duelStale {
		t.Fatal("wrong side or late order accepted")
	}
	before, _ := json.Marshal(m.Battle)
	if err = m.order(host, 1, first, 30); err != nil {
		t.Fatal(err)
	}
	if m.order(host, 1, pvp.Order{}, 31) != duelStale {
		t.Fatal("replaced a sealed order")
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	restored := pvpRoom{Deadline: m.Deadline}
	if err = json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(restored.view(guest)["battle"])
	if !reflect.DeepEqual(before, after) || restored.view(guest)["mine"] != nil ||
		restored.view(host)["mine"] != first || restored.view(guest)["locked"] != [2]bool{true, false} {
		t.Fatal("a pending order changed the public board, leaked or was lost")
	}
	if err = restored.order(guest, 1, counter, 40); err != nil {
		t.Fatal(err)
	}
	log := restored.Battle.Rounds[0]
	if log.Tactic == nil || log.Orders != [2]pvp.Order{first, counter} || log.Tactic.Blocked != [2]bool{true, false} ||
		restored.lessonFor(0) != "blockedCharge" || restored.lessonFor(1) != "loss" ||
		restored.Deadline != 40+int64(cfg.DecisionMs+log.PlaybackMs) {
		t.Fatal("counter, clock or reveal lost after reconnect")
	}
	if restored.order(host, 2, first, 50) == nil || restored.Orders[0] != nil {
		t.Fatal("cooldown was bypassed")
	}
	if err = restored.order(host, 2, pvp.Order{}, 60); err != nil {
		t.Fatal(err)
	}
	at := restored.Deadline
	if changed, err := restored.advance(at); err != nil || !changed {
		t.Fatal("timeout failed to reveal", err)
	}
	log = restored.Battle.Rounds[1]
	if log.Auto != [2]bool{false, true} || restored.Deadline != at+int64(cfg.DecisionMs+log.PlaybackMs) ||
		restored.Misses != [2]int{0, 1} {
		t.Fatal("wrong missing seat or timeout extended by reconnect")
	}
	if _, err = restored.advance(1 << 40); err != nil || restored.phase() != "done" || restored.Battle.Reason == "timeout" {
		t.Fatal("forced passes should play to a natural ending", err)
	}
	restored.Runback = &runback{Accepted: [2]bool{true, true}}
	next, err := restored.nextDuel(100)
	if err != nil {
		t.Fatal(err)
	}
	if next.Deadline != 100+int64(cfg.FirstMs) || !reflect.DeepEqual(next.Battle.Tactics, cfg) ||
		next.Battle.Mana != [2]int{rules.StartMana, rules.StartMana} || next.Misses != [2]int{} ||
		next.Battle.Priority == m.Battle.Priority || len(next.Battle.Rounds) != 0 || next.order(host, 1, first, 110) != nil {
		t.Fatal("runback reused an order, mana or cooldown or used the legacy clock")
	}
}

func TestPVPLegacyAutomaticRoom(t *testing.T) {
	tables, err := jade.LoadGame()
	if err != nil {
		t.Fatal(err)
	}
	rules := tables.Five
	// A persisted invitation created by the automatic game has a live
	// medium roster and no tactic tables. Joining must not upgrade it.
	rules.Lab.Tactics, rules.Lab.TacticSkills = nil, nil
	f := rules.Default
	m := pvpRoom{Rules: rules, Deadline: 1000, HostCells: f.Cells, HostSpirit: f.Spirit}
	m.Seats[0] = turn.Seat{UID: "player-left", Heroes: f.Team}
	if err = m.join("player-right", f, 10); err != nil {
		t.Fatal(err)
	}
	if m.Battle.Tactics != nil || m.Deadline != 10+int64(rules.FirstMs) {
		t.Fatal("pre-tactics game was upgraded")
	}
	if err = m.order("player-left", 1, pvp.Order{Skill: 4, Target: f.Team[0]}, 50); err != nil {
		t.Fatal(err)
	}
	log := m.Battle.Rounds[0]
	if log.Auto != [2]bool{true, true} || log.Tactic != nil || log.Orders != [2]pvp.Order{} || m.Misses != [2]int{} ||
		m.Deadline != 50+int64(rules.DecisionMs+log.PlaybackMs) {
		t.Fatal("legacy one-request combat changed")
	}
}
