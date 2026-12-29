// This file is added to internal/pvp only by run.py's private overlay.
package pvp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
)

type ChannelRule struct{ ID, Threshold, Act, Guard, MaxCasters, OpenMs int }
type MediumHero struct {
	ID, HP, Rage, Speed, Beats, Initial, Gain, Seat, ShieldBP, RoundCapBP, DuelCapBP int
	Name, Ultimate, FX, Role, Passive, Effect, Condition, Field                      string
	Normal, Damage                                                                   float64
}
type Spread struct{ ID, TotalBP, PrimaryBP int }

type ChannelState struct {
	Value, OpenRound, Granted int
	GuardPaid                 bool
}
type ChannelFrame struct {
	Round, At, End, Actor, Target       int
	Kind                                string
	Guard                               bool
	Value                               [2]int
	Opened                              []int
	Grant, Damage, Absorbed, HP, Shield int
}
type MediumLab struct {
	Rule   ChannelRule
	Hero   MediumHero
	Spread []Spread
	// Per-run instrumentation. Neither callback is part of the saved rules.
	Observe   func(ChannelFrame)
	Sealed    [2]bool
	NoField   bool
	SplitTies bool
}

func MediumRules(r *Rules, dir string) (*Rules, error) {
	var rules []ChannelRule
	var heroes []MediumHero
	var spread []Spread
	for file, dst := range map[string]any{"tbchannel": &rules, "tbmedium": &heroes, "tbspread": &spread} {
		data, err := os.ReadFile(filepath.Join(dir, file+".json"))
		if err != nil {
			return nil, err
		}
		d := json.NewDecoder(bytes.NewReader(data))
		d.DisallowUnknownFields()
		if err := d.Decode(dst); err != nil {
			return nil, err
		}
	}
	if len(rules) != 1 || len(heroes) != 1 || len(spread) != teamSize {
		return nil, fmt.Errorf("incomplete medium rules")
	}
	c, h := rules[0], heroes[0]
	if c.ID != 1 || c.Threshold <= 0 || c.Act <= 0 || c.Guard < 0 || c.MaxCasters != 1 || c.OpenMs < 0 ||
		h.ID <= 0 || r.Heroes[h.ID].ID != 0 || h.Seat != r.GuardSeat || h.ShieldBP < 1 || h.RoundCapBP < h.ShieldBP || h.RoundCapBP > 10000 || h.DuelCapBP < h.ShieldBP || h.DuelCapBP > 10000 ||
		h.Role != "ranged" || h.Effect != "block" || h.Condition != "incomingUltimate" || h.Field == "" {
		return nil, fmt.Errorf("invalid candidate or ID collision: %d", h.ID)
	}
	for i, row := range spread {
		if row.ID != i+1 || row.TotalBP < 10000 || row.TotalBP > 20000 || row.PrimaryBP < 1 || row.PrimaryBP > 10000 ||
			i == 0 && (row.PrimaryBP != 10000 || row.TotalBP != 10000) || i > 0 && row.PrimaryBP == 10000 {
			return nil, fmt.Errorf("bad spread %+v", row)
		}
	}
	out := r.WithGrowth(nil, nil)
	out.Lab = &MediumLab{Rule: c, Hero: h, Spread: spread}
	p := &Passive{Name: h.Passive, Effect: h.Effect, Condition: h.Condition, Hint: "受到绝招", Initial: h.Initial, Gain: h.Gain}
	u := Unit{ID: h.ID, Name: h.Name, Ultimate: h.Ultimate, Ranged: true, HP: h.HP, MaxHP: h.HP, Rage: h.Rage, Speed: h.Speed, Passive: p, Meter: h.Initial}
	out.Heroes[h.ID] = hero{rosterUnit: rosterUnit{Unit: u, NormalDamage: int(math.Round(h.Normal * float64(r.NormalPower))),
		UltimateDamage: int(math.Round(h.Damage * float64(r.UltimatePower*h.Beats)))}, FX: h.FX, Beats: h.Beats}
	if err := out.validate(); err != nil {
		return nil, err
	}
	return out, nil
}

// Round the total, then the primary share. Later seats take the remainder.
func (s Spread) Split(power int) []int {
	total := (power*s.TotalBP + 5000) / 10000
	out := make([]int, s.ID)
	out[0] = (total*s.PrimaryBP + 5000) / 10000
	left := total - out[0]
	for i := 1; i < s.ID; i++ {
		out[i] = (left + i - 1) / (s.ID - 1)
	}
	return out
}

