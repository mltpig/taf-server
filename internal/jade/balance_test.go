package jade

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"testing"
)

// This matrix compares two historical four-seat balance patches. Both
// predate rage carry-over, just like archived manual decision snapshots.
func fourSeatBalanceTables(t *testing.T) *Tables {
	t.Helper()
	tb := ledgerTables(t)
	tb.Battle.CarryRage = false
	return tb
}

// Recreate just the pre-tuning rules. No second simulator or network service.
// nil is also how a turn_sessions snapshot without these columns is decoded.
func beforeTuning(t *testing.T) *Tables {
	tb := fourSeatBalanceTables(t)
	tb.Battle.JadeTriggers = nil
	for i := range tb.Battle.Wards {
		w := &tb.Battle.Wards[i]
		w.AttackPct, w.RampRounds, w.AttackOnOpen = nil, 0, false
	}
	if err := tb.Restore(); err != nil {
		t.Fatal(err)
	}
	return tb
}

// Keep the same rolls on the same squad slots when swapping a hero. The
// four-piece stage extends the two-piece set without rerolling existing slots.
func frostKit(tb *Tables, team []int, pieces, grade, level int) map[int]Bonus {
	d := &Ledger{Next: 1}
	j := &tb.Jade
	for i, id := range team {
		for slot := range pieces {
			item := Jade{Owner: id, Set: j.StarterSet, Slot: slot, Grade: grade, Level: level}
			for k := range j.Grades[grade].Sub {
				item.Sub = append(item.Sub, (slot+i+k)%len(j.Stats))
				item.Roll = append(item.Roll, j.Boost)
			}
			for k := range level / j.BoostEvery {
				item.Roll[(slot+k)%len(item.Roll)] += j.Boost
			}
			d.add(item)
		}
	}
	return tb.Bonuses(d)
}

// Manual pass keeps the encounter mechanics active. Omitting strategy would
// also switch off ice, burn, thunder, fury and charm.
func playAbyss(t *testing.T, tb *Tables, region, tier int, squad ward, kits map[int]Bonus, plan Strategy) Battle {
	var commands []Command
	for {
		b, err := tb.SimulateStrategy("balance", squad.Team, squad.Cells, region, tier, kits, squad.Spirit, plan, commands)
		if err != nil || b.RoundLimit != 20 || len(b.Events) == 0 || b.Events[len(b.Events)-1].Round > b.RoundLimit {
			t.Fatalf("invalid run %d/%d %+v %+v: %v", region, tier, squad, plan, err)
		}
		if b.Decision == nil {
			return b
		}
		if plan.Mode != "manual" || len(commands) >= b.RoundLimit*len(b.Units) {
			t.Fatal("unexpected decision or stalled encounter")
		}
		commands = append(commands, Command{})
	}
}

func outcome(b Battle) string {
	round := b.Events[len(b.Events)-1].Round
	if b.Win {
		return fmt.Sprintf("K%d/%dms", round, b.DurationMs)
	}
	return fmt.Sprintf("%s%d/%dhp", b.Reason, round, bossRemaining(b))
}

func TestAbyssBalanceMatrix(t *testing.T) {
	old, now := beforeTuning(t), fourSeatBalanceTables(t)
	stages := []struct {
		name                 string
		pieces, grade, level int
	}{
		{"bare", 0, 0, 0}, {"pair", 2, 0, 0}, {"proc", 4, 0, 0}, {"trained", 4, 1, 3}, {"full", 6, 1, 3}, {"max", 6, 2, 9},
	}
	for region, w := range now.Battle.Wards {
		plan := presetStrategy(now, "auto", now.Battle.Intents[region].Skills...)
		for _, stage := range stages {
			kit := frostKit(now, w.Team, stage.pieces, stage.grade, stage.level)
			// The client's default attack preset and all alternative plans,
			// with and without procs, must keep every shallow hit and timing.
			for _, p := range append([]preset{{Skills: plan.Skills}}, now.Battle.Presets...) {
				s := presetStrategy(now, "auto", p.Skills...)
				a := playAbyss(t, old, region, 0, w, kit, s)
				b := playAbyss(t, now, region, 0, w, kit, s)
				if !reflect.DeepEqual(a, b) {
					t.Fatalf("shallow battle changed: %d %s %v", region, stage.name, s)
				}
			}
			for _, tier := range []int{1, 2} {
				a := playAbyss(t, old, region, tier, w, kit, plan)
				b := playAbyss(t, now, region, tier, w, kit, plan)
				t.Logf("%s tier%d %s %s -> %s", now.Battle.Lords[region].Name, tier, stage.name, outcome(a), outcome(b))
				if (tier == 1 || stage.pieces >= 2) && !b.Win {
					t.Errorf("recommended party blocked in %d/%d %s", region, tier, stage.name)
				}
			}
		}
	}
}

