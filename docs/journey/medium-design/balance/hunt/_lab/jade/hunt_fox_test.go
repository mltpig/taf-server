package jade

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// All swap choices use only information available in the original formation.
func TestBalanceHuntFox(t *testing.T) {
	tb := mediumTables(t)
	r := tb.Five
	s := loadHuntSchedule(t, r)
	pool := huntPool(r)
	write := labCSV(t, "fox", "sample", "policy", "games", "wins", "gainedVsNone", "lostVsNone", "movedGuardTeams", "brokenComboTeams", "opened", "repeatWinP50", "repeatWinP90")
	const region, tier = 4, 2
	for _, seed := range [][2]uint64{{311, 966}, {33117, 891}, {80427, 521}, {46113, 719}} {
		for _, policy := range []string{"none", "rotate", "slow", "pairSlow", "near", "far", "lowHP", "guard-none", "guard-rotate", "guard-far"} {
			rng := rand.New(rand.NewPCG(seed[0], seed[1]))
			var group timeGroup
			var gains, losses, broken, moved int
			rule, seatGuard := strings.CutPrefix(policy, "guard-")
			for i := range 200 {
				squad, cells := huntDraw(rng, pool)
				paired := map[int]bool{}
				for _, pair := range tb.Progression.Pairs {
					if slices.Contains(squad, pair[0]) && slices.Contains(squad, pair[1]) {
						paired[pair[0]], paired[pair[1]] = true, true
					}
				}
				protected := func(j int) bool { return r.Numbers[cells[j]] == r.GuardSeat && r.Heroes[squad[j]].Guard }
				if seatGuard {
					cell := slices.Index(r.Numbers, r.GuardSeat)
					occupant := slices.Index(cells, cell)
					if occupant < 0 || !protected(occupant) {
						for j, id := range squad {
							if !r.Heroes[id].Guard {
								continue
							}
							if occupant >= 0 {
								cells[occupant] = cells[j]
							}
							cells[j] = cell
							moved++
							break
						}
					}
				}
				prefer := func(j, k int) bool {
					a, b := r.Heroes[squad[j]], r.Heroes[squad[k]]
					// Boss in the centre lane targets 1,4,7,2,3,5,6,8,9 in that order.
					order := []int{1, 4, 7, 2, 3, 5, 6, 8, 9}
					rank := func(i int) int { return slices.Index(order, r.Numbers[cells[i]]) }
					switch rule {
					case "near":
						return rank(j) < rank(k)
					case "far":
						return rank(j) > rank(k)
					case "lowHP":
						return a.HP < b.HP
					case "pairSlow":
						if paired[a.ID] != paired[b.ID] {
							return !paired[a.ID]
						}
					}
					return a.Speed < b.Speed
				}
				base := slices.Clone(squad)
				if rule != "none" {
					slot := i % len(squad)
					if protected(slot) {
						slot = (slot + 1) % len(squad)
					}
					if rule != "rotate" {
						for j := range squad {
							if !protected(j) && prefer(j, slot) {
								slot = j
							}
						}
					}
					if paired[squad[slot]] {
						broken++
					}
					squad[slot] = r.Lab.Hero.ID
				}
				before := frostKit(tb, base, 6, 0, 0)
				after := frostKit(tb, squad, 6, 0, 0)
				for _, id := range []string{"a", "d"} {
					old := tb.SimulateFive(id, base, cells, region, tier, before)
					b := tb.SimulateFive(id, squad, cells, region, tier, after)
					if !old.Win && b.Win {
						gains++
					}
					if old.Win && !b.Win {
						losses++
					}
					next, full := s.replay(b, true)
					s.check(t, b, next, full)
					group.add(b, next, full)
				}
			}
			p, q := labQuantile(group.wins, 50), labQuantile(group.wins, 90)
			write(seed[0], policy, len(group.repeat), len(group.wins), gains, losses, moved, broken, group.opened, p, q)
			if p < 18000 || p > 22000 || q > 26000 {
				t.Fatal("fox timing", seed[0], policy, p, q)
			}
		}
	}
}
