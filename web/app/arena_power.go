package app

import (
	"slices"

	"taf-server/internal/arena"
	"taf-server/internal/jade"
	"taf-server/internal/pvp"
)

// This private packet lives only in arena_queue.rules. A later change to
// a ledger must not affect a ticket's search range or its starting build.
type admission struct {
	Rules     arena.MatchRules `json:"rules"`
	Formation pvp.Formation    `json:"formation"`
	Build     *duelBuild       `json:"build"`
	Power     int              `json:"power"`
	Health    int              `json:"health"`
}

func (q *admission) valid() bool {
	return q.Power > 0 && q.Health > 0 && q.Rules.Validate() == nil && q.Build != nil && q.Build.valid([2][]int{q.Formation.Team, nil})
}

func (q *admission) matches(f pvp.Formation) bool {
	return q.Formation.Spirit == f.Spirit && slices.Equal(q.Formation.Team, f.Team) && slices.Equal(q.Formation.Cells, f.Cells)
}

func (q *admission) admit(p *pvpTx, r arena.MatchRules) error {
	q.Rules, q.Formation = r, p.formation
	q.Build = &duelBuild{Growth: make(pvp.DuelGrowth), Equipment: make(jade.Equipment)}
	if err := p.freeze(q.Build, false); err != nil {
		return err
	}
	q.measure(p.rules)
	return nil
}

// Ratios compare this exact lineup with its own untrained, unequipped
// baseline. Each dummy cast is independent. No order, crit or
// guard influences the score. Cast sequence and HP brackets come from Luban.
func (q *admission) measure(r *pvp.Rules) {
	var baseHP, hp, basePower, power int
	for _, id := range q.Formation.Team {
		h := r.Heroes[id]
		baseHP += h.MaxHP
		hp += pvp.GrowthValue(h.MaxHP, q.Build.Growth[id])
	}
	for _, target := range q.Rules.ProbeTargets {
		probe := q.Build.Equipment
		for turn, cast := range q.Rules.ProbeCasts {
			for _, id := range q.Formation.Team {
				h := r.Heroes[id]
				kind, raw := "normal", h.NormalDamage
				if cast == 1 {
					kind, raw = "ultimate", h.UltimateDamage
				}
				basePower += raw
				power += probe.DuelProbe(id, kind, turn+1, target, 100, pvp.GrowthValue(raw, q.Build.Growth[id]))
			}
		}
	}
	q.Power = (power*10000 + basePower/2) / basePower
	q.Health = (hp*10000 + baseHP/2) / baseHP
}

func (q *arenaTicket) buildGap(now int64) int {
	sec := (now - q.Started) / 1000
	switch {
	case sec >= int64(q.Rules.SuggestSeconds):
		return q.Rules.BuildGapPct[2]
	case sec >= int64(q.Rules.ExpandSeconds):
		return q.Rules.BuildGapPct[1]
	default:
		return q.Rules.BuildGapPct[0]
	}
}

// Inclusive integer bounds for max(a,b)/min(a,b)-1 <= pct/100.
func band(v, pct int) (int, int) {
	r := 100 + pct
	return (100*v + r - 1) / r, v * r / 100
}

func (q *arenaTicket) compatible(peer *arenaTicket, now int64) bool {
	gap := min(q.buildGap(now), peer.buildGap(now))
	lo, hi := band(q.Power, gap)
	if peer.Power < lo || peer.Power > hi {
		return false
	}
	lo, hi = band(q.Health, gap)
	return peer.Health >= lo && peer.Health <= hi
}