func TestAbyssBalanceCounters(t *testing.T) {
	now, old := fourSeatBalanceTables(t), beforeTuning(t)
	for r, w := range now.Battle.Wards {
		for _, tier := range []int{1, 2} {
			plan := presetStrategy(now, "auto", now.Battle.Intents[r].Skills...)
			pass := plan
			pass.Mode = "manual"
			moved, missing, other := w, w, w
			moved.Cells = slices.Clone(w.Cells)
			moved.Cells[0], moved.Cells[3] = moved.Cells[3], moved.Cells[0]
			missing.Team = slices.Clone(w.Team)
			missing.Team[1] = 10004
			other.Spirit = w.Spirit%len(now.Battle.Spirits) + 1
			type scenario struct {
				name  string
				squad ward
				s     Strategy
			}
			cases := []scenario{{"matched", w, plan}, {"no-opener", missing, plan}, {"off-seat", moved, plan}, {"other-spirit", other, plan}, {"pass", w, pass}}
			if now.Battle.Intents[r].Effect == "ice" {
				ice := plan
				ice.Rules = slices.Clone(plan.Rules)
				ice.Rules[0] = "always"
				cases = append(cases, scenario{"ice-ready", w, ice})
			}
			for _, p := range now.Battle.Presets {
				cases = append(cases, scenario{p.Name, w, presetStrategy(now, "auto", p.Skills...)})
			}
			for _, tc := range cases {
				kit := frostKit(now, tc.squad.Team, 4, 0, 0)
				a := playAbyss(t, old, r, tier, tc.squad, kit, tc.s)
				b := playAbyss(t, now, r, tier, tc.squad, kit, tc.s)
				t.Logf("%s tier%d %s %s -> %s", now.Battle.Lords[r].Name, tier, tc.name, outcome(a), outcome(b))
				if tc.name == "ice-ready" && !slices.ContainsFunc(b.Events, func(a Attack) bool {
					return a.Round == 3 && a.Hero == 10001 && a.Kind == "ultimate" && a.Channel.Intent.Countered
				}) {
					t.Error("ice advice missed Shen's first ultimate")
				}
				if tc.name == "no-opener" {
					// Turtle + temporary weaken can still reach 53%. Other
					// regions cannot open with the suggested spells alone.
					opened := slices.ContainsFunc(b.Events, func(a Attack) bool { return a.Hero > 0 && a.Tactic.Open })
					if opened != (w.Trait == "weaken") || b.Win && (tier == 2 || !opened) {
						t.Errorf("unexpected opening or win without support: %s", w.Trait)
					}
				}
				if tc.name == "off-seat" && w.Trait == "guard" && (b.Win || slices.ContainsFunc(b.Events, func(a Attack) bool { return a.Tactic.Open })) {
					t.Errorf("unprotected guard ward opened")
				}
				if tier == 2 && b.Win && (tc.name == "other-spirit" && w.Trait != "dual" || tc.name == "pass" && w.Trait != "weaken") {
					t.Errorf("lost counter sensitivity for %s / %s", w.Trait, tc.name)
				}
			}
		}
	}
}

