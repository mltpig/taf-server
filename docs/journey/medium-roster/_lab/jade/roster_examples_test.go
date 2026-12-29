// Curated, paired counterexamples, excluded from all random win rates.
package jade

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"taf-server/internal/pvp"
	"testing"
)

type rosterBuild struct {
	ID, Spirit        int
	Team, Seats, Sets []int
}

type rosterTrace struct {
	Team   [2]pvp.Formation  `json:"team"`
	Start  []pvp.Unit        `json:"start"`
	Frames []pvp.RosterFrame `json:"frames"`
	Winner int               `json:"winner"`
	Open   int               `json:"open"`
	Procs  int               `json:"procs"`
}

// Verify that a reader can play the saved JSON using only event facts.
// No targeting, passives, damage or timing formula is run by this reader.
func (z rosterTrace) verify(t *testing.T, r *pvp.Rules, result rosterResult) {
	units := slices.Clone(z.Start)
	byID := map[int]*pvp.Unit{}
	for i := range units {
		byID[units[i].ID] = &units[i]
	}
	var values [2]int
	var round, at int
	for i, x := range z.Frames {
		if round != x.Round {
			round = x.Round
			at = 0
			for _, u := range byID {
				u.Shield = 0
			}
		}
		if x.Version != r.Lab.Rule.Version || x.Action != i+1 || at+len(x.PreOpened)*r.Lab.Rule.OpenMs != x.At || x.End <= x.At {
			t.Fatal("timeline", i, x)
		}
		at = x.End + len(x.Opened)*r.Lab.Rule.OpenMs
		hero := byID[x.Actor]
		if hero.HP <= 0 || (hero.Rage == r.RageMax) != (x.Kind == "ultimate") {
			t.Fatal("wrong cast", x)
		}
		for _, a := range x.Events {
			if a.HeroMeter != nil {
				hero.Meter = *a.HeroMeter
			}
			hero.Rage = a.Rage
			u := byID[a.Target]
			if a.TargetMeter != nil {
				u.Meter = *a.TargetMeter
			}
			for _, h := range a.Hits {
				u.HP -= h.Damage
				u.Shield -= h.Absorbed
				u.Rage = h.Rage
				if u.HP != h.HP || u.Shield < 0 {
					t.Fatal("hit replay", i, h, *u)
				}
			}
		}
		for _, c := range x.Changes {
			u := byID[c.Target]
			switch c.Reason {
			case "shield":
				u.Shield += c.Amount
			case "drain":
				u.Rage += c.Amount
			case "light", "extinguish":
			case "feather", "bell", "spring", "thunder", "lamp", "herb":
				u.HP += c.Amount
				u.Shield -= c.Absorbed
			case "act", "guard", "crit", "rage", "heal", "focus", "danger":
				values[c.Side] += c.Amount
			default:
				t.Fatal("unknown reason", c)
			}
			if u.HP < 0 || u.HP > u.MaxHP || u.Shield < 0 || u.Rage < 0 || u.Rage > r.RageMax {
				t.Fatal("out of bounds", *u, c)
			}
		}
		if values != x.Value {
			t.Fatal("meter replay", x)
		}
	}
	for i, u := range units {
		if [3]int{u.HP, u.Rage, u.Meter} != result.final[i/5][i%5] {
			t.Fatal("final state", i, u, result.final)
		}
	}
}

func signature(z rosterTrace) string {
	for _, x := range z.Frames {
		for _, c := range x.Changes {
			if c.Side != 0 {
				continue
			}
			switch c.Reason {
			case "shield", "drain", "feather", "spring", "thunder", "lamp":
				return fmt.Sprintf("%d/%d/%d/%s/%d/%d", x.Round, x.Action, x.Actor, c.Reason, c.Target, c.Amount)
			}
		}
	}
	return ""
}

