package pvp

import "slices"

// StoryGuardOrigin is a teaching annotation on an already revealed strike.
// Reuse the target resolver at that point with interceptions exhausted. A
// focused strike cannot have Guard=true. Never mutate the saved timeline.
func (r *Rules) StoryGuardOrigin(stage int, history []Round, round Round, index int) int {
	if index < 0 || index >= len(round.Events) || !round.Events[index].Guard || round.Events[index].Hero >= 0 {
		return 0
	}
	// Echo uses the previous round to choose its original target. Pass only
	// the already revealed prefix, excluding the round being annotated.
	b := Battle{Round: round.Round, Rounds: history, Units: slices.Clone(round.Start)}
	for _, e := range round.Events[:index] {
		for _, h := range e.Hits {
			b.unit(h.Target).HP = h.HP
		}
	}
	e := round.Events[index]
	turn := r.storyTurn(stage, &b)
	target, _ := r.target(&b, b.unit(e.Hero), &plan{blocks: r.GuardHits}, &turn)
	if target == nil || target.ID == e.Target {
		return 0
	}
	return target.ID
}