// The starting gift and three targeted crafts go to the third recommended
// hero (Shen, Zhu or Bai). Exhaust all 3^6 one-stat rolls, no rare jade.
func TestAbyssBalanceCraftRoute(t *testing.T) {
	old, tb := beforeTuning(t), fourSeatBalanceTables(t)
	j := &tb.Jade
	d := tb.Fresh()
	set, grade := j.StarterSet, 0
	// Only the guaranteed shallow dust counts towards the budget.
	for range 12 {
		d.Deposit(nil, tb.Abyss.Tiers[0].Dust, 0, 0)
	}
	for slot := j.Starter; slot < len(j.Slots); slot++ {
		if !tb.Apply(d, Action{Op: "craft", Set: &set, Slot: &slot, Grade: &grade}) {
			t.Fatal("cannot craft a missing piece")
		}
	}
	if len(d.Bag) != 6 || d.Dust != 0 || j.Grades[grade].Sub != 1 {
		t.Fatal("starter route changed")
	}
	for r, w := range tb.Battle.Wards {
		for _, item := range d.Bag {
			if !tb.Apply(d, Action{Op: "equip", ID: w.Team[2], UID: item.UID}) {
				t.Fatal("cannot transfer starter equipment")
			}
		}
		plan := presetStrategy(tb, "auto", tb.Battle.Intents[r].Skills...)
		var runs, oldWins int
		fastest, slowest := math.MaxInt, 0
		var visit func(int)
		visit = func(slot int) {
			if slot < len(d.Bag) {
				for sub := range j.Stats {
					d.Bag[slot].Sub[0] = sub
					visit(slot + 1)
				}
				return
			}
			kits := tb.Bonuses(d)
			if playAbyss(t, old, r, 2, w, kits, plan).Win {
				oldWins++
			}
			b := playAbyss(t, tb, r, 2, w, kits, plan)
			if !b.Win {
				t.Fatalf("%s blocked on roll %d, %s", w.Trait, runs, outcome(b))
			}
			runs++
			fastest, slowest = min(fastest, b.DurationMs), max(slowest, b.DurationMs)
		}
		visit(0)
		t.Logf("%s %d -> %d winning builds / %d..%dms", tb.Battle.Lords[r].Name, oldWins, runs, fastest, slowest)
	}
}

func TestAbyssFrozenHighTier(t *testing.T) {
	old, now := beforeTuning(t), fourSeatBalanceTables(t)
	raw, err := json.Marshal(old)
	if err != nil || bytes.Contains(raw, []byte("CarryRage")) || bytes.Contains(raw, []byte("JadeTriggers")) || bytes.Contains(raw, []byte("AttackPct")) {
		t.Fatal("expected a pre-tuning rules snapshot", err)
	}
	var restored Tables
	if err = json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	if err = restored.Restore(); err != nil {
		t.Fatal(err)
	}
	for _, r := range []int{2, 3} {
		w := old.Battle.Wards[r]
		kits := frostKit(old, w.Team, 4, 0, 0)
		plan := presetStrategy(old, "manual", old.Battle.Intents[r].Skills...)
		play := func(tb *Tables, commands ...Command) Battle {
			b, err := tb.SimulateStrategy("resume", w.Team, w.Cells, r, 2, kits, w.Spirit, plan, commands)
			if err != nil {
				t.Fatal(err)
			}
			return b
		}
		prefix := play(old)
		auto := Command{Auto: true}
		got := play(&restored, auto)
		if prefix.Decision == nil || !reflect.DeepEqual(prefix.Events, got.Events[:len(prefix.Events)]) ||
			!reflect.DeepEqual(play(old, auto), got) || reflect.DeepEqual(play(now, auto).Events, got.Events) {
			t.Fatalf("lost frozen session for %s", w.Trait)
		}
		data, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		replay, err := now.Replay(data)
		if err != nil || !bytes.Equal(data, replay) {
			t.Fatal("high-tier replay changed", err)
		}
	}
}

