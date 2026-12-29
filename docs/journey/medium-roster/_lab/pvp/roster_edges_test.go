// Controlled edge fixtures. Combat uses the overlay's exact same cast resolver.
package pvp

import (
	"os"
	"slices"
	"testing"
)

type edgeRoom struct {
	*Rules
	b      Battle
	log    Round
	frames []RosterFrame
}

func edge(t *testing.T, a, b int) *edgeRoom {
	t.Helper()
	base, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	r, err := RosterRules(base, os.Getenv("ROSTER_DIR"))
	if err != nil {
		t.Fatal(err)
	}
	pair := [2]Formation{r.Default, r.Default}
	for i, id := range []int{a, b} {
		if id != 0 {
			pair[i].Team = slices.Clone(pair[i].Team)
			pair[i].Team[2] = id
		}
	}
	fight, err := r.Start(pair, 0)
	if err != nil {
		t.Fatal(err)
	}
	e := &edgeRoom{Rules: r, b: fight}
	r.Lab.Duel = true
	r.Lab.Observe = func(x RosterFrame) { e.frames = append(e.frames, x) }
	r.beginRoster(&e.b, &e.log)
	return e
}
func (e *edgeRoom) next() {
	e.b.next()
	for i := range e.b.Units {
		e.b.Units[i].Shield = 0
	}
	e.log = Round{}
	e.beginRoster(&e.b, &e.log)
}
func (e *edgeRoom) open(s int) {
	e.b.Channel[s].Value = e.Lab.Rule.Threshold
	e.b.Channel[s].OpenRound = e.b.Round
}
func (e *edgeRoom) hit(a, d int, g bool) RosterFrame {
	e.rosterCast(&e.b, &e.log, e.b.unit(a), e.b.unit(d), g, roundEffects{current: e.log.Events})
	return e.frames[len(e.frames)-1]
}
func TestRosterBoundaries(t *testing.T) {
	e := edge(t, 0, 0)
	f := e.Default
	f.Team = slices.Clone(f.Team)
	f.Team[0], f.Team[1] = 10036, 10039
	if e.ValidFormation(f) || len(e.b.Skills) > 0 || e.b.ManaMax != 0 || e.ValidOrder(&e.b, 0, Order{Skill: 1, Target: -10002}) {
		t.Fatal("double caster / order leakage")
	}
	for range 3 {
		if err := e.Resolve(&e.b, [2]Order{}, [2]bool{}, [32]byte{}); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range e.b.Channel {
		if c.Owner != 0 || c.OpenRound != 0 || c.Value != 100 {
			t.Fatal("no caster", c)
		}
	}
	for p := range 2 {
		e = edge(t, 10034, 10034)
		e.b.Priority = p
		for s := range 2 {
			e.b.Channel[s].Value = 96
		}
		e.b.unit(10007).Rage = e.RageMax
		x := e.hit(10007, -10002, true)
		want := []int{10034, -10034}
		if p == 1 {
			slices.Reverse(want)
		}
		if !slices.Equal(x.Opened, want) || x.Value != [2]int{100, 100} || x.Procs != [2]int{} || e.log.DurationMs != x.End+2*e.Lab.Rule.OpenMs || len(x.Changes) != 2 || x.Changes[0].Amount != 4 || x.Changes[1].Amount != 4 || e.b.unit(10034).Rage != 20 {
			t.Fatal("simultaneous boundary", x)
		}
		e.b.unit(10034).HP = 0
		for _, id := range []int{10001, 10010} {
			e.b.unit(id).Rage = e.RageMax
			x = e.hit(id, -10010, false)
			if x.Procs[0] != 1 || e.b.unit(10002).Shield != 160 || len(x.Opened) > 0 {
				t.Fatal("retained field and cap", x)
			}
		}
		e.next()
		if e.b.unit(10002).Shield != 0 || e.b.Channel[0].OpenRound != 1 {
			t.Fatal("round cleanup")
		}
		e.b.unit(10002).HP = 0
		e.b.unit(10001).Rage = e.RageMax
		if e.hit(10001, -10007, false).Procs[0] != 1 {
			t.Fatal("cannot transfer shield")
		}
	}
	e = edge(t, 10034, 0)
	e.b.Channel[0].Value = 96
	e.Lab.Sealed[0] = true
	if x := e.hit(10001, -10002, false); len(x.Opened) > 0 || x.Value[0] != 100 {
		t.Fatal("sealed", x)
	}
	e.Lab.Sealed[0] = false
	e.next()
	if x := e.hit(10007, -10002, false); !slices.Equal(x.PreOpened, []int{10034}) || x.At != e.Lab.Rule.OpenMs || len(x.Opened) > 0 {
		t.Fatal("unseal", x)
	}
	e = edge(t, 10034, 0)
	e.b.Channel[0].Value = 96
	e.b.unit(10034).HP = 1
	if x := e.hit(-10007, 10034, true); len(x.Opened) > 0 || x.Value[0] != 100 {
		t.Fatal("KO on last contribution", x)
	}
	e.b.unit(10034).HP = 100
	if x := e.hit(10001, -10002, false); !slices.Equal(x.Opened, []int{10034}) {
		t.Fatal("return before boundary", x)
	}
	e = edge(t, 10034, 0)
	e.b.Channel[0].Value = 96
	for i := range e.b.Units {
		if e.b.Units[i].ID < 0 {
			e.b.Units[i].HP = 0
		}
	}
	e.b.unit(-10002).HP = 1
	if x := e.hit(10001, -10002, false); len(x.Opened) != 0 {
		t.Fatal("opening after wipe", x)
	}
}
func TestRosterResist(t *testing.T) {
	e := edge(t, 10036, 0)
	e.open(0)
	f := e.Lab.Fields[10036]
	u := e.b.unit(-10002)
	u.HP, u.MaxHP, u.Passive = 100000, 100000, nil
	for turn := 1; turn <= f.ResistRounds+2; turn++ {
		u.Rage = f.GateRage
		x := e.hit(10007, u.ID, false)
		wanted := f.GateRage + e.RageHit
		if turn == 1 || turn == f.ResistRounds+2 {
			wanted -= f.Drain
		}
		if u.Rage != wanted {
			t.Fatal("resistance window", turn, x)
		}
		e.next()
	}
	for _, rage := range []int{f.GateRage - 1, e.RageMax - e.RageHit, e.RageMax} {
		target := e.b.unit(-10001)
		target.Rage = rage
		x := e.hit(10010, target.ID, false)
		if target.Rage != min(rage+e.RageHit, e.RageMax) || len(x.Changes) != 0 {
			t.Fatal("rage floor or full", x)
		}
		e.next()
	}
	if x := e.hit(-10001, 10010, false); x.Kind != "ultimate" {
		t.Fatal("must get a cast", x)
	}
	e = edge(t, 10036, 0)
	e.b.Units = e.b.Units[:6]
	e.open(0)
	e.Lab.Duel = false
	u = &e.b.Units[5]
	u.Rage = e.RageMax
	x := e.hit(10007, u.ID, false)
	if u.Rage != e.RageMax || len(x.Changes) != 1 || x.Changes[0].Reason != "bell" || x.Changes[0].Amount != -f.BossDamage || e.hit(10001, u.ID, false).Procs[0] != 1 {
		t.Fatal("boss replacement", x)
	}
}

func TestRosterHealing(t *testing.T) {
	e := edge(t, 10037, 0)
	f := e.Lab.Fields[10037]
	tank := e.b.unit(10002)
	target := e.b.unit(-10002)
	target.MaxHP, target.HP, target.Passive = 100000, 100000, nil
	// No useful heal at full HP. A regular cast still counts.
	if x := e.hit(10037, -10002, false); x.Value[0] != 8 || e.b.Channel[0].Herbs != 0 {
		t.Fatal(x)
	}
	for i := 0; i < f.NormalMax+1; i++ {
		e.next()
		e.b.unit(10037).Rage = 0
		tank.HP = 500
		x := e.hit(10037, -10002, false)
		want := 500
		if i < f.NormalMax {
			want += tank.MaxHP * f.NormalHealBP / 10000
		}
		if tank.HP != want || i == 0 && x.Value[0] != 24 {
			t.Fatal("herb", i, x, tank.HP)
		}
	}
	e = edge(t, 10037, 0)
	e.open(0)
	tank = e.b.unit(10002)
	for i := 0; i <= f.BattleMax; i++ {
		e.next()
		tank.HP = 750
		e.b.unit(-10007).Rage = 0
		x := e.hit(-10007, 10002, false)
		want := 750 - directLoss(x.Events[0])
		if i < f.BattleMax {
			want += tank.MaxHP * f.HealBP / 10000
		}
		if tank.HP != want || x.Procs[0] != min(f.BattleMax, i+1) {
			t.Fatal("heal cap", i, x)
		}
		tank.HP = 750
		if y := e.hit(-10001, 10002, false); y.Procs != x.Procs {
			t.Fatal("multiple rescue", y)
		}
	}
	e = edge(t, 10037, 0)
	e.open(0)
	e.b.unit(10002).HP = 1
	if x := e.hit(-10001, 10002, false); x.Procs[0] != 0 || e.b.unit(10002).HP != 0 {
		t.Fatal("resurrection", x)
	}
}

func TestRosterLamp(t *testing.T) {
	for _, active := range []bool{false, true} {
		for _, dead := range []bool{false, true} {
			e := edge(t, 10039, 0)
			if active {
				e.open(0)
			}
			u := e.b.unit(10002)
			u.HP = u.MaxHP*e.Lab.Fields[10039].HPBP/10000 + 1
			if dead {
				u.HP = 1
			}
			x := e.hit(-10007, u.ID, false)
			if !active {
				if x.Value[0] != 8 || e.b.Channel[0].Lamp != 0 {
					t.Fatal("death cannot pay double", x)
				}
				if !dead {
					e.next()
					u.HP = 1
					if y := e.hit(-10001, u.ID, false); y.Value[0] != 8 {
						t.Fatal("paid twice for same crisis", y)
					}
				}
			} else {
				y := e.hit(10001, -10002, false)
				if dead && y.Procs[0] != 0 || !dead && y.Procs[0] != 1 || e.b.Channel[0].Lamp != 0 || e.b.unit(-10002).Rage != 20+e.RageHit {
					t.Fatal("assist eligibility", dead, x, y)
				}
			}
		}
	}
	e := edge(t, 10039, 0)
	e.open(0)
	e.b.unit(10002).HP = 810
	e.hit(-10007, 10002, false)
	e.b.unit(10002).HP = 1
	e.hit(-10001, 10002, false)
	if x := e.hit(10007, -10002, false); x.Procs[0] != 0 || e.b.Channel[0].Lamp != 0 {
		t.Fatal("fallen lamp assisted", x)
	}
}

func TestRosterOffense(t *testing.T) {
	e := edge(t, 10038, 0)
	e.open(0)
	target := e.b.unit(-10002)
	target.HP, target.MaxHP, target.Passive = 100000, 100000, nil
	e.b.unit(10038).Rage = e.RageMax
	if x := e.hit(10038, target.ID, false); x.Procs[0] != 0 || len(x.Events) != 5 {
		t.Fatal("self combo", x)
	}
	if x := e.hit(10038, target.ID, false); x.Procs[0] != 0 {
		t.Fatal("repeated actor", x)
	}
	target.Shield = 2000
	if x := e.hit(10001, target.ID, false); x.Procs[0] != 0 {
		t.Fatal("full absorption", x)
	}
	target.Shield = 0
	if x := e.hit(10007, target.ID, false); x.Procs[0] != 1 || x.Changes[0].Reason != "thunder" || target.Rage != 20+4*e.RageHit {
		t.Fatal("no focus or recursive rage", x)
	}
	if x := e.hit(10010, target.ID, false); x.Procs[0] != 1 {
		t.Fatal("multiple thunder", x)
	}
	e = edge(t, 10035, 0)
	e.open(0)
	target = e.b.unit(-10002)
	target.HP, target.MaxHP, target.Passive = 100000, 100000, nil
	for i, id := range []int{10035, 10001, 10035} {
		u := e.b.unit(id)
		u.Rage, u.Meter = e.RageMax, e.SpiritMax-1
		if x := e.hit(id, target.ID, false); x.Procs[0] != min(i+1, 2) || !x.Events[0].Crit {
			t.Fatal("feather cap", x)
		}
	}
	// Damage from an extra strike takes the opponent under the line.
	// It cannot generate another +8 or light a lamp.
	e = edge(t, 10035, 10039)
	e.open(0)
	target = e.b.unit(-10002)
	target.Passive = nil
	a := e.b.unit(10035)
	a.Meter = e.SpiritMax - 1
	base := e.damage(&Attack{Crit: true}, e.Heroes[10035].NormalDamage, 1, 100)
	target.HP = target.MaxHP*e.Lab.Fields[10039].HPBP/10000 + base + 1
	if x := e.hit(a.ID, target.ID, false); x.Procs[0] != 1 || x.Value[1] != 0 || e.b.Channel[1].Lamp != 0 {
		t.Fatal("recursive feather", x)
	}
}
