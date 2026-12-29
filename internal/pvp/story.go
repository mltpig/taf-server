package pvp

import (
	"cmp"
	"errors"
	"slices"
)

// Story shares the two-seat duel timeline. Negative IDs encode species on
// seat 1, never playable heroes. Do not mutate the shared roster or passives.
func (r *Rules) StartStory(stage int, f Formation) (Battle, error) {
	s := r.story(stage)
	if s == nil || !r.ValidFormation(f) || r.SpiritMax <= 0 {
		return Battle{}, errors.New("invalid story stage or formation")
	}
	if r.spirit(s.Spirit).ID == 0 {
		return Battle{}, errors.New("missing story spirit")
	}
	b := r.newBattle(0)
	b.Spirits = []int{r.spirit(f.Spirit).ID, s.Spirit}
	r.deploy(&b, 0, f)
	for i, id := range s.Foes {
		row := s.Beasts[i]
		source := r.Heroes[row.PassiveHero].Passive
		if source == nil {
			return Battle{}, errors.New("missing story passive")
		}
		passive := *source
		passive.Name = row.PassiveName
		cell := s.Cells[i]
		guard := r.Numbers[cell] == r.GuardSeat
		hp, rage := s.HP, s.InitialRage
		if i == 0 {
			hp += s.LordHP
			rage = s.LordRage
		}
		if !row.Ranged {
			hp += s.MeleeHP
		}
		if guard {
			hp += s.GuardHP
		}
		b.Units = append(b.Units, Unit{ID: -1 - id, Name: row.Name, Ultimate: row.Ultimate, Speed: row.Speed,
			Ranged: row.Ranged, Cell: cell, Guard: guard, MaxHP: hp, HP: hp, Rage: rage,
			Passive: &passive, Meter: passive.Initial})
	}
	turn := r.storyTurn(stage, &b)
	turn.open()
	return b, nil
}

// StoryOrder chooses the next sealed order from public pre-round state alone.
// Persist it privately before accepting the player's order. Ties follow the
// displayed seat number, regardless of the order in which heroes were saved.
func (r *Rules) StoryOrder(stage int, b *Battle) Order {
	if r.Automatic() {
		return Order{}
	}
	s := r.story(stage)
	if s == nil || b == nil || b.Reason != "pending" || s.Opening == "hold" && b.Round == 1 {
		return Order{}
	}
	var charge Skill
	for _, s := range r.Skills {
		if s.Mode == "charge" {
			charge = s
		}
	}
	plan := func(mode string, u *Unit) Order {
		for _, s := range r.Skills {
			if s.Mode == mode && u != nil && s.Cost <= b.Mana[1] {
				return Order{s.ID, u.ID}
			}
		}
		return Order{}
	}
	living := make([]*Unit, 0, len(b.Units))
	for i := range b.Units {
		if b.Units[i].HP > 0 {
			living = append(living, &b.Units[i])
		}
	}
	slices.SortFunc(living, func(a, c *Unit) int {
		return cmp.Or(cmp.Compare(a.HP, c.HP), cmp.Compare(r.Numbers[a.Cell], r.Numbers[c.Cell]))
	})
	var wounded, guard, ally, weakest, ready *Unit
	for _, u := range living {
		if u.ID < 0 {
			if wounded == nil {
				wounded = u
			}
			if u.Guard {
				guard = u
			}
			if u.Rage < b.RageMax && u.Rage+charge.Value >= b.RageMax && (ally == nil || u.Speed > ally.Speed) {
				ally = u
			}
		} else if u.Shield == 0 {
			if weakest == nil {
				weakest = u
			}
			if u.Rage >= b.RageMax-r.RageHit && (ready == nil || u.Speed > ready.Speed) {
				ready = u
			}
		}
	}
	switch {
	case ready != nil && b.Mana[1] > 0 && ((b.Round+s.DrainPhase)%3 != 0 || b.Mana[1] == 1):
		return plan("drain", ready)
	case wounded != nil && wounded.HP*s.WardDivisor < wounded.MaxHP && wounded.Rage >= b.RageMax-r.RageAttack:
		return plan("ward", wounded)
	case weakest != nil && weakest.HP < s.FinishHP:
		return plan("focus", weakest)
	case ally != nil:
		return plan("charge", ally)
	case b.Round == 1 && s.Opening == "ward":
		return plan("ward", cmp.Or(guard, wounded))
	default:
		return plan("focus", weakest)
	}
}

// ResolveStory takes the server's sealed second order. The persisted board
// already includes this round's opening effects, even after a reconnect.
func (r *Rules) ResolveStory(stage int, b *Battle, orders [2]Order, auto [2]bool) error {
	s := r.story(stage)
	if s == nil || b == nil || len(b.Spirits) != 2 || len(b.Units) != 2*teamSize || b.Round != len(b.Rounds)+1 {
		return errors.New("invalid story battle")
	}
	for i, id := range s.Foes {
		if b.Units[i+teamSize].ID != -1-id {
			return errors.New("story opponent mismatch")
		}
	}
	turn := r.storyTurn(stage, b)
	if err := turn.r.resolve(b, orders, auto, [32]byte{}, &turn); err != nil {
		return err
	}
	if b.Reason == "pending" {
		turn.open()
	}
	return nil
}

// This per-round adapter is reconstructed from the saved battle. No pointers
// to players, pending commands or rule callbacks need to survive in JSON.
type storyTurn struct {
	*storySnapshot
	b    *Battle
	lord *Unit
	r    *Rules
}

// Teaching and practice use the same locked preferences as the live turn.
func (r *Rules) storyTurn(stage int, b *Battle) storyTurn {
	// Command puzzles and legacy lessons have fixed openings and exact
	// solutions tuned to the old capped meter. Live story uses the roster.
	if !r.Automatic() && r.CarryRage {
		training := *r
		training.CarryRage = false
		r = &training
	}
	return storyTurn{r.story(stage), b, b.unit(-1 - stage), r}
}

func (s storyTurn) move(a Attack, m Move) Move {
	if a.Hero > 0 {
		return m
	}
	row := s.Beasts[slices.Index(s.Foes[:], -1-a.Hero)]
	m.FX = row.FX
	if a.Kind == "ultimate" {
		m.Power, m.Beats = s.Power, row.Beats
		if a.Hero == s.lord.ID {
			m.Power += s.LordPower
		}
		if row.Skill.boost(s, a) {
			m.Power = (m.Power*(100+row.Skill.Value) + 50) / 100
		}
	} else {
		m.Power, m.Beats = s.Normal, 1
		if a.Hero == s.lord.ID {
			m.Power += s.LordNormal
		}
	}
	return m
}
