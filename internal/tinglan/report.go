package tinglan

import (
	"cmp"
	"slices"

	"taf-server/internal/pvp"
)

type Report struct {
	Hero       Hero     `json:"hero"`
	Numbers    []int    `json:"numbers"`
	RageMax    int      `json:"rageMax"`
	RoundLimit int      `json:"roundLimit"`
	Battles    []Battle `json:"battles"`
}

type Battle struct {
	Route  string     `json:"route"`
	Units  []pvp.Unit `json:"units"`
	Events []Event    `json:"events"`
	Winner int        `json:"winner"`
	Reason string     `json:"reason"`
}

type State struct {
	ID     int `json:"id"`
	HP     int `json:"hp"`
	Rage   int `json:"rage"`
	Shield int `json:"shield"`
}

type Event struct {
	pvp.Attack
	Name        string         `json:"name"`
	Charge      [2]int         `json:"charge"`
	Open        [2]bool        `json:"open"`
	Bonus       int            `json:"bonus"`
	Beneficiary int            `json:"beneficiary"`
	After       []State        `json:"after"`
	Defenses    map[int]string `json:"defenses,omitempty"`
}

// One multi-target cast has a single cost and time span. The original per-
// target strikes stay in the engine's history for conditional passives.
func join(cast []pvp.Attack) Event {
	a := cast[0]
	if len(cast) == 1 {
		return Event{Attack: a}
	}
	e := Event{Attack: pvp.Attack{Round: a.Round, At: a.At, End: a.End, Hero: a.Hero,
		Target: a.Target, Kind: a.Kind, Rage: a.Rage}, Defenses: map[int]string{}}
	for _, part := range cast {
		e.Hits = append(e.Hits, part.Hits...)
		switch {
		case part.Block:
			e.Defenses[part.Target] = "block"
		case part.Dodge:
			e.Defenses[part.Target] = "dodge"
		case part.Immune:
			e.Defenses[part.Target] = "immune"
		}
	}
	slices.SortStableFunc(e.Hits, func(a, b pvp.Hit) int { return cmp.Compare(a.At, b.At) })
	return e
}

func seat(id int) int {
	if id < 0 {
		return 1
	}
	return 0
}

func (h Hero) play(r *pvp.Rules, b *pvp.Battle, route string) Battle {
	out := Battle{Route: route, Units: slices.Clone(b.Units)}
	units := map[int]*pvp.Unit{}
	var front, medium [2]*pvp.Unit
	for i := range b.Units {
		u := &b.Units[i]
		units[u.ID] = u
		if r.Numbers[u.Cell] == r.GuardSeat {
			front[seat(u.ID)] = u
		}
		if u.ID == h.ID || u.ID == -h.ID {
			medium[seat(u.ID)] = u
		}
	}
	var charge, guarded [2]int
	var open [2]bool
	record := func(e Event) {
		e.Charge, e.Open = charge, open
		for _, u := range b.Units {
			e.After = append(e.After, State{ID: u.ID, HP: u.HP, Rage: u.Rage, Shield: u.Shield})
		}
		out.Events = append(out.Events, e)
	}

	r.TinglanTrial(b, h.ID, func(cast []pvp.Attack) int {
		e := join(cast)
		actor := units[e.Hero]
		side := seat(actor.ID)
		e.Name = "普攻"
		if e.Kind == "ultimate" {
			e.Name = actor.Ultimate
			if f := front[side]; open[side] && f != nil && f.HP > 0 {
				e.Bonus = f.MaxHP * h.ShieldPct / 100
				e.Beneficiary = f.ID
				f.Shield += e.Bonus
			}
		} else if actor == medium[side] {
			e.Name = h.NormalName
		}
		charge[side] = min(h.Threshold, charge[side]+h.Act)
		if e.Guard && guarded[1-side] != b.Round {
			guarded[1-side] = b.Round
			charge[1-side] = min(h.Threshold, charge[1-side]+h.Guard)
		}
		record(e)

		// An inserted awakening never contributes a turn, grants a shield
		// retroactively, or resets the caster's personal rage.
		at := e.End
		if !slices.ContainsFunc(b.Units, func(u pvp.Unit) bool { return seat(u.ID) != side && u.HP > 0 }) {
			return at
		}
		for _, s := range []int{side, 1 - side} {
			m := medium[s]
			if m != nil && m.HP > 0 && !open[s] && charge[s] == h.Threshold {
				open[s] = true
				record(Event{Attack: pvp.Attack{Round: b.Round, At: at, End: at + h.AwakenMs,
					Hero: m.ID, Target: m.ID, Kind: "awaken", Rage: m.Rage, Hits: []pvp.Hit{}}, Name: h.Spirit})
				at += h.AwakenMs
			}
		}
		return at
	})
	out.Winner, out.Reason = b.Winner, b.Reason
	return out
}
