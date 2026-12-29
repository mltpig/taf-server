package pvp

import (
	"slices"
	"testing"
)

func TestRosterWail(t *testing.T) {
	const stage = 24 // 六目阵, zero-based
	for _, n := range []int{0, 1, 2} {
		e := edge(t, 10035, 0)
		f := e.Default
		f.Team = slices.Clone(f.Team)
		f.Team[2] = 10035
		b, err := e.StartStory(stage, f)
		if err != nil {
			t.Fatal(err)
		}
		e.b = b
		e.Lab.Duel = false
		e.Lab.Observe = nil // The outcome must not depend on the presence of telemetry.
		e.beginRoster(&e.b, &e.log)
		e.open(0)
		turn := e.storyTurn(stage, &e.b)
		if turn.Key != "wail" {
			t.Fatal("wrong stage")
		}
		a := e.b.unit(10035)
		e.log.Start = slices.Clone(e.b.Units)
		for k := 0; k < n; k++ {
			u := &e.b.Units[teamSize+1+k]
			u.HP, u.Passive, u.Speed = 5, nil, a.Speed-1
			a.Rage, a.Meter = 0, e.SpiritMax-1
			e.rosterCast(&e.b, &e.log, a, u, false, roundEffects{encounter: func(_ Attack, m Move) Move { m.Power = 1; return m }})
			if u.HP != 0 || slices.ContainsFunc(e.log.Events[k].Hits, fatal) {
				t.Fatal("fixture must kill only by feather", k, u.HP)
			}
		}
		e.b.Rounds = []Round{e.log}
		for i := range e.b.Units[:teamSize] {
			e.b.Units[i].Rage = e.RageMax
		}
		for j := 0; j < 2; j++ {
			e.b.next()
			turn.open()
			want := e.RageMax
			if n > 0 {
				want -= turn.Rage
			}
			for _, u := range e.b.Units[:teamSize] {
				if u.Rage != want {
					t.Fatalf("%d field kills, round %d: rage %d, want %d", n, e.b.Round, u.Rage, want)
				}
			}
			e.b.Rounds = append(e.b.Rounds, Round{Start: slices.Clone(e.b.Units)})
		}
	}
}
