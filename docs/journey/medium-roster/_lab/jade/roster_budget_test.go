// Private overlay. Run exactly one live round, scoring only its first cast.
// All enemy changes below are controlled dummies, never balancing opponents.
package jade

import (
	"slices"
	"testing"

	"taf-server/internal/pvp"
)

func TestRosterBudget(t *testing.T) {
	tb := rosterTables(t)
	full := rosterTiers(t, tb)[2]
	if tb.Jade.Sets[0].Name != "凝霜" || tb.Jade.Sets[4].Name != "归魂" {
		t.Fatal("unexpected jade set order")
	}
	write := rosterCSV(t, "budget", "id", "case", "targets", "primary", "secondary", "direct", "extra", "total", "extraHits", "absorbed", "rageGains", "teamGain", "procs", "crit")
	for id := 10034; id <= 10039; id++ {
		cases := []string{"bare", "duelFrost", "hardEcho", "guard", "immune", "fatal", "ward", "secondaryImmune", "active"}
		if tb.Five.Heroes[id].Passive.Effect == "crit" {
			cases = append(cases, "crit", "activeCrit", "wardCrit", "activeWardCrit")
		}
		for _, fixture := range cases {
			for count := 1; count <= 5; count++ {
				if count == 1 && fixture == "secondaryImmune" {
					continue
				}
				rosterBudgetCase(t, tb, full, id, fixture, count, write)
			}
		}
	}
}

func rosterBudgetCase(t *testing.T, tb *Tables, full rosterTier, id int, fixture string, count int, write func(...any)) {
	t.Helper()
	r := tb.Five
	pve := fixture == "hardEcho"
	r.Lab.Duel = !pve
	form := pvp.Formation{Team: []int{id, 10010, 10006, 10007, 10002}, Cells: []int{4, 3, 6, 8, 5}, Spirit: 1}
	kits := map[int]Bonus{}
	var b pvp.Battle
	var err error
	var equip Equipment
	growth := pvp.DuelGrowth{}
	if pve {
		// Stage 0 changes beast targeting, not outgoing hero damage.
		r = r.WithGrowth([]int{id}, func(int) int { return full.bp })
		r, b, err = r.StartRematch(0, form)
		if err != nil {
			t.Fatal(err)
		}
		kits[id] = full.sets[4][0]
		equip = tb.FreezeEquipment(form.Team, kits)
	} else {
		b, err = r.Start([2]pvp.Formation{form, r.Default}, 0)
		if err != nil {
			t.Fatal(err)
		}
		if fixture == "duelFrost" || fixture == "immune" || fixture == "fatal" {
			kits[id] = full.sets[0][0]
		}
		equip = tb.FreezeDuel(form.Team, kits, false)
		for k, h := range tb.FreezeDuel(r.Default.Team, nil, true) {
			equip[k] = h
		}
		for k := range equip {
			growth[k] = 0
		}
		if fixture == "duelFrost" {
			growth[id] = full.bp
		}
		if err = r.ApplyOpening(&b, growth); err != nil {
			t.Fatal(err)
		}
	}
	active := fixture == "active" || fixture == "activeCrit" || fixture == "activeWardCrit"
	crit := fixture == "crit" || fixture == "activeCrit" || fixture == "wardCrit" || fixture == "activeWardCrit"
	if active {
		b.Channel[0].OpenRound = 1
		b.Channel[0].Value = r.Lab.Rule.Threshold
	}
	b.Units[0].Speed, b.Units[0].Rage, b.Units[0].Meter = 500, r.RageMax, 0
	if crit {
		b.Units[0].Meter = r.SpiritMax - 1
	}
	// Lane 1 target first. Deliberately scramble the remaining seat numbers.
	seats := []int{5, 6, 8, 3, 2}
	display := map[int]int{}
	for i := range seats {
		u := &b.Units[5+i]
		u.MaxHP, u.HP, u.Rage, u.Passive, u.Meter, u.Guard, u.Cell = 100000, 100000, 0, nil, 0, false, seats[i]
		display[u.ID] = r.Numbers[u.Cell]
		if i >= count {
			u.HP = 0
			continue
		}
		if i == 0 {
			switch fixture {
			case "guard":
				u.Guard = true
			case "fatal":
				u.HP = 1
			case "ward", "wardCrit", "activeWardCrit":
				u.Shield = u.MaxHP
			}
		}
		if (i == 0 && fixture == "immune") || (i == 1 && fixture == "secondaryImmune") {
			u.Passive, u.Meter = r.Heroes[10010].Passive, r.SpiritMax-1
		}
	}
	var first pvp.RosterFrame
	r.Lab.Observe = func(x pvp.RosterFrame) {
		if x.Action == 1 {
			first = x
		}
	}
	adapted, calls := 0, 0
	move := func(units []pvp.Unit, a pvp.Attack, m pvp.Move) pvp.Move {
		m = equip.Move(units, a, m)
		if a.Hero == id {
			adapted = m.Power
			calls++
		}
		return m
	}
	if pve {
		err = r.ResolveEquippedStory(0, &b, [2]pvp.Order{}, [2]bool{}, move)
	} else {
		err = r.ResolveDuel(&b, [2]pvp.Order{}, [2]bool{}, [32]byte{}, growth, move)
	}
	if err != nil {
		t.Fatal(err)
	}
	if first.Actor != id || first.Target != b.Units[5].ID || len(first.Events) != count || first.At != 0 || first.End != r.UltimateMs {
		t.Fatal("first cast", id, fixture, count, first)
	}
	if calls != 1 || (kits[id].Counts == nil && adapted != r.Heroes[id].UltimateDamage) {
		t.Fatal("unexpected gear adapter invocation", id, fixture, count, calls, adapted)
	}
	rosterBudgetCheck(t, r, first, fixture, display, b.Units[6].ID, adapted, active, crit, write)
}

