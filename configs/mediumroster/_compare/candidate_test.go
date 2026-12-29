// Loaded only via compare.py in the candidate's temporary Go overlay.
package mediumroster

import (
	"os"
	"slices"
	"testing"

	"taf-server/internal/pvp"
)

func TestCandidate(t *testing.T) {
	cfg, err := load()
	if err != nil {
		t.Fatal(err)
	}
	base, err := pvp.Load()
	if err != nil {
		t.Fatal(err)
	}
	r, err := pvp.RosterRules(base, os.Getenv("ROSTER_DIR"))
	if err != nil {
		t.Fatal(err)
	}
	r.Lab.Duel = true
	for _, a := range cfg.trials {
		t.Run(a.Route, func(t *testing.T) {
			want, err := cfg.play(a)
			if err != nil {
				t.Fatal(err)
			}
			b, err := r.Start([2]pvp.Formation{{Team: a.Team, Cells: a.Cells}, {Team: a.Enemy, Cells: a.EnemyCells}}, a.Priority)
			if err != nil {
				t.Fatal(err)
			}
			// Match the preview's neutral spirits and boosted front guards.
			b.Spirits = []int{-1, -1}
			for i := range b.Units {
				u := &b.Units[i]
				if u.Guard {
					u.MaxHP = (u.MaxHP*a.GuardHPPct + 50) / 100
					u.HP = u.MaxHP
				}
			}
			var procs [2]int
			next, offset, hitCount := 0, 0, 0
			r.Lab.Observe = func(f pvp.RosterFrame) {
				e := want.Events[next]
				next++
				if f.Version != cfg.heroes[0].Version || f.Actor != e.Hero || f.Target != e.Target || f.Action != e.Action || f.Round != e.Round ||
					f.Kind != e.Kind || f.At+offset != e.At || f.End+offset != e.End || f.Value != e.Charge {
					t.Fatalf("different action or charge at %d", e.Seq)
				}
				hits := slices.Clone(join(f.Events).Hits)
				for i := range hits {
					hits[i].At += offset
				}
				if !slices.Equal(hits, e.Hits) {
					t.Fatalf("different hits at %d", e.Seq)
				}
				hitCount += len(hits)
				for i, u := range b.Units {
					if snapshot(&u) != e.After[i] {
						t.Fatalf("HP/rage mismatch at %d for %d", e.Seq, u.ID)
					}
				}
				checkChanges(t, r, want.Mediums, e, f.Changes)
				for _, fx := range e.Effects {
					if fx.Field {
						procs[fx.Side]++
					}
				}
				if f.Procs != procs {
					t.Fatalf("different field use counts at %d", e.Seq)
				}
				for _, med := range f.Opened {
					open := want.Events[next]
					next++
					if open.Kind != "awaken" || open.Action != e.Action || open.Hero != med {
						t.Fatalf("different opening at %d", e.Seq)
					}
				}
			}
			for b.Reason == "pending" {
				if err := r.Resolve(&b, [2]pvp.Order{}, [2]bool{}, [32]byte{}); err != nil {
					t.Fatal(err)
				}
				offset += b.Rounds[len(b.Rounds)-1].DurationMs
			}
			if next != len(want.Events) || b.Winner != want.Winner || b.Reason != want.Reason {
				t.Fatal("different result")
			}
			t.Logf("%d actions, %d hits, %d field effects matched", b.Actions, hitCount, procs[0]+procs[1])
		})
	}
}

// Normalize the art playback's trigger actor and unsigned magnitude back to
// the candidate's field owner and signed change. Lamps are a separate flag.
func checkChanges(t *testing.T, r *pvp.Rules, owners [2]int, e Event, changes []pvp.Change) {
	t.Helper()
	gi, fi, lit := 0, 0, 0
	for _, c := range changes {
		id := owners[c.Side]
		rule := r.Lab.Fields[max(id, -id)]
		switch c.Reason {
		case "act", rule.Trigger:
			g := e.Gains[gi]
			gi++
			if c.Side != g.Side || c.Source != g.Source || c.Target != g.Target || c.Amount != g.Amount || (g.Reason == "行动") != (c.Reason == "act") {
				t.Fatalf("different gain at %d", e.Seq)
			}
		case "light":
			lit = c.Target
		case "extinguish":
			if e.Lamps[c.Side] != 0 {
				t.Fatalf("lamp not extinguished at %d", e.Seq)
			}
		default:
			fx := e.Effects[fi]
			fi++
			amount, reason := fx.Amount, rule.Effect
			if !fx.Field {
				reason = "herb"
			}
			if fx.Kind != "heal" {
				amount = -amount
			}
			if fx.Kind == "drain" {
				reason = "drain"
			}
			if c.Side != fx.Side || c.Source != id || c.Target != fx.Target || c.Amount != amount || c.Reason != reason {
				t.Fatalf("different effect at %d", e.Seq)
			}
		}
	}
	if lit != e.Lit || gi != len(e.Gains) || fi != len(e.Effects) {
		t.Fatalf("different changes at %d", e.Seq)
	}
}
