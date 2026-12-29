package pvp

import (
	"fmt"
	"math/rand/v2"
)

type Spirit struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Effect string `json:"effect"`
	Bonus  int    `json:"bonus"`
}

type Passive struct {
	Name      string `json:"name"`
	Effect    string `json:"effect"`
	Condition string `json:"condition"`
	Hint      string `json:"hint"`
	Initial   int    `json:"initial"`
	Gain      int    `json:"gain"`
	Threshold int    `json:"threshold"`
}

func (r *Rules) spirit(id int) Spirit {
	if id == 0 {
		id = r.Default.Spirit
	}
	for _, s := range r.Spirits {
		if s.ID == id {
			return s
		}
	}
	return Spirit{}
}

func (r *Rules) validatePassives() error {
	if r.SpiritMax <= 0 || r.Default.Spirit <= 0 || r.spirit(r.Default.Spirit).ID == 0 {
		return fmt.Errorf("pvp: invalid spirit threshold or default")
	}
	bonus := map[string]int{"block": 0, "dodge": 0, "immune": 0, "crit": 0}
	ids := map[int]bool{}
	for _, s := range r.Spirits {
		b, ok := bonus[s.Effect]
		if !ok || b != 0 || s.Bonus <= 0 || s.Bonus >= r.SpiritMax || s.Name == "" || s.ID <= 0 || ids[s.ID] {
			return fmt.Errorf("pvp: invalid or duplicate spirit %d", s.ID)
		}
		ids[s.ID], bonus[s.Effect] = true, s.Bonus
	}
	owners := map[string]bool{}
	for id, h := range r.Heroes {
		p := h.Passive
		if h.Chances != (Chances{}) || p == nil && h.Meter != 0 {
			return fmt.Errorf("pvp: unexpected combat attributes on hero %d", id)
		}
		if p == nil {
			continue
		}
		if p.Name == "" || p.Hint == "" || p.Initial < 0 || p.Initial >= r.SpiritMax || p.Initial != h.Meter ||
			p.Gain <= 0 || bonus[p.Effect] <= 0 || p.Gain > r.SpiritMax-bonus[p.Effect] ||
			!p.validCondition(h.Guard, r.RageMax) {
			return fmt.Errorf("pvp: invalid passive for hero %d", id)
		}
		owners[p.Effect] = true
	}
	if len(owners) != len(bonus) {
		return fmt.Errorf("pvp: each combat effect needs a spirit and at least one passive")
	}
	return nil
}

func (p *Passive) validCondition(canGuard bool, rageMax int) bool {
	attack := p.Effect == "crit"
	switch p.Condition {
	case "castUltimate", "faster", "sameLane", "allyUltimate", "repeatTarget":
		return attack && p.Threshold == 0
	case "targetHp", "selfHp":
		return attack == (p.Condition == "targetHp") && p.Threshold > 0 && p.Threshold <= 100
	case "selfRage":
		return !attack && p.Threshold > 0 && p.Threshold <= rageMax
	case "guard":
		return !attack && canGuard && p.Threshold == 0
	case "afterBloom":
		return p.Effect == "immune" && p.Threshold == 0
	case "incomingUltimate", "incomingNormal", "incomingRanged", "incomingMelee",
		"afterUltimate", "beforeTurnUltimate", "repeatHit", "frontOrLane":
		return !attack && p.Threshold == 0
	}
	return false
}

// A living unit acts at most once per round. Signed IDs keep mirror
// matchups distinct. Never rely on a client-provided buff or target ID.
func actionOf(events []Attack, id int) *Attack {
	for i := range events {
		if events[i].Hero == id {
			return &events[i]
		}
	}
	return nil
}

