package pvp

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Check each live pattern with and without its trigger. Use a controlled
// previous round so a balance change elsewhere cannot erase the test case.
func TestStoryPatternCounters(t *testing.T) {
	base := rules(t)
	live, err := base.WithMediums()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		stage int
		key   string
	}{
		{3, "grainWard"}, {5, "reckless"}, {6, "breakDrum"}, {7, "stalk"}, {10, "winded"},
		{15, "loneTide"}, {17, "gulp"}, {19, "readStep"},
		{21, "moonVeil"}, {23, "dryWind"}, {29, "nineGates"},
		{36, "drumline"}, {45, "resonance"}, {47, "floodmark"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			id := tc.stage - 1
			r, err := live.ForStory(id)
			if err != nil || r.Story.Key != tc.key || base.story(id).Key == tc.key {
				t.Fatalf("stage %d: wrong live or command pattern, %v", tc.stage, err)
			}
			b, err := r.StartStory(id, r.Default)
			if err != nil {
				t.Fatal(err)
			}
			s := r.storyTurn(id, &b)
			l, a, z := s.lord, &b.Units[0], &b.Units[1]
			x, y := &b.Units[teamSize+1], &b.Units[teamSize+2]
			b.Round = 2
			b.Rounds = []Round{{Round: 1}}
			prev := &b.Rounds[0]
			hits := []Hit{{Absorbed: 500}, {Damage: 15}, {Damage: 25}}
			want := func(got, expected int) {
				t.Helper()
				if got != expected {
					t.Fatalf("%s: got %d, want %d", s.Mechanic, got, expected)
				}
			}
			forecast := func(part string) {
				t.Helper()
				before := encode(t, b)
				got := r.StoryForecast(id, &b)
				if got == "" || strings.ContainsAny(got, "{}|") || !strings.Contains(got, part) || !bytes.Equal(before, encode(t, b)) {
					t.Fatalf("forecast %q expected %q without mutating the board", got, part)
				}
			}
			switch tc.key {
			case "grainWard":
				x.HP -= 100
				y.HP -= 50
				l.HP -= 200
				s.open()
				want(x.Shield, s.Ward)
				want(y.Shield+l.Shield, 0)
				a.Cell = x.Cell
				want(s.damage(a, x, false), 100+s.Pct)
				forecast(x.Name)
				a.Cell = (x.Cell + width) % (width * width)
				want(s.damage(a, x, false), 100)
				x.Shield, a.Cell = 0, x.Cell
				want(s.damage(a, x, true), 100)
			case "reckless":
				x.HP, y.HP, l.Rage = 0, 0, 0
				s.open()
				want(l.Rage, 2*s.Rage)
				l.MaxHP, l.HP = 100, s.HPPct+1
				want(s.damage(l, a, true), 100)
				l.HP--
				want(s.damage(l, a, true), 100+s.Pct)
				want(s.damage(a, l, false), 100+s.Pct)
				want(s.damage(a, z, false), 100)
				forecast("背水")
			case "breakDrum":
				want(s.Quorum, 2)
				prev.Events = []Attack{
					{Hero: a.ID, Target: l.ID, Hits: hits},
					{Hero: a.ID, Target: l.ID, Hits: hits},
					{Hero: z.ID, Target: x.ID, Hits: hits},
					{Hero: z.ID, Target: l.ID, Hits: hits[:1]},
				}
				x.Rage, l.Rage, b.Round = 0, 0, s.Period-1
				s.open()
				want(x.Rage, 0)
				forecast("1")
				b.Round++
				s.open()
				want(x.Rage, s.Rage)
				want(l.Rage, s.Rage)
				forecast("雷鼓响")
				prev.Events[3].Hits = hits
				s.open()
				want(x.Rage, s.Rage)
				want(l.Rage, s.Rage)
				forecast("中断")
				l.HP, prev.Events = 0, nil
				s.open()
				want(x.Rage, s.Rage)
			case "stalk":
				for i, cell := range []int{0, 3, 1, 8, 5} {
					b.Units[i].Cell = cell
				}
				a.Speed = z.Speed + 1
				want(s.prefer(z).ID, a.ID)
				forecast(a.Name)
				want(s.damage(a, l, false), 100)
				a.Cell, z.Cell = 2, 4
				want(s.prefer(z).ID, z.ID)
				want(s.damage(a, l, false), 100+s.Pct)
				forecast("无人")
			case "winded":
				prev.Events = []Attack{{Hero: x.ID, Kind: "ultimate"}, {Hero: l.ID, Kind: "normal"}}
				want(s.damage(a, l, true), 100)
				prev.Events[1].Kind = "ultimate"
				want(s.damage(a, l, false), 100+s.Pct)
				want(s.damage(a, x, true), 100)
				forecast("脱力")
				prev.Events = nil
				want(s.damage(a, l, true), 100)
			case "loneTide":
				for i, cell := range []int{0, 1, 3, 4, 6} {
					b.Units[i].Cell, b.Units[i].Shield = cell, 0
				}
				z.HP = 0
				s.open()
				want(a.Shield, s.Ward)
				want(z.Shield, 0)
				want(b.Units[2].Shield, 0)
				want(b.Units[4].Shield, s.Ward)
				forecast("2")
			case "gulp":
				l.Rage = 0
				prev.Events = []Attack{{Hero: l.ID, Target: a.ID, Kind: "ultimate", Hits: hits[:1]}}
				s.open()
				want(l.Rage, 0)
				prev.Events[0].Hits, prev.Events[0].Kind = hits, "normal"
				s.open()
				want(l.Rage, 0)
				prev.Events[0].Kind = "ultimate"
				s.open()
				want(l.Rage, s.Rage)
				forecast(strconv.Itoa(s.Rage))
				l.HP, l.Rage = 0, 0
				s.open()
				want(l.Rage, 0)
			case "readStep":
				prev.Events = []Attack{{Hero: a.ID, Target: l.ID, Hits: hits}, {Hero: z.ID, Target: l.ID, Hits: hits[:1]}}
				want(s.damage(a, l, false), 100-s.Pct)
				want(s.damage(a, l, true), 100-s.Pct)
				want(s.damage(z, l, true), 100)
				want(s.damage(a, x, true), 100)
				forecast("1")
				prev.Events = nil
				want(s.damage(a, l, false), 100)
			case "moonVeil":
				for _, round := range []int{s.Period, 2 * s.Period} {
					b.Round = round - 1
					want(s.damage(a, l, true), 100-s.Pct)
					forecast("1")
					b.Round++
					want(s.damage(a, l, false), 100+s.AltPct)
					want(s.damage(a, x, true), 100)
					forecast(strconv.Itoa(s.AltPct))
				}
			case "dryWind":
				a.MaxHP, z.MaxHP = 100, 100
				a.HP, z.HP, a.Rage, z.Rage = s.HPPct, s.HPPct+1, 50, 50
				b.Units[2].HP, b.Units[2].Rage = 0, 50
				b.Round = s.Period - 1
				s.open()
				want(a.Rage, 50)
				forecast("1")
				b.Round++
				s.open()
				want(a.Rage, max(0, 50-s.Rage))
				want(z.Rage, 50)
				want(b.Units[2].Rage, 50)
				forecast("1")
			case "nineGates":
				a.Cell = l.Cell
				want(s.damage(a, l, false), 100+s.Pct)
				want(s.damage(l, a, true), 100+s.Pct)
				want(s.damage(z, l, true), 100)
				forecast(strconv.Itoa(s.Pct))
			case "drumline":
				prev.Events = []Attack{{Hero: x.ID, Kind: "ultimate"}, {Hero: l.ID, Kind: "ultimate"}, {Hero: y.ID, Kind: "normal"}}
				x.Rage, y.Rage, l.Rage = 0, 0, 0
				s.open()
				want(x.Rage, s.Rage)
				want(y.Rage, 0)
				want(l.Rage, 0)
				forecast("1")
				l.HP, x.Rage = 0, 0
				s.open()
				want(x.Rage, 0)
			case "resonance":
				prev.Events = []Attack{
					{Hero: a.ID, Target: x.ID, Kind: "ultimate", Hits: hits},
					{Hero: a.ID, Target: l.ID, Kind: "ultimate", Hits: hits},
					{Hero: z.ID, Target: y.ID, Kind: "ultimate", Hits: hits[:1]},
					{Hero: b.Units[2].ID, Target: l.ID, Kind: "normal", Hits: hits},
				}
				a.HP = 0 // the caster was defeated after dealing damage
				s.open()
				want(l.Shield, s.Ward)
				forecast(strconv.Itoa(s.Ward))
				l.HP, l.Shield = 0, 0
				s.open()
				want(l.Shield, 0)
			case "floodmark":
				prev.Events = []Attack{
					{Hero: a.ID, Target: x.ID, Hits: hits},
					{Hero: a.ID, Target: y.ID, Hits: hits},
					{Hero: z.ID, Target: l.ID, Hits: []Hit{{Damage: 65, Absorbed: 2000}}},
				}
				forecast(a.Name)
				want(s.prefer(z).ID, a.ID)
				want(s.damage(l, a, true), 100+s.Pct)
				want(s.damage(l, z, true), 100)
				if guard, ok := r.target(&b, l, &plan{}, &s); !ok || !guard.Guard {
					t.Fatal("the marked target bypassed interception")
				}
				a.HP = 0
				want(s.prefer(nil).ID, z.ID)
				z.HP = 0
				if s.prefer(nil) != nil {
					t.Fatal("a zero-damage hero was marked")
				}
			}
		})
	}
}

