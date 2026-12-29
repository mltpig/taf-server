package pvp

import "errors"

// DuelGrowth uses signed battlefield IDs. The two copies of a hero can have
// completely different development. The source Rules stay shared and immutable.
type DuelGrowth map[int]int

func (g DuelGrowth) valid(units []Unit) bool {
	if len(g) != 2*teamSize || len(units) != len(g) {
		return false
	}
	for _, u := range units {
		if bp, ok := g[u.ID]; !ok || bp < 0 {
			return false
		}
	}
	return true
}

// ApplyOpening is called once, before publishing the first turn. Derive
// maximum HP from the roster row, never from an already adjusted live value.
func (r *Rules) ApplyOpening(b *Battle, growth DuelGrowth) error {
	if b.Round != 1 || len(b.Rounds) != 0 || !growth.valid(b.Units) {
		return errors.New("invalid opening duel growth")
	}
	for i := range b.Units {
		u := &b.Units[i]
		u.MaxHP = GrowthValue(r.Heroes[abs(u.ID)].MaxHP, growth[u.ID])
		u.HP = u.MaxHP
	}
	return nil
}

// ResolveDuel scales only base casts before applying equipment. The adapter
// owns the signed actor's independent cooldowns. No equipment is read from
// either player's live profile after they take their seat.
func (r *Rules) ResolveDuel(b *Battle, orders [2]Order, auto [2]bool, seed [32]byte, growth DuelGrowth, equip func([]Unit, Attack, Move) Move) error {
	if !growth.valid(b.Units) || equip == nil {
		return errors.New("missing duel loadout")
	}
	return r.resolveMoves(b, orders, auto, seed, nil, func(a Attack, m Move) Move {
		m.Power = GrowthValue(m.Power, growth[a.Hero])
		for i := range b.Units {
			if b.Units[i].ID == a.Target {
				u := b.Units[i]
				m.DuelTarget = &u
				break
			}
		}
		start := side(a.Hero) * teamSize
		return equip(b.Units[start:start+teamSize], a, m)
	})
}
