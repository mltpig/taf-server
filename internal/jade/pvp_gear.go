package jade

import (
	"fmt"
	"math"
	"slices"
	"taf-server/internal/pvp"
)

type duelKit struct {
	SoftBP, MultiplierBP, Pieces int
	Set                          *pvp.DuelSet `json:",omitempty"`
	// Each target records the last two distinct allies who landed an ultimate.
	// A hero cannot trigger its own linked follow-up.
	LastTarget          int
	Struck, Intercepted bool
	Ult                 [2]mark
}
type mark struct{ Hero, Round int }

func (t *Tables) checkDuelGear(r *pvp.Rules) error {
	if r.DuelGear == nil || len(r.DuelGear.Sets) != len(t.Jade.Sets) || len(t.Jade.Thresholds) != 3 {
		return fmt.Errorf("jade: incomplete duel sets")
	}
	for i, row := range r.DuelGear.Sets {
		if row.Name != t.Jade.Sets[i].Name {
			return fmt.Errorf("jade: mismatched duel set %d", i)
		}
	}
	return nil
}

// Only new PvP rooms use the duel budget. PvE and old snapshots keep their
// own effects. Count each distinct two-piece bonus once, including 4+2/2+2+2.
func (t *Tables) FreezeDuel(team []int, kits map[int]Bonus, guest bool) Equipment {
	cfg := t.Five.DuelGear
	th := t.Jade.Thresholds
	out := make(Equipment, len(team))
	for _, id := range team {
		k := kits[id]
		h := &equippedHero{Stats: k.Stats, Duel: &duelKit{SoftBP: cfg.SoftBP, MultiplierBP: 10000}}
		pairs := 0
		for i, n := range k.Counts {
			if n < th[0] {
				continue
			}
			pairs++
			h.Stats.Attack += float64(cfg.PairBP)/10000 - t.Jade.Sets[i].Bonus
			if n < th[1] {
				continue
			}
			row := cfg.Sets[i]
			h.Duel.Set = &row
			h.Duel.Pieces = th[1]
			if n >= th[2] {
				h.Duel.Pieces = th[2]
				h.Duel.MultiplierBP = cfg.SixBP
			}
		}
		if pairs > 1 && h.Duel.Pieces == th[1] {
			h.Duel.MultiplierBP = cfg.MixBP
		}
		if guest {
			id = -id
		}
		out[id] = h
	}
	return out
}

func (k *duelKit) burst(u, target pvp.Unit, enemy *duelKit, a pvp.Attack) bool {
	v := k.Set.Value
	switch k.Set.Trigger {
	case "cycle":
		return (a.Round-1)%v == 0
	case "execute":
		return target.MaxHP > 0 && 100*target.HP <= v*target.MaxHP
	case "lane":
		return u.SameLane(target) && u.Speed > target.Speed
	case "linked":
		if enemy != nil {
			for _, x := range enemy.Ult {
				if x.Hero != 0 && x.Hero != a.Hero && a.Round-x.Round <= v {
					return true
				}
			}
		}
	case "wounded":
		return u.MaxHP > 0 && 100*u.HP <= v*u.MaxHP
	case "counter":
		return k.Struck
	case "switch":
		return k.LastTarget != 0 && k.LastTarget != target.ID
	case "guard":
		return k.Intercepted
	case "ultimate":
		return a.Kind == "ultimate"
	}
	return false
}

func (e Equipment) duelMove(allies []pvp.Unit, a pvp.Attack, m pvp.Move) pvp.Move {
	h := e[a.Hero]
	k := h.Duel
	bonus := h.Stats.Attack
	if a.Kind == "ultimate" {
		bonus += h.Stats.Skill
	}
	base := m.Power
	extra := int(math.Round(float64(base)*(1+bonus))) - base
	if extra > 0 {
		// Scale only the equipment increment. Keep the pre-gear star multiplier.
		n := int64(base) * int64(k.SoftBP)
		d := n + 10000*int64(extra)
		m.Power += int((int64(extra)*n + d/2) / d)
	}
	var u, t pvp.Unit
	for _, unit := range allies {
		if unit.ID == a.Hero {
			u = unit
			break
		}
	}
	if m.DuelTarget != nil {
		t = *m.DuelTarget
	}
	var enemy *duelKit
	if other := e[a.Target]; other != nil {
		enemy = other.Duel
	}
	if row := k.Set; row != nil && !a.Immune && !a.Dodge {
		bp := row.BaseBP
		if k.burst(u, t, enemy, a) {
			bp = row.BurstBP
		}
		rate := int(math.Round(float64(bp*k.MultiplierBP) * (1 + h.Stats.Proc) / 10000))
		m.Followups = []pvp.Followup{{Kind: "jade", FX: row.FX, Beats: 1, Pieces: k.Pieces, RateBP: rate}}
	}
	k.LastTarget, k.Struck, k.Intercepted = a.Target, false, false
	if enemy != nil {
		enemy.Intercepted = enemy.Intercepted || a.Guard
		if !a.Dodge && !a.Immune {
			enemy.Struck = true
			if a.Kind == "ultimate" {
				if enemy.Ult[0].Hero != a.Hero {
					enemy.Ult[1] = enemy.Ult[0]
				}
				enemy.Ult[0] = mark{a.Hero, a.Round}
			}
		}
	}
	return m
}

// FreshDuel preserves the seated gear but never carries trigger history,
// cooldowns or mutable slices over to a rematch.
func (e Equipment) FreshDuel() Equipment {
	out := make(Equipment, len(e))
	for id, h := range e {
		b := *h
		b.Extra = slices.Clone(h.Extra)
		for i := range b.Extra {
			b.Extra[i].Ready = 0
		}
		if k := h.Duel; k != nil {
			b.Duel = &duelKit{SoftBP: k.SoftBP, MultiplierBP: k.MultiplierBP, Pieces: k.Pieces, Set: k.Set}
		}
		out[id] = &b
	}
	return out
}

// DuelProbe uses a neutral dummy and never mutates a live participant.
func (e Equipment) DuelProbe(id int, kind string, round, targetHP, targetMaxHP, power int) int {
	h := e[id]
	if h == nil {
		return power
	}
	clean := Equipment{id: h}.FreshDuel()
	m := clean.Move([]pvp.Unit{{ID: id, HP: 1, MaxHP: 1}}, pvp.Attack{Hero: id, Target: -id, Round: round, Kind: kind}, pvp.Move{Power: power, Beats: 1, DuelTarget: &pvp.Unit{ID: -id, HP: targetHP, MaxHP: targetMaxHP}})
	total := m.Power
	if m.Echo != nil {
		total += m.Power
	}
	for _, f := range m.Followups {
		total += f.Beats * f.AfterMitigation(m.Power)
	}
	return total
}
