package jade

import (
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"testing"
)

func ledgerTables(t *testing.T) *Tables {
	t.Helper()
	tables, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	return tables
}

func TestLedgerActions(t *testing.T) {
	tables := ledgerTables(t)
	j := tables.Jade
	d := tables.Fresh()
	if len(d.Bag) != j.Starter || d.Next != j.Starter+1 || d.Dust != 0 || d.Plans == nil || d.Best == nil || len(tables.Bonuses(d)) != 0 {
		t.Fatal(d)
	}
	for i, v := range d.Bag {
		if v.UID != i+1 || v.Set != j.StarterSet || v.Slot != i || v.Owner != 0 || v.Level != 0 || v.Grade != 0 || len(v.Sub) != j.Grades[0].Sub || v.Roll[0] != j.Boost {
			t.Fatal(v)
		}
	}
	check := func(a Action, want bool) {
		t.Helper()
		before, _ := json.Marshal(d)
		if tables.Apply(d, a) != want {
			t.Fatalf("action %+v expected %v", a, want)
		}
		if !want {
			after, _ := json.Marshal(d)
			if string(before) != string(after) {
				t.Fatalf("rejected action %+v altered the ledger", a)
			}
		}
	}
	first, second := tables.Progression.Starters[0], tables.Progression.Starters[1]
	check(Action{Op: "equip", ID: -1, UID: 1}, false)
	check(Action{Op: "equip", ID: first, UID: 0}, false)
	check(Action{Op: "upgrade", ID: first, UID: 1}, false)
	check(Action{Op: "save", ID: first, Index: j.Profiles}, false)
	check(Action{Op: "save", ID: first, Index: -1}, false)
	check(Action{Op: "load", ID: first}, false)
	check(Action{Op: "save", ID: first}, true)
	if d.Plans["10001-0"] == nil {
		t.Fatal("empty plan must serialize to []")
	}
	check(Action{Op: "auto", ID: first}, true)
	check(Action{Op: "save", ID: first, Index: 1}, true)
	if !slices.Equal(d.Plans["10001-1"], []int{1, 2, 3}) {
		t.Fatal(d.Plans)
	}
	check(Action{Op: "recycle", ID: first, UID: 1}, false)
	check(Action{Op: "remove", ID: second, UID: 1}, false)
	check(Action{Op: "equip", ID: second, UID: 1}, true)
	check(Action{Op: "auto", ID: first}, true)
	if d.Bag[0].Owner != second {
		t.Fatal("auto stole an item")
	}
	check(Action{Op: "load", ID: first, Index: 1}, false)
	check(Action{Op: "remove", ID: second, UID: 1}, true)
	check(Action{Op: "load", ID: first, Index: 1}, true)
	if d.Bag[0].Owner != first {
		t.Fatal("plan did not restore item")
	}
	check(Action{Op: "load", ID: first}, true)
	if len(tables.Bonuses(d)) != 0 {
		t.Fatal("empty plan did not clear items")
	}
	for i := range j.Starter {
		check(Action{Op: "recycle", ID: first, UID: i + 1}, true)
	}
	if d.Bag == nil || len(d.Bag) != 0 || d.Dust != j.Starter*j.Grades[0].Dust {
		t.Fatal(d)
	}
	check(Action{Op: "load", ID: first, Index: 1}, false)
}

func TestLedgerCraftAndUpgrade(t *testing.T) {
	tables := ledgerTables(t)
	j := tables.Jade
	d := tables.Fresh()
	hero := tables.Progression.Starters[0]
	zero, bad, grade := 0, len(j.Sets), len(j.Grades)-1
	craft := Action{Op: "craft", Set: &zero, Slot: &zero, Grade: &grade}
	uid := d.Next
	if tables.Apply(d, craft) {
		t.Fatal("free craft")
	}
	d.Dust = j.Grades[grade].Price
	if tables.Apply(d, Action{Op: "craft", Set: &zero, Slot: &zero}) || tables.Apply(d, Action{Op: "craft", Set: &bad, Slot: &zero, Grade: &grade}) {
		t.Fatal("invalid craft input")
	}
	if !tables.Apply(d, craft) || d.Dust != 0 || d.Next != uid+1 {
		t.Fatal(d)
	}
	x := &d.Bag[len(d.Bag)-1]
	if x.UID != uid || x.Grade != grade || x.Set != zero || x.Slot != zero {
		t.Fatal(x)
	}
	if !tables.Apply(d, Action{Op: "auto", ID: hero}) || x.Owner != hero || d.Bag[0].Owner != 0 {
		t.Fatal("auto failed to prefer higher grade")
	}
	upgrade := Action{Op: "upgrade", ID: hero, UID: uid}
	for level, fee := range j.Cost {
		d.Dust = fee
		if !tables.Apply(d, upgrade) || x.Level != level+1 || d.Dust != 0 {
			t.Fatal(x)
		}
		total := 0
		for _, v := range x.Roll {
			total += v
		}
		if total != (len(x.Sub)+x.Level/j.BoostEvery)*j.Boost {
			t.Fatal(x)
		}
	}
	d.Dust = 100
	if tables.Apply(d, upgrade) || d.Dust != 100 {
		t.Fatal("upgraded past cap")
	}
	if !tables.Apply(d, Action{Op: "equip", ID: hero, UID: 1}) || x.Owner != 0 || d.Bag[0].Owner != hero {
		t.Fatal("equip left duplicate slot")
	}
}

