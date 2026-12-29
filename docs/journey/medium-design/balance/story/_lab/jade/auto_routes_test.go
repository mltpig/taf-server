package jade

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"taf-server/internal/pvp"
)

func readStudy(t *testing.T, name string, dst any) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(os.Getenv("MEDIUM_DIR"), name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, dst); err != nil {
		t.Fatal(err)
	}
}

type hardJade struct{ ID, MultiBP, Echo4BP, Echo6BP int }

// Freeze the same equipment and cooldowns. In hard mode only, assign one
// budget to a multi-hit tier instead of multiplying the budget by its length.
func (c hardJade) freeze(tb *Tables, team []int, items map[int]Bonus) Equipment {
	eq := tb.FreezeEquipment(team, items)
	for _, id := range team {
		h := eq[id]
		for i := range h.Extra {
			e := &h.Extra[i]
			if e.Kind == "jade" && e.Beats > 1 {
				den := e.Beats * 10000
				e.Damage = (e.Damage*c.MultiBP + den/2) / den
			}
		}
		if h.Echo {
			for _, move := range items[id].Effects {
				if move.Mode == "echo" {
					h.EchoBP = c.Echo4BP
					if move.Pieces == 6 {
						h.EchoBP = c.Echo6BP
					}
				}
			}
		}
	}
	return eq
}

type storyOutcome struct {
	Winner, Round, AllyHP, FoeHP, Alive int
}

