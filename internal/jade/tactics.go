package jade

import (
	"fmt"
	"math"
	"slices"
)

type discipline struct {
	ID, Armor, Resist, Power, Value int
	Job, School, Passive, Desc      string
}

type spirit struct {
	ID, ArmorBreak, ResistBreak, Weaken int
	Name, Desc                          string
}

type ward struct {
	ID, Armor, Resist, Threshold, Spirit int
	School, Trait, Desc, Advice          string
	Team, Cells                          []int
	AttackPct                            []int `json:",omitempty"`
	RampRounds                           int   `json:",omitempty"`
	AttackOnOpen                         bool  `json:",omitempty"`
}

// Old manual sessions have neither the tier overrides nor a ramp. Use the
// original multiplier for their entire lifetime, including unplayed rounds.
func (w *ward) attackScale(tier, round int, open bool) float64 {
	if w.AttackPct == nil || w.AttackOnOpen && !open {
		return 1
	}
	goal := pct(w.AttackPct[tier])
	if w.RampRounds == 0 || round > w.RampRounds {
		return goal
	}
	return 1 + (goal-1)*float64(round-1)/float64(w.RampRounds)
}

// Tactic is the authoritative state at the start of a cast, after applying
// the actor's aura. A defeated support drops out before the next cast.
type Tactic struct {
	Armor       int  `json:"armor"`
	Resist      int  `json:"resist"`
	ArmorBreak  int  `json:"armorBreak"`
	ResistBreak int  `json:"resistBreak"`
	Weaken      int  `json:"weaken"`
	Rally       int  `json:"rally"`
	Open        bool `json:"open"`
	Guard       bool `json:"guard,omitempty"`
}

func (r *battleConfig) ValidSpirit(id int) bool {
	return id > 0 && id <= len(r.Spirits)
}

func (r *battleConfig) validateTactics(t *Tables) error {
	school := func(s string) bool { return s == "physical" || s == "arcane" }
	if r.DefenseBase <= 0 || r.EnemyPower <= 0 || r.BreakCap <= 0 || r.BreakCap >= 100 || r.WeakenCap <= 0 || r.WeakenCap >= 100 || r.FinishPct <= 0 || r.FinishPct >= 100 ||
		len(r.Numbers) != len(r.Columns)*len(r.Lanes) || !slices.Contains(r.Numbers, r.GuardSeat) {
		return fmt.Errorf("invalid battlefield modifiers")
	}
	for i, n := range r.Numbers {
		if n <= 0 || n > len(r.Numbers) || slices.Contains(r.Numbers[:i], n) {
			return fmt.Errorf("invalid board number %d", n)
		}
	}
	if len(r.ClosedPct) != len(t.Abyss.Tiers) || r.JadeTriggers != nil && len(r.JadeTriggers) != len(t.Abyss.Tiers) {
		return fmt.Errorf("invalid tier modifiers")
	}
	for _, v := range r.ClosedPct {
		if v < 1 || v >= 100 {
			return fmt.Errorf("invalid closed ward damage %d", v)
		}
	}
	if len(r.Disciplines) != len(r.Skills) || len(r.Wards) != len(r.Lords) || len(r.Spirits) == 0 {
		return fmt.Errorf("missing battle tactics")
	}
	for id := range r.Skills {
		d := r.Disciplines[id]
		if d.ID != id || d.Job == "" || d.Desc == "" || !school(d.School) || d.Armor < 0 || d.Resist < 0 || d.Power <= 0 || d.Value < 1 || d.Value >= 100 ||
			!slices.Contains([]string{"guard", "crush", "finish", "burst", "weaken", "shred", "sunder", "rally"}, d.Passive) {
			return fmt.Errorf("invalid discipline %d", id)
		}
	}
	for i, s := range r.Spirits {
		if s.ID != i+1 || s.Name == "" || s.Desc == "" || s.ArmorBreak < 0 || s.ArmorBreak > r.BreakCap || s.ResistBreak < 0 || s.ResistBreak > r.BreakCap || s.Weaken < 0 || s.Weaken > r.WeakenCap || s.ArmorBreak+s.ResistBreak+s.Weaken == 0 {
			return fmt.Errorf("invalid spirit %d", s.ID)
		}
	}
	for i, w := range r.Wards {
		if w.RampRounds < 0 || w.RampRounds >= r.RoundLimit || w.AttackPct == nil && (w.RampRounds != 0 || w.AttackOnOpen) ||
			w.AttackPct != nil && (len(w.AttackPct) != len(t.Abyss.Tiers) || slices.Min(w.AttackPct) <= 0) {
			return fmt.Errorf("invalid attack curve for ward %d", w.ID)
		}
		if w.ID != i+1 || !school(w.School) || w.Armor < 0 || w.Resist < 0 || w.Desc == "" || w.Advice == "" || w.Threshold < 1 ||
			!slices.Contains([]string{"armor", "resist", "weaken", "dual", "guard"}, w.Trait) ||
			!r.ValidSpirit(w.Spirit) || !t.ValidTeam(w.Team, i, 0) || w.Cells == nil || !t.ValidCells(w.Cells) {
			return fmt.Errorf("invalid ward %d", w.ID)
		}
		heroes := t.lineup(w.Team, w.Cells, 1, i)[:len(w.Team)]
		if !r.status(heroes, w.Team, i, w.Spirit).Open {
			return fmt.Errorf("ward %d cannot be opened by suggested team", w.ID)
		}
	}
	return nil
}