func TestLedgerAutoPriority(t *testing.T) {
	tables := ledgerTables(t)
	id := tables.Progression.Starters[0]
	d := &Ledger{Bag: []Jade{
		{UID: 1, Slot: 0}, {UID: 2, Slot: 0, Owner: id},
		{UID: 3, Slot: 1, Owner: id}, {UID: 4, Slot: 1, Level: 1},
		{UID: 5, Slot: 2}, {UID: 6, Slot: 2},
	}}
	if !tables.Apply(d, Action{Op: "auto", ID: id}) {
		t.Fatal("auto rejected")
	}
	for i, owner := range []int{0, id, 0, id, id, 0} {
		if d.Bag[i].Owner != owner {
			t.Fatal(d.Bag)
		}
	}
}

func TestLedgerBonuses(t *testing.T) {
	tables := ledgerTables(t)
	hero := tables.Progression.Starters[0]
	d := tables.Fresh()
	d.Bag = []Jade{}
	for slot := range tables.Jade.Slots {
		d.add(Jade{Owner: hero, Slot: slot, Set: 0, Level: 1, Grade: 2, Sub: []int{2, 0, 1}, Roll: []int{3, 1, 2}})
		b := tables.Bonuses(d)[hero]
		n := slot + 1
		attack := float64(n) * .06
		if n >= 2 {
			attack += .08
		}
		if math.Abs(b.Stats.Attack-attack) > 1e-9 || math.Abs(b.Stats.Skill-float64(n)*.02) > 1e-9 || math.Abs(b.Stats.Proc-float64(n)*.03) > 1e-9 {
			t.Fatal(b)
		}
		count := max(0, n/2-1)
		if len(b.Counts) != len(tables.Jade.Sets) || b.Counts[0] != n || !reflect.DeepEqual(b.Effects, tables.Jade.Sets[0].Effects[:count]) {
			t.Fatal(b)
		}
	}
}

func TestLedgerRewards(t *testing.T) {
	tables := ledgerTables(t)
	d := tables.Fresh()
	for region, area := range tables.Abyss.Regions {
		for tier := len(tables.Abyss.Tiers) - 1; tier >= 0; tier-- {
			level := tables.Abyss.Tiers[tier]
			loot, dust := tables.Reward(region, tier)
			if len(loot) != level.Drops || dust != level.Dust {
				t.Fatal(loot, dust)
			}
			for _, x := range loot {
				if x.UID != 0 || x.Owner != 0 || !slices.Contains(area.Sets, x.Set) || x.Slot < 0 || x.Slot >= len(tables.Jade.Slots) || level.Weights[x.Grade] <= 0 {
					t.Fatal(x)
				}
				if len(x.Sub) != tables.Jade.Grades[x.Grade].Sub || len(x.Roll) != len(x.Sub) {
					t.Fatal(x)
				}
				for i, v := range x.Sub {
					if v < 0 || v >= len(tables.Jade.Stats) || slices.Contains(x.Sub[:i], v) || x.Roll[i] != tables.Jade.Boost {
						t.Fatal(x)
					}
				}
			}
			next, prior := d.Next, d.Dust
			d.Deposit(loot, dust, region, tier)
			if d.Next != next+len(loot) || d.Dust != prior+dust || d.Best[region] != len(tables.Abyss.Tiers) {
				t.Fatal(d)
			}
			for i, x := range loot {
				if x.UID != next+i || !reflect.DeepEqual(x, d.Bag[len(d.Bag)-len(loot)+i]) {
					t.Fatal(x)
				}
			}
		}
	}
}
