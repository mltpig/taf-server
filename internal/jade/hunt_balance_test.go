package jade

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// Run each formation with both ways of breaking the opening speed tie.
// The same team, positions and jade rolls are used for both difficulty
// changes and equipment changes. No inventories or settlement are written.
func TestHuntBalance(t *testing.T) {
	tb := ledgerTables(t)
	var roster []int
	for id := range tb.Five.Heroes {
		roster = append(roster, id)
	}
	slices.Sort(roster)
	for region, hunt := range tb.Hunts {
		rng := rand.New(rand.NewPCG(311, 966))
		var wins [3][4]int
		for n := 0; n < 202; n++ {
			team, cells := hunt.Team, hunt.Cells
			if n == 1 {
				team, cells = tb.Five.Default.Team, tb.Five.Default.Cells
			}
			if n > 1 {
				ids := rng.Perm(len(roster))[:len(hunt.Team)]
				for i, id := range ids {
					ids[i] = roster[id]
				}
				team, cells = ids, rng.Perm(9)[:len(ids)]
			}
			for k, count := range []int{0, 2, 4, 6} {
				kits := frostKit(tb, team, count, 0, 0)
				for _, seed := range []string{"a", "d"} {
					for tier := range tb.Abyss.Tiers {
						b := tb.SimulateFive(seed, team, cells, region, tier, kits)
						if len(b.Events) == 0 || len(b.Units) != 6 || b.Spirit != 0 || b.Strategy != nil || b.Decision != nil || b.RoundLimit != 20 {
							t.Fatal("invalid report")
						}
						if !b.Win && ((n <= 1 && tier == 0 && count == 0) ||
							(n == 0 && ((tier == 1 && count == 2) || (tier == 2 && count == 6)))) {
							t.Fatalf("area %d team %d seed %s tier %d pieces %d failed: %s", region, n, seed, tier, count, outcome(b))
						}
						if n <= 1 && seed == "a" {
							t.Logf("area=%d team=%d tier=%d pieces=%d %s", region, n, tier, count, outcome(b))
						}
						if n > 1 && b.Win {
							wins[tier][k]++
						}
					}
				}
			}
		}
		t.Logf("area=%d wins per 400 [0/2/4/6 pieces]: %v", region, wins)
	}
}