func TestRosterExamples(t *testing.T) {
	tb := rosterTables(t)
	r := tb.Five
	r.Lab.Duel = true
	r.Lab.SplitTies = true
	if r.Lab.Rule.Version != "MR7" && r.Lab.Rule.Version != "MR8" {
		t.Skip("paired examples use the selected candidate")
	}
	dir := os.Getenv("ROSTER_DIR")
	raw, err := os.ReadFile(filepath.Join(dir, "tblineup.json"))
	if err != nil {
		t.Fatal(err)
	}
	var builds []rosterBuild
	if err = json.Unmarshal(raw, &builds); err != nil || len(builds) != 6 {
		t.Fatal(err)
	}
	tier := rosterTiers(t, tb)[2]
	draws := rosterDraws(t, ledgerTables(t).Five, len(tb.Jade.Sets), 256, [2]uint64{13899, 447})
	write := rosterCSV(t, "examples", "id", "draw", "from", "to", "baseOpen", "editOpen", "baseProcs", "editProcs", "baseFirst", "editFirst", "winnerWithoutField", "enemy", "enemyCells", "enemySpirit", "enemyOffset")
	for _, build := range builds {
		f := pvp.Formation{Team: build.Team, Spirit: build.Spirit}
		kit := map[int]Bonus{}
		for i, seat := range build.Seats {
			f.Cells = append(f.Cells, slices.Index(r.Numbers, seat))
			kit[f.Team[i]] = tier.sets[build.Sets[i]][i]
		}
		if !r.ValidFormation(f) || !slices.Contains(f.Team, build.ID) {
			t.Fatal(build)
		}
		row := rosterDuelRow{ids: [2]int{build.ID, 0}, tiers: [2]rosterTier{tier, tier}}
		found := false
		for n, draw := range draws {
			foe := draw[1]
			kits := [2]map[int]Bonus{kit, tier.kits(foe.f, foe.offset)}
			play := func(own pvp.Formation) (rosterTrace, rosterResult) {
				z := rosterTrace{Team: [2]pvp.Formation{own, foe.f}}
				r.Lab.Observe = func(x pvp.RosterFrame) { z.Frames = append(z.Frames, x) }
				q := row.play(t, tb, z.Team, kits, 0, 0)
				r.Lab.Observe = nil
				z.Winner, z.Open, z.Procs = q.winner, q.team[0].action, q.team[0].procs
				return z, q
			}
			base, q0 := play(f)
			if q0.winner != 0 || base.Procs == 0 || !q0.team[0].cast {
				continue
			}
			r.Lab.NoField = true
			no := row.play(t, tb, base.Team, kits, 0, 0)
			r.Lab.NoField = false
			if no.winner != 1 {
				continue
			}
			for i, old := range f.Cells {
				if r.Numbers[old] == r.GuardSeat {
					continue
				}
				for to := range r.Numbers {
					j := slices.Index(f.Cells, to)
					if j >= 0 && j <= i || r.Numbers[to] == r.GuardSeat {
						continue
					}
					alt := f
					alt.Cells = slices.Clone(f.Cells)
					alt.Cells[i] = to
					if j >= 0 {
						alt.Cells[j] = old
					}
					edit, q1 := play(alt)
					if q1.winner != 1 || signature(base) == signature(edit) {
						continue
					}
					both := []rosterTrace{base, edit}
					scores := []rosterResult{q0, q1}
					for k, z := range both {
						if scores[k] != row.play(t, tb, z.Team, kits, 0, 1) {
							t.Fatal("physical swap")
						}
						b, err := r.Start(z.Team, 0)
						if err != nil {
							t.Fatal(err)
						}
						growth := pvp.DuelGrowth{}
						for _, u := range b.Units {
							growth[u.ID] = tier.bp
						}
						if err = r.ApplyOpening(&b, growth); err != nil {
							t.Fatal(err)
						}
						both[k].Start = b.Units
					}
					data, err := json.Marshal(both)
					if err != nil {
						t.Fatal(err)
					}
					var read []rosterTrace
					if err = json.Unmarshal(data, &read); err != nil {
						t.Fatal(err)
					}
					for k, z := range read {
						z.verify(t, r, scores[k])
					}
					if err = os.WriteFile(filepath.Join(dir, fmt.Sprintf("battle-%d.json", build.ID)), append(data, '\n'), 0644); err != nil {
						t.Fatal(err)
					}
					write(build.ID, n, r.Numbers[old], r.Numbers[to], base.Open, edit.Open, base.Procs, edit.Procs, signature(base), signature(edit), no.winner, foe.f.Team, foe.f.Cells, foe.f.Spirit, foe.offset)
					found = true
					break
				}
				if found {
					break
				}
			}
			if found {
				break
			}
		}
		if !found {
			t.Fatal("missing paired example", build.ID)
		}
	}
}
