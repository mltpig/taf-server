package pvp

import "slices"

// A suggested replay round is UI metadata, never an achievement criterion.
// The deadline and affected line come from the frozen battle mechanics.
func (r *Rules) answersThreat(scope string, stage int, kind string, before *Battle, log Round, e Attack, baseline *Attack) bool {
	if scope == "" {
		return true
	}
	if log.Auto[0] {
		return false
	}
	lord := -stage - 1
	switch scope {
	case "lord":
		if kind == "interrupt" {
			return e.Hero == lord
		}
		if kind != "lordKO" || e.Target != lord {
			return false
		}
		for _, prev := range before.Rounds {
			if a := actionOf(prev.Events, lord); a != nil && a.Kind == "ultimate" {
				return false
			}
		}
		return true
	case "drum":
		s := r.story(stage)
		if s.Key != scope || s.Period <= 0 {
			return false
		}
		if kind == "lordKO" {
			return log.Round <= s.Period && e.Target == lord
		}
		if log.Round != s.Period {
			return false
		}
		// Multiple beasts gain rage. An actual interrupted or absorbed
		// ultimate counts, including one by a beast other than the lord.
		return kind == "interrupt" || kind == "absorb" && e.Kind == "ultimate" && e.Hero < 0
	case "fire":
		s := r.story(stage)
		if s.Key != scope || s.Period <= 0 || log.Round%s.Period != 0 {
			return false
		}
		if kind == "reposition" {
			return true
		}
		if kind == "interrupt" && baseline != nil {
			e = *baseline
		}
		victim := before.unit(e.Target)
		return victim != nil && victim.ID > 0 && victim.Cell%width == 0
	}
	return false
}

// Require fewer exposed seats and a surviving participant who actually
// left the rear. A mere reorder of the same formation is not a move.
func (r *Rules) movedFromRear(before *Battle, hero int) bool {
	i := slices.Index(r.Default.Team, hero)
	actor := before.unit(hero)
	if i < 0 || i >= len(r.Default.Cells) || r.Default.Cells[i]%width != 0 || actor == nil || actor.Cell%width == 0 {
		return false
	}
	delta := 0
	for _, c := range r.Default.Cells {
		if c%width == 0 {
			delta++
		}
	}
	for _, u := range before.Units {
		if u.ID > 0 && u.Cell%width == 0 {
			delta--
		}
	}
	return delta > 0
}
