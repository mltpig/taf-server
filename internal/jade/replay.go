package jade

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
)

// Replay upgrades only the display of historical snapshots. The database
// timeline, hash, settlement deadline, outcome and loot remain unchanged.
func (t *Tables) Replay(raw json.RawMessage) (json.RawMessage, error) {
	var b Battle
	if err := json.Unmarshal(raw, &b); err != nil {
		return nil, err
	}
	// Five-hero fights are already complete authoritative reports. Never
	// reinterpret them with the historical four-slot migration or replace
	// their frozen actors, move timing, passive values or equipment.
	if t.ValidFiveTeam(b.Team, b.Region, b.Tier) {
		if b.Mode != "turn" || b.HP <= 0 || b.DurationMs <= 0 || len(b.Events) == 0 ||
			b.Cells == nil || !t.ValidFiveCells(b.Cells) || len(b.Units) != len(b.Team)+1 ||
			b.Units[len(b.Team)].ID != -1 {
			return nil, fmt.Errorf("invalid five-hero abyss timeline")
		}
		return raw, nil
	}
	if !t.ValidTeam(b.Team, b.Region, b.Tier) || b.HP <= 0 || b.DurationMs <= 0 {
		return nil, fmt.Errorf("invalid legacy abyss timeline")
	}
	r := &t.Battle
	lord := r.Lords[b.Region]
	if b.Mode == "turn" && len(b.Units) == len(b.Team)+1 {
		boss := b.Units[len(b.Team)]
		if boss.ID == -1 && boss.Name == lord.Name && boss.Ultimate == lord.Ultimate && boss.Skin == lord.Skin {
			return raw, nil
		}
	}
	if b.Cells == nil || !t.ValidCells(b.Cells) {
		b.Cells = r.DefaultCells
	}
	if b.RageMax <= 0 {
		b.RageMax = r.RageMax
	}
	initial := t.lineup(b.Team, b.Cells, b.HP, b.Region)
	if len(b.Units) == 0 {
		// V1 had a single boss and flat, interleaved strike records.
		b.Units = initial
		if err := r.legacyHits(raw, &b); err != nil {
			return nil, err
		}
	} else {
		// Remove retired actors before looking up their now absent styles.
		n := len(b.Units)
		b.Units = slices.DeleteFunc(b.Units, func(u Unit) bool { return u.ID == -2 || u.ID == -3 })
		for i := range b.Units {
			u := &b.Units[i]
			j := slices.IndexFunc(initial, func(v Unit) bool { return v.ID == u.ID })
			if j < 0 {
				return nil, fmt.Errorf("unknown legacy unit %d", u.ID)
			}
			v := initial[j]
			u.Cell, u.Ranged = v.Cell, v.Ranged
			if u.ID == -1 {
				u.Name, u.Skin, u.Ultimate = v.Name, v.Skin, v.Ultimate
			}
		}
		// Saved attacks keep their original hit count and timing, even when
		// this region's new boss performs more or fewer strikes.
		for _, a := range b.Events {
			if a.Hero < 0 {
				for j := range a.Hits {
					a.Hits[j].FX = lord.FX
				}
			}
		}
		if b.Mode == "auto" {
			b.Events = serialHits(b.Events)
		} else {
			// V2 already has one serial action per turn and includes a
			// round number. A single skill could hit multiple opponents.
			for i := range b.Events {
				e := &b.Events[i]
				if len(e.Hits) == 0 {
					return nil, fmt.Errorf("missing legacy attack target")
				}
				e.Target = e.Hits[0].Target
			}
		}
		if n != len(b.Units) {
			if err := r.mergeOpponents(&b); err != nil {
				return nil, err
			}
		}
	}
	if len(b.Events) == 0 || len(b.Events) > b.DurationMs {
		return nil, fmt.Errorf("invalid legacy abyss duration")
	}
	if b.Events[0].Round == 0 {
		r.retime(&b)
	}
	b.Mode = "turn"
	return json.Marshal(b)
}

// Combine the old front line into one visible health bar. Add only damage
// actually absorbed by the retired enemies. Adding their entire health would
// leave the boss alive in victories where a guard was never defeated.
func (r *battleConfig) mergeOpponents(b *Battle) error {
	index := slices.IndexFunc(b.Units, func(u Unit) bool { return u.ID == -1 })
	if index < 0 {
		return fmt.Errorf("missing legacy abyss lord")
	}
	for i := range b.Events {
		a := &b.Events[i]
		if a.Hero < -1 {
			a.Hero = -1
		}
		if a.Target < -1 {
			a.Target = -1
		}
		for j := range a.Hits {
			h := &a.Hits[j]
			if h.Target >= -1 {
				continue
			}
			// An old finishing blow can lack its echo or have a reduced
			// echo. Do not manufacture a second hit against the merged HP.
			if h.HP == 0 && (h.Kind == a.Kind || h.Kind == "jade" && h.FX == "echo") {
				h.Truncated = slices.ContainsFunc(b.Units, func(u Unit) bool { return u.ID == a.Hero && u.Echo })
			}
			b.HP += h.Damage
			h.Target = -1
		}
	}
	b.Units[index].HP = b.HP
	hp := b.HP
	for _, a := range b.Events {
		for j := range a.Hits {
			h := &a.Hits[j]
			if h.Target == -1 {
				hp -= h.Damage
				h.HP = hp
			}
		}
	}
	if hp < 0 || (hp == 0) != b.Win {
		return fmt.Errorf("inconsistent legacy abyss outcome")
	}
	return nil
}

