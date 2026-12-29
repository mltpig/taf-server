package jade

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"taf-server/internal/pvp"
	"taf-server/internal/roster"
)

func mediumTables(t *testing.T) *Tables {
	t.Helper()
	tb := ledgerTables(t)
	rules, err := pvp.MediumRules(tb.Five, os.Getenv("MEDIUM_DIR"))
	if err != nil {
		t.Fatal(err)
	}
	tb.Five = rules
	return tb
}

func labCSV(t *testing.T, name string, header ...string) func(...any) {
	t.Helper()
	f, err := os.Create(filepath.Join(os.Getenv("MEDIUM_DIR"), name+".csv"))
	if err != nil {
		t.Fatal(err)
	}
	w := csv.NewWriter(f)
	t.Cleanup(func() {
		w.Flush()
		if err := w.Error(); err != nil {
			t.Error(err)
		}
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := w.Write(header); err != nil {
		t.Fatal(err)
	}
	return func(row ...any) {
		t.Helper()
		if len(row) != len(header) {
			t.Fatal(name, "wrong column count", row)
		}
		fields := make([]string, len(row))
		for i, v := range row {
			fields[i] = fmt.Sprint(v)
		}
		if err := w.Write(fields); err != nil {
			t.Fatal(err)
		}
	}
}

func labForm(r *pvp.Rules, mate int) pvp.Formation {
	return pvp.Formation{Team: []int{10002, 10010, 10001, r.Lab.Hero.ID, mate}, Cells: []int{5, 4, 1, 0, 6}, Spirit: 1}
}

func TestMediumLabHanjiang(t *testing.T) {
	tb := mediumTables(t)
	r := tb.Five
	type sample struct {
		Mate        int
		Seed        string
		Team, Cells []int
		Win         bool
		DurationMs  int
		Frames      []pvp.ChannelFrame
	}
	var all []sample
	for _, mate := range []int{10007, 10006} {
		f := labForm(r, mate)
		for _, seed := range []string{"a", "d"} {
			s := sample{Mate: mate, Seed: seed, Team: f.Team, Cells: f.Cells}
			r.Lab.Observe = func(x pvp.ChannelFrame) { s.Frames = append(s.Frames, x) }
			b := tb.SimulateFive(seed, f.Team, f.Cells, 0, 0, nil)
			s.Win, s.DurationMs = b.Win, b.DurationMs
			all = append(all, s)
			if !b.Win || len(s.Frames) < 15 || s.Frames[5].Value[0] != 48 || s.Frames[11].Value[0] != 96 ||
				len(s.Frames[12].Opened) != 1 || s.Frames[12].Grant != 0 {
				t.Fatal("charge timeline", mate, seed, s.Frames)
			}
			surges := 0
			for _, x := range s.Frames {
				if x.Round != 3 || x.Actor != -1 {
					continue
				}
				surges++
				t.Logf("mate=%d seed=%s openBy=%d surge=%d absorbed=%d hp=%d duration=%d", mate, seed, s.Frames[12].Actor, x.Damage, x.Absorbed, x.HP, b.DurationMs)
				if x.Damage+x.Absorbed != 578 {
					t.Fatal("surge changed")
				}
				if seed == "a" {
					if mate == 10007 && (x.Damage != 418 || x.Absorbed != 160) || mate == 10006 && (x.Damage != 578 || x.Absorbed != 0) {
						t.Fatal("demo drift")
					}
				} else if (mate == 10007 && x.Absorbed != 320) || (mate == 10006 && x.Absorbed != 160) {
					t.Fatal("tie drift")
				}
			}
			if surges != 1 {
				t.Fatal("missing surge")
			}
		}
	}
	data, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(os.Getenv("MEDIUM_DIR"), "hanjiang.json"), append(data, '\n'), 0644); err != nil {
		t.Fatal(err)
	}
}

type labTier struct {
	name string
	bp   int
	sets [][]Bonus
}

func labTiers(t *testing.T, tb *Tables) []labTier {
	cfg := roster.Config()
	var out []labTier
	for _, tier := range []balanceTier{
		{tag: "bare"},
		{tag: "basic4", pieces: 4},
		{tag: "full6", grade: len(tb.Jade.Grades) - 1, level: len(tb.Jade.Cost), pieces: 6, bp: len(cfg.Costs) * cfg.StepBP * cfg.Steps},
	} {
		k := labTier{name: tier.tag, bp: tier.bp}
		for idx := range tb.Jade.Sets {
			k.sets = append(k.sets, balanceKit(t, tb, tier, idx))
		}
		out = append(out, k)
	}
	return out
}

// The same mix is reused for the replaced seat and follows that side across swaps.
func (tier labTier) kits(f pvp.Formation, offset int) map[int]Bonus {
	out := map[int]Bonus{}
	for i, id := range f.Team {
		out[id] = tier.sets[(offset+i)%len(tier.sets)][i]
	}
	return out
}

type labScore struct {
	win                                                             int
	rounds, opened, cast, granted, absorbed, earlyDead, grantedOnce int
	capped                                                          bool
}

func labGame(t *testing.T, tb *Tables, pair [2]pvp.Formation, tiers [2]labTier, index, reverse, side, priority int) labScore {
	r := tb.Five
	if side == 1 {
		pair[0], pair[1] = pair[1], pair[0]
	}
	b, err := r.Start(pair, priority)
	if err != nil {
		t.Fatal(err)
	}
	growth := pvp.DuelGrowth{}
	equips := Equipment{}
	for s, f := range pair {
		k := tiers[s^side]
		for id, h := range tb.FreezeDuel(f.Team, k.kits(f, index+5*(s^side^reverse)), s == 1) {
			equips[id] = h
			growth[id] = k.bp
		}
	}
	if err := r.ApplyOpening(&b, growth); err != nil {
		t.Fatal(err)
	}
	var score labScore
	id := r.Lab.Hero.ID * (1 - 2*side)
	for b.Reason == "pending" {
		if err := r.ResolveDuel(&b, [2]pvp.Order{}, [2]bool{}, [32]byte{}, growth, equips.Move); err != nil {
			t.Fatal(err)
		}
		score.granted += b.Channel[side].Granted
		for _, e := range b.Rounds[len(b.Rounds)-1].Events {
			if e.Hero == id && e.Kind == "ultimate" {
				score.cast = 1
			}
			if (e.Target > 0) == (side == 0) {
				for _, h := range e.Hits {
					score.absorbed += h.Absorbed
				}
			}
		}
	}
	score.opened = b.Channel[side].OpenRound
	for _, u := range b.Units {
		if u.ID == id && u.HP == 0 && score.opened == 0 && !r.Lab.NoField {
			score.earlyDead = 1
		}

	}
	if score.granted > 0 {
		score.grantedOnce = 1
	}
	score.win = b.Winner
	if score.win >= 0 {
		score.win ^= side
	}
	score.rounds = len(b.Rounds)
	score.capped = b.Reason == "limit"
	return score
}

func labQuantile(v []int, p int) int {
	if len(v) == 0 {
		return 0
	}
	slices.Sort(v)
	return v[(len(v)*p-1)/100]
}

func TestMediumLabDuel(t *testing.T) {
	// Generate the reference pool before installing the candidate.
	base := ledgerTables(t)
	tb := mediumTables(t)
	r := tb.Five
	tiers := labTiers(t, tb)
	write := labCSV(t, "duel", "seed", "case", "A", "B", "games", "Awin", "draw", "AwinsWithPriority", "AwinsWithoutPriority", "priorityWins", "openedA", "round3A", "castA", "killedBeforeFieldA", "gamesGrantedA", "grantedA", "absorbedA", "gamesAbsorbedA", "P50", "P90", "limit", "AwinRate")
	original := *r.Lab
	n := 600
	probe := os.Getenv("MEDIUM_PROBE") == "1"
	if probe {
		n = 80
	}
	for _, seed := range [][2]uint64{{12547, 173}, {20261227, 753}, {91003, 2281}} {
		if probe && seed[0] != 12547 {
			break
		}
		pairs := balanceTeams(base.Five, n, rand.New(rand.NewPCG(seed[0], seed[1])))
		for _, scenario := range []string{"none", "jiang", "noField", "both", "noneSplit", "jiangSplit", "bothSplit", "exposed", "guardOff", "doubleShield", "noGuardBonus", "fullVsBare", "bareVsFull", "controlFullVsBare", "starsOnly", "controlStarsOnly"} {
			for k, tier := range tiers {
				vs := tier
				switch scenario {
				case "starsOnly", "controlStarsOnly":
					if k != 0 {
						continue
					}
					tier.name = "stars"
					tier.bp = tiers[2].bp
				case "bareVsFull":
					if k != 0 {
						continue
					}
					vs = tiers[2]
				case "fullVsBare", "controlFullVsBare":
					if k != 2 {
						continue
					}
					vs = tiers[0]
				}
				*r.Lab = original
				r.Lab.NoField = scenario == "noField"
				r.Lab.SplitTies = scenario == "noneSplit" || scenario == "jiangSplit" || scenario == "bothSplit"
				if scenario != "doubleShield" {
					r.Lab.Hero.RoundCapBP = r.Lab.Hero.DuelCapBP
				}
				if scenario == "noGuardBonus" {
					r.Lab.Rule.Guard = 0
				}
				var wins, draws, first, open, r3, cast, early, paid, granted, absorbed, used, limit, adv int
				var rounds []int
				for i, source := range pairs {
					for reverse := range 2 {
						pair := [2]pvp.Formation{source[reverse], source[1-reverse]}
						// Default seats have four non-guards followed by the only guard.
						for s := range 2 {
							if scenario == "none" || scenario == "noneSplit" || scenario == "controlFullVsBare" || scenario == "controlStarsOnly" || (s == 1 && scenario != "both" && scenario != "bothSplit") {
								continue
							}
							pair[s].Team = slices.Clone(pair[s].Team)
							slot := (i + (s ^ reverse)) % 4
							pair[s].Team[slot] = r.Lab.Hero.ID
							if scenario == "exposed" || scenario == "guardOff" {
								pair[s].Cells = slices.Clone(pair[s].Cells)
								if scenario == "guardOff" {
									pair[s].Cells[4] = 4
								} else {
									pair[s].Cells[slot], pair[s].Cells[4] = pair[s].Cells[4], pair[s].Cells[slot]
								}
							}
						}
						for priority := range 2 {
							var previous labScore
							for side := range 2 {
								x := labGame(t, tb, pair, [2]labTier{tier, vs}, i, reverse, side, priority^side)
								if side == 1 && previous != x {
									t.Fatal("seat changed outcome", i, scenario, previous, x)
								}
								previous = x
								if x.win == 0 {
									wins++
									if priority == 0 {
										adv++
									}
								}
								if x.win < 0 {
									draws++
								}
								if x.win == priority {
									first++
								}
								if x.opened > 0 {
									open++
								}
								if x.opened == 3 {
									r3++
								}
								cast += x.cast
								early += x.earlyDead
								paid += x.grantedOnce
								granted += x.granted
								absorbed += x.absorbed
								if x.absorbed > 0 {
									used++
								}
								if x.capped {
									limit++
								}
								rounds = append(rounds, x.rounds)
							}
						}
					}
				}
				total := len(rounds)
				if (scenario == "none" || scenario == "both" || scenario == "noneSplit" || scenario == "bothSplit") && wins*2+draws != total {
					t.Fatal("asymmetric baseline")
				}
				if (scenario == "none" || scenario == "noneSplit" || scenario == "noField") && (open+absorbed+granted != 0) {
					t.Fatal("field leakage")
				}
				pct := fmt.Sprintf("%.2f", 100*float64(wins)/float64(total))
				write(seed, scenario, tier.name, vs.name, total, wins, draws, adv, wins-adv, first, open, r3, cast, early, paid, granted, absorbed, used, labQuantile(rounds, 50), labQuantile(rounds, 90), limit, pct)
				t.Logf("%d %s %s/%s %s%% open=%d early=%d used=%d / %d", seed[0], scenario, tier.name, vs.name, pct, open, early, used, total)
			}
		}
	}
}

// Find a concrete counterexample with unchanged gear and opening priority.
// This deliberately selects an illustrative reversal, never a rate sample.
func TestMediumLabEarly(t *testing.T) {
	tb := mediumTables(t)
	r := tb.Five
	tier := labTiers(t, tb)[2]
	f := labForm(r, 10007)
	// Full six-piece Asura includes an echo and a finite follow-up.
	kits := map[int]Bonus{}
	for i, id := range f.Team {
		kits[id] = tier.sets[6][i]
	}
	local := *tb
	local.Five = r.WithGrowth(f.Team, func(int) int { return tier.bp })
	var boss []pvp.ChannelFrame
	r.Lab.Observe = func(x pvp.ChannelFrame) { boss = append(boss, x) }
	hunt := local.SimulateFive("a", f.Team, f.Cells, 0, 0, kits)
	if !hunt.Win || len(boss) == 0 || boss[len(boss)-1].Round >= 3 || slices.ContainsFunc(boss, func(x pvp.ChannelFrame) bool { return len(x.Opened) != 0 }) {
		t.Fatal("expected early kill", hunt.Win, hunt.DurationMs, boss)
	}
	type example struct {
		Pair           [2]pvp.Formation
		Winner, Rounds int
		ThroughR3      []pvp.ChannelFrame
	}
	r.Lab.Hero.RoundCapBP = r.Lab.Hero.DuelCapBP
	pairs := balanceTeams(ledgerTables(t).Five, 600, rand.New(rand.NewPCG(12547, 173)))
	for i, pair := range pairs {
		slot := i % 4
		pair[0].Team[slot] = r.Lab.Hero.ID
		var examples []example
		for test := range 2 {
			if test == 1 {
				cells := slices.Clone(pair[0].Cells)
				cells[slot], cells[4] = cells[4], cells[slot]
				pair[0].Cells = cells
			}
			e := example{Pair: pair}
			r.Lab.Observe = func(x pvp.ChannelFrame) {
				if x.Round <= 3 {
					e.ThroughR3 = append(e.ThroughR3, x)
				}
			}
			x := labGame(t, tb, pair, [2]labTier{tier, tier}, i, 0, 0, 0)
			if (test == 0 && (x.opened != 3 || x.win != 0 || x.absorbed == 0)) || (test == 1 && (x.earlyDead != 1 || x.win != 1)) {
				break
			}
			e.Winner, e.Rounds = x.win, x.rounds
			examples = append(examples, e)
		}
		if len(examples) != 2 {
			continue
		}
		data, err := json.MarshalIndent(map[string]any{"duelIndex": i, "duel": examples, "boss": boss}, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(os.Getenv("MEDIUM_DIR"), "early.json"), append(data, '\n'), 0644); err != nil {
			t.Fatal(err)
		}
		t.Logf("early kill pair=%d, boss duration=%d", i, hunt.DurationMs)
		return
	}
	t.Fatal("no illustrative reversal")
}
