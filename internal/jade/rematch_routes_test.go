package jade

import (
	"testing"

	"taf-server/internal/pvp"
)

// Every rematch can be cleared without upgrading a single jade, using the
// default lineup and no more than two orders. These are test fixtures, not
// production hints or requirements. Team order follows the deployed party.
func TestJourneyRematchRoutes(t *testing.T) {
	tb, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	type route struct {
		sets   []int
		orders [][3]int // round, skill, target. Other rounds explicitly hold.
	}
	frost := []int{0}
	pair := []int{0, 0}
	trio := []int{0, 1, 6}
	mixed := []int{0, 1, 6, 1, 6}
	asura := []int{6, 6, 6, 6, 6}
	plans := []route{
		{}, {}, {}, {}, {nil, [][3]int{{1, 1, -5}}}, {},
		{frost, nil}, {frost, [][3]int{{2, 2, 10010}}}, {frost, [][3]int{{1, 1, -9}}}, {frost, [][3]int{{1, 1, -7}}}, {frost, [][3]int{{1, 4, 10001}}}, {pair, [][3]int{{3, 2, 10001}}},
		{pair, [][3]int{{1, 2, 10002}}}, {trio, nil}, {trio, nil}, {trio, nil}, {trio, nil}, {trio, nil},
		{trio, [][3]int{{1, 2, 10002}}}, {trio, [][3]int{{1, 4, 10001}}}, {mixed, nil}, {mixed, nil}, {mixed, [][3]int{{1, 1, -23}}}, {mixed, [][3]int{{1, 1, -21}}},
		{mixed, [][3]int{{1, 2, 10002}, {3, 2, 10002}}},
		{mixed, [][3]int{{1, 1, -20}, {2, 2, 10001}}},
		{mixed, [][3]int{{1, 2, 10007}, {2, 4, 10006}}},
		{mixed, [][3]int{{1, 3, -28}}},
		{mixed, [][3]int{{1, 1, -22}, {2, 4, 10002}}},
		{mixed, [][3]int{{2, 4, 10001}}},
		// 31–40
		{mixed, [][3]int{{1, 3, -15}}},
		{asura, [][3]int{{1, 3, -22}, {2, 2, 10002}}},
		{asura, [][3]int{{1, 1, -32}, {3, 4, 10006}}},
		{mixed, [][3]int{{1, 1, -33}, {2, 3, -20}}},
		{asura, [][3]int{{1, 4, 10010}, {5, 2, 10007}}},
		{mixed, [][3]int{{1, 3, -18}, {2, 2, 10002}}},
		{asura, [][3]int{{1, 1, -10}, {2, 1, -10}}},
		{asura, [][3]int{{1, 2, 10002}, {2, 2, 10002}}},
		{asura, [][3]int{{2, 3, -39}}},
		{asura, [][3]int{{2, 3, -38}, {3, 1, -39}}},
		// 41–50
		{asura, [][3]int{{1, 2, 10002}, {2, 3, -34}}},
		{asura, [][3]int{{1, 3, -42}, {2, 2, 10001}}},
		{mixed, [][3]int{{1, 2, 10002}, {2, 4, 10010}}},
		{asura, [][3]int{{1, 2, 10002}, {4, 4, 10007}}},
		{asura, [][3]int{{1, 3, -45}, {2, 2, 10002}}},
		{asura, [][3]int{{3, 2, 10010}}},
		{asura, [][3]int{{2, 2, 10002}}},
		{asura, [][3]int{{1, 4, 10007}, {3, 1, -48}}},
		{asura, [][3]int{{2, 3, -48}, {3, 1, -9}}},
		{asura, [][3]int{{1, 4, 10002}, {3, 1, -35}}},
	}
	levels := pvp.StoryStages()
	if len(plans) != len(levels) {
		t.Fatal("missing routes")
	}
	for stage, plan := range plans {
		t.Run(levels[stage].Name, func(t *testing.T) {
			formation := tb.Five.Default
			d := tb.Fresh()
			d.Bag = nil
			d.Next = 1
			for idx, set := range plan.sets {
				for slot := range tb.Jade.Slots {
					d.add(Jade{Slot: slot, Owner: formation.Team[idx], Set: set, Sub: []int{slot % len(tb.Jade.Stats)}, Roll: []int{tb.Jade.Boost}})
				}
			}
			if err := tb.CheckItems(d.Bag); err != nil {
				t.Fatal(err)
			}
			kit := tb.Bonuses(d)
			play := func(hold bool) pvp.Battle {
				t.Helper()
				gear := tb.FreezeEquipment(formation.Team, kit)
				rules, b, err := tb.Five.StartRematch(stage, formation)
				if err != nil {
					t.Fatal(err)
				}
				used := 0
				for b.Reason == "pending" {
					o := pvp.Order{}
					if !hold && used < len(plan.orders) && plan.orders[used][0] == b.Round {
						o = pvp.Order{Skill: plan.orders[used][1], Target: plan.orders[used][2]}
						used++
					}
					if !rules.ValidOrder(&b, 0, o) {
						t.Fatalf("illegal order %+v at round %d", o, b.Round)
					}
					enemy := rules.StoryOrder(stage, &b)
					if err := rules.ResolveEquippedStory(stage, &b, [2]pvp.Order{o, enemy}, [2]bool{}, gear.Move); err != nil {
						t.Fatal(err)
					}
				}
				if b.RoundLimit != 20 || len(b.Rounds) > 20 {
					t.Fatal("invalid round limit")
				}
				if !hold && used != len(plan.orders) {
					t.Fatal("match ended before route completed")
				}
				return b
			}
			if b := play(false); b.Winner != 0 {
				t.Errorf("route lost in %d rounds", len(b.Rounds))
			} else {
				t.Logf("%d %dR sets%v orders%v", stage+1, len(b.Rounds), plan.sets, plan.orders)
			}
			if stage >= 24 && play(true).Winner == 0 {
				t.Error("reference set cleared endgame with hold alone")
			}
		})
	}
}
