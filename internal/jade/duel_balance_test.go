package jade

import (
	"math/rand/v2"
	"os"
	"slices"
	"testing"

	"taf-server/internal/pvp"
	"taf-server/internal/roster"
)

// Fix the lineups, seating and substat rolls across all scenarios. Only
// the named gear changes. Map iteration must not affect the random sample.
func balanceTeams(r *pvp.Rules, n int, rng *rand.Rand) [][2]pvp.Formation {
	var guards, others []int
	for id, h := range r.Heroes {
		if h.Guard {
			guards = append(guards, id)
		} else {
			others = append(others, id)
		}
	}
	slices.Sort(guards)
	slices.Sort(others)
	draw := func() pvp.Formation {
		team := make([]int, len(r.Default.Team))
		order := rng.Perm(len(others))
		next := 0
		for i, cell := range r.Default.Cells {
			if r.Numbers[cell] == r.GuardSeat {
				team[i] = guards[rng.IntN(len(guards))]
				continue
			}
			team[i] = others[order[next]]
			next++
		}
		return pvp.Formation{Team: team, Cells: r.Default.Cells, Spirit: r.Spirits[rng.IntN(len(r.Spirits))].ID}
	}
	pairs := make([][2]pvp.Formation, n)
	for i := range pairs {
		pairs[i] = [2]pvp.Formation{draw(), draw()}
	}
	return pairs
}

type balanceTier struct {
	tag                      string
	grade, level, bp, pieces int
	mixed                    bool
}

// Slots after the four-piece bonus can be a distinct two-piece set.
// Two-piece bonuses use a common coefficient. Capture it via Bonuses
// and FreezeDuel, without duplicating the production combat formula.
func balanceKit(t *testing.T, tb *Tables, tier balanceTier, set int) []Bonus {
	cfg := tb.Jade
	d := &Ledger{Next: 1}
	team := tb.Five.Default.Team
	for i, id := range team {
		for slot := range tier.pieces {
			item := Jade{Owner: id, Set: set, Slot: slot, Grade: tier.grade, Level: tier.level}
			if tier.mixed && slot >= cfg.Thresholds[1] {
				item.Set = (set + 1) % len(cfg.Sets)
			}
			for k := range cfg.Grades[tier.grade].Sub {
				item.Sub = append(item.Sub, (slot+i+k)%len(cfg.Stats))
				item.Roll = append(item.Roll, cfg.Boost)
			}
			for k := range tier.level / cfg.BoostEvery {
				item.Roll[(slot+k)%len(item.Roll)] += cfg.Boost
			}
			d.add(item)
		}
	}
	if err := tb.CheckItems(d.Bag); err != nil {
		t.Fatal(err)
	}
	kits := tb.Bonuses(d)
	bySeat := make([]Bonus, len(team))
	for i, id := range team {
		bySeat[i] = kits[id]
	}
	return bySeat
}

func balanceOrder(b *pvp.Battle, side int, skill pvp.Skill) pvp.Order {
	if skill.ID == 0 || b.Mana[side] < skill.Cost {
		return pvp.Order{}
	}
	var low, target int
	for _, u := range b.Units {
		if (u.ID < 0) == (side == 0) && u.HP > 0 && (target == 0 || u.HP < low) {
			low, target = u.HP, u.ID
		}
	}
	return pvp.Order{Skill: skill.ID, Target: target}
}

func balanceGame(t *testing.T, tb *Tables, pair [2]pvp.Formation, starter, swap, bp int, gear [2][]Bonus, skill pvp.Skill) (int, int) {
	r := tb.Five
	b, err := r.Start(pair, starter)
	if err != nil {
		t.Fatal(err)
	}
	growth := pvp.DuelGrowth{}
	equips := Equipment{}
	for side, f := range pair {
		bonuses := make(map[int]Bonus, len(f.Team))
		for i, id := range f.Team {
			bonuses[id] = gear[side^swap][i]
		}
		for id, h := range tb.FreezeDuel(f.Team, bonuses, side == 1) {
			equips[id] = h
			growth[id] = bp
		}
	}
	if err := r.ApplyOpening(&b, growth); err != nil {
		t.Fatal(err)
	}
	for b.Reason == "pending" {
		orders := [2]pvp.Order{balanceOrder(&b, 0, skill), balanceOrder(&b, 1, skill)}
		if err := r.ResolveDuel(&b, orders, [2]bool{}, [32]byte{}, growth, equips.Move); err != nil {
			t.Fatal(err)
		}
	}
	return b.Winner, len(b.Rounds)
}

