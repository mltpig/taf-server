package pvp

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
)

func beastSpreadTurn(t *testing.T, area string, targets int) storyTurn {
	t.Helper()
	live, err := rules(t).WithMediums()
	if err != nil {
		t.Fatal(err)
	}
	r, err := live.ForStory(0)
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.StartStory(0, r.Default)
	if err != nil {
		t.Fatal(err)
	}
	s := r.storyTurn(0, &b)
	s.Power, s.LordPower = 600, 150 // 75% and 25% both land exactly on half-points.
	s.Beasts[0].Skill = beastSkill{Area: area, Targets: targets, PrimaryPct: 75, SplashPct: 25, Effect: "spread"}
	for i := range b.Units {
		u := &b.Units[i]
		u.Passive, u.Meter, u.Shield, u.Rage = nil, 0, 0, 0
	}
	s.lord.Rage = r.RageMax
	return s
}

func TestBeastSpreadSelection(t *testing.T) {
	for _, tc := range []struct {
		area  string
		limit int
		dead  int
		cells []int
	}{
		{"lane", 3, -1, []int{4, 5, 3}},
		{"rank", 3, -1, []int{4, 1}},
		{"rank", 3, 1, []int{4}}, // no secondary, restore full primary damage
		{"cross", 5, -1, []int{4, 5, 1, 3}},
		{"swift", 3, -1, []int{4, 3, 5}},
		{"weak", 3, -1, []int{4, 8, 1}},
		{"all", 5, -1, []int{4, 5, 8, 1, 3}},
		{"all", 5, 5, []int{4, 8, 1, 3}},
	} {
		t.Run(tc.area, func(t *testing.T) {
			for _, reverse := range []bool{false, true} {
				s := beastSpreadTurn(t, tc.area, tc.limit)
				heroes := s.b.Units[:teamSize]
				for i, cell := range []int{4, 3, 5, 1, 8} {
					u := &heroes[i]
					u.Cell = cell
					u.Speed = []int{180, 220, 200, 200, 140}[i]
					u.HP = []int{1400, 800, 1200, 800, 700}[i]
					if cell == tc.dead {
						u.HP = 0
					}
				}
				primary := heroes[0].ID
				if reverse {
					slices.Reverse(heroes)
				}
				fx := roundEffects{story: &s, encounter: s.move}
				casts := s.r.rosterTargets(s.b, s.lord, s.b.unit(primary), false, 0, fx)
				if len(casts) != len(tc.cells) {
					t.Fatalf("got %d targets, want %v", len(casts), tc.cells)
				}
				for i, a := range casts {
					u := s.b.unit(a.Target)
					power := 188
					if i == 0 {
						power = 563
						if len(casts) == 1 {
							power = 750
						}
					}
					if u.Cell != tc.cells[i] || directLoss(a) != power || u.Rage != s.r.RageHit {
						t.Fatalf("hit %d: cell %d, damage %d, rage %d", i, u.Cell, directLoss(a), u.Rage)
					}
				}
			}
		})
	}
}

func TestBeastSpreadSingleAction(t *testing.T) {
	s := beastSpreadTurn(t, "all", teamSize)
	r, b := s.r, s.b
	// Only the lord gets talon's bonus, and only against unshielded targets.
	s.Key, s.Pct = "talon", 25
	primary, guard := r.target(b, s.lord, &plan{}, &s)
	if !guard || primary != &b.Units[4] {
		t.Fatal("missing guard in default team")
	}
	primary.HP = 1 // KO on the first beat must not cancel the other attacks.
	s.lord.Passive = &Passive{Condition: "castUltimate", Effect: "crit", Gain: 1}
	s.lord.Meter = r.SpiritMax - 1
	b.Units[0].Shield = 50
	for i, effect := range []string{"dodge", "block"} {
		u := &b.Units[i+2]
		u.Passive = &Passive{Condition: "incomingUltimate", Effect: effect, Gain: 1}
		u.Meter = r.SpiritMax - 1
	}
	calls := 0
	fx := roundEffects{story: &s, encounter: func(a Attack, m Move) Move {
		calls++
		return s.move(a, m)
	}}
	log := Round{Round: b.Round, DurationMs: 123}
	r.rosterCast(b, &log, s.lord, primary, guard, fx)
	if calls != 1 || b.Actions != 1 || len(log.Actions) != 1 || len(log.Events) != teamSize ||
		len(log.Actions[0].Events) != teamSize || s.lord.Rage != 0 || s.lord.Meter != 0 {
		t.Fatal("cast spent more than one action or repeated the primary adapter", calls, log)
	}
	main := log.Events[0]
	if !main.Guard || !main.Crit || main.Target != primary.ID || len(main.Hits) != 1 || primary.HP != 0 {
		t.Fatal("incorrect primary guard, critical or knockout", main)
	}
	for _, a := range log.Events[1:] {
		if a.At != main.At || a.End != main.End || a.Hero != s.lord.ID || a.Kind != "ultimate" ||
			a.Guard || a.Crit || a.HeroMeter != nil || len(a.Hits) != s.Beasts[0].Beats {
			t.Fatal("secondary cast lost its timing or repeated the offensive passive", a)
		}
		for _, h := range a.Hits {
			if h.FX != s.Beasts[0].FX || h.Target != a.Target {
				t.Fatal("wrong species or target", h)
			}
		}
	}
	heroes := b.Units[:teamSize]
	blocked := r.damage(&Attack{Block: true}, 188, s.Beasts[0].Beats, 125)
	for i, loss := range []int{138, 235, 0, blocked} {
		a := slices.IndexFunc(log.Events, func(a Attack) bool { return a.Target == heroes[i].ID })
		if a < 1 || directLoss(log.Events[a]) != loss || log.Events[a].Dodge != (i == 2) || log.Events[a].Block != (i == 3) {
			t.Fatalf("secondary %d should lose %d HP", i, loss)
		}
	}
	if heroes[0].Shield != 0 || heroes[2].Rage != 0 || heroes[3].Rage != r.RageHit {
		t.Fatal("secondary defenses or on-hit rage diverged")
	}
}

