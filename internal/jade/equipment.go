package jade

import (
	"math"
	"slices"

	"taf-server/internal/pvp"
)

// Equipment is the private per-fight state shared by hunts, story and jade rematches.
// Resolve all table-dependent effects at the start. Only cooldowns advance.
type Equipment map[int]*equippedHero

type equippedHero struct {
	Duel  *duelKit `json:",omitempty"`
	Stats Stats
	Echo  bool
	Extra []extraMove
}

type extraMove struct {
	pvp.Followup
	Partner         int
	Cooldown, Ready int
}

func (t *Tables) FreezeEquipment(team []int, kits map[int]Bonus) Equipment {
	base := math.Max(t.Progression.AttackBase, t.Progression.AttackFloor) * t.Battle.AttackScale
	e := make(Equipment, len(team))
	for _, id := range team {
		kit := kits[id]
		h := &equippedHero{Stats: kit.Stats}
		e[id] = h
		if t.Jade.BaseKit >= t.comboRank {
			for _, pair := range t.Progression.Pairs {
				if pair[0] != id || !slices.Contains(team, pair[1]) {
					continue
				}
				fx := t.Battle.Skills[id].Combo
				c := t.combos[fx]
				h.Extra = append(h.Extra, extraMove{Partner: pair[1], Followup: pvp.Followup{
					Kind: "combo", FX: fx, Damage: max(1, int(math.Round(base*c.Damage))), Beats: max(1, c.Count)}})
			}
		}
		for _, move := range kit.Effects {
			if move.Mode == "echo" {
				h.Echo = true
				continue
			}
			h.Extra = append(h.Extra, extraMove{Cooldown: move.CooldownRounds, Followup: pvp.Followup{
				Kind: "jade", FX: move.FX, Pieces: move.Pieces, Damage: max(1, int(math.Round(base*move.Damage*(1+kit.Stats.Proc)))), Beats: move.Beats}})
		}
	}
	return e
}

// Move modifies direct damage before guard/block/crit. Each followup retains
// its own cooldown and does not consume another turn or grant extra rage.
func (e Equipment) Move(heroes []pvp.Unit, a pvp.Attack, m pvp.Move) pvp.Move {
	h := e[a.Hero]
	if h.Duel != nil {
		return e.duelMove(heroes, a, m)
	}
	boost := 1 + h.Stats.Attack
	if a.Kind == "ultimate" {
		boost += h.Stats.Skill
	}
	m.Power = int(math.Round(float64(m.Power) * boost))
	if h.Echo {
		m.Echo = &pvp.Followup{Kind: "jade", FX: "echo"}
	}
	for i := range h.Extra {
		x := &h.Extra[i]
		if x.Partner != 0 && (a.Kind != "ultimate" || !slices.ContainsFunc(heroes, func(u pvp.Unit) bool {
			return u.ID == x.Partner && u.HP > 0
		})) {
			continue
		}
		if a.Round >= x.Ready {
			x.Ready = a.Round + x.Cooldown
			m.Followups = append(m.Followups, x.Followup)
		}
	}
	return m
}
