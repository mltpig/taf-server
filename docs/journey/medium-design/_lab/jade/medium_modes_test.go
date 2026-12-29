package jade

import (
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"taf-server/internal/pvp"
	"testing"
)

func labStory(t *testing.T, tb *Tables, stage int, f pvp.Formation, mode string, tier labTier) pvp.Battle {
	r := tb.Five
	var b pvp.Battle
	var err error
	var gear Equipment
	if mode == "hard" {
		r = r.WithGrowth(f.Team, func(int) int { return tier.bp })
		r, b, err = r.StartRematch(stage, f)
		kits := map[int]Bonus{}
		for i, id := range f.Team {
			set := 0
			if tier.name == "asura6" {
				set = 6
			}
			kits[id] = tier.sets[set][i]
		}
		gear = tb.FreezeEquipment(f.Team, kits)
	} else {
		b, err = r.StartStory(stage, f)
	}
	if err != nil {
		t.Fatal(err)
	}
	for b.Reason == "pending" {
		var orders [2]pvp.Order
		if mode == "old" {
			orders[1] = r.StoryOrder(stage, &b)
		}
		if gear != nil {
			err = r.ResolveEquippedStory(stage, &b, orders, [2]bool{}, gear.Move)
		} else {
			err = r.ResolveStory(stage, &b, orders, [2]bool{})
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return b
}

func TestMediumLabStory(t *testing.T) {
	tb := mediumTables(t)
	base := ledgerTables(t)
	write := labCSV(t, "story", "mode", "tier", "team", "stage", "win", "rounds", "openRound", "living", "hp", "winningEdits", "firstWinningEdit")
	tiers := labTiers(t, tb)
	asura := tiers[2]
	asura.name = "asura6"
	tiers = append(tiers, asura)
	for _, mode := range []string{"old", "normal", "hard"} {
		for k, tier := range tiers {
			if k > 0 && mode != "hard" {
				continue
			}
			for _, tag := range []string{"default", "gu", "zhu"} {
				if mode == "old" && tag != "default" {
					continue
				}
				table := tb
				if mode == "old" {
					table = base
				}
				f := tb.Five.Default
				if tag == "gu" {
					f = labForm(tb.Five, 10007)
				}
				if tag == "zhu" {
					f = labForm(tb.Five, 10006)
				}
				wins, flipped := 0, 0
				for stage := range pvp.StoryStages() {
					b := labStory(t, table, stage, f, mode, tier)
					living, hp := 0, 0
					for _, u := range b.Units {
						if u.ID > 0 && u.HP > 0 {
							living++
							hp += u.HP
						}
					}
					edits, first := -1, ""
					if b.Winner == 0 {
						wins++
					} else if mode != "old" {
						// 5x4 empty destinations and 10 transpositions. Each trial starts afresh.
						edits = 0
						for i, from := range f.Cells {
							for to := range tb.Five.Numbers {
								j := slices.Index(f.Cells, to)
								if j >= 0 && j <= i {
									continue
								}
								alt := f
								alt.Cells = slices.Clone(f.Cells)
								alt.Cells[i] = to
								if j >= 0 {
									alt.Cells[j] = from
								}
								if labStory(t, table, stage, alt, mode, tier).Winner == 0 {
									edits++
									if first == "" {
										first = fmt.Sprintf("%d>%d", tb.Five.Numbers[from], tb.Five.Numbers[to])
									}
								}
							}
						}
						if edits > 0 {
							flipped++
						}
					}
					write(mode, tier.name, tag, stage+1, b.Winner == 0, len(b.Rounds), b.Channel[0].OpenRound, living, hp, edits, first)
				}
				t.Logf("story %s %s %s wins=%d recoverable=%d", mode, tier.name, tag, wins, flipped)
			}
		}
	}
}

func TestMediumLabHunt(t *testing.T) {
	tb := mediumTables(t)
	r := tb.Five
	var roster []int
	for id := range r.Heroes {
		if id != r.Lab.Hero.ID {
			roster = append(roster, id)
		}
	}
	slices.Sort(roster)
	tierMax := labTiers(t, tb)[2]
	write := labCSV(t, "hunt", "region", "tier", "gear", "team", "games", "wins", "open", "killsBeforeR3", "P50WinMs", "P90WinMs", "P50AllMs", "P90AllMs")
	n := 200
	if os.Getenv("MEDIUM_PROBE") == "1" {
		n = 10
	}
	for region := range tb.Hunts {
		for tier := range tb.Abyss.Tiers {
			for _, kit := range []balanceTier{{tag: "bare"}, {tag: "basic2", pieces: 2}, {tag: "basic4", pieces: 4}, {tag: "basic6", pieces: 6},
				{tag: "full6", pieces: 6, grade: len(tb.Jade.Grades) - 1, level: len(tb.Jade.Cost), bp: tierMax.bp}} {
				for _, with := range []bool{false, true} {
					var times, wins []int
					open, fast := 0, 0
					rng := rand.New(rand.NewPCG(311, 966))
					for sample := range n {
						ids := rng.Perm(len(roster))[:5]
						for i, id := range ids {
							ids[i] = roster[id]
						}
						cells := rng.Perm(9)[:5]
						if with {
							j := sample % 5
							if r.Numbers[cells[j]] == r.GuardSeat && r.Heroes[ids[j]].Guard {
								j = (j + 1) % 5
							}
							ids[j] = r.Lab.Hero.ID
						}
						local := *tb
						local.Five = r.WithGrowth(ids, func(int) int { return kit.bp })
						bonuses := frostKit(tb, ids, kit.pieces, kit.grade, kit.level)
						r.Lab.Observe = func(x pvp.ChannelFrame) { open += len(x.Opened) }
						for _, seed := range []string{"a", "d"} {
							b := local.SimulateFive(seed, ids, cells, region, tier, bonuses)
							if len(b.Events) == 0 || b.RoundLimit != 20 || b.Events[len(b.Events)-1].Round > 20 {
								t.Fatal("hunt failed")
							}
							times = append(times, b.DurationMs)
							if b.Win {
								wins = append(wins, b.DurationMs)
								if b.Events[len(b.Events)-1].Round < 3 {
									fast++
								}
							}
						}
					}
					if !with && open != 0 {
						t.Fatal("no caster")
					}
					write(region+1, tier+1, kit.tag, map[bool]string{true: "jiang", false: "none"}[with], len(times), len(wins), open, fast, labQuantile(wins, 50), labQuantile(wins, 90), labQuantile(times, 50), labQuantile(times, 90))
				}
			}
		}
	}
}
