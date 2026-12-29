package jade

import (
	"encoding/json"
	"taf-server/internal/pvp"
	"testing"
)

func TestDuelGearIsSeatLocal(t *testing.T) {
	tb := ledgerTables(t)
	team := tb.Five.Default.Team
	id := tb.FirstReward.Hero
	d := &Ledger{Next: 1}
	for slot := range 4 {
		d.add(Jade{Set: tb.FirstReward.Set, Grade: tb.FirstReward.Grade, Slot: slot, Owner: id, Sub: []int{slot % 3}, Roll: []int{1}})
	}
	bonus := tb.Bonuses(d)
	eq := tb.FreezeDuel(team, bonus, false)
	for k, h := range tb.FreezeDuel(team, bonus, true) {
		eq[k] = h
	}
	if len(eq) != 2*len(team) || eq[id].Duel == eq[-id].Duel {
		t.Fatal("mirrored gear not independent")
	}
	for _, h := range eq {
		if h.Echo || len(h.Extra) > 0 {
			t.Fatal("PvE effects leaked")
		}
	}
	cast := func(actor, round int) int {
		m := eq.Move(nil, pvp.Attack{Hero: actor, Target: -actor, Kind: "normal", Round: round}, pvp.Move{Power: 100, Beats: 1})
		if len(m.Followups) != 1 || m.Followups[0].Beats != 1 || m.Followups[0].Pieces != 4 {
			t.Fatal("one proc per cast", m)
		}
		return m.Followups[0].RateBP
	}
	first := cast(id, 1)
	raw, err := json.Marshal(eq)
	eq = nil
	if err != nil || json.Unmarshal(raw, &eq) != nil {
		t.Fatal("equipment restore")
	}
	if !eq[-id].Duel.Struck || eq[id].Duel.Struck || eq[id].Duel.LastTarget != -id || eq[-id].Duel.LastTarget != 0 {
		t.Fatal("signed gear state leaked")
	}
	if first <= 0 || cast(id, 2) != first || cast(-id, 1) != first {
		t.Fatal("steady pursuit lost across seats/turns")
	}
	fresh := eq.FreshDuel()
	if fresh[id].Duel.LastTarget != 0 || fresh[id].Duel.Struck || eq[id].Duel.LastTarget == 0 || fresh[id].Duel.Set == nil {
		t.Fatal("bad reset")
	}
	// An old persisted room with no duel budget must keep its cooldown.
	eq[id] = &equippedHero{Extra: []extraMove{{Cooldown: 2, Followup: pvp.Followup{Kind: "jade", Damage: 25, Beats: 1}}}}
	for i, n := range []int{1, 0, 1} {
		if got := eq.Move(nil, pvp.Attack{Hero: id, Round: i + 1}, pvp.Move{Power: 100}); len(got.Followups) != n {
			t.Fatal("legacy cooldown")
		}
	}
}

func TestDuelTriggerAndBudget(t *testing.T) {
	tb := ledgerTables(t)
	u := tb.Five.Default.Team[0]
	for _, s := range tb.Five.DuelGear.Sets {
		for _, n := range []int{4, 6} {
			d := &Ledger{Next: 1}
			for i := range n {
				d.add(Jade{Set: s.ID, Slot: i, Owner: u, Sub: []int{0}, Roll: []int{1}})
			}
			eq := tb.FreezeDuel([]int{u}, tb.Bonuses(d), false)
			if eq[u].Duel.Pieces != n {
				t.Fatal(s.Name, n)
			}
			base := eq.DuelProbe(u, "normal", 1, 100, 100, 1000)
			if base <= 1000 || base > 1600 || eq[u].Duel.LastTarget != 0 {
				t.Fatal(s.Name, n, base)
			}
			if s.Trigger == "execute" && eq.DuelProbe(u, "normal", 1, 50, 100, 1000) <= base {
				t.Fatal("execute threshold")
			}
			if s.Trigger == "cycle" && eq.DuelProbe(u, "normal", 2, 100, 100, 1000) >= base {
				t.Fatal("periodic burst")
			}
			for _, immune := range []bool{true, false} {
				x := eq.Move(nil, pvp.Attack{Hero: u, Target: -u, Round: 1, Dodge: !immune, Immune: immune}, pvp.Move{Power: 1000, Beats: 15})
				if len(x.Followups) > 0 || x.Echo != nil {
					t.Fatal("evaded proc")
				}
			}
		}
	}
}
