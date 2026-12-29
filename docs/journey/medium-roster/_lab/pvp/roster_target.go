// Adapted from the original medium-design experiment. Private overlay only.
package pvp

import "slices"

// Round the total, then the primary share. Later seats take the remainder.
func (s Spread) Split(power int) []int {
	total := int((int64(power)*int64(s.TotalBP) + 5000) / 10000)
	out := make([]int, s.ID)
	out[0] = int((int64(total)*int64(s.PrimaryBP) + 5000) / 10000)
	left := total - out[0]
	for i := 1; i < s.ID; i++ {
		out[i] = (left + i - 1) / (s.ID - 1)
	}
	return out
}

// One immutable target list. Reuse the real strike pipeline and target passives.
// Only the primary invokes the gear adapter, mutates actor rage or advances cooldowns.
func (r *Rules) rosterTargets(b *Battle, actor, target *Unit, guard bool, at int, fx roundEffects) []Attack {
	if _, ok := r.Lab.Fields[abs(actor.ID)]; !ok || actor.Rage != r.RageMax {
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
		copy.Passive = nil // no secondary crit, no gain/spend of the attacker meter
		fx.encounter = func(a Attack, m Move) Move { m.Power = powers[i+1]; return m }
		casts = append(casts, r.strike(&copy, u, b.Round, at, false, fx))
	}
	return casts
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
