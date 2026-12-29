package pvp

import (
	"fmt"
	"strconv"
	"strings"
)

// Each phase has its own copy. Tokens can refer only to public information
// available before either order is revealed.
func (s *storySnapshot) validateForecast() error {
	if s.Forecast == "" {
		return nil
	}
	// A token is legal only in phases where it can be resolved. For
	// example, a missed hunt has no target and the drum has no countdown
	// on the round when it sounds.
	var fields []string
	switch s.Key {
	case "weakest", "hunt", "echo", "coil", "talon", "summons", "floodmark":
		fields = []string{"target"}
	case "loneTide", "readStep", "nineGates", "drumline":
		fields = []string{"count"}
	case "resonance", "stone", "streams":
		fields = []string{"count total"}
	case "gulp", "devour":
		fields = []string{"now"}
	case "moonVeil", "fire":
		fields = []string{"remaining", ""}
	case "dryWind":
		fields = []string{"remaining", "count"}
	case "breakDrum":
		fields = []string{"remaining", "", ""}
	case "grainWard":
		fields = []string{"", "target"}
	case "stalk":
		fields = []string{"target", ""}
	case "reckless", "winded", "dayNight":
		fields = []string{"now", "now"}
	case "armor", "tide", "swallow":
		fields = []string{""}
	case "cry":
		fields = []string{"target now"}
	case "swap":
		fields = []string{"target speed"}
	case "wrath":
		fields = []string{"now speed"}
	case "repeat":
		fields = []string{"skill"}
	case "eclipse":
		fields = []string{"stock"}
	case "twins":
		fields = make([]string, 2)
	case "calamities":
		fields = make([]string, 5)
	case "storm", "flood":
		fields = make([]string, 3)
	default:
		return fmt.Errorf("unsupported forecast for %s", s.Key)
	}
	lines := strings.Split(s.Forecast, "|")
	if len(lines) != len(fields) {
		return fmt.Errorf("expected %d forecast phases", len(fields))
	}
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			return fmt.Errorf("empty forecast")
		}
		for _, field := range strings.Fields(fields[i]) {
			line = strings.ReplaceAll(line, "{"+field+"}", "")
		}
		if strings.ContainsAny(line, "{}") {
			return fmt.Errorf("invalid forecast token in %s", s.Key)
		}
	}
	return nil
}

// StoryForecast does not accept the sealed order. Empty means use the
// ordinary stage hint (including while no preferred target exists).
func (r *Rules) StoryForecast(stage int, b *Battle) string {
	cfg := r.story(stage)
	if cfg == nil || cfg.Forecast == "" || b == nil || b.Reason != "pending" || b.Round < 1 {
		return ""
	}
	if r.Automatic() {
		switch cfg.Key {
		case "wrath", "swallow", "repeat", "eclipse", "summons":
			// These legacy forecasts describe player commands or their mana.
			return ""
		}
	}
	s := r.storyTurn(stage, b)
	u := s.lord
	if u == nil {
		return ""
	}
	switch s.Key {
	case "weakest", "armor", "grainWard", "reckless", "breakDrum", "stalk", "winded", "hunt", "echo", "cry", "dayNight", "wrath", "stone", "repeat", "swallow", "devour", "coil", "talon", "summons", "twins", "streams":
		if u.HP <= 0 {
			return ""
		}
	}
	lines := strings.Split(s.Forecast, "|")
	line := lines[(b.Round-1)%len(lines)]
	switch s.Key {
	case "loneTide", "gulp", "readStep", "moonVeil", "dryWind", "nineGates", "drumline", "resonance", "floodmark":
		return s.patternForecast(lines)
	case "weakest", "hunt", "echo", "coil", "talon", "summons":
		u = s.prefer(nil)
	case "grainWard":
		for _, ally := range s.living(1) {
			if ally.Shield > 0 {
				return strings.ReplaceAll(lines[1], "{target}", ally.Name)
			}
		}
		return lines[0]
	case "stalk":
		u = s.prefer(nil)
		if u == nil {
			return lines[1]
		}
		line = lines[0]
	case "fire", "breakDrum":
		if n := b.Round % s.Period; n != 0 {
			return strings.ReplaceAll(lines[0], "{remaining}", strconv.Itoa(s.Period-n))
		}
		if s.Key == "breakDrum" && s.drumBroken() {
			return lines[2]
		}
		return lines[1]
	case "reckless", "winded":
		line = lines[0]
		if s.Key == "reckless" && u.HP*100 <= u.MaxHP*s.HPPct || s.Key == "winded" && s.winded() {
			line = lines[1]
		}
	case "cry", "swap":
		u = highest(s.living(0), func(h *Unit) int { return h.Speed })
	case "swallow":
		if b.Round%s.Period != 0 {
			return ""
		}
	case "repeat":
		last := r.skill(s.previous().Orders[0].Skill)
		if last.ID == 0 {
			return ""
		}
		line = strings.ReplaceAll(line, "{skill}", last.Name)
	case "stone", "streams":
		var count int
		if s.Key == "stone" {
			count = s.neighbors(u)
		} else {
			count = s.woundedCompanions()
		}
		line = strings.ReplaceAll(line, "{count}", strconv.Itoa(count))
		line = strings.ReplaceAll(line, "{total}", strconv.Itoa(count*s.Pct))
	}
	if u == nil {
		return ""
	}
	return strings.NewReplacer("{now}", strconv.Itoa(u.Rage), "{speed}", strconv.Itoa(u.Speed), "{target}", u.Name, "{stock}", strconv.Itoa(b.Mana[0])).Replace(line)
}
