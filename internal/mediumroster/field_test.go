package mediumroster

import (
	"testing"

	"taf-server/internal/pvp"
)

// A small hand-built state isolates boundaries that are hard to arrange in
// the five full replays. Hero values still come from the trial snapshot.
func scenario(t *testing.T, left, right int) *duel {
	t.Helper()
	cfg, err := load()
	if err != nil {
		t.Fatal(err)
	}
	b := &pvp.Battle{Round: 1, RoundLimit: cfg.rules.RoundLimit, Priority: 1}
	d := &duel{r: cfg.rules, b: b, before: map[int]State{}, units: map[int]*pvp.Unit{}}
	d.out.Mediums = [2]int{left, -right}
	for _, h := range cfg.heroes {
		if h.ID == left {
			d.field[0].h = h
		}
		if h.ID == right {
			d.field[1].h = h
		}
	}
	for _, id := range []int{left, -right, 10001, -10002} {
		b.Units = append(b.Units, pvp.Unit{ID: id, HP: 1000, MaxHP: 1000, Rage: 80})
	}
	for i := range b.Units {
		u := &b.Units[i]
		d.units[u.ID] = u
		d.before[u.ID] = snapshot(u)
	}
	return d
}

func cast(d *duel, actor, target, damage int, crit bool) Event {
	u := d.units[target]
	u.HP -= damage
	d.finish([]pvp.Attack{{Hero: actor, Target: target, Round: d.b.Round, Kind: "normal", Crit: crit, Rage: d.units[actor].Rage,
		End: d.r.NormalMs, Hits: []pvp.Hit{{Kind: "normal", Target: target, Damage: damage, HP: u.HP, Rage: u.Rage}}}})
	return d.out.Events[len(d.out.Events)-1]
}

func TestSimultaneousOpen(t *testing.T) {
	d := scenario(t, 10035, 10039)
	d.field[0].charge = 88
	d.field[1].charge = 96
	cast(d, 10001, -10002, 600, true)
	events := d.out.Events
	if len(events) != 3 || events[0].Charge != [2]int{100, 100} || events[0].Open != [2]bool{} ||
		len(events[0].Effects) != 0 || events[0].Lit != 0 || events[1].Hero != -10039 || events[2].Hero != 10035 ||
		events[1].End != events[2].At || events[2].Action != 1 || events[2].Open != [2]bool{true, true} {
		t.Fatal("a shared threshold must resolve both fields after the triggering cast in priority order")
	}
	// A dead medium may bank full resonance but cannot perform the insertion.
	d = scenario(t, 10035, 10039)
	d.field[0].charge = 96
	d.units[10035].HP = 0
	if e := cast(d, 10001, -10002, 100, false); e.Open[0] || e.Charge[0] != 100 {
		t.Fatal("dead owner opened")
	}
	// The last enemy is gone. There is no future action to benefit.
	d = scenario(t, 10035, 10039)
	d.field[0].charge = 96
	d.units[-10039].HP = 0
	if e := cast(d, 10001, -10002, 1000, true); e.Open[0] {
		t.Fatal("opening after victory")
	}
}

func TestNoRecursiveEffects(t *testing.T) {
	d := scenario(t, 10035, 10039)
	d.field[0].open = true
	d.field[0].charge = 100
	e := cast(d, 10001, -10002, 550, true)
	if len(e.Effects) != 1 || e.Effects[0].HP >= 400 || e.Charge[1] != 0 || e.Lit != 0 {
		t.Fatal("derived fire damage must not trigger danger")
	}
	d.b.Round++
	e = cast(d, 10001, -10002, d.units[-10002].HP, false)
	if e.Charge[1] != 8 || e.Lit != 0 {
		t.Fatal("direct death can accelerate once but cannot light a lamp")
	}
	d = scenario(t, 10038, 10039)
	cast(d, 10001, -10002, 100, false)
	if e = cast(d, 10001, -10002, 100, false); e.Charge[0] != 16 {
		t.Fatal("repeat attacker counted as two")
	}
	if e = cast(d, 10038, -10002, 100, false); e.Charge[0] != 32 {
		t.Fatal("missing focus bonus")
	}
	if e = cast(d, 10001, -10002, 100, false); e.Charge[0] != 40 {
		t.Fatal("multiple focus gains in one round")
	}
}

func TestDrainAndLampBoundaries(t *testing.T) {
	d := scenario(t, 10036, 10039)
	for i := range d.field {
		d.field[i].open = true
		d.field[i].charge = 100
	}
	d.units[-10002].Rage = 100
	e := cast(d, 10001, -10002, 600, false)
	if e.Lit != -10002 || len(e.Effects) != 0 {
		t.Fatal("should light at exact boundary, preserving full rage")
	}
	e = cast(d, 10001, -10002, 400, false)
	if e.Lamps[1] != 0 || e.Lit != 0 {
		t.Fatal("lamp outlived its bearer")
	}
	for round := 2; round <= 5; round++ {
		d.b.Round = round
		e = cast(d, 10001, -10039, 100, false)
		if (round == 2 || round == 5) != (len(e.Effects) == 1) {
			t.Fatalf("wrong resistance interval at %d", round)
		}
	}
	d = scenario(t, 10037, 10039)
	d.field[0].open = true
	d.field[0].charge = 100
	if e = cast(d, -10039, 10001, 1000, false); len(e.Effects) > 0 || d.units[10001].HP > 0 {
		t.Fatal("spring resurrected a dead ally")
	}
}