// TAF_DUEL_BALANCE=1 selects the full deterministic sample for the tuning
// report. Use "holdout" only after freezing the tuning parameters. The
// default smoke test still covers every set and loadout tier.
func TestDuelSetBalance(t *testing.T) {
	tb := ledgerTables(t)
	cfg := tb.Jade
	r := tb.Five
	n := 600
	rng := rand.New(rand.NewPCG(12547, 173))
	switch os.Getenv("TAF_DUEL_BALANCE") {
	case "":
		n = 4
	case "1":
	case "holdout":
		rng = rand.New(rand.NewPCG(20261226, 53))
	default:
		t.Fatal("TAF_DUEL_BALANCE must be 1, holdout or unset")
	}
	pairs := balanceTeams(r, n, rng)
	var focus pvp.Skill
	for _, skill := range r.Skills {
		if skill.Mode == "focus" {
			focus = skill
		}
	}
	if focus.ID == 0 || len(cfg.Sets) != 10 || cfg.Sets[0].Name != "凝霜" {
		t.Fatal("balance baseline changed")
	}
	stars := roster.Config()
	maxBP := len(stars.Costs) * stars.StepBP * stars.Steps
	maxGrade, maxLevel := len(cfg.Grades)-1, len(cfg.Cost)
	four, six := cfg.Thresholds[1], cfg.Thresholds[2]
	tiers := []balanceTier{
		{"basic4", 0, 0, 0, four, false},
		{"basic6", 0, 0, 0, six, false},
		{"full6", maxGrade, maxLevel, maxBP, six, false},
		{"basic4+2", 0, 0, 0, six, true},
		{"full4+2", maxGrade, maxLevel, maxBP, six, true},
	}
	total, first, limits, ties, cells, inRange := 0, 0, 0, 0, 0, 0
	for _, tier := range tiers {
		baseline := tier
		baseline.mixed = false
		frost := balanceKit(t, tb, baseline, 0)
		for i, set := range cfg.Sets {
			gear := [2][]Bonus{balanceKit(t, tb, tier, i), frost}
			for _, skill := range []pvp.Skill{{Mode: "hold"}, focus} {
				wins, draws, capped, priorityWins := 0, 0, 0, 0
				rounds := make([]int, 0, 4*n)
				for _, pair := range pairs {
					for starter := range 2 {
						for swap := range 2 {
							winner, count := balanceGame(t, tb, pair, starter, swap, tier.bp, gear, skill)
							if count < 1 || count > r.RoundLimit {
								t.Fatal("invalid rounds", count)
							}
							if winner == swap {
								wins++
							}
							if winner < 0 {
								draws++
							}
							if winner == starter {
								priorityWins++
							}
							if count == r.RoundLimit {
								capped++
							}
							rounds = append(rounds, count)
						}
					}
				}
				slices.Sort(rounds)
				games := len(rounds)
				if i == 0 && !tier.mixed && wins*2+draws != games {
					t.Fatal("asymmetric identical-kit control")
				}
				total += games
				first += priorityWins
				limits += capped
				ties += draws
				cells++
				if 100*wins >= 45*games && 100*wins <= 55*games {
					inRange++
				}
				t.Logf("%s %s %s %d/%d %.2f%% rounds=%d/%d/%d draws=%d cap=%d priority=%d",
					tier.tag, set.Name, skill.Mode, wins, games, float64(wins)*100/float64(games),
					rounds[(games-1)/10], rounds[(games-1)/2], rounds[(games*9-1)/10], draws, capped, priorityWins)
			}
		}
	}
	if n == 600 {
		t.Logf("games=%d in[45%%,55%%]=%d/%d priority=%d (%.2f%%) draws=%d atLimit=%d", total, inRange, cells, first, float64(first)*100/float64(total), ties, limits)
	}
}
