// Matched one-star fox trials. Pin roster, item rolls, replacement index and
// both seating edits before resolving any fight. Never search winning boards.
package jade

import (
	"cmp"
	"fmt"
	"hash/crc32"
	"math/rand/v2"
	"slices"
	"testing"

	"taf-server/internal/pvp"
)

type foxDraw struct {
	team        []int
	cells       [3][]int
	slot, guard int
}

// Reverse of the single-target preference from Rules.target. The fox sits on
// the middle lane: most distant lane, rearmost depth, largest display number.
func foxLastCell(tb *Tables, region int) int {
	width := len(tb.Battle.Columns)
	origin := tb.Battle.Lords[region].Cell / width
	distance := func(c int) int { return max(c/width-origin, origin-c/width) }
	behind := func(a, b int) bool {
		return cmp.Or(cmp.Compare(distance(a), distance(b)), cmp.Compare(b%width, a%width), cmp.Compare(tb.Five.Numbers[a], tb.Five.Numbers[b])) > 0
	}
	last := 0
	for cell := range tb.Five.Numbers {
		if behind(cell, last) {
			last = cell
		}
	}
	return last
}

func foxMove(cells []int, slot, to int) []int {
	out := slices.Clone(cells)
	if old := slices.Index(cells, to); old >= 0 {
		out[old] = cells[slot]
	}
	out[slot] = to
	return out
}

func foxDraws(t *testing.T, r *pvp.Rules, pool []int, safe int, seed [2]uint64) []foxDraw {
	rng := rand.New(rand.NewPCG(seed[0], seed[1]))
	front := slices.Index(r.Numbers, r.GuardSeat)
	if front < 0 || safe == front {
		t.Fatal("invalid guard or rear seat")
	}
	out := make([]foxDraw, 100)
	for i := range out {
		d := &out[i]
		d.team = rng.Perm(len(pool))[:len(r.Default.Team)]
		for j, p := range d.team {
			d.team[j] = pool[p]
		}
		d.cells[0] = rng.Perm(len(r.Numbers))[:len(d.team)]
		d.slot = i % len(d.team)
		// Protect all guard-eligible heroes, including those off seat 1.
		for n := 0; r.Heroes[d.team[d.slot]].Guard; n++ {
			if n >= len(d.team) {
				t.Fatal("no replaceable slot")
			}
			d.slot = (d.slot + 1) % len(d.team)
		}
		d.guard = -1
		for j, id := range d.team {
			if !r.Heroes[id].Guard {
				continue
			}
			if d.cells[0][j] == front {
				d.guard = j
				break
			}
			// Otherwise the fastest available guard, ties by display number.
			if d.guard < 0 || cmp.Or(cmp.Compare(r.Heroes[id].Speed, r.Heroes[d.team[d.guard]].Speed), cmp.Compare(r.Numbers[d.cells[0][d.guard]], r.Numbers[d.cells[0][j]])) > 0 {
				d.guard = j
			}
		}
		d.cells[1] = d.cells[0]
		if d.guard >= 0 {
			d.cells[1] = foxMove(d.cells[0], d.guard, front)
		}
		d.cells[2] = foxMove(d.cells[1], d.slot, safe)
		if d.guard >= 0 && d.cells[2][d.guard] != front {
			t.Fatal("guard displaced")
		}
	}
	return out
}

type foxResult struct {
	win, first, cast, fellBeforeCast, guarded bool
	open, procs, rounds                       int
}

func foxFight(t *testing.T, tb *Tables, kits map[int]Bonus, f pvp.Formation, id, slot, region, tier int, key string) foxResult {
	var out foxResult
	tb.Five.Lab.Observe = func(x pvp.RosterFrame) {
		out.procs = x.Procs[0]
		if len(x.Opened) > 0 {
			if id == 0 || len(x.Opened) != 1 || x.Opened[0] != id || out.open != 0 {
				t.Fatal("incorrect awakening", x.Opened)
			}
			out.open = x.Round
		}
	}
	b := tb.SimulateFive(key, f.Team, f.Cells, region, tier, kits)
	tb.Five.Lab.Observe = nil
	if len(b.Units) != 6 || len(b.Events) == 0 || b.RoundLimit != 20 || b.Units[5].Name != "九尾狐" ||
		!slices.Equal(b.Team, f.Team) || !slices.Equal(b.Cells, f.Cells) {
		t.Fatal("unexpected fox encounter", f)
	}
	out.win = b.Win
	out.rounds = b.Events[len(b.Events)-1].Round
	seen := false
	for _, e := range b.Events {
		if e.Hero == f.Team[slot] && e.Kind == "ultimate" {
			out.cast = true
		}
		if e.Hero != -1 {
			continue
		}
		if !seen {
			seen = true
			out.first, out.guarded = e.Target == f.Team[slot], e.Guard
		}
		if !out.cast && e.Target == f.Team[slot] && len(e.Hits) > 0 && e.Hits[len(e.Hits)-1].HP == 0 {
			out.fellBeforeCast = true
		}
	}
	if !seen || out.rounds > 20 || out.open == 0 && out.procs > 0 {
		t.Fatal("invalid fox result", out)
	}
	return out
}

