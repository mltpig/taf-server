package jade

import (
	"math/rand/v2"
	"os"
	"slices"
	"testing"

	"taf-server/internal/pvp"
	"taf-server/internal/roster"
)

// Craft every slot once. Keep every roll and strengthen the very same item
// through the bands. Spending is accounted in a disposable in-memory ledger.
func TestBalanceStoryCraft(t *testing.T) {
	tb := mediumTables(t)
	var jade []hardJade
	var bands []pvp.AutoBand
	var rows []pvp.Reaction
	readStudy(t, "tbhardjade", &jade)
	readStudy(t, "tbautoband", &bands)
	readStudy(t, "tbreaction", &rows)
	reactions := map[int]pvp.Reaction{}
	for _, row := range rows {
		reactions[row.Stage] = row
	}
	boards := routeBoards(tb.Five, false)
	f := tb.Five.Default
	cfg := roster.Config()
	for _, id := range f.Team {
		if !slices.Contains(cfg.Pool, id) || !slices.Contains(slices.Concat(cfg.Starters, cfg.StorySupport), id) {
			t.Fatal("requires unavailable starter or recruit", id)
		}
	}
	write := labCSV(t, "craft", "seed", "set", "stage", "pieces", "level", "dustSpent", "tried", "winningCells", "rounds", "remainingHP")
	defer func() { storyPermutation = rand.Perm }()
	for seed := uint64(1); seed <= 6; seed++ {
		if seed > 1 && os.Getenv("MEDIUM_PROBE") == "1" {
			break
		}
		for _, set := range []int{0, 1} {
			storyPermutation = rand.New(rand.NewPCG(27001, seed)).Perm
			grade := 0
			if tb.Jade.Grades[grade].Sub != 1 || !slices.Contains(tb.Abyss.Regions[set].Sets, set) || tb.Abyss.Tiers[0].Weights[grade] <= 0 {
				t.Fatal("craft test no longer models the shallow-region grade")
			}
			d := &Ledger{Next: 1}
			spent, prev, pieces := 0, 0, 0
			for _, band := range bands {
				if band.Grade != grade || band.Pieces < pieces {
					t.Fatal("not monotonic", band)
				}
				for slot := pieces; slot < band.Pieces; slot++ {
					for _, id := range f.Team {
						cost := tb.Jade.Grades[grade].Price
						d.Dust += cost
						spent += cost
						if !tb.Apply(d, Action{Op: "craft", Set: &set, Slot: &slot, Grade: &grade}) || !tb.Apply(d, Action{Op: "equip", UID: d.Next - 1, ID: id}) {
							t.Fatal("craft/equip failed", slot, id)
						}
					}
				}
				pieces = band.Pieces
				for i := range d.Bag {
					x := &d.Bag[i]
					for x.Level < band.Level {
						cost := tb.Jade.Cost[x.Level]
						d.Dust += cost
						spent += cost
						if !tb.Apply(d, Action{Op: "upgrade", UID: x.UID, ID: x.Owner}) {
							t.Fatal("upgrade failed", x)
						}
					}
				}
				if d.Dust != 0 || len(d.Bag) != len(f.Team)*pieces {
					t.Fatal("unexpected spend or reroll")
				}
				if err := tb.CheckItems(d.Bag); err != nil {
					t.Fatal(err)
				}
				gear := jade[0].freeze(tb, f.Team, tb.Bonuses(d))
				for stage := prev; stage < band.UntilStage; stage++ {
					r, err := tb.Five.AutoStage(stage, band, reactions[stage+1], true)
					if err != nil {
						t.Fatal(err)
					}
					found := false
					for n, cells := range boards {
						f.Cells = cells
						x := fullTrial(t, r, stage, f, gear)
						if x.Winner == 0 {
							write(seed, tb.Jade.Sets[set].Name, stage+1, pieces, band.Level, spent, n+1, cells, x.Round, x.AllyHP)
							found = true
							break
						}
					}
					if !found {
						t.Errorf("not reachable from crafted loadout: seed %d set %d stage %d", seed, set, stage+1)
					}
				}
				prev = band.UntilStage
			}
		}
	}
}
