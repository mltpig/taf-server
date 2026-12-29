package pvp

import (
	"cmp"
	"slices"
)

// TinglanTrial runs only the offline trial command. Keep the card out of Load,
// matchmaking and persisted battles. Finish sees every target of one cast and
// returns the end of any inserted animation on the same millisecond clock.
func (r *Rules) TinglanTrial(b *Battle, medium int, finish func([]Attack) int) {
	var fx roundEffects // keep passives, without the legacy spirit bonus or orders
	at := 0
	for {
		queue := make([]*Unit, 0, len(b.Units))
		for i := range b.Units {
			if b.Units[i].HP > 0 {
				queue = append(queue, &b.Units[i])
			}
			b.Units[i].Shield = 0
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
			var cast []Attack
			if abs(actor.ID) == medium && actor.Rage >= r.RageMax {
				// Resolve each defender against the same pre-cast attacker.
				// No redirection or consumption of single-target guard charges.
				for i := range b.Units {
					t := &b.Units[i]
					if t.HP > 0 && side(actor.ID) != side(t.ID) {
						caster := *actor
						cast = append(cast, r.strike(&caster, t, b.Round, at, false, fx))
					}
				}
				if len(cast) > 0 {
					actor.Rage = cast[0].Rage
				}
			} else if t, guard := r.target(b, actor, &plans[side(actor.ID)], nil); t != nil {
				cast = append(cast, r.strike(actor, t, b.Round, at, guard, fx))
			}
			if len(cast) == 0 {
				break
			}
			fx.current = append(fx.current, cast...)
			at = finish(cast)
		}
		if b.decide() {
			return
		}
		b.next()
	}
}
