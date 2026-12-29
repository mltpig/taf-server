package jade

import (
	"fmt"
	"os"
	"slices"
	"testing"
)

type sweepTotals struct {
	wins, teams, limits, guardWins, innateWins, closedWins, lossesOnUpgrade int
}

func (n *sweepTotals) record(b Battle, guard, innate, wonPrevious bool) {
	if b.Reason == "limit" {
		n.limits++
	}
	if !b.Win {
		if wonPrevious {
			n.lossesOnUpgrade++
		}
		return
	}
	n.wins++
	if guard {
		n.guardWins++
	}
	if innate {
		n.innateWins++
	}
	if !slices.ContainsFunc(b.Events, func(a Attack) bool { return a.Hero > 0 && a.Tactic.Open }) {
		n.closedWins++
	}
}

// Count a team once per stage and version even if several spirits win.
func sweepRegion(t *testing.T, old, now *Tables, region, tier, step int) {
	var counts [2][3]sweepTotals
	var seen, runs, guarded, innate int
	plan := presetStrategy(now, "auto", now.Battle.Intents[region].Skills...)
	w := now.Battle.Wards[region]
	eachAbyssParty(now, w, func(team []int) {
		seen++
		if (seen-1)%step != 0 {
			return
		}
		squad := w
		squad.Team = team
		heroes := now.lineup(team, w.Cells, 1, region)[:len(team)]
		guard := now.Battle.sentinel(heroes) != nil
		kits := []map[int]Bonus{nil, frostKit(now, team, 2, 0, 0), frostKit(now, team, 4, 0, 0)}
		var passed [2][3]bool
		for _, sp := range now.Battle.Spirits {
			runs++
			squad.Spirit = sp.ID
			// Classify the lineup at full strength without a spell. Every
			// run still starts cold and can gain or lose auras mid-battle.
			open := now.Battle.status(heroes, team, region, sp.ID).Open
			if open {
				innate++
			}
			if guard {
				guarded++
			}
			for version, tb := range []*Tables{old, now} {
				won := false
				for stage, kit := range kits {
					b := playAbyss(t, tb, region, tier, squad, kit, plan)
					n := &counts[version][stage]
					n.record(b, guard, open, won)
					won = b.Win
					if won && !passed[version][stage] {
						passed[version][stage] = true
						n.teams++
					}
				}
			}
		}
	})
	for version, stages := range counts {
		for stage, n := range stages {
			t.Logf("%s t%d v%d pieces%d wins=%d/%d teams=%d limit=%d guard=%d/%d innate=%d/%d closedWins=%d lossesOnUpgrade=%d",
				now.Battle.Lords[region].Name, tier, version, 2*stage, n.wins, runs, n.teams, n.limits, n.guardWins, guarded, n.innateWins, innate, n.closedWins, n.lossesOnUpgrade)
			if version == 1 && n.closedWins != 0 {
				t.Errorf("won without opening the ward at stage %d", stage)
			}
		}
	}
	bare, pair, proc := counts[1][0], counts[1][1], counts[1][2]
	if proc.teams < 2 || proc.wins == runs || proc.wins < pair.wins || pair.wins < bare.wins {
		t.Error("expected multiple builds, meaningful growth and active counters")
	}
	if step == 1 && proc.lossesOnUpgrade >= counts[0][2].lossesOnUpgrade {
		t.Error("four-piece reversals did not improve")
	}
}

// Every 32nd combination is a quick deterministic regression. JADE_SWEEP=all
// evaluates all C(19,4) squads, including those using a spell to open the ward.
func TestAbyssBalanceSweep(t *testing.T) {
	if testing.Short() {
		t.Skip("roster sweep")
	}
	old, now := beforeTuning(t), fourSeatBalanceTables(t)
	step := 32
	if os.Getenv("JADE_SWEEP") == "all" {
		step = 1
	}
	for region := range now.Battle.Wards {
		for _, tier := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s/tier%d", now.Battle.Lords[region].Name, tier), func(t *testing.T) {
				t.Parallel()
				sweepRegion(t, old, now, region, tier, step)
			})
		}
	}
}

// Keep team order, gear, spirit and spells fixed. Every permutation of four
// distinct cells is valid, including an empty guard seat.
func TestAbyssBalancePositions(t *testing.T) {
	if testing.Short() || os.Getenv("JADE_SWEEP") != "all" {
		t.Skip("set JADE_SWEEP=all for the full board sweep")
	}
	old, now := beforeTuning(t), fourSeatBalanceTables(t)
	for r, w := range now.Battle.Wards {
		t.Run(now.Battle.Lords[r].Name, func(t *testing.T) {
			t.Parallel()
			plan := presetStrategy(now, "auto", now.Battle.Intents[r].Skills...)
			kit := frostKit(now, w.Team, 4, 0, 0)
			for _, tier := range []int{1, 2} {
				var wins [2][2]int
				var samples [2]int
				for n := range 9 * 9 * 9 * 9 {
					w.Cells = []int{n % 9, n / 9 % 9, n / 81 % 9, n / 729}
					if !now.ValidCells(w.Cells) {
						continue
					}
					bucket := 0
					if now.Battle.Numbers[w.Cells[0]] == now.Battle.GuardSeat {
						bucket = 1
					}
					samples[bucket]++
					for v, tb := range []*Tables{old, now} {
						if playAbyss(t, tb, r, tier, w, kit, plan).Win {
							wins[v][bucket]++
						}
					}
				}
				t.Logf("%s t%d [off-seat,guard] %v -> %v of %v", now.Battle.Lords[r].Name, tier, wins[0], wins[1], samples)
				if samples != [2]int{2688, 336} || wins[1][1] == 0 || w.Trait == "guard" && wins[1][0] != 0 {
					t.Error("unexpected board coverage or ineffective guard seat")
				}
			}
		})
	}
}