func (p *Passive) qualifies(a *Attack, actor, target *Unit, history *roundEffects) bool {
	switch p.Condition {
	case "castUltimate", "incomingUltimate":
		return a.Kind == "ultimate"
	case "incomingNormal":
		return a.Kind == "normal"
	case "incomingRanged":
		return actor.Ranged
	case "incomingMelee":
		return !actor.Ranged
	case "guard":
		return a.Guard
	case "targetHp", "selfHp":
		return int64(target.HP)*100 <= int64(target.MaxHP)*int64(p.Threshold)
	case "selfRage":
		return target.Rage >= p.Threshold
	case "faster":
		return actor.Speed > target.Speed
	case "afterUltimate":
		last := actionOf(history.current, target.ID)
		if last == nil {
			last = actionOf(history.previous, target.ID)
		}
		return last != nil && last.Kind == "ultimate"
	case "beforeTurnUltimate":
		return a.Kind == "ultimate" && actionOf(history.current, target.ID) == nil
	case "sameLane":
		return actor.Cell/width == target.Cell/width
	case "allyUltimate":
		for _, events := range [][]Attack{history.current, history.previous} {
			for i := range events {
				e := &events[i]
				if e.Kind != "ultimate" || e.Target != target.ID || e.Hero == actor.ID || side(e.Hero) != side(actor.ID) {
					continue
				}
				// A shield may absorb the opening hits. Any HP loss qualifies.
				for _, hit := range e.Hits {
					if hit.Damage > 0 {
						return true
					}
				}
			}
		}
	case "repeatTarget":
		last := actionOf(history.previous, actor.ID)
		return last != nil && last.Target == target.ID && !last.Immune && !last.Dodge
	case "afterBloom":
		// Only the first incoming cast since a landed ultimate may charge
		// the field. Even a fully shielded or immune response spends it.
		// Walking signed actions backwards also works after a room restore.
		for _, events := range [][]Attack{history.current, history.previous} {
			for i := len(events) - 1; i >= 0; i-- {
				e := &events[i]
				if e.Target == target.ID {
					return false
				}
				if e.Hero == target.ID && e.Kind == "ultimate" {
					return !e.Dodge && !e.Immune
				}
			}
		}
	case "repeatHit": // Rooms created before the Flower Field revision.
		for i := range history.current {
			e := &history.current[i]
			if e.Target == target.ID && !e.Dodge && !e.Immune {
				return true
			}
		}
	case "frontOrLane":
		return actor.Cell/width == target.Cell/width || target.Cell%width == width-1
	}
	return false
}

// Evaluate once against pre-hit state. Keep a copy of the result for the
// public report, including an explicit zero when the cost is exactly met.
func (r *Rules) accumulate(u *Unit, spirit Spirit) (meter *int, bonus int, triggered bool) {
	p := u.Passive
	if spirit.Effect == p.Effect {
		bonus = spirit.Bonus
	}
	next := u.Meter + p.Gain + bonus
	if next >= r.SpiritMax {
		next -= r.SpiritMax
		triggered = true
	}
	u.Meter = next
	return &next, bonus, triggered
}

type roundEffects struct {
	enemyUltimateFrom int // Only set by the single-boss adapter.
	story             *storyTurn
	encounter         func(Attack, Move) Move
	spirits           [2]Spirit
	legacy            *rand.Rand
	previous, current []Attack // read-only, strictly before this cast
}

func (r *Rules) effects(b *Battle, seed [32]byte) roundEffects {
	if r.SpiritMax == 0 {
		return roundEffects{legacy: legacyStream(seed, b.Round)}
	}
	fx := roundEffects{spirits: [2]Spirit{r.spirit(b.Spirits[0]), r.spirit(b.Spirits[1])}}
	if n := len(b.Rounds); n > 0 {
		fx.previous = b.Rounds[n-1].Events
	}
	return fx
}

func (r *Rules) applyEffects(a *Attack, actor, target *Unit, round roundEffects) {
	if round.legacy != nil {
		a.legacyRolls(round.legacy, actor, target)
		return
	}
	// Avoidance protects both the defender's shield and the attacker's
	// accumulated critical meter. A block can coexist with a critical.
	if p := target.Passive; p != nil && p.Effect != "crit" && p.qualifies(a, actor, target, &round) {
		var triggered bool
		a.TargetMeter, a.TargetBonus, triggered = r.accumulate(target, round.spirits[side(target.ID)])
		if triggered {
			switch p.Effect {
			case "immune":
				a.Immune = true
				return
			case "dodge":
				a.Dodge = true
				return
			case "block":
				a.Block = true
			}
		}
	}
	if p := actor.Passive; p != nil && p.Effect == "crit" && p.qualifies(a, actor, target, &round) {
		a.HeroMeter, a.HeroBonus, a.Crit = r.accumulate(actor, round.spirits[side(actor.ID)])
	}
}
