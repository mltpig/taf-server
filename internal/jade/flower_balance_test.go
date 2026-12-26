package jade

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"taf-server/internal/pvp"
)

const flowerHero = 10025

type flowerResult struct {
	win                 bool
	charges, immunities int
}

type flowerPair struct {
	games, gained, lost                                  int
	wins, charged, immune, multiple, charges, immunities [2]int
}

// Count a passive accumulation or immunity once per enemy cast, independent
// of the number of beats, and only for the positively signed Tang Xiaoman.
func (r *flowerResult) observe(target int, meter *int, immune bool) {
	if target != flowerHero {
		return
	}
	if meter != nil {
		r.charges++
	}
	if immune {
		r.immunities++
	}
}

func (p *flowerPair) record(results [2]flowerResult) {
	p.games++
	if results[0].win && !results[1].win {
		p.lost++
	}
	if !results[0].win && results[1].win {
		p.gained++
	}
	for i, r := range results {
		if r.win {
			p.wins[i]++
		}
		if r.charges > 0 {
			p.charged[i]++
		}
		if r.immunities > 0 {
			p.immune[i]++
		}
		if r.immunities > 1 {
			p.multiple[i]++
		}
		p.charges[i] += r.charges
		p.immunities[i] += r.immunities
	}
}

func (p flowerPair) report(t *testing.T, name string) {
	t.Helper()
	if p.games == 0 || p.wins[1]-p.wins[0] != p.gained-p.lost {
		t.Fatalf("%s invalid sample: %+v", name, p)
	}
	n := float64(p.games)
	rates := func(v [2]int) string { return fmt.Sprintf("%.2f%%→%.2f%%", 100*float64(v[0])/n, 100*float64(v[1])/n) }
	t.Logf("%s n=%d 胜率=%s (%+d胜，转胜%d/转非胜%d) 有积势=%s 有免疫=%s 免疫/场=%.3f→%.3f 累计积势=%v 免疫=%v 至少两次免疫的场次=%v",
		name, p.games, rates(p.wins), p.gained-p.lost, p.gained, p.lost, rates(p.charged), rates(p.immune),
		float64(p.immunities[0])/n, float64(p.immunities[1])/n, p.charges, p.immunities, p.multiple)
}

func flowerFormation(rng *rand.Rand, roster []int, include bool) pvp.Formation {
	team := rng.Perm(len(roster))[:5]
	for i, x := range team {
		team[i] = roster[x]
	}
	if include {
		team[rng.IntN(5)] = flowerHero
	}
	return pvp.Formation{Team: team, Cells: rng.Perm(9)[:5]}
}

// Pick a single legal script for all four guardians and both passive rules.
// After casualties diverge, a shared target must be alive in every unfinished
// battle. If none is available, everyone passes rather than changing targets.
func flowerOrders(rng *rand.Rand, rules *pvp.Rules, battles [][2]pvp.Battle, teams [2]pvp.Formation) [2]pvp.Order {
	var orders [2]pvp.Order
	for seat := range orders {
		i := rng.IntN(len(rules.Skills) + 1)
		if i == len(rules.Skills) {
			continue
		}
		skill := rules.Skills[i]
		side := seat
		if skill.Aim == "enemy" {
			side = 1 - seat
		}
	targets:
		for _, idx := range rng.Perm(len(teams[side].Team)) {
			o := pvp.Order{Skill: skill.ID, Target: teams[side].Team[idx]}
			if side == 1 {
				o.Target = -o.Target
			}
			for i := range battles {
				for j := range battles[i] {
					b := &battles[i][j]
					if b.Reason == "pending" && !rules.ValidOrder(b, seat, o) {
						continue targets
					}
				}
			}
			orders[seat] = o
			break
		}
	}
	return orders
}