func (r *battleConfig) sentinel(heroes []Unit) *Unit {
	for i := range heroes {
		u := &heroes[i]
		if u.HP > 0 && r.Numbers[u.Cell] == r.GuardSeat && r.Disciplines[u.ID].Passive == "guard" {
			return u
		}
	}
	return nil
}

// The companion is active from the opening. A hero adds their effect once,
// beginning with their first action. Different sources add percentage points.
// Inspiration uses only the strongest active source.
func (r *battleConfig) status(heroes []Unit, acted []int, region, companion int) *Tactic {
	s := r.Spirits[companion-1]
	a := &Tactic{ArmorBreak: s.ArmorBreak, ResistBreak: s.ResistBreak, Weaken: s.Weaken}
	for _, u := range heroes {
		if u.HP <= 0 || !slices.Contains(acted, u.ID) {
			continue
		}
		d := r.Disciplines[u.ID]
		switch d.Passive {
		case "shred":
			a.ArmorBreak += d.Value
		case "sunder":
			a.ResistBreak += d.Value
		case "weaken":
			a.Weaken += d.Value
		case "rally":
			a.Rally = max(a.Rally, d.Value)
		}
	}
	r.resolveWard(a, heroes, region)
	return a
}

func (r *battleConfig) resolveWard(a *Tactic, heroes []Unit, region int) {
	w := r.Wards[region]
	a.ArmorBreak = min(r.BreakCap, a.ArmorBreak)
	a.ResistBreak = min(r.BreakCap, a.ResistBreak)
	a.Weaken = min(r.WeakenCap, a.Weaken)
	a.Armor = int(math.Round(float64(w.Armor) * pct(100-a.ArmorBreak)))
	a.Resist = int(math.Round(float64(w.Resist) * pct(100-a.ResistBreak)))
	switch w.Trait {
	case "armor":
		a.Open = a.ArmorBreak >= w.Threshold
	case "resist":
		a.Open = a.ResistBreak >= w.Threshold
	case "weaken":
		a.Open = a.Weaken >= w.Threshold
	case "dual":
		a.Open = min(a.ArmorBreak, a.ResistBreak) >= w.Threshold
	case "guard":
		a.Open = r.sentinel(heroes) != nil && a.ArmorBreak >= w.Threshold
	}
}

func (r *battleConfig) bossTarget(actor *Unit, heroes []Unit, a *Tactic) *Unit {
	if u := r.sentinel(heroes); u != nil {
		a.Guard = true
		return u
	}
	if actor.Rage < r.RageMax {
		return r.target(actor, heroes)
	}
	// An unguarded ultimate reaches the rearmost column, then the closest lane.
	width := len(r.Columns)
	var out *Unit
	score := func(u *Unit) int {
		return u.Cell%width*len(r.Lanes) + int(math.Abs(float64(actor.Cell/width-u.Cell/width)))
	}
	for i := range heroes {
		u := &heroes[i]
		if u.HP > 0 && (out == nil || score(u) < score(out)) {
			out = u
		}
	}
	return out
}

func pct(v int) float64 { return float64(v) / 100 }

func (r *battleConfig) mitigation(school string, armor, resist int) float64 {
	def := armor
	if school == "arcane" {
		def = resist
	}
	return float64(r.DefenseBase) / float64(r.DefenseBase+def)
}

func (t *Tables) multiplier(actor, target *Unit, region, tier, round int, a *Tactic, kind string) float64 {
	if a == nil {
		return 1
	}
	r := &t.Battle
	if actor.ID < 0 {
		d := r.Disciplines[target.ID]
		w := &r.Wards[region]
		m := r.EnemyPower * w.attackScale(tier, round, a.Open) * pct(100-a.Weaken) * r.mitigation(w.School, d.Armor, d.Resist)
		if a.Guard {
			m *= pct(100 - d.Value)
		}
		return m
	}
	d := r.Disciplines[actor.ID]
	m := pct(d.Power) * pct(100+a.Rally) * r.mitigation(d.School, a.Armor, a.Resist)
	if !a.Open {
		m *= pct(r.ClosedPct[tier])
	}
	if d.Passive == "burst" && kind == "ultimate" || d.Passive == "crush" && a.Open ||
		d.Passive == "finish" && target.HP*100 <= t.Abyss.Tiers[tier].HP*r.FinishPct {
		m *= pct(100 + d.Value)
	}
	return m
}