// One immutable target list. Reuse the real strike pipeline and target passives.
// Only the primary invokes the gear adapter, mutates actor rage or advances cooldowns.
func (r *Rules) channelTargets(b *Battle, actor, target *Unit, guard bool, at int, fx roundEffects) []Attack {
	if abs(actor.ID) != r.Lab.Hero.ID || actor.Rage != r.RageMax {
		return []Attack{r.strike(actor, target, b.Round, at, guard, fx)}
	}
	var others []*Unit
	for i := range b.Units {
		u := &b.Units[i]
		if u.HP > 0 && u != target && side(u.ID) != side(actor.ID) {
			others = append(others, u)
		}
	}
	slices.SortFunc(others, func(a, c *Unit) int { return r.Numbers[a.Cell] - r.Numbers[c.Cell] })
	before := *actor
	adapt := fx.encounter
	var powers []int
	fx.encounter = func(a Attack, m Move) Move {
		if adapt != nil {
			m = adapt(a, m)
		}
		powers = r.Lab.Spread[len(others)].Split(m.Power)
		m.Power = powers[0]
		return m
	}
	casts := []Attack{r.strike(actor, target, b.Round, at, guard, fx)}
	for i, u := range others {
		copy := before
		fx.encounter = func(a Attack, m Move) Move { m.Power = powers[i+1]; return m }
		casts = append(casts, r.strike(&copy, u, b.Round, at, false, fx))
	}
	return casts
}

func (r *Rules) beginChannelRound(b *Battle) {
	for s := range b.Channel {
		b.Channel[s].GuardPaid = false
		b.Channel[s].Granted = 0
	}
	// No shields carry into the boss adapter. Story wards are already in Round.Start.
	if len(b.Units) == teamSize+1 {
		for i := range b.Units {
			b.Units[i].Shield = 0
		}
	}
}

func (r *Rules) openFields(b *Battle, log *Round) []int {
	if r.Lab.NoField {
		return nil
	}
	var living [2]bool
	for _, u := range b.Units {
		if u.HP > 0 {
			living[side(u.ID)] = true
		}
	}
	if !living[0] || !living[1] {
		return nil
	}
	var opened []int
	for _, s := range []int{b.Priority, 1 - b.Priority} {
		meter := &b.Channel[s]
		owner := b.unit((1 - 2*s) * r.Lab.Hero.ID)
		if meter.OpenRound == 0 && meter.Value == r.Lab.Rule.Threshold && owner != nil && owner.HP > 0 && !r.Lab.Sealed[s] {
			meter.OpenRound = b.Round
			opened = append(opened, owner.ID)
			log.DurationMs += r.Lab.Rule.OpenMs
		}
	}
	return opened
}

func (r *Rules) channelCast(b *Battle, log *Round, actor, target *Unit, guard bool, fx roundEffects) {
	l := r.Lab
	team := side(actor.ID)
	state, other := &b.Channel[team], &b.Channel[1-team]
	casts := r.channelTargets(b, actor, target, guard, log.DurationMs, fx)
	a := casts[0]
	// All subtargets have the same clock: scan target-specific contacts as
	// history, but bill only one action, one hold and one activation check.
	log.Events = append(log.Events, casts...)
	log.DurationMs = a.End
	granted := 0
	if a.Kind == "ultimate" {
		log.PlaybackMs += r.UltimateHoldMs
		if state.OpenRound > 0 {
			for i := range b.Units {
				u := &b.Units[i]
				if side(u.ID) == team && u.HP > 0 && r.Numbers[u.Cell] == l.Hero.Seat {
					granted = min(u.MaxHP*l.Hero.ShieldBP/10000, u.MaxHP*l.Hero.RoundCapBP/10000-state.Granted)
					state.Granted += granted
					u.Shield += granted
					break
				}
			}
		}
	}
	if _, ok := r.Heroes[abs(actor.ID)]; ok {
		state.Value = min(l.Rule.Threshold, state.Value+l.Rule.Act)
	}
	if _, ok := r.Heroes[abs(target.ID)]; ok && guard && !other.GuardPaid {
		other.GuardPaid = true
		other.Value = min(l.Rule.Threshold, other.Value+l.Rule.Guard)
	}
	opened := r.openFields(b, log)
	if l.Observe != nil {
		frame := ChannelFrame{Round: b.Round, At: a.At, End: a.End, Actor: a.Hero, Target: a.Target, Guard: guard, Kind: a.Kind,
			Value: [2]int{b.Channel[0].Value, b.Channel[1].Value}, Opened: opened, Grant: granted, HP: target.HP}
		for _, u := range b.Units {
			if u.ID > 0 && r.Numbers[u.Cell] == l.Hero.Seat {
				frame.Shield = u.Shield
			}
		}
		for _, cast := range casts {
			for _, h := range cast.Hits {
				frame.Damage += h.Damage
				frame.Absorbed += h.Absorbed
			}
		}
		l.Observe(frame)
	}
}

// Counterfactual for duels only. Alternate the side winning each distinct
// cross-side speed tie. Entries were already sorted by the production queue.
func alternateTies(q []*Unit) {
	swap := false
	for len(q) > 0 {
		n := 1
		for n < len(q) && q[n].Speed == q[0].Speed {
			n++
		}
		if side(q[0].ID) != side(q[n-1].ID) {
			if swap {
				i := 1
				for side(q[i].ID) == side(q[0].ID) {
					i++
				}
				slices.Reverse(q[:i])
				slices.Reverse(q[i:n])
				slices.Reverse(q[:n])
			}
			swap = !swap
		}
		q = q[n:]
	}
}
