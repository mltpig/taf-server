package mediumroster

import (
	"cmp"
	"fmt"
	"slices"

	"taf-server/internal/pvp"
)

type Report struct {
	Version    string   `json:"version"`
	Heroes     []Hero   `json:"heroes"`
	Numbers    []int    `json:"numbers"`
	RageMax    int      `json:"rageMax"`
	RoundLimit int      `json:"roundLimit"`
	Battles    []Battle `json:"battles"`
}

type Battle struct {
	Route   string     `json:"route"`
	Mediums [2]int     `json:"mediums"`
	Units   []pvp.Unit `json:"units"`
	Events  []Event    `json:"events"`
	Winner  int        `json:"winner"`
	Reason  string     `json:"reason"`
}

type State struct {
	ID     int `json:"id"`
	HP     int `json:"hp"`
	Rage   int `json:"rage"`
	Shield int `json:"shield"`
}

type Gain struct {
	Side   int    `json:"side"`
	Reason string `json:"reason"`
	Amount int    `json:"amount"`
	Source int    `json:"source"`
	Target int    `json:"target"`
}

type Effect struct {
	Side   int    `json:"side"`
	At     int    `json:"at"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Source int    `json:"source"`
	Target int    `json:"target"`
	Amount int    `json:"amount"`
	HP     int    `json:"hp"`
	Rage   int    `json:"rage"`
	Field  bool   `json:"field"`
}

type Event struct {
	pvp.Attack
	Seq      int            `json:"seq"`
	Action   int            `json:"action"`
	Name     string         `json:"name"`
	Charge   [2]int         `json:"charge"`
	Open     [2]bool        `json:"open"`
	Lamps    [2]int         `json:"lamps"`
	Lit      int            `json:"lit,omitempty"`
	Gains    []Gain         `json:"gains"`
	Effects  []Effect       `json:"effects"`
	After    []State        `json:"after"`
	Defenses map[int]string `json:"defenses,omitempty"`
}

// Keep a single clock, cost and action number for a multi-target cast.
func join(cast []pvp.Attack) Event {
	e := Event{Attack: cast[0], Gains: []Gain{}, Effects: []Effect{}}
	if len(cast) == 1 {
		return e
	}
	e.Hits = nil
	e.Block, e.Dodge, e.Immune, e.TargetMeter = false, false, false, nil
	e.Defenses = map[int]string{}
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

func side(id int) int {
	if id < 0 {
		return 1
	}
	return 0
}

type duel struct {
	r      *pvp.Rules
	b      *pvp.Battle
	out    Battle
	units  map[int]*pvp.Unit
	before map[int]State
	field  [2]field
	action int
}

func (cfg *configuration) play(t trial) (Battle, error) {
	r, heroes := cfg.rules, cfg.heroes
	b, err := r.Start([2]pvp.Formation{{Team: t.Team, Cells: t.Cells}, {Team: t.Enemy, Cells: t.EnemyCells}}, t.Priority)
	if err != nil || t.Route == "" || t.GuardHPPct <= 0 {
		return Battle{}, fmt.Errorf("mediumroster: invalid trial %q", t.Route)
	}
	d := duel{r: r, b: &b, units: map[int]*pvp.Unit{}, before: map[int]State{}}
	for s := range d.field {
		// A team without a medium still banks the common action gain.
		d.field[s].h = Hero{Act: heroes[0].Act, Threshold: heroes[0].Threshold}
	}
	for i := range b.Units {
		u := &b.Units[i]
		if u.Guard {
			u.MaxHP = (u.MaxHP*t.GuardHPPct + 50) / 100
			u.HP = u.MaxHP
		}
		d.units[u.ID] = u
		d.before[u.ID] = snapshot(u)
		s := side(u.ID)
		for _, h := range heroes {
			if u.ID != h.ID && u.ID != -h.ID {
				continue
			}
			if d.out.Mediums[s] != 0 {
				return Battle{}, fmt.Errorf("mediumroster: multiple mediums on team %d", s)
			}
			d.out.Mediums[s], d.field[s].h = u.ID, h
		}
	}
	d.out.Route, d.out.Units = t.Route, slices.Clone(b.Units)
	if err := r.MediumRosterTrial(&b, d.out.Mediums, cfg.rows.split, d.finish); err != nil {
		return Battle{}, err
	}
	d.out.Winner, d.out.Reason = b.Winner, b.Reason
	return d.out, nil
}

func snapshot(u *pvp.Unit) State {
	return State{ID: u.ID, HP: u.HP, Rage: u.Rage, Shield: u.Shield}
}

func (d *duel) record(e Event) {
	e.Seq, e.Action = len(d.out.Events)+1, d.action
	for s, f := range d.field {
		e.Charge[s], e.Open[s] = f.charge, f.open
		if f.lamp != 0 {
			e.Lamps[s] = 1
		}
	}
	for i := range d.b.Units {
		u := &d.b.Units[i]
		d.before[u.ID] = snapshot(u)
		e.After = append(e.After, d.before[u.ID])
	}
	d.out.Events = append(d.out.Events, e)
}

// A wipe or the final action of the last round ends the battle immediately.
func (d *duel) terminal(e Event) bool {
	if !slices.ContainsFunc(d.b.Units, func(u pvp.Unit) bool { return side(u.ID) != side(e.Hero) && u.HP > 0 }) {
		return true
	}
	if e.Round < d.b.RoundLimit {
		return false
	}
	for _, u := range d.b.Units {
		if u.HP > 0 && !slices.ContainsFunc(d.out.Events, func(x Event) bool {
			return x.Round == e.Round && x.Kind != "awaken" && x.Hero == u.ID
		}) {
			return false
		}
	}
	return true
}

func (d *duel) finish(cast []pvp.Attack) int {
	d.action++
	e := join(cast)
	s := side(e.Hero)
	e.Name = "普攻"
	if e.Kind == "ultimate" {
		e.Name = d.units[e.Hero].Ultimate
	} else if d.out.Mediums[s] == e.Hero {
		e.Name = d.field[s].h.NormalName
	}
	for i := range d.field {
		d.field[i].startRound(e.Round)
	}
	// Only a direct cast can feed either team. Resolve effects from fields
	// that were already open, with the pre-hit state still available.
	d.field[s].gain(&e, s, e.Hero, e.Target, "行动", d.field[s].h.Act)
	d.resolve(&e, cast)
	d.record(e)
	at := e.End
	if d.terminal(e) {
		return at
	}
	// Both teams can reach the threshold on the same action. A visual
	// insertion never changes initiative, personal rage or the action ID.
	for _, team := range []int{d.b.Priority, 1 - d.b.Priority} {
		f := &d.field[team]
		m := d.units[d.out.Mediums[team]]
		if m == nil || m.HP == 0 || f.open || f.charge < f.h.Threshold {
			continue
		}
		f.open = true
		d.record(Event{Attack: pvp.Attack{Round: e.Round, At: at, End: at + f.h.AwakenMs,
			Hero: m.ID, Target: m.ID, Kind: "awaken", Rage: m.Rage, Hits: []pvp.Hit{}},
			Name: f.h.Spirit, Gains: []Gain{}, Effects: []Effect{}})
		at += f.h.AwakenMs
	}
	return at
}
