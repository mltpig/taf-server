package pvp

import (
	"slices"
	"strconv"
	"strings"
)

// Both the opening effect and its public forecast use the same surviving
// units. A single area cast can produce several Events, all with one actor.
func (s storyTurn) patternTargets() []*Unit {
	switch s.Key {
	case "loneTide":
		heroes := s.living(0)
		var lanes [width]int
		for _, u := range heroes {
			lanes[u.Cell/width]++
		}
		return slices.DeleteFunc(heroes, func(u *Unit) bool { return lanes[u.Cell/width] != 1 })
	case "gulp":
		if s.lord.HP > 0 {
			for _, e := range s.previous().Events {
				if e.Hero == s.lord.ID && e.Kind == "ultimate" && slices.ContainsFunc(e.Hits, injured) {
					return []*Unit{s.lord}
				}
			}
		}
	case "dryWind":
		if s.b.Round%s.Period == 0 {
			return slices.DeleteFunc(s.living(0), func(u *Unit) bool { return u.HP*100 > u.MaxHP*s.HPPct })
		}
	case "drumline":
		if s.lord.HP > 0 {
			return slices.DeleteFunc(s.living(1), func(u *Unit) bool {
				a := actionOf(s.previous().Events, u.ID)
				return u == s.lord || a == nil || a.Kind != "ultimate"
			})
		}
	}
	return nil
}

// 叠响 counts the caster once even if they were defeated later in the round.
func (s storyTurn) resonanceCount() int {
	casters := map[int]bool{}
	for _, e := range s.previous().Events {
		if e.Hero > 0 && e.Target < 0 && e.Kind == "ultimate" && slices.ContainsFunc(e.Hits, injured) {
			casters[e.Hero] = true
		}
	}
	return len(casters)
}

func (s storyTurn) patternOpen() {
	switch s.Key {
	case "loneTide":
		for _, u := range s.patternTargets() {
			u.Shield += s.Ward
		}
	case "gulp", "drumline":
		for _, u := range s.patternTargets() {
			s.rage(u, s.Rage)
		}
	case "dryWind":
		for _, u := range s.patternTargets() {
			s.rage(u, -s.Rage)
		}
	case "resonance":
		if s.lord.HP > 0 {
			s.lord.Shield += s.resonanceCount() * s.Ward
		}
	}
}

func (s storyTurn) readStep(actor int) bool {
	for _, e := range s.previous().Events {
		if e.Hero == actor && e.Target == s.lord.ID && slices.ContainsFunc(e.Hits, injured) {
			return true
		}
	}
	return false
}

func (s storyTurn) patternDamage(actor, target *Unit) int {
	switch s.Key {
	case "readStep":
		if target == s.lord && s.readStep(actor.ID) {
			return 100 - s.Pct
		}
	case "moonVeil":
		if target == s.lord {
			if s.b.Round%s.Period == 0 {
				return 100 + s.AltPct
			}
			return 100 - s.Pct
		}
	case "nineGates":
		if actor.Cell == target.Cell {
			return 100 + s.Pct
		}
	case "floodmark":
		if actor == s.lord && target == s.patternPrefer(nil) {
			return 100 + s.Pct
		}
	}
	return 100
}

// 追浪 counts HP damage from every resolved hit, including secondary targets,
// but ignores absorption and separate field effects. Guard still precedes it.
func (s storyTurn) patternPrefer(fallback *Unit) *Unit {
	if s.Key == "floodmark" && s.lord.HP > 0 {
		loss := map[int]int{}
		for _, e := range s.previous().Events {
			if e.Hero > 0 && e.Target < 0 {
				for _, h := range e.Hits {
					loss[e.Hero] += h.Damage
				}
			}
		}
		best := highest(s.living(0), func(u *Unit) int { return loss[u.ID] })
		if best != nil && loss[best.ID] > 0 {
			return best
		}
	}
	return fallback
}

func (s storyTurn) patternForecast(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	if s.lord.HP == 0 && s.Key != "loneTide" && s.Key != "dryWind" && s.Key != "nineGates" {
		return ""
	}
	line, count := lines[0], 0
	switch s.Key {
	case "loneTide", "drumline":
		count = len(s.patternTargets())
	case "gulp":
		if len(s.patternTargets()) == 0 {
			return ""
		}
		return strings.ReplaceAll(line, "{now}", strconv.Itoa(s.lord.Rage))
	case "readStep":
		for _, u := range s.living(0) {
			if s.readStep(u.ID) {
				count++
			}
		}
	case "moonVeil", "dryWind":
		if n := s.b.Round % s.Period; n != 0 {
			return strings.ReplaceAll(line, "{remaining}", strconv.Itoa(s.Period-n))
		}
		line, count = lines[1], len(s.patternTargets())
	case "nineGates":
		var occupied [width * width]bool
		for _, u := range s.living(1) {
			occupied[u.Cell] = true
		}
		for _, u := range s.living(0) {
			if occupied[u.Cell] {
				count++
			}
		}
	case "resonance":
		count = s.resonanceCount()
		line = strings.ReplaceAll(line, "{total}", strconv.Itoa(count*s.Ward))
	case "floodmark":
		if u := s.patternPrefer(nil); u != nil {
			return strings.ReplaceAll(line, "{target}", u.Name)
		}
		return ""
	default:
		return ""
	}
	return strings.ReplaceAll(line, "{count}", strconv.Itoa(count))
}
