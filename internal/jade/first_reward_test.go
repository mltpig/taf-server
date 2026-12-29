package jade

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestFirstRewardAndFit(t *testing.T) {
	tb := ledgerTables(t)
	f := tb.FirstReward
	for _, bad := range []func(*FirstReward){
		func(v *FirstReward) { v.Key = "" },
		func(v *FirstReward) { v.Hero = -1 },
		func(v *FirstReward) { v.Slots = []int{1} },
		func(v *FirstReward) { v.Slots[2] = v.Slots[1] },
		func(v *FirstReward) { v.Dust = 0 },
		func(v *FirstReward) { v.RematchDust = -1 },
		func(v *FirstReward) { v.Set = len(tb.Jade.Sets) },
		func(v *FirstReward) { v.Region = len(tb.Abyss.Regions) },
		func(v *FirstReward) { v.Tier = -1 },
		func(v *FirstReward) { v.Grade = -1 },
	} {
		v := f
		v.Slots = slices.Clone(f.Slots)
		bad(&v)
		if v.valid(tb) {
			t.Fatal("invalid first reward accepted", v)
		}
	}
	d := tb.Fresh()
	first := tb.RollFirst()
	first.Owner = 10002
	d.add(first)
	if got := f.Choose(d, tb.RollFirst()); got.Item.Slot != f.Slots[1] {
		t.Fatal("ignored another hero's equipment")
	}
	other := tb.Jade.roll(1, 0, 0)
	other.Owner = f.Hero
	d.add(other)
	cmd := Action{Op: "fit", ID: f.Hero, Set: &f.Set}
	if !tb.Apply(d, cmd) || tb.Apply(d, cmd) || d.Bag[0].Owner != 0 ||
		d.Bag[3].Owner != first.Owner || d.Bag[4].Owner != f.Hero || tb.Bonuses(d)[f.Hero].Counts[f.Set] != 2 {
		t.Fatal("fit replaced or moved worn gear")
	}
}

func TestHanjiangJourney(t *testing.T) {
	tb := ledgerTables(t)
	f, hunt := tb.FirstReward, tb.Hunts[tb.FirstReward.Region]
	// With the tide broken, the first four-piece clear can finish one normal
	// cast earlier depending on which side wins the opening speed tie.
	for _, tc := range []struct{ n, msA, msD, hits, damage int }{{3, 18080, 18080, 0, 0}, {4, 16220, 16840, 4, 374}, {6, 14980, 14980, 8, 911}} {
		d := &Ledger{Next: 1}
		for slot := range tc.n {
			d.add(Jade{Set: f.Set, Grade: f.Grade, Slot: slot, Owner: f.Hero, Sub: []int{slot % 3}, Roll: []int{1}})
		}
		for _, id := range []string{"a", "d"} {
			b := tb.SimulateFive(id, hunt.Team, hunt.Cells, f.Region, f.Tier, tb.Bonuses(d))
			raw, err := json.Marshal(b)
			if err != nil {
				t.Fatal(err)
			}
			replay, err := tb.Replay(raw)
			if err != nil || !slices.Equal(raw, []byte(replay)) {
				t.Fatal("replay diverged", err)
			}
			var hits, damage int
			groups := map[int]int{}
			for _, e := range b.Events {
				for _, h := range e.Hits {
					if h.Kind != "jade" {
						continue
					}
					if e.Hero != f.Hero || (h.Pieces != 4 && h.Pieces != 6) {
						t.Fatal("wrong chase attribution")
					}
					hits++
					damage += h.Damage
					groups[h.Pieces] += h.Damage
				}
			}
			t.Logf("id=%s pieces=%d win=%t duration=%dms hits=%d damage=%d byThreshold=%v", id, tc.n, b.Win, b.DurationMs, hits, damage, groups)
			ms := tc.msA
			if id == "d" {
				ms = tc.msD
			}
			if !b.Win || b.RoundLimit != 20 || b.DurationMs != ms || hits != tc.hits || damage != tc.damage || tc.n == 6 && len(groups) != 2 {
				t.Fatal("unexpected encounter outcome")
			}
		}
	}
}