func fullTrial(t *testing.T, r *pvp.Rules, stage int, f pvp.Formation, gear Equipment) storyOutcome {
	r.Auto.Events = r.Auto.Events[:0]
	var b pvp.Battle
	var err error
	if gear == nil {
		b, err = r.StartStory(stage, f)
	} else {
		r, b, err = r.StartRematch(stage, f)
		gear = gear.FreshDuel()
	}
	if err != nil {
		t.Fatal(err)
	}
	for b.Reason == "pending" {
		if gear == nil {
			err = r.ResolveStory(stage, &b, [2]pvp.Order{}, [2]bool{})
		} else {
			err = r.ResolveEquippedStory(stage, &b, [2]pvp.Order{}, [2]bool{}, gear.Move)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	out := storyOutcome{Winner: b.Winner, Round: len(b.Rounds)}
	for _, u := range b.Units {
		if u.ID > 0 {
			out.AllyHP += u.HP
			if u.HP > 0 {
				out.Alive++
			}
		} else {
			out.FoeHP += u.HP
		}
	}
	return out
}

// The starter formation has guard last. Keep that hero in seat 1, permute
// four allies over eight unoccupied cells. Sort by edit count before looking
// for the shortest change, so a first win is easy to reproduce by hand.
func routeBoards(r *pvp.Rules, probe bool) [][]int {
	var boards [][]int
	var place func([]int)
	place = func(cells []int) {
		if len(cells) == 4 {
			boards = append(boards, append(slices.Clone(cells), 5))
			return
		}
		for i := range 9 {
			if i != 5 && !slices.Contains(cells, i) {
				place(append(cells, i))
			}
		}
	}
	place(nil)
	cost := func(pair []int) int {
		n := 0
		for i, c := range pair {
			if r.Default.Cells[i] != c {
				n++
			}
		}
		return n
	}
	rand.New(rand.NewPCG(28033, 177)).Shuffle(len(boards), func(i, j int) { boards[i], boards[j] = boards[j], boards[i] })
	if probe {
		boards = append(boards[:140], r.Default.Cells)
	}
	slices.SortStableFunc(boards, func(a, b []int) int { return cost(a) - cost(b) })
	return boards
}

func TestBalanceStoryRoutes(t *testing.T) {
	tb := mediumTables(t)
	var jade []hardJade
	readStudy(t, "tbhardjade", &jade)
	var dragon []struct{ Stage, AttackPct, GuardPct int }
	readStudy(t, "tbautodragon", &dragon)
	var bands []pvp.AutoBand
	var rows []pvp.Reaction
	readStudy(t, "tbautoband", &bands)
	readStudy(t, "tbreaction", &rows)
	if len(bands) != 9 || len(rows) != 10 {
		t.Fatal("expected nine bands and ten mechanisms")
	}
	byStage := map[int]pvp.Reaction{}
	for _, row := range rows {
		if row.Stage < 1 || row.Stage > 50 || row.Name == "" || row.Hint == "" || row.Counter == "" || byStage[row.Stage].Stage != 0 {
			t.Fatal(row)
		}
		byStage[row.Stage] = row
	}
	probe := os.Getenv("MEDIUM_PROBE") == "1"
	boards := routeBoards(tb.Five, probe)
	if !probe && len(boards) != 1680 {
		t.Fatal("wrong board count")
	}
	starter := labCSV(t, "starter", "stage", "team", "cells", "spirit", "winner", "rounds", "survivors", "remainingHP")
	route := labCSV(t, "routes", "stage", "stageName", "mode", "set", "pieces", "grade", "level", "HPpct", "damagePct", "defaultWin", "wins", "trials", "winningCells", "rounds", "survivors", "remainingHP")
	evidence := labCSV(t, "reactions", "stage", "key", "mode", "trials", "triggered", "changedEnd", "flipped", "exampleCells", "firstRound", "unit", "deltaOrFallback", "winner", "rounds", "hp", "enemyHP", "disabledWinner", "disabledRounds", "disabledHP", "disabledEnemyHP")
	for _, set := range []int{-1, 0, 1} {
		mode := "normal"
		setName := "none"
		hard := set >= 0
		if hard {
			mode = "hard"
			setName = tb.Jade.Sets[set].Name
		}
		prev, baseWins, totalWins := 0, 0, 0
		for _, band := range bands {
			var gear Equipment
			hp, dmg := band.NormalHpPct, band.NormalDamagePct
			pieces, grade, level := 0, 0, 0
			if band.UntilStage <= prev || band.HardHpPct <= hp || band.HardDamagePct <= dmg {
				t.Fatal("invalid band", band)
			}
			if hard {
				hp, dmg = band.HardHpPct, band.HardDamagePct
				pieces, grade, level = band.Pieces, band.Grade, band.Level
				kit := balanceKit(t, tb, balanceTier{pieces: pieces, grade: grade, level: level}, set)
				items := map[int]Bonus{}
				for i, id := range tb.Five.Default.Team {
					items[id] = kit[i]
				}
				gear = jade[0].freeze(tb, tb.Five.Default.Team, items)
			}
			var counts []int
			for stage := prev; stage < band.UntilStage; stage++ {
				row := byStage[stage+1]
				r, err := tb.Five.AutoStage(stage, band, row, hard)
				if err != nil {
					t.Fatal(err)
				}
				off, err := tb.Five.AutoStage(stage, band, pvp.Reaction{}, hard)
				if err != nil {
					t.Fatal(err)
				}
				if !hard && stage+1 == dragon[0].Stage {
					if r.Story.Key != "dragons" {
						t.Fatal("dragon stage changed")
					}
					r.Story.Pct, r.Story.AltPct = dragon[0].AttackPct, dragon[0].GuardPct
				}
				if !hard && stage < 2 {
					for _, trial := range []pvp.Formation{r.Default, labForm(r, 10006), labForm(r, 10007)} {
						out := fullTrial(t, r, stage, trial, nil)
						starter(stage+1, trial.Team, trial.Cells, trial.Spirit, out.Winner, out.Round, out.Alive, out.AllyHP)
						if out.Winner != 0 {
							t.Fatal("starter loan lost", stage+1, trial)
						}
					}
				}
				var first, example, comparison storyOutcome
				var cue pvp.ReactionEvent
				var chosen, exampleCells []int
				var base bool
				wins, triggered, changed, flips := 0, 0, 0, 0
				f := r.Default
				for i, cells := range boards {
					f.Cells = cells
					x := fullTrial(t, r, stage, f, gear)
					if x.Winner == 0 {
						if i == 0 {
							base = true
							baseWins++
						}
						if wins == 0 {
							chosen, first = cells, x
						}
						wins++
					}
					if row.Stage != 0 {
						y := fullTrial(t, off, stage, f, gear)
						if len(r.Auto.Events) > 0 {
							triggered++
						}
						if x != y {
							if len(r.Auto.Events) == 0 {
								t.Fatal("unaccounted state change", stage+1)
							}
							changed++
							if x.Winner != y.Winner {
								flips++
							}
							if exampleCells == nil || flips == 1 && x.Winner != y.Winner {
								exampleCells, example, comparison, cue = cells, x, y, r.Auto.Events[0]
							}
						}
					}
				}
				if row.Stage != 0 {
					if changed == 0 || triggered == 0 || (!probe && flips == 0) {
						t.Errorf("ineffective reaction %s %s", row.Key, setName)
					}
					evidence(stage+1, row.Key, setName, len(boards), triggered, changed, flips, exampleCells, cue.Round, cue.Target, cue.Value, example.Winner, example.Round, example.AllyHP, example.FoeHP, comparison.Winner, comparison.Round, comparison.AllyHP, comparison.FoeHP)
				}
				if !probe && (wins == 0 || !hard && stage < 2 && !base) {
					t.Errorf("unreachable %s stage %d", setName, stage+1)
				}
				totalWins += wins
				counts = append(counts, wins)
				route(stage+1, pvp.StoryStages()[stage].Name, mode, setName, pieces, grade, level, hp, dmg, base, wins, len(boards), chosen, first.Round, first.Alive, first.AllyHP)
			}
			t.Logf("%s %02d-%02d %v/%d", setName, prev+1, band.UntilStage, counts, len(boards))
			prev = band.UntilStage
		}
		if prev != len(pvp.StoryStages()) {
			t.Fatal("bands do not cover stages")
		}
		t.Logf("%s default %d/50 across guard positions %s", setName, baseWins, fmt.Sprintf("%.1f%%", float64(totalWins)*100/float64(prev*len(boards))))
	}
}