// Mirror ta/test/jade-roster.cjs. These teams cover character animations.
// Their losses are a diagnostic, not the target win rate.
func TestAbyssBalanceShowcase(t *testing.T) {
	old, now := beforeTuning(t), fourSeatBalanceTables(t)
	squads := []ward{
		{Team: []int{10019, 10002, 10030, 10011}, Cells: []int{2, 5, 3, 6}, Spirit: 1},
		{Team: []int{10018, 10004, 10006, 10007}, Cells: []int{3, 4, 1, 8}, Spirit: 1},
		{Team: []int{10023, 10009, 10021, 10017}, Cells: []int{5, 4, 0, 7}, Spirit: 3},
		{Team: []int{10001, 10010, 10003, 10024}, Cells: []int{5, 3, 0, 6}, Spirit: 1},
		{Team: []int{10029, 10025, 10027, 10030}, Cells: []int{3, 5, 2, 6}, Spirit: 1},
	}
	ults := map[int]bool{}
	for r, w := range squads {
		plan := presetStrategy(now, "auto", now.Battle.Presets[0].Skills...)
		if r == 0 {
			plan = Strategy{"auto", []int{10, 11, 12}, []string{"always", "wounded", "always"}}
		}
		a := playAbyss(t, old, r, 2, w, nil, plan)
		b := playAbyss(t, now, r, 2, w, nil, plan)
		t.Logf("%s %s -> %s", now.Battle.Lords[r].Name, outcome(a), outcome(b))
		for _, e := range b.Events {
			if e.Kind == "ultimate" {
				if e.Hero < 0 {
					ults[-1-r] = true
				} else {
					ults[e.Hero] = true
				}
			}
		}
	}
	if len(ults) != len(now.Battle.Skills)+len(now.Battle.Lords) {
		t.Fatalf("incomplete ultimate coverage: %v", ults)
	}
}

func TestAbyssBalanceHitTriggers(t *testing.T) {
	tb := ledgerTables(t)
	w := tb.Battle.Wards[2]
	s := presetStrategy(tb, "auto", tb.Battle.Intents[2].Skills...)
	// Pair an echo and a proc on the opening fighter. Both still deal
	// damage. The second action previews exactly the first one's stacks.
	kits := map[int]Bonus{w.Team[1]: {Effects: tb.Jade.Sets[4].Effects}}
	for tier, want := range []int{3, 1, 1} {
		b := playAbyss(t, tb, 2, tier, w, kits, s)
		hits := b.Events[0].Hits
		if len(hits) != 3 || hits[1].FX != "echo" || hits[2].Kind != "jade" || hits[2].Damage == 0 ||
			hits[2].Rage != b.Units[4].Rage+want*tb.Battle.RageHit || b.Events[1].Channel.Intent.Stacks != want {
			t.Fatalf("tier %d wrong proc / thunder policy: %+v", tier, hits)
		}
	}
}

func TestAbyssBalanceAttackCurve(t *testing.T) {
	r := ledgerTables(t).Battle
	thunder, fury := r.Wards[2], r.Wards[3]
	for tier, step := range []int{0, 25, 30} {
		for round := 1; round <= r.RoundLimit; round++ {
			want := pct(100 + min(5, round-1)*step)
			if math.Abs(thunder.attackScale(tier, round, true)-want) > 1e-9 || math.Abs(thunder.attackScale(tier, round, false)-want) > 1e-9 {
				t.Fatalf("wrong thunder curve at tier %d round %d", tier, round)
			}
		}
		if fury.attackScale(tier, 1, false) != 1 || fury.attackScale(tier, 1, true) != pct([]int{100, 95, 88}[tier]) {
			t.Fatalf("fury relief must require an open ward at tier %d", tier)
		}
	}
}

// Crossing the fury threshold earlier or changing the charm target can still
// change the winner. Retain a viable preset on the same four heroes and gear.
func TestAbyssBalanceRecovery(t *testing.T) {
	tb := fourSeatBalanceTables(t)
	for _, tc := range []struct {
		region, pieces int
		team           []int
	}{
		{3, 4, []int{10019, 10017, 10018, 10003}},
		{4, 2, []int{10006, 10007, 10018, 10027}},
	} {
		w := tb.Battle.Wards[tc.region]
		w.Team = tc.team
		kit := frostKit(tb, w.Team, tc.pieces, 0, 0)
		run := func(ids []int) Battle {
			return playAbyss(t, tb, tc.region, 2, w, kit, presetStrategy(tb, "auto", ids...))
		}
		b := run(tb.Battle.Presets[2].Skills)
		t.Logf("%v region preset %s, sustain %s", tc.team, outcome(run(tb.Battle.Intents[tc.region].Skills)), outcome(b))
		if !b.Win {
			t.Error("sustain no longer protects this build")
		}
	}
}
