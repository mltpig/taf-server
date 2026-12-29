package arena

import (
	"slices"

	"taf-server/internal/pvp"
)

// Upgrade replays the player's answers against the current lessons. Never
// copy v1 damage, block flags or the old opponent's ward into a charge round.
// The caller persists the upgraded snapshot without counting weekly tasks.
func (t *Tables) Upgrade(old *Drill) (*Drill, error) {
	if err := old.validate(1); err != nil {
		return nil, err
	}
	d, err := t.Start()
	if err != nil {
		return nil, err
	}
	replay := func(o pvp.Order) error {
		l := old.Scripts[len(d.History)]
		b, err := l.start(old.Rules, old.Mirror)
		if err != nil || !slices.Contains(l.Allowed, o.Skill) || !old.Rules.ValidOrder(&b, l.Side, o) {
			return errSnapshot
		}
		// The original five-hero lessons and the new ones use the same
		// skill IDs. For a replaced hero, follow its station on the board.
		for i, id := range old.Mirror.Team {
			if (id == o.Target || id == -o.Target) && !slices.Contains(d.Mirror.Team, id) {
				slot := slices.Index(d.Mirror.Cells, old.Mirror.Cells[i])
				if slot < 0 {
					return errSnapshot
				}
				o.Target = (o.Target / id) * d.Mirror.Team[slot]
				break
			}
		}
		return d.Order(o)
	}
	for _, history := range old.History {
		if replay(history.Orders[history.Side]) != nil || d.Next() != nil {
			return nil, errSnapshot
		}
	}
	if prev := old.Previous; prev != nil {
		if replay(prev.Orders[prev.Side]) != nil || d.Retry() != nil {
			return nil, errSnapshot
		}
	}
	if old.done() && replay(old.Battle.Rounds[0].Orders[old.current().Side]) != nil {
		return nil, errSnapshot
	}
	return d, nil
}