// Preserve the exact order of damage in an old simultaneous battle, including
// ties. A cancelled windup has no hits. A cast interleaved with another unit's
// hit is split into contiguous groups without duplicating damage.
func serialHits(events []Attack) []Attack {
	type strike struct {
		index int
		hit   Hit
	}
	var hits []strike
	for i, e := range events {
		for _, h := range e.Hits {
			hits = append(hits, strike{i, h})
		}
	}
	slices.SortStableFunc(hits, func(a, b strike) int { return cmp.Compare(a.hit.At, b.hit.At) })
	var result []Attack
	last := -1
	rage := map[int]int{}
	emitted := make([]bool, len(events))
	for _, s := range hits {
		if s.index != last {
			a := events[s.index]
			a.Target = s.hit.Target
			a.Hits = nil
			if emitted[s.index] {
				a.Rage = rage[a.Hero]
			}
			rage[a.Hero] = a.Rage
			emitted[s.index] = true
			result = append(result, a)
			last = s.index
		}
		e := &result[len(result)-1]
		e.Hits = append(e.Hits, s.hit)
		rage[s.hit.Target] = s.hit.Rage
	}
	return result
}

// Historical non-turn fights get compact, non-overlapping display slots that
// sum to the saved duration. A second action by the same unit starts a round.
func (r *battleConfig) retime(b *Battle) {
	round := 1
	seen := map[int]bool{}
	for i := range b.Events {
		a := &b.Events[i]
		if seen[a.Hero] {
			round++
			clear(seen)
		}
		seen[a.Hero] = true
		a.Round = round
		a.At = i * b.DurationMs / len(b.Events)
		a.End = (i + 1) * b.DurationMs / len(b.Events)
		duration, windup := r.NormalMs, r.NormalHitMs
		if a.Kind == "ultimate" {
			duration, windup = r.UltimateMs, r.UltimateHitMs
		}
		width := a.End - a.At
		first := a.At + width*windup/duration
		last := a.End - width*r.RecoverMs/duration
		for j := range a.Hits {
			a.Hits[j].At = first + (last-first)*j/max(1, len(a.Hits)-1)
		}
	}
	b.RoundLimit = round
	if b.Reason != "limit" {
		b.RoundLimit = max(round, r.RoundLimit)
	}
}

func (r *battleConfig) legacyHits(raw json.RawMessage, b *Battle) error {
	var old struct {
		Events []struct {
			Hero int
			Hit
		} `json:"events"`
	}
	if err := json.Unmarshal(raw, &old); err != nil {
		return err
	}
	b.Events = nil
	b.Reason = "limit"
	if b.Win {
		b.Reason = "kill"
	}
	// Group nearby strikes per actor and retain the last attacker of each
	// window, including the original killing blow.
	for _, e := range old.Events {
		if e.At < 0 || e.At > b.DurationMs || !slices.Contains(b.Team, e.Hero) || e.Damage <= 0 {
			return fmt.Errorf("invalid legacy abyss hit")
		}
		bucket := e.At / r.NormalMs
		a := Attack{At: bucket, Hero: e.Hero, Target: -1, Kind: "normal"}
		for i := len(b.Events) - 1; i >= 0 && b.Events[i].At == bucket; i-- {
			if b.Events[i].Hero == e.Hero {
				a = b.Events[i]
				b.Events = slices.Delete(b.Events, i, i+1)
				break
			}
		}
		if e.Kind == "ultimate" {
			a.Kind = "ultimate"
		}
		e.Target = -1
		if e.Kind == "" {
			e.Kind = a.Kind
		}
		if e.FX == "" {
			e.FX = r.Skills[e.Hero].FX
		}
		a.Hits = append(a.Hits, e.Hit)
		b.Events = append(b.Events, a)
	}
	rage := map[int]int{}
	for _, u := range b.Units {
		rage[u.ID] = u.Rage
	}
	hp := b.HP
	for i := range b.Events {
		a := &b.Events[i]
		a.Rage = min(r.RageMax, rage[a.Hero]+r.RageAttack)
		if a.Kind == "ultimate" {
			a.Rage = 0
		}
		rage[a.Hero] = a.Rage
		for j := range a.Hits {
			h := &a.Hits[j]
			hp -= h.Damage
			h.HP = hp
			rage[-1] = min(r.RageMax, rage[-1]+r.RageHit)
			h.Rage = rage[-1]
		}
	}
	if hp < 0 || (hp == 0) != b.Win {
		return fmt.Errorf("inconsistent legacy abyss result")
	}
	return nil
}