func TestBeastSpreadScope(t *testing.T) {
	for _, mode := range []string{"normal", "old", "other"} {
		s := beastSpreadTurn(t, "all", teamSize)
		fx := roundEffects{story: &s, encounter: s.move}
		want := 750
		switch mode {
		case "normal":
			s.lord.Rage--
			want = s.Normal + s.LordNormal
		case "old":
			s.Beasts[0].Skill = beastSkill{}
		case "other":
			fx.story = nil
		}
		casts := s.r.rosterTargets(s.b, s.lord, &s.b.Units[0], false, 0, fx)
		if len(casts) != 1 || directLoss(casts[0]) != want {
			t.Fatalf("%s should keep one full-strength attack", mode)
		}
	}
}

func TestBeastSpreadGuardLane(t *testing.T) {
	s := beastSpreadTurn(t, "all", teamSize)
	s.Beasts[1].Skill = beastSkill{Area: "lane", Targets: 3, PrimaryPct: 80, SplashPct: 20, Effect: "spread"}
	r, b := s.r, s.b
	other := &b.Units[teamSize+1]
	other.Rage = r.RageMax
	primary, guard := r.target(b, other, &plan{}, &s)
	if !guard || other.SameLane(*primary) {
		t.Fatal("fixture needs an interception from a different lane")
	}
	casts := r.rosterTargets(b, other, primary, guard, 0, roundEffects{story: &s, encounter: s.move})
	if len(casts) != 2 || !casts[0].Guard || !primary.SameLane(*b.unit(casts[1].Target)) ||
		directLoss(casts[1]) != 120 || len(casts[1].Hits) != s.Beasts[1].Beats || casts[1].Hits[0].FX != s.Beasts[1].FX {
		t.Fatal("non-lord should use its own skill and the guard's lane", casts)
	}
}

func TestBeastSpreadRematchReplay(t *testing.T) {
	live, err := rules(t).WithMediums()
	if err != nil {
		t.Fatal(err)
	}
	const stage = 29 // Yinglong's full-party ultimate
	r, b, err := live.StartRematch(stage, live.Default)
	if err != nil {
		t.Fatal(err)
	}
	b.Units[teamSize].Rage, b.Units[teamSize].Speed = r.RageMax, 1000
	type state struct {
		Rules *Rules
		Board Battle
	}
	var saved state
	if err := json.Unmarshal(encode(t, state{r, b}), &saved); err != nil {
		t.Fatal(err)
	}
	restored, err := saved.Rules.RestoreStory(stage)
	if err != nil {
		t.Fatal(err)
	}
	for b.Reason == "pending" {
		if err := r.ResolveStory(stage, &b, [2]Order{}, [2]bool{}); err != nil {
			t.Fatal(err)
		}
		if err := restored.ResolveStory(stage, &saved.Board, [2]Order{}, [2]bool{}); err != nil {
			t.Fatal(err)
		}
	}
	if len(b.Rounds[0].Actions[0].Events) != teamSize || !bytes.Equal(encode(t, b), encode(t, saved.Board)) {
		t.Fatal("rematch omitted the group cast or diverged after snapshot restore")
	}
}