// Verify a real medium cast and a mid-fight reload on the production path.
func TestStoryResonanceAreaReplay(t *testing.T) {
	live, err := rules(t).WithMediums()
	if err != nil {
		t.Fatal(err)
	}
	const stage = 44
	r, err := live.ForStory(stage)
	if err != nil {
		t.Fatal(err)
	}
	f := r.Default
	f.Team = slices.Clone(f.Team)
	f.Team[2] = 10034
	b, err := r.StartStory(stage, f)
	if err != nil {
		t.Fatal(err)
	}
	b.Units[2].Rage = r.RageMax
	if err := r.ResolveStory(stage, &b, [2]Order{}, [2]bool{}); err != nil {
		t.Fatal(err)
	}
	targets := map[int]bool{}
	for _, e := range b.Rounds[0].Events {
		if e.Hero == f.Team[2] && e.Kind == "ultimate" && slices.ContainsFunc(e.Hits, injured) {
			targets[e.Target] = true
		}
	}
	if len(targets) < 2 || b.Units[teamSize].Shield != r.Story.Ward {
		t.Fatalf("one group cast should grant one ward, got %d", b.Units[teamSize].Shield)
	}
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
	if !bytes.Equal(encode(t, b), encode(t, saved.Board)) {
		t.Fatal("reloading the pattern changed the report")
	}
}
