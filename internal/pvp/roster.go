package pvp

import "maps"

// GrowthValue applies the server's cumulative basis points once to an already
// rounded combat base. Never compound ranks or scale the individual hit count.
func GrowthValue(value, bonusBP int) int {
	return int((int64(value)*(10000+int64(bonusBP)) + 5000) / 10000)
}

// WithGrowth makes a private one-side rules snapshot for a new PvE fight.
// The shared roster, passives and existing battles stay unchanged.
func (r *Rules) WithGrowth(team []int, bonusBP func(int) int) *Rules {
	return r.WithProgress(team, bonusBP, nil)
}

// WithProgress freezes the owner's training and opening rage together.
// A temporary support has neither bonus. Opening rage is never scaled by stars.
func (r *Rules) WithProgress(team []int, bonusBP, talentRage func(int) int) *Rules {
	frozen := *r
	frozen.Heroes = maps.Clone(r.Heroes)
	for _, id := range team {
		h, ok := r.Heroes[id]
		if !ok {
			continue
		}
		bp := bonusBP(id)
		h.MaxHP = GrowthValue(h.MaxHP, bp)
		h.HP = h.MaxHP
		h.NormalDamage = GrowthValue(h.NormalDamage, bp)
		h.UltimateDamage = GrowthValue(h.UltimateDamage, bp)
		if talentRage != nil {
			h.Rage += talentRage(id)
		}
		frozen.Heroes[id] = h
	}
	return &frozen
}
