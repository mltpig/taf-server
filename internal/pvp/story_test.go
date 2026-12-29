package pvp

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestStoryStagesAndRecovery(t *testing.T) {
	r := rules(t)
	roster := encode(t, r)
	stages, names := StoryStages(), StoryBeasts()
	if len(stages) != 50 || len(names) != len(stages) {
		t.Fatal("incomplete story tables")
	}
	stages[0].Cells[0], names[0] = -1, ""
	stages, names = StoryStages(), StoryBeasts()
	mechanics := map[string]bool{}
	lords, casts := map[string]bool{}, map[string]bool{}
	for i, level := range stages {
		if level.Foes[0] != i || level.Mechanic == "" || level.Tip == "" || level.Hint == "" || mechanics[level.Mechanic] {
			t.Fatalf("stage %d has invalid lord or mechanic", i+1)
		}
		mechanics[level.Mechanic] = true
		lord := storyStages[i].Beasts[0]
		if lords[lord.Name] || casts[lord.Ultimate] {
			t.Fatalf("duplicate lord or ultimate at stage %d: %s / %s", i+1, lord.Name, lord.Ultimate)
		}
		lords[lord.Name], casts[lord.Ultimate] = true, true
		b, err := r.StartStory(i, r.Default)
		if err != nil {
			t.Fatal(err)
		}
		if len(b.Units) != 2*teamSize || len(b.Spirits) != 2 || b.Spirits[1] != level.Spirit {
			t.Fatalf("stage %d invalid deployment", i+1)
		}
		ids, cells := map[int]bool{}, map[int]bool{}
		for j, u := range b.Units[teamSize:] {
			id := level.Foes[j]
			if u.ID != -id-1 || u.Name == "" || u.Name != names[id] || ids[id] || u.Cell != level.Cells[j] || cells[u.Cell] ||
				u.Passive == nil || u.Guard != (r.Numbers[u.Cell] == r.GuardSeat) || !u.Guard && u.Passive.Condition == "guard" {
				t.Fatalf("stage %d bad deployment %+v", i+1, u)
			}
			ids[id], cells[u.Cell] = true, true
		}
		// Resume from a fresh JSON snapshot, never a shared object. Opening
		// effects must not be applied a second time on resume or on polling.
		type state struct {
			Rules *Rules
			Board Battle
			Enemy Order
		}
		before := encode(t, b)
		enemy := r.StoryOrder(i, &b)
		if !bytes.Equal(before, encode(t, b)) {
			t.Fatal("opponent changed board before reveal")
		}
		var resumed state
		if err = json.Unmarshal(encode(t, state{r, b, enemy}), &resumed); err != nil {
			t.Fatal(err)
		}
		for b.Reason == "pending" {
			if b.Round > b.RoundLimit {
				t.Fatal("round limit exceeded")
			}
			if err = r.ResolveStory(i, &b, [2]Order{{}, enemy}, [2]bool{}); err != nil {
				t.Fatal(err)
			}
			if err = resumed.Rules.ResolveStory(i, &resumed.Board, [2]Order{{}, resumed.Enemy}, [2]bool{}); err != nil {
				t.Fatal(err)
			}
			enemy = r.StoryOrder(i, &b)
			resumed.Enemy = resumed.Rules.StoryOrder(i, &resumed.Board)
		}
		if !bytes.Equal(encode(t, b), encode(t, resumed.Board)) {
			t.Fatalf("stage %d replay diverged", i+1)
		}
		if err = r.ResolveStory(i, &b, [2]Order{}, [2]bool{}); err == nil {
			t.Fatal("finished story battle accepted another command")
		}
	}
	if !bytes.Equal(roster, encode(t, r)) {
		t.Fatal("story mutated duel rules")
	}
}

func TestStoryRejectsInvalidOrders(t *testing.T) {
	r := rules(t)
	for _, stage := range []int{-1, len(storyStages)} {
		if _, err := r.StartStory(stage, r.Default); err == nil {
			t.Fatal("unknown stage allowed")
		}
	}
	if _, err := r.StartStory(0, Formation{}); err == nil {
		t.Fatal("invalid party allowed")
	}
	b, err := r.StartStory(0, r.Default)
	if err != nil {
		t.Fatal(err)
	}
	before := encode(t, b)
	for _, tc := range []struct {
		stage  int
		orders [2]Order
		auto   [2]bool
	}{
		{stage: 1},
		{orders: [2]Order{{1, 10001}, {}}},
		{orders: [2]Order{{2, -1}, {}}},
		{orders: [2]Order{{1, -30}, {}}},
		{orders: [2]Order{{1, -1}, {1, -1}}},
		{orders: [2]Order{{1, -1}, {}}, auto: [2]bool{true, false}},
	} {
		if r.ResolveStory(tc.stage, &b, tc.orders, tc.auto) == nil || !bytes.Equal(before, encode(t, b)) {
			t.Fatalf("invalid story order accepted or board changed: %+v", tc)
		}
	}
}

func TestStoryYinglong(t *testing.T) {
	r := rules(t)
	b, err := r.StartStory(29, r.Default)
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range b.Units[teamSize:] {
		if u.Shield != 180 {
			t.Fatal("missing opening ward")
		}
	}
	for _, o := range []Order{{2, 10002}, {3, -27}, {3, -27}, {4, 10007}, {3, -27}, {3, -30}, {}, {4, 10010}, {3, -27}} {
		if err = r.ResolveStory(29, &b, [2]Order{o, r.StoryOrder(29, &b)}, [2]bool{}); err != nil {
			t.Fatal(err)
		}
	}
	if b.Winner != 0 || b.Reason != "wipe" || len(b.Rounds) != 9 {
		t.Fatal("finale tactics no longer clear on round nine")
	}
}
