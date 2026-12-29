package pvp

import (
	"cmp"
	"slices"
)

// MediumRosterTrial drives an isolated, order-free preview. The caller installs
// up to one medium per team on a private Rules copy. split allocates a single
// ultimate budget among live targets. finish sees the completed cast, applies
// team effects and returns the time after any inserted awakenings.
func (r *Rules) MediumRosterTrial(b *Battle, mediums [2]int, split func(int, int) []int, finish func([]Attack) int) error {
	if err := r.validate(); err != nil {
		return err
	}
	var fx roundEffects // Passives accumulate normally, with no guardian bonus.
	at := 0
	for {
		var queue []*Unit
		for i := range b.Units {
			u := &b.Units[i]
			if u.HP > 0 {
				queue = append(queue, u)
			}
		}
		slices.SortFunc(queue, func(a, c *Unit) int {
			return cmp.Or(cmp.Compare(c.Speed, a.Speed),
				cmp.Compare(side(a.ID)^b.Priority, side(c.ID)^b.Priority),
				cmp.Compare(r.Numbers[a.Cell], r.Numbers[c.Cell]))
		})
		fx.previous, fx.current = fx.current, nil
		var plans [2]plan
		for _, actor := range queue {
			if actor.HP == 0 {
				continue
			}
			s := side(actor.ID)
			primary, guard := r.target(b, actor, &plans[s], nil)
			if primary == nil {
				break
			}
			var cast []Attack
			if actor.ID == mediums[s] && actor.Rage >= r.RageMax {
				var secondary []*Unit
				for _, u := range queue {
					if u.HP > 0 && side(u.ID) != s && u != primary {
						secondary = append(secondary, u)
					}
				}
				slices.SortFunc(secondary, func(a, c *Unit) int {
					return cmp.Compare(r.Numbers[a.Cell], r.Numbers[c.Cell])
				})
				// Only the primary can consume guard, accumulate offensive
				// passive meter or spend rage. All targets roll their own defense.
				clone := *actor
				clone.Passive = nil
				powers := split(r.Heroes[abs(actor.ID)].UltimateDamage, len(secondary)+1)
				strike := func(caster, target *Unit, intercept bool, power int) {
					effects := fx
					effects.encounter = func(_ Attack, m Move) Move {
						m.Power = power
						return m
					}
					cast = append(cast, r.strike(caster, target, b.Round, at, intercept, effects))
				}
				strike(actor, primary, guard, powers[0])
				for i, t := range secondary {
					caster := clone
					strike(&caster, t, false, powers[i+1])
				}
			} else {
				cast = append(cast, r.strike(actor, primary, b.Round, at, guard, fx))
			}
			fx.current = append(fx.current, cast...)
			at = finish(cast)
		}
		if b.decide() {
			return nil
		}
		b.next()
	}
}
