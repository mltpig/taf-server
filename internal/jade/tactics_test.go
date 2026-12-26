package jade

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"
)

func bossRemaining(b Battle) int {
	hp := b.HP
	for _, a := range b.Events {
		for _, h := range a.Hits {
			if h.Target == -1 {
				hp = h.HP
			}
		}
	}
	return hp
}

func TestWardCounters(t *testing.T) {
	tb := ledgerTables(t)
	for i, w := range tb.Battle.Wards {
		play := func(team, cells []int, sp int) Battle {
			return tb.SimulateWithSpirit("trial", team, cells, i, 0, nil, sp)
		}
		b := play(w.Team, w.Cells, w.Spirit)
		if !b.Win || b.Spirit != w.Spirit || b.DurationMs < 15000 || b.DurationMs > 21500 {
			t.Fatalf("region %d %s, %dms", i, b.Reason, b.DurationMs)
		}
		checkReplay(t, tb, b)
		naked := tb.SimulateWithSpirit("trial", w.Team, w.Cells, i, 1, nil, w.Spirit)
		if naked.DurationMs <= b.DurationMs || naked.Events[len(naked.Events)-1].Round <= 5 {
			t.Errorf("%s: deeper fight should continue past five rounds", w.Trait)
		}
		// Remove the opener while preserving the same formation and companion.
		swap := slices.Clone(w.Team)
		swap[1] = 10004
		missing := play(swap, w.Cells, w.Spirit)
		if missing.Win || slices.ContainsFunc(missing.Events, func(a Attack) bool { return a.Tactic.Open }) {
			t.Errorf("%s: missing support still opened ward", w.Trait)
		}
		wrong := play(w.Team, w.Cells, w.Spirit%len(tb.Battle.Spirits)+1)
		if w.Trait != "dual" && wrong.Win {
			t.Errorf("%s: companion did not matter", w.Trait)
		}
		seats := slices.Clone(w.Cells)
		seats[0], seats[3] = seats[3], seats[0]
		moved := play(w.Team, seats, w.Spirit)
		if w.Trait == "guard" && (moved.Win || slices.ContainsFunc(moved.Events, func(a Attack) bool { return a.Tactic.Open })) {
			t.Error("misplaced sentinel opened ward")
		}
		if w.Trait == "dual" && (!wrong.Win || wrong.DurationMs == b.DurationMs) {
			t.Error("dual ward should allow a second companion with a different outcome")
		}
		t.Logf("%s %dms, HP left after changing spirit / removing support / moving tank = %d / %d / %d", tb.Battle.Lords[i].Name, b.DurationMs, bossRemaining(wrong), bossRemaining(missing), bossRemaining(moved))
	}
}

func TestSupportTimingAndReplay(t *testing.T) {
	tb := ledgerTables(t)
	r := &tb.Battle
	w := r.Wards[4]
	b := tb.SimulateWithSpirit("double", w.Team, w.Cells, 4, 0, nil, w.Spirit)
	// Gu acts first. Shen goes before Bai and misses the first opening.
	if a := b.Events[1]; a.Hero != 10001 || a.Tactic.ArmorBreak != 36 || a.Tactic.ResistBreak != 0 || a.Tactic.Open {
		t.Fatal("future support applied early", a)
	}
	if a := b.Events[2]; a.Hero != 10010 || !a.Tactic.Open || a.Tactic.ResistBreak != 40 || a.Tactic.Weaken != 28 {
		t.Fatal("support missed its own cast", a)
	}
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	// A balance update must not change historical defenses, auras or timings.
	r.Spirits[2].Weaken = 1
	replayed, err := tb.Replay(raw)
	if err != nil || string(replayed) != string(raw) {
		t.Fatal("tactics changed during replay", err)
	}
	heroes := tb.lineup(w.Team, w.Cells, b.HP, 4)[:len(w.Team)]
	heroes[2].HP = 0
	if a := r.status(heroes, w.Team, 4, 3); a.Open || a.ResistBreak != 0 {
		t.Fatal("fallen support preserved its aura")
	}
}

