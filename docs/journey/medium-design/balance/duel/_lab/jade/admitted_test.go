package jade

import (
	"fmt"
	"os"
	"slices"
	"testing"

	"taf-server/internal/pvp"
)

// Extend exactly the same streams beyond the initial 4k/6k/8k pairs. Reuse the
// admission result across layouts: neither the dummy nor an item's probe
// reads cells. Never filter on the result of a fight.
func TestBalanceDuelAdmitted(t *testing.T) {
	if os.Getenv("MEDIUM_PROBE") == "1" {
		t.Skip("full-run only")
	}
	raw := mediumTables(t)
	config := loadCandidates(t)
	c := config["trial"]
	earlier := config["linear"]
	// The control must change only the curvature. Reusing the same combat
	// snapshot for it is then intentional.
	linear := c
	linear.ID, linear.FrontBP = "linear", 0
	if linear != earlier {
		t.Fatal("linear comparison changes unrelated coefficients")
	}
	tb := c.bind(raw)
	roster := ledgerTables(t).Five
	tiers := duelTiers(t, raw)
	gate := studyBand{rules: rawBand(t, raw.Five)}
	const n = 50000
	type row struct {
		seed       [2]uint64
		mode, a, b string
		first      int
		early, all [2]duelAggregate
		linearWins [2]int
	}
	var rows []*row
	t.Run("extend", func(t *testing.T) {
		for _, seed := range duelStreams() {
			pairs := buildPairs(roster, n, seed, "default")
			spread := buildPairs(roster, n, seed, "spread")
			for _, test := range [][3]string{{"none", "full6", "midMix"}, {"jiang", "full6", "midMix"}, {"jiang", "midMix", "full6"}} {
				x := &row{seed: seed, mode: test[0], a: test[1], b: test[2], first: duelPairsPerStream(seed)}
				rows = append(rows, x)
				t.Run(fmt.Sprint(len(rows)), func(t *testing.T) {
					t.Parallel()
					both := [2]labTier{tiers[x.a], tiers[x.b]}
					for i, src := range pairs {
						for rev := range 2 {
							pair := [2]pvp.Formation{src[rev], src[1-rev]}
							if x.mode == "jiang" {
								pair[0].Team = slices.Clone(pair[0].Team)
								pair[0].Team[(i+rev)%4] = tb.Five.Lab.Hero.ID
							}
							if gate.eligible(raw, pair, both, i, rev) >= 3 {
								continue
							}
							for l := range 2 {
								if l == 1 {
									pair[0].Cells = spread[i][rev].Cells
									pair[1].Cells = spread[i][1-rev].Cells
								}
								for pr := range 2 {
									r := playBalanced(t, tb, c, pair, both, i, rev, 0, pr, false)
									x.all[l].add(r, pr, false)
									before := playBalanced(t, tb, earlier, pair, both, i, rev, 0, pr, false)
									if before.win == 0 {
										x.linearWins[l]++
									}
									if i < x.first {
										x.early[l].add(r, pr, false)
									}
								}
							}
						}
					}
				})
			}
		}
	})
	if t.Failed() {
		return
	}
	write := labCSV(t, "admitted", "seed", "stream", "layout", "mode", "a", "b", "pairs", "originalEligible", "originalWins", "eligible", "wins", "priorityWins", "limit", "linearWins")
	for _, x := range rows {
		for l, k := range []string{"default", "spread"} {
			u, r := x.early[l], x.all[l]
			write(x.seed[0], x.seed[1], k, x.mode, x.a, x.b, n, u.games, u.win, r.games, r.win, r.first, r.cap, x.linearWins[l])
			t.Logf("extend %d %s %s %s %d %d %.3f", x.seed[0], x.mode, x.a, k, r.games, r.win, rate(r.win, r.games))
			if r.games < 16000 || r.cap*100 >= r.games || r.first*100 < 47*r.games || r.first*100 > 53*r.games || r.win*100 < 45*r.games || r.win*100 > 55*r.games {
				t.Errorf("eligible %d %s %s %s %.3f", x.seed[0], x.mode, x.a, k, rate(r.win, r.games))
			}
		}
	}
}
