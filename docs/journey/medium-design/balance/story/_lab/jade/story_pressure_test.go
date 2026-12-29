package jade

import (
	"math/rand/v2"
	"os"
	"slices"
	"testing"

	"taf-server/internal/pvp"
	"taf-server/internal/roster"
)

type dragonTuning struct{ Stage, AttackPct, GuardPct int }

func TestBalanceStoryDragons(t *testing.T) {
	tb := mediumTables(t)
	var bands []pvp.AutoBand
	var cfg []dragonTuning
	readStudy(t, "tbautoband", &bands)
	readStudy(t, "tbautodragon", &cfg)
	chosen := cfg[0]
	stage := chosen.Stage - 1
	r, err := tb.Five.AutoStage(stage, bands[len(bands)-1], pvp.Reaction{}, false)
	if err != nil {
		t.Fatal(err)
	}
	boards := routeBoards(r, false)
	write := labCSV(t, "dragons", "stage", "attackPct", "guardPct", "wins", "trials", "selected")
	f := r.Default
	for _, pair := range [][2]int{{r.Story.Pct, r.Story.AltPct}, {25, 30}, {20, 25}, {15, 20}, {10, 15}} {
		r.Story.Pct, r.Story.AltPct = pair[0], pair[1]
		wins := 0
		for _, cells := range boards {
			f.Cells = cells
			if fullTrial(t, r, stage, f, nil).Winner == 0 {
				wins++
			}
		}
		write(stage+1, pair[0], pair[1], wins, len(boards), pair[0] == chosen.AttackPct && pair[1] == chosen.GuardPct)
		t.Logf("dragons %v %d/%d", pair, wins, len(boards))
	}
}

// For each tier, hold the hero, position, level and substat rolls fixed.
// Change the hard-mode jade adapter only. Include every echo carrier.
func TestBalanceStorySets(t *testing.T) {
	tb := mediumTables(t)
	var jade []hardJade
	var bands []pvp.AutoBand
	var reactions []pvp.Reaction
	readStudy(t, "tbhardjade", &jade)
	readStudy(t, "tbautoband", &bands)
	readStudy(t, "tbreaction", &reactions)
	rows := map[int]pvp.Reaction{}
	for _, row := range reactions {
		rows[row.Stage] = row
	}
	if len(jade) != 1 || jade[0].MultiBP <= 0 || jade[0].Echo4BP <= 0 || jade[0].Echo6BP <= 0 || len(tb.Jade.Sets) != 10 {
		t.Fatal("set inputs changed")
	}
	write := labCSV(t, "sets", "setID", "set", "echoTier", "variant", "trials", "wins", "early24", "late26", "defaultWins", "capped")
	f := tb.Five.Default
	boards := routeBoards(tb.Five, false)[1:]
	rand.New(rand.NewPCG(49017, 901)).Shuffle(len(boards), func(i, j int) { boards[i], boards[j] = boards[j], boards[i] })
	n := 60
	if os.Getenv("MEDIUM_PROBE") == "1" {
		n = 12
	}
	boards = append([][]int{slices.Clone(f.Cells)}, boards[:n]...)
	cfg := roster.Config()
	var budgetWins []int
	for set, definition := range tb.Jade.Sets {
		echoTier := 0
		for _, e := range definition.Effects {
			if e.Mode == "echo" {
				echoTier = e.Pieces
			}
		}
		for _, variant := range []string{"original", "budget", "maxOriginal", "maxBudget"} {
			maxed := variant == "maxOriginal" || variant == "maxBudget"
			if maxed && os.Getenv("MEDIUM_PROBE") == "1" {
				continue
			}
			base := tb.Five
			used := boards
			if maxed {
				base = base.WithGrowth(f.Team, func(int) int { return len(cfg.Costs) * cfg.StepBP * cfg.Steps })
				used = boards[:1]
			}
			seen, wins, early, def, capped, start := 0, 0, 0, 0, 0, 0
			for _, band := range bands {
				spec := balanceTier{pieces: band.Pieces, grade: band.Grade, level: band.Level}
				if maxed {
					spec = balanceTier{pieces: 6, grade: len(tb.Jade.Grades) - 1, level: len(tb.Jade.Cost)}
				}
				kit := balanceKit(t, tb, spec, set)
				items := map[int]Bonus{}
				for i, id := range f.Team {
					items[id] = kit[i]
				}
				gear := tb.FreezeEquipment(f.Team, items)
				if variant == "budget" || variant == "maxBudget" {
					gear = jade[0].freeze(tb, f.Team, items)
					if echoTier > 0 && spec.pieces >= echoTier && gear[f.Team[0]].EchoBP == 0 {
						t.Fatal("echo not budgeted", set)
					}
				}
				for stage := start; stage < band.UntilStage; stage++ {
					r, err := base.AutoStage(stage, band, rows[stage+1], true)
					if err != nil {
						t.Fatal(err)
					}
					for i, cells := range used {
						f.Cells = cells
						result := fullTrial(t, r, stage, f, gear)
						seen++
						if result.Round == r.RoundLimit {
							capped++
						}
						if result.Winner == 0 {
							wins++
							if i == 0 {
								def++
							}
							if stage < 24 {
								early++
							}
						}
					}
				}
				start = band.UntilStage
			}
			if variant == "budget" {
				budgetWins = append(budgetWins, wins)
			}
			write(set, definition.Name, echoTier, variant, seen, wins, early, wins-early, def, capped)
			t.Logf("set %s %s %d/%d early%d late%d", definition.Name, variant, wins, seen, early, wins-early)
		}
	}
	if n == 60 && (slices.Max(budgetWins)-slices.Min(budgetWins))*100 > (n+1)*len(pvp.StoryStages())*5 {
		t.Fatal("hard set spread exceeds five points", budgetWins)
	}
}
