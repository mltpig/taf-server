package jade

import (
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"testing"
)

func TestJadeTurnProfile(t *testing.T) {
	tb := ledgerTables(t)
	var profile struct {
		Stats []struct{ ID, Name string }
		Sets  []struct {
			Name    string
			Bonus   float64
			Effects []Technique
		}
		Grades []struct{ Name, Color string }
	}
	if err := json.Unmarshal(tb.JadeJSON, &profile); err != nil {
		t.Fatal(err)
	}
	if len(profile.Sets) != len(tb.Jade.Sets) || profile.Grades[0].Color == "" || profile.Stats[2].ID != "proc" || profile.Stats[2].Name != "追击" {
		t.Fatal("incomplete client profile")
	}
	raw, err := battleTables.ReadFile("luban/tbjadeproc.json")
	if err != nil {
		t.Fatal(err)
	}
	var procs []jadeProc
	if err = json.Unmarshal(raw, &procs); err != nil {
		t.Fatal(err)
	}
	id := tb.Progression.Starters[0]
	for i, set := range profile.Sets {
		if set.Name == "" || set.Bonus != tb.Jade.Sets[i].Bonus {
			t.Fatal("lost set metadata", i)
		}
		account := &Ledger{Next: 1}
		for slot := range tb.Jade.Slots {
			account.add(Jade{Owner: id, Set: i, Slot: slot})
			b := tb.Bonuses(account)[id]
			n := slot + 1
			expected := 0
			for _, threshold := range tb.Jade.Thresholds[1:] {
				if n >= threshold {
					expected++
				}
			}
			if !reflect.DeepEqual(b.Effects, set.Effects[:expected]) {
				t.Fatalf("%s: profile and active effects diverge at %d items", set.Name, n)
			}
		}
		for _, m := range set.Effects {
			if !slices.Contains(procs, jadeProc{Mode: m.Mode, Hint: m.Hint, CooldownRounds: m.CooldownRounds}) ||
				m.Mode == "echo" && m.CooldownRounds != 0 || m.Mode != "echo" && m.CooldownRounds < 1 {
				t.Fatal("invalid turn-based trigger", set.Name, m)
			}
		}
	}
}

func TestJadeTurnDamage(t *testing.T) {
	tb := ledgerTables(t)
	pair := tb.Progression.Pairs[0]
	spec := tb.Battle.Skills[pair[0]]
	base := math.Max(tb.Progression.AttackBase, tb.Progression.AttackFloor) * tb.Battle.AttackScale
	stats := Stats{Attack: 0.25, Skill: 0.50, Proc: 0.12}
	move := tb.Jade.Sets[0].Effects[0]
	bonus := Bonus{Stats: stats, Effects: []Technique{move}}
	// Isolate item scaling. The same ward and school modifiers are applied
	// later to the direct strike, the pair's combo and the triggered hits.
	for _, ult := range []bool{false, true} {
		heroes := []Unit{{ID: pair[0], HP: 100}, {ID: pair[1], HP: 100}}
		foe := Unit{ID: -1, HP: 1_000_000}
		want := map[string]int{"jade": 1, "normal": 1}
		if ult {
			heroes[0].Rage = tb.Battle.RageMax
			want = map[string]int{"jade": 1, "combo": max(1, tb.combos[spec.Combo].Count), "ultimate": spec.Beats}
		}
		cast := tb.action(&heroes[0], &foe, heroes, 1, 0, 0, 0, bonus, []int{0}, nil, nil)
		got := map[string]int{}
		for _, h := range cast.Hits {
			got[h.Kind]++
			var expected float64
			switch h.Kind {
			case "normal":
				expected = base * spec.Normal * 1.25
			case "ultimate":
				expected = base * spec.Damage * tb.Progression.Ultimate * 1.75
			case "jade":
				expected = base * move.Damage * 1.12
			case "combo":
				expected = base * tb.combos[spec.Combo].Damage
			}
			if h.Damage != int(math.Round(expected)) {
				t.Fatalf("%s: damage %d, expected %.2f", h.Kind, h.Damage, expected)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatal("missing cast effects", got, want)
		}
	}
}

func TestJadeIndependentTurnClocks(t *testing.T) {
	tb := ledgerTables(t)
	effects := slices.Clone(tb.Jade.Sets[0].Effects)
	effects[0].CooldownRounds, effects[1].CooldownRounds = 1, 2
	for i := range effects {
		effects[i].Cooldown = 1000
	}
	actor := Unit{ID: 10001, HP: 100}
	foe := Unit{ID: -1, HP: 1_000_000}
	ready := make([]int, len(effects))
	cast := func(round, at int) []int {
		actor.Rage = 0
		a := tb.action(&actor, &foe, nil, round, at, 0, 0, Bonus{Effects: effects}, ready, nil, nil)
		var damage []int
		for _, h := range a.Hits {
			if h.Kind == "jade" {
				damage = append(damage, h.Damage)
			}
		}
		return damage
	}
	first := cast(1, 0)
	if len(first) != 2 || len(cast(1, 2_000_000)) != 0 || !slices.Equal(cast(2, 2_000_750), first[:1]) || !slices.Equal(cast(3, 2_001_500), first) {
		t.Fatal("elapsed time affected a round timer, or the two effects shared a cooldown")
	}
}

func TestFrozenLegacyJadeClock(t *testing.T) {
	tb := ledgerTables(t)
	hero := tb.Progression.Starters[0]
	// Older snapshots lack cooldownRounds. Restoring the original seconds
	// clock is critical to accepting a command against the existing prefix.
	move := &tb.Jade.Sets[0].Effects[0]
	move.CooldownRounds, move.Cooldown = 0, 1000
	type frozen struct {
		Rules *Tables
		Kits  map[int]Bonus
	}
	before := frozen{tb, map[int]Bonus{hero: {Effects: []Technique{*move}}}}
	raw, err := json.Marshal(before)
	if err != nil {
		t.Fatal(err)
	}
	var after frozen
	if err = json.Unmarshal(raw, &after); err != nil {
		t.Fatal(err)
	}
	if err = after.Rules.Restore(); err != nil {
		t.Fatal(err)
	}
	play := func(snapshot frozen) Battle {
		b, err := snapshot.Rules.SimulateStrategy("historic", tb.Progression.Starters, nil, 0, 0, snapshot.Kits, 1, presetStrategy(tb, "auto", 4, 5, 6), nil)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	b := play(after)
	if !reflect.DeepEqual(b, play(before)) {
		t.Fatal("restore rewrote the recorded timeline")
	}
	casts, triggers := 0, 0
	for _, a := range b.Events {
		if a.Hero == hero {
			casts++
			for _, h := range a.Hits {
				if h.Kind == "jade" {
					triggers++
				}
			}
		}
	}
	if casts <= 1 || triggers != 1 {
		t.Fatal("legacy trigger was converted to rounds", casts, triggers)
	}
}
