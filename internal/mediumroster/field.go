package mediumroster

import "taf-server/internal/pvp"

type field struct {
	h                                       Hero
	open, accelerated                       bool
	charge, round, uses, total, herbs, lamp int
	last                                    map[int]int  // signed primary target -> most recent direct attacker
	resist                                  map[int]int  // signed target -> last round immune to rage drain
	danger                                  map[int]bool // teammate already credited for entering danger
}

func (f *field) startRound(round int) {
	if f.round == round {
		return
	}
	if f.round == 0 {
		f.last = map[int]int{}
		f.resist = map[int]int{}
		f.danger = map[int]bool{}
	}
	f.round, f.accelerated, f.uses = round, false, 0
	clear(f.last)
}

func (f *field) gain(e *Event, team, source, target int, reason string, amount int) {
	actual := min(amount, f.h.Threshold-f.charge)
	if actual > 0 {
		f.charge += actual
		e.Gains = append(e.Gains, Gain{team, reason, actual, source, target})
	}
}

func (f *field) accelerate(e *Event, team, source, target int) {
	if !f.accelerated && !f.open {
		f.accelerated = true
		f.gain(e, team, source, target, f.h.Trigger, f.h.Bonus)
	}
}

func (f *field) available() bool {
	return f.open && f.uses < f.h.Limit && (f.h.BattleMax == 0 || f.total < f.h.BattleMax)
}

// Additional effects are terminal. They neither award hit rage nor enter the
// history used for passives, focus, lamps or resonance. The isolated formations
// have no shield source. Only real health/rage changes are reported.
func (d *duel) apply(e *Event, target *pvp.Unit, team, source int, kind string) bool {
	f := &d.field[team]
	normal := kind == "herb"
	if target.HP == 0 || !normal && !f.available() {
		return false
	}
	name, amount := f.h.ProcName, f.h.DamageFlat
	switch kind {
	case "damage":
		amount = min(target.HP, amount)
		target.HP -= amount
	case "drain":
		if target.Rage == d.r.RageMax || f.resist[target.ID] >= e.Round {
			return false
		}
		amount = min(target.Rage, f.h.Drain)
		target.Rage -= amount
		f.resist[target.ID] = e.Round + f.h.ResistRounds
	case "heal", "herb":
		bp := f.h.HealBP
		if normal {
			bp, name, kind = f.h.NormalHealBP, f.h.NormalName, "heal"
		}
		amount = min(target.MaxHP-target.HP, target.MaxHP*bp/10000)
		target.HP += amount
	}
	if amount <= 0 {
		return false
	}
	if !normal {
		f.uses++
		f.total++
	}
	e.Effects = append(e.Effects, Effect{
		Side: team, At: e.End - d.r.RecoverMs/2, Kind: kind, Name: name,
		Source: source, Target: target.ID, Amount: amount, HP: target.HP, Rage: target.Rage, Field: !normal,
	})
	return true
}

// A normal from the healer can sustain resonance without a second healer.
// Lowest health ratio wins, ties use displayed formation number.
func (d *duel) wounded(team int) *pvp.Unit {
	var best *pvp.Unit
	for i := range d.b.Units {
		u := &d.b.Units[i]
		if side(u.ID) != team || u.HP == 0 || u.HP == u.MaxHP {
			continue
		}
		if best == nil || u.HP*best.MaxHP < best.HP*u.MaxHP ||
			u.HP*best.MaxHP == best.HP*u.MaxHP && d.r.Numbers[u.Cell] < d.r.Numbers[best.Cell] {
			best = u
		}
	}
	return best
}

func directLoss(a pvp.Attack) int {
	n := 0
	for _, hit := range a.Hits {
		if hit.Kind == a.Kind {
			n += hit.Damage
		}
	}
	return n
}

// Only the primary target can trigger an offensive field, once per cast.
func (d *duel) offense(e *Event, s int) {
	a := &d.field[s]
	t := d.units[e.Target]
	switch a.h.Trait {
	case "crit":
		if e.Crit {
			a.accelerate(e, s, e.Hero, t.ID)
			d.apply(e, t, s, e.Hero, "damage")
		}
	case "rage":
		if d.before[t.ID].Rage >= a.h.GateRage {
			a.accelerate(e, s, e.Hero, t.ID)
			d.apply(e, t, s, e.Hero, "drain")
		}
	case "heal":
		if e.Kind == "normal" && e.Hero == d.out.Mediums[s] && a.herbs < a.h.NormalMax {
			if u := d.wounded(s); u != nil && d.apply(e, u, s, e.Hero, "herb") {
				a.herbs++
				a.accelerate(e, s, e.Hero, u.ID)
			}
		}
	case "focus":
		if last := a.last[t.ID]; last != 0 && last != e.Hero {
			a.accelerate(e, s, e.Hero, t.ID)
			d.apply(e, t, s, e.Hero, "damage")
		}
		a.last[t.ID] = e.Hero
	case "danger":
		if a.lamp != 0 && d.units[a.lamp].HP > 0 && d.apply(e, t, s, e.Hero, "damage") {
			a.lamp = 0
		}
	}
}

func (d *duel) resolve(e *Event, cast []pvp.Attack) {
	s := side(e.Hero)
	if directLoss(cast[0]) > 0 {
		d.offense(e, s)
	}
	b := &d.field[1-s]
	// Defensive checks see only direct losses, primary first. The saved
	// pre-cast values keep a follow-up from recursively triggering a rescue.
	for _, part := range cast {
		t := d.units[part.Target]
		before := d.before[t.ID].HP
		loss := directLoss(part)
		line := t.MaxHP * b.h.HPBP
		if loss == 0 || (before-loss)*10000 > line {
			continue
		}
		switch b.h.Trait {
		case "heal":
			d.apply(e, t, 1-s, t.ID, "heal")
		case "danger":
			if t.ID != d.out.Mediums[1-s] && !b.danger[t.ID] && (before*10000 > line || before == loss) {
				b.danger[t.ID] = true
				b.accelerate(e, 1-s, t.ID, e.Hero)
				if t.HP > 0 && b.available() && b.lamp == 0 {
					e.Lit, b.lamp = t.ID, t.ID
				}
			}
		}
	}
	if b.lamp != 0 && d.units[b.lamp].HP == 0 {
		b.lamp = 0
	}
}
