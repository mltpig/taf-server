// Combat resolves one primary target and all secondary targets in a single cast.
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
	if !r.canUltimate(actor, b.Round, fx) {
		return []Attack{r.strike(actor, target, b.Round, at, guard, fx)}
	}
	if fx.story != nil && actor.ID < 0 {
		if skill := fx.story.beastSkill(actor.ID); skill.Targets > 1 {
			return r.beastCastTargets(b, actor, target, guard, at, fx, skill)
		}
	}
	if _, ok := r.Lab.Fields[abs(actor.ID)]; !ok {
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

func (skill beastSkill) reaches(primary, other *Unit) bool {
	switch skill.Area {
	case "lane":
		return primary.SameLane(*other)
	case "rank":
		return primary.Cell%width == other.Cell%width
	case "cross":
		return abs(primary.Cell/width-other.Cell/width)+abs(primary.Cell%width-other.Cell%width) == 1
	case "swift", "weak", "all":
		return true
	}
	return false
}

// Resolve guard first, then lock the area around the actual primary target.
// Each secondary uses its own share of the unmodified species move.
func (r *Rules) beastCastTargets(b *Battle, actor, primary *Unit, guard bool, at int, fx roundEffects, skill beastSkill) []Attack {
	var others []*Unit
	for i := range b.Units {
		u := &b.Units[i]
		if u.ID > 0 && u.HP > 0 && u != primary && skill.reaches(primary, u) {
			others = append(others, u)
		}
	}
	if len(others) == 0 {
		return []Attack{r.strike(actor, primary, b.Round, at, guard, fx)}
	}
	slices.SortFunc(others, func(a, c *Unit) int {
		if skill.Area == "swift" && a.Speed != c.Speed {
			return c.Speed - a.Speed
		}
		if skill.Area == "weak" && a.HP != c.HP {
			return a.HP - c.HP
		}
		return r.Numbers[a.Cell] - r.Numbers[c.Cell]
	})
	others = others[:min(len(others), skill.Targets-1)]
	before := *actor
	before.Passive = nil
	adapt := fx.encounter
	var splash Move
	fx.encounter = func(a Attack, m Move) Move {
		m = adapt(a, m)
		splash = Move{Power: (m.Power*skill.SplashPct + 50) / 100, Beats: m.Beats, FX: m.FX}
		m.Power = (m.Power*skill.PrimaryPct + 50) / 100
		return m
	}
	casts := make([]Attack, 1, len(others)+1)
	casts[0] = r.strike(actor, primary, b.Round, at, guard, fx)
	fx.encounter = func(Attack, Move) Move { return splash }
	// Stage modifiers identify the lord by pointer. Preserve that identity
	// for secondary hits without changing the real actor or the shared turn.
	var caster Unit
	if actor == fx.story.lord {
		turn := *fx.story
		turn.lord = &caster
		fx.story = &turn
	}
	for _, u := range others {
		caster = before
		casts = append(casts, r.strike(&caster, u, b.Round, at, false, fx))
	}
	return casts
}

// For duels, alternate the side winning each distinct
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