func flowerDuels(t *testing.T, tables [2]*Tables, roster []int, samples int) {
	t.Helper()
	r := tables[1].Five
	rng := rand.New(rand.NewPCG(10025, 5))
	var all, lotus, other flowerPair
	for sample := range samples {
		teams := [2]pvp.Formation{flowerFormation(rng, roster, true), flowerFormation(rng, roster, false)}
		teams[1].Spirit = r.Spirits[sample%len(r.Spirits)].ID
		for priority := range 2 {
			ordersRNG := rand.New(rand.NewPCG(uint64(sample), 10025))
			battles := make([][2]pvp.Battle, len(r.Spirits))
			for i, s := range r.Spirits {
				teams[0].Spirit = s.ID
				for j, tb := range tables {
					b, err := tb.Five.Start(teams, priority)
					if err != nil {
						t.Fatal(err)
					}
					battles[i][j] = b
				}
			}
			for range r.RoundLimit {
				orders := flowerOrders(ordersRNG, r, battles, teams)
				pending := false
				for i := range battles {
					for j, tb := range tables {
						b := &battles[i][j]
						if b.Reason != "pending" {
							continue
						}
						if err := tb.Five.Resolve(b, orders, [2]bool{}, [32]byte{}); err != nil {
							t.Fatal(err)
						}
						pending = pending || b.Reason == "pending"
					}
				}
				if !pending {
					break
				}
			}
			for i, s := range r.Spirits {
				var pair [2]flowerResult
				for j, b := range battles[i] {
					if b.Reason == "pending" {
						t.Fatal("duel did not settle")
					}
					pair[j].win = b.Winner == 0
					for _, round := range b.Rounds {
						for _, a := range round.Events {
							pair[j].observe(a.Target, a.TargetMeter, a.Immune)
						}
					}
				}
				all.record(pair)
				if s.Effect == "immune" {
					lotus.record(pair)
				} else {
					other.record(pair)
				}
			}
		}
	}
	all.report(t, "5v5 全部")
	lotus.report(t, "5v5 免疫守护")
	other.report(t, "5v5 其余三种守护等权")
}

func flowerHunts(t *testing.T, tables [2]*Tables, roster []int, samples int) {
	t.Helper()
	tb := tables[1]
	rng := rand.New(rand.NewPCG(10025, 1))
	pieces := []int{0, 2, 4, 6}
	totals := make([]flowerPair, len(pieces))
	tiers := make([][]flowerPair, len(pieces))
	for i := range tiers {
		tiers[i] = make([]flowerPair, len(tb.Abyss.Tiers))
	}
	for range samples {
		f := flowerFormation(rng, roster, true)
		for i, count := range pieces {
			kits := frostKit(tb, f.Team, count, 0, 0)
			for region := range tb.Hunts {
				for tier := range tb.Abyss.Tiers {
					for _, seed := range []string{"a", "d"} {
						var pair [2]flowerResult
						for j, v := range tables {
							b := v.SimulateFive(seed, f.Team, f.Cells, region, tier, kits)
							if len(b.Events) == 0 {
								t.Fatal("empty hunt")
							}
							pair[j].win = b.Win
							for _, a := range b.Events {
								pair[j].observe(a.Target, a.TargetMeter, a.Immune)
							}
						}
						tiers[i][tier].record(pair)
						totals[i].record(pair)
					}
				}
			}
		}
	}
	for i, n := range pieces {
		totals[i].report(t, fmt.Sprintf("深渊 %d件", n))
		for tier, p := range tiers[i] {
			p.report(t, fmt.Sprintf("深渊 %d件 tier%d", n, tier))
		}
		if totals[i].charges[0] != 0 {
			t.Fatal("single boss cannot satisfy repeatHit")
		}
	}
}

// go test ./internal/jade -run '^TestFlowerBalance$' -count=1 -v
// Compare a frozen legacy passive with the live table, on private copies.
// No account, production snapshot, jade inventory or global rule is edited.
func TestFlowerBalance(t *testing.T) {
	old, now := ledgerTables(t), ledgerTables(t)
	h := old.Five.Heroes[flowerHero]
	if h.Passive == nil || h.Passive.Condition != "afterBloom" || h.Passive.Effect != "immune" {
		t.Fatal("expected new Flower Field config")
	}
	p := *h.Passive
	p.Condition, p.Initial, p.Gain, p.Threshold = "repeatHit", 30, 35, 0
	p.Hint = "本轮已被命中后再受击"
	h.Passive, h.Meter = &p, p.Initial
	old.Five.Heroes[flowerHero] = h
	var roster []int
	for id := range now.Five.Heroes {
		if id != flowerHero {
			roster = append(roster, id)
		}
	}
	slices.Sort(roster)
	duels, hunts := 4, 2
	if testing.Verbose() && !testing.Short() {
		duels, hunts = 600, 100
	}
	t.Logf("旧→新 %+v → %+v", p, *now.Five.Heroes[flowerHero].Passive)
	pair := [2]*Tables{old, now}
	flowerDuels(t, pair, roster, duels)
	flowerHunts(t, pair, roster, hunts)
}