func TestSpiritAlternativesAndCaps(t *testing.T) {
	tb := ledgerTables(t)
	r := &tb.Battle
	test := func(team []int, region, spirit int) *Tactic {
		return r.status(tb.lineup(team, r.DefaultCells, 1, region)[:len(team)], team, region, spirit)
	}
	if a := test([]int{10007, 10018, 10003, 10024}, 0, 1); a.ArmorBreak != r.BreakCap || a.Weaken != 56 || a.Armor != 26 {
		t.Fatal("physical cap or effective armor", a)
	}
	if a := test([]int{10010, 10027, 10025, 10030}, 1, 2); a.ResistBreak != r.BreakCap || a.Rally != 18 || a.Resist != 29 {
		t.Fatal("magic cap or inspiration", a)
	}
	if a := test([]int{10003, 10024, 10025, 10030}, 2, 3); a.Weaken != r.WeakenCap {
		t.Fatal("attack cap", a)
	}
	b := tb.SimulateWithSpirit("alternative", []int{10003, 10024, 10010, 10006}, []int{1, 5, 3, 6}, 2, 0, nil, 2)
	if !b.Win || !b.Events[1].Tactic.Open {
		t.Error("dual support did not provide an alternative", bossRemaining(b))
	}
}

func TestInvalidTacticConfig(t *testing.T) {
	for _, edit := range []func(*battleConfig){
		func(r *battleConfig) { r.Numbers[0] = r.Numbers[1] },
		func(r *battleConfig) { r.Spirits[0].ArmorBreak = -1 },
		func(r *battleConfig) { r.Wards[0].Threshold = 90 },
		func(r *battleConfig) { r.Wards[3].Cells = []int{3, 5, 1, 6} },
		func(r *battleConfig) { delete(r.Disciplines, 10001) },
		func(r *battleConfig) { r.ClosedPct[0] = 0 },
		func(r *battleConfig) { r.JadeTriggers = []bool{true} },
		func(r *battleConfig) { r.Wards[0].AttackPct = []int{100, 100} },
		func(r *battleConfig) { r.Wards[0].AttackPct[1] = 0 },
		func(r *battleConfig) { r.Wards[2].RampRounds = r.RoundLimit },
	} {
		tb := ledgerTables(t)
		edit(&tb.Battle)
		if tb.validate() == nil {
			t.Error("accepted invalid tactic configuration")
		}
	}
}

// The same board policy for every unordered squad makes sensitivity to a
// change in defense or break thresholds easy to reproduce without a seed.
func eachAbyssParty(tb *Tables, w ward, visit func([]int)) {
	ids := slices.Sorted(maps.Keys(tb.Battle.Skills))
	team := make([]int, 0, len(w.Cells))
	var choose func(int)
	choose = func(start int) {
		if len(team) < len(w.Cells) {
			for i := start; i <= len(ids)-(len(w.Cells)-len(team)); i++ {
				team = append(team, ids[i])
				choose(i + 1)
				team = team[:len(team)-1]
			}
			return
		}
		lineup := slices.Clone(team)
		guard := slices.IndexFunc(lineup, func(id int) bool { return tb.Battle.Disciplines[id].Passive == "guard" })
		if guard >= 0 {
			slot := slices.IndexFunc(w.Cells, func(c int) bool { return tb.Battle.Numbers[c] == tb.Battle.GuardSeat })
			if slot >= 0 {
				lineup[guard], lineup[slot] = lineup[slot], lineup[guard]
			}
		}
		visit(lineup)
	}
	choose(0)
}

func TestAbyssLineupSweep(t *testing.T) {
	if testing.Short() {
		t.Skip("full roster sweep")
	}
	tb := ledgerTables(t)
	for region, w := range tb.Battle.Wards {
		var runs, opened, wins, teams int
		eachAbyssParty(tb, w, func(lineup []int) {
			passed := false
			for _, sp := range tb.Battle.Spirits {
				b := tb.SimulateWithSpirit("sweep", lineup, w.Cells, region, 0, nil, sp.ID)
				runs++
				if slices.ContainsFunc(b.Events, func(a Attack) bool { return a.Hero > 0 && a.Tactic.Open }) {
					opened++
				} else if b.Win {
					t.Fatalf("%s: unequipped team %v won with spirit %d without breaking the ward", w.Trait, lineup, sp.ID)
				}
				if b.Win {
					passed = true
					wins++
				}
			}
			if passed {
				teams++
			}
		})
		t.Logf("%s: %d trials / %d opened / %d wins / %d distinct winning parties", tb.Battle.Lords[region].Name, runs, opened, wins, teams)
		if teams < 2 || wins == runs {
			t.Fatal("expected multiple winning and losing strategies")
		}
	}
}