func rosterBudgetCheck(t *testing.T, r *pvp.Rules, first pvp.RosterFrame, fixture string, display map[int]int, secondID, adapted int, active, crit bool, write func(...any)) {
	t.Helper()
	id, count := first.Actor, len(first.Events)
	pve := fixture == "hardEcho"
	var parts []int
	direct, extra, nExtra, absorbed, rage, last := 0, 0, 0, 0, 0, 0
	for i, a := range first.Events {
		if a.Hero != id || a.Rage != 0 || a.Kind != "ultimate" || len(a.Hits) == 0 || a.At != first.At || a.End != first.End ||
			a.Guard != (i == 0 && fixture == "guard") || a.Crit != (i == 0 && crit) {
			t.Fatal(id, fixture, count, a)
		}
		if i > 0 {
			if a.HeroMeter != nil || a.HeroBonus != 0 || display[a.Target] <= last {
				t.Fatal("secondary state/order", a, last)
			}
			last = display[a.Target]
		}
		amount, beats := 0, 0
		for _, h := range a.Hits {
			if h.Kind == "ultimate" {
				direct += h.Damage
				amount += h.Damage
				beats++
			} else {
				if i != 0 {
					t.Fatal("secondary gear proc", a)
				}
				extra += h.Damage
				nExtra++
			}
			absorbed += h.Absorbed
			if h.Target != a.Target || h.Rage != a.Hits[0].Rage || (h.Rage != 0 && h.Rage != r.RageHit) {
				t.Fatal("target/rage", h)
			}
		}
		if !(fixture == "fatal" && i == 0) && beats != r.Heroes[id].Beats {
			t.Fatal("direct hit count", id, fixture, a)
		}
		if a.Hits[0].Rage == r.RageHit {
			rage++
		}
		parts = append(parts, amount)
	}
	gain := first.Value[0]
	if active {
		gain -= r.Lab.Rule.Threshold
	}
	want, procs := r.Lab.Rule.Act, 0
	if crit && parts[0] > 0 {
		want += r.Lab.Rule.Bonus
	}
	if active {
		want = 0
		if r.Lab.Fields[id].Effect == "shield" || (crit && parts[0] > 0) {
			procs = 1
		}
	}
	if gain != want || first.Procs[0] != procs || len(first.Opened) != 0 {
		t.Fatal("multiple action/field", id, fixture, count, first)
	}
	wantRage := count
	if fixture == "immune" || fixture == "secondaryImmune" {
		wantRage--
	}
	if rage != wantRage {
		t.Fatal("rage", id, fixture, count, rage)
	}
	switch fixture {
	case "duelFrost":
		if nExtra != 1 || extra == 0 {
			t.Fatal("duel equipment", id, count, nExtra)
		}
	case "hardEcho":
		if nExtra != r.Heroes[id].Beats+1 || extra <= parts[0] {
			t.Fatal("echo equipment", id, count, nExtra, extra)
		}
	}
	// Independent aggregate and remainder check. Full shields, immunity,
	// and overkill never redistribute budget to another target.
	row := r.Lab.Spread[count-1]
	total := (adapted*row.TotalBP + 5000) / 10000
	main := (total*row.PrimaryBP + 5000) / 10000
	planned := []int{main}
	for j := 1; j < count; j++ {
		v := (total - main) / (count - 1)
		if j >= count-(total-main)%(count-1) {
			v++
		}
		planned = append(planned, v)
	}
	switch fixture {
	case "guard":
		planned[0] = (main*(100-r.GuardPct) + 50) / 100
	case "fatal":
		planned[0] = 1
	case "ward", "wardCrit", "activeWardCrit", "immune":
		planned[0] = 0
	case "secondaryImmune":
		i := slices.IndexFunc(first.Events, func(a pvp.Attack) bool { return a.Target == secondID })
		if i < 1 || !first.Events[i].Immune || first.Events[i].TargetMeter == nil {
			t.Fatal("secondary immunity", id, count, first)
		}
		planned[i] = 0
	case "crit", "activeCrit":
		planned[0] = (main*r.CritDamagePct + 50) / 100
	}
	wantAbsorb := 0
	switch fixture {
	case "ward":
		wantAbsorb = main
	case "wardCrit", "activeWardCrit":
		wantAbsorb = (main*r.CritDamagePct + 50) / 100
	}
	if !slices.Equal(parts, planned) || (fixture != "duelFrost" && !pve && nExtra != 0) || absorbed != wantAbsorb {
		t.Fatal("budget", id, fixture, count, parts, planned, nExtra, absorbed)
	}
	write(id, fixture, count, parts[0], parts[1:], direct, extra, direct+extra, nExtra, absorbed, rage, gain, first.Procs[0], crit)
}
