package jade

import (
	"strings"
	"testing"

	"taf-server/internal/pvp"
	"taf-server/internal/roster"
)

// Use the shipped roster, its actual cells, and the PvE attack adapter even
// when no jade is equipped. A naked team can still trigger partner combos.
func checkStoryFight(t *testing.T, tb *Tables, owner *roster.Profile, bag *Ledger, f pvp.Formation, number int, hard, win bool) {
	t.Helper()
	stage := number - 1
	r := tb.Five.WithProgress(f.Team, owner.BonusBP, owner.TalentRage)
	equipment := tb.FreezeEquipment(f.Team, tb.Bonuses(bag))
	var b pvp.Battle
	var err error
	if hard {
		r, b, err = r.StartRematch(stage, f)
	} else if r, err = r.ForStory(stage); err == nil {
		b, err = r.StartStory(stage, f)
	}
	if err != nil {
		t.Fatal(err)
	}
	for b.Reason == "pending" {
		cue := r.StoryForecast(stage, &b)
		if err := r.ResolveEquippedStory(stage, &b, [2]pvp.Order{}, [2]bool{}, equipment.Move); err != nil {
			t.Fatal(err)
		}
		last := b.Rounds[len(b.Rounds)-1]
		if strings.ContainsAny(cue, "{}|") || last.Forecast != cue {
			t.Fatalf("stage %d round %d: forecast %q, replay %q", number, last.Round, cue, last.Forecast)
		}
	}
	if (b.Winner == 0) != win {
		t.Fatalf("stage %d hard=%t cells=%v: wanted win=%t, got winner %d in %d rounds", number, hard, f.Cells, win, b.Winner, len(b.Rounds))
	}
}

func TestStoryStarterCurve(t *testing.T) {
	tb, err := LoadGame()
	if err != nil {
		t.Fatal(err)
	}
	f, owner, bag := tb.Five.Default, roster.New(), tb.Fresh()
	fight := func(stage int, win bool) {
		t.Helper()
		checkStoryFight(t, tb, owner, bag, f, stage, false, win)
	}
	fight(1, true)
	fight(2, true)
	fight(3, true)
	fight(4, true)
	fight(5, false)
	// These three alternatives use only repositioning and no training.
	for stage, cells := range map[int][]int{
		3: {7, 3, 6, 8, 5}, // move Shen to seat 6
		6: {2, 0, 1, 3, 5}, // put three attackers on the drum's lane
		7: {2, 4, 1, 8, 5}, // deprive Qiongqi of its preferred targets
	} {
		p := f
		p.Cells = cells
		checkStoryFight(t, tb, owner, bag, p, stage, false, true)
	}
	// The three starter items have no proc yet. Give them only proc
	// substats so neither a lucky attack roll nor a draw is required.
	fit := func() {
		if !tb.Apply(bag, Action{Op: "fit", ID: 10001, Set: &tb.Jade.StarterSet}) {
			t.Fatal("cannot fit frost")
		}
	}
	for i := range bag.Bag {
		bag.Bag[i].Sub[0] = 2
	}
	fit()
	fight(3, true)
	fight(4, true)
	fight(5, false)
	guard := owner.Heroes[10002]
	guard.Stars++
	owner.Heroes[guard.ID] = guard
	fight(5, true)
	fight(6, false)
	// Count only the guaranteed supplement, even if the normal drop
	// would have added another socket or a higher grade.
	frost := tb.RollFirst()
	frost.Sub[0] = 2
	gift := tb.FirstReward.Choose(bag, frost)
	if err := tb.Grant(bag, &gift); err != nil {
		t.Fatal(err)
	}
	fit()
	fight(6, true)
	fight(7, false)
	// Keep the same team and gear. Jiang's third talent rank advances
	// her first ultimate and makes the next three stages reachable.
	jiang := owner.Heroes[10034]
	jiang.Stars = 4
	owner.Heroes[jiang.ID] = jiang
	fight(7, false)
	jiang.Talent = 2
	owner.Heroes[jiang.ID] = jiang
	fight(7, false)
	jiang.Talent = 3
	owner.Heroes[jiang.ID] = jiang
	for stage := 7; stage <= 9; stage++ {
		fight(stage, true)
	}
	fight(10, false)
}

func TestStoryEquippedRoutes(t *testing.T) {
	tb, err := LoadGame()
	if err != nil {
		t.Fatal(err)
	}
	f, owner := tb.Five.Default, roster.New()
	for _, id := range f.Team {
		h := owner.Heroes[id]
		h.Stars++
		if id == 10034 {
			h.Stars, h.Talent = 4, 3 // Retain Jiang's talent from the starter route.
		}
		owner.Heroes[id] = h
	}
	for _, tc := range []struct {
		set, level, sub int
		hard            bool
	}{
		{tb.Jade.StarterSet, 0, 2, false}, // six frost pieces on each starter
		{1, 6, 0, true},                   // field damage without echo
		{6, 6, 0, true},                   // upgraded Asura pieces for rematches
	} {
		bag := &Ledger{Next: 1}
		for _, id := range f.Team {
			for slot := range tb.Jade.Slots {
				item := tb.Jade.roll(tc.set, slot, 0)
				item.Owner, item.Level = id, tc.level
				item.Sub[0] = tc.sub
				item.Roll[0] += tc.level / tb.Jade.BoostEvery * tb.Jade.Boost
				bag.add(item)
			}
		}
		if err := tb.CheckItems(bag.Bag); err != nil {
			t.Fatal(err)
		}
		for stage := range tb.Five.StoryStages() {
			checkStoryFight(t, tb, owner, bag, f, stage+1, tc.hard, true)
		}
	}
}