type foxStats struct {
	games, wins, changed, first, guarded, cast, fell, opened, third, effective, r20 int
	rescued, reversed, stepRescued, stepReversed                                    int
	firstLoss, firstRescue, firstReversal                                           string
}

func (s *foxStats) add(key string, x, raw, prior foxResult, changed bool) {
	s.games++
	if changed {
		s.changed++
	}
	if x.first {
		s.first++
	}
	if x.guarded {
		s.guarded++
	}
	if x.cast {
		s.cast++
	}
	if x.fellBeforeCast {
		s.fell++
	}
	if x.open > 0 {
		s.opened++
	}
	if x.open == 3 {
		s.third++
	}
	if x.procs > 0 {
		s.effective++
	}
	if x.rounds == 20 {
		s.r20++
	}
	if x.win {
		s.wins++
		if !raw.win {
			s.rescued++
			if s.firstRescue == "" {
				s.firstRescue = key
			}
		}
		if !prior.win {
			s.stepRescued++
		}
	} else {
		if s.firstLoss == "" {
			s.firstLoss = key
		}
		if raw.win {
			s.reversed++
			if s.firstReversal == "" {
				s.firstReversal = key
			}
		}
		if prior.win {
			s.stepReversed++
		}
	}
}

func TestRosterFox(t *testing.T) {
	tb := rosterTables(t)
	const region, tier = 4, 2
	last := foxLastCell(tb, region)
	if tb.Five.Numbers[last] != 9 || tb.Jade.Thresholds[2] != 6 || tb.Jade.Sets[tb.Jade.StarterSet].Name != "凝霜" ||
		crc32.ChecksumIEEE([]byte("a"))&1 == crc32.ChecksumIEEE([]byte("d"))&1 {
		t.Fatal("fox fixture changed")
	}
	var pool []int
	for id := range ledgerTables(t).Five.Heroes {
		pool = append(pool, id)
	}
	slices.Sort(pool)
	gear := modeGear{"base6", 0, balanceKit(t, tb, balanceTier{pieces: tb.Jade.Thresholds[2]}, tb.Jade.StarterSet)}
	write := rosterCSV(t, "fox", "seed", "stream", "holdout", "id", "group", "layout", "games", "wins", "changedFromRandom", "guardFirst", "testedTargetFirst", "testedDiedBeforeUlt", "testedCast", "opened", "r3", "effective", "r20", "rescued", "reversed", "stepRescued", "stepReversed", "firstLoss", "firstRescue", "firstReversal")
	holdout := [2]uint64{681737, 89707}
	if slices.Contains(evaluationSeeds(tb.Five), holdout) {
		t.Fatal("fox holdout was reused")
	}
	for _, seed := range append(slices.Clone(modeSeeds), holdout) {
		draws := foxDraws(t, tb.Five, pool, last, seed)
		for _, id := range modeIDs {
			var stats [3][3]foxStats
			for i, d := range draws {
				group := 1
				if d.guard < 0 {
					group = 2
				}
				f := modeParty(pvp.Formation{Team: d.team, Cells: d.cells[0]}, id, d.slot)
				local, kits := gear.freeze(t, tb, f)
				for _, key := range []string{"a", "d"} {
					var outcomes [3]foxResult
					for j, cells := range d.cells {
						f.Cells = cells
						x := foxFight(t, local, kits, f, id, d.slot, region, tier, key)
						outcomes[j] = x
						changed := !slices.Equal(cells, d.cells[0])
						if (!changed && x != outcomes[0]) || (j > 0 && x.guarded != (d.guard >= 0)) || (j == 2 && x.first) {
							t.Fatal("targeting or repeat drift", seed, i, key, id, j, x)
						}
						for _, g := range []int{0, group} {
							stats[g][j].add(fmt.Sprintf("%d/%s", i, key), x, outcomes[0], outcomes[max(j-1, 0)], changed)
						}
					}
				}
			}
			for g, group := range []string{"all", "withGuard", "noGuard"} {
				for j, layout := range []string{"random", "guard", "guardRear"} {
					s := stats[g][j]
					if s.wins != stats[g][0].wins+s.rescued-s.reversed || s.wins != stats[g][max(0, j-1)].wins+s.stepRescued-s.stepReversed ||
						stats[0][j].games != 2*len(draws) || stats[0][j].games != stats[1][j].games+stats[2][j].games {
						t.Fatal("unpaired result", seed, id, group, layout)
					}
					write(seed[0], seed[1], seed == holdout, id, group, layout, s.games, s.wins, s.changed, s.guarded, s.first, s.fell, s.cast, s.opened, s.third, s.effective, s.r20, s.rescued, s.reversed, s.stepRescued, s.stepReversed, s.firstLoss, s.firstRescue, s.firstReversal)
				}
			}
		}
	}
}
