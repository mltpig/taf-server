package pvp

import (
	"fmt"
	"strconv"
	"strings"
)

func (s storyTurn) neighbors() int {
	n, c := 0, s.lord.Cell
	for _, u := range s.living(1) {
		if abs(c/width-u.Cell/width)+abs(c%width-u.Cell%width) == 1 {
			n++
		}
	}
	return n
}

// Each phase has its own copy. Tokens can refer only to public information
// available before either order is revealed.
func (s *storySnapshot) validateForecast() error {
	if s.Forecast == "" {
		return nil
	}
	phases, fields := 1, ""
	switch s.Key {
	case "hunt", "echo":
		fields = "target"
	case "cry":
		fields = "target now"
	case "swap":
		fields = "target speed"
	case "dayNight":
		phases, fields = 2, "now"
	case "wrath":
		fields = "now speed"
	case "stone":
		fields = "count total"
	case "repeat":
		fields = "skill"
	case "eclipse":
		fields = "stock"
	case "devour":
		fields = "now"
	case "storm", "flood":
		phases = 3
	case "swallow":
	default:
		return fmt.Errorf("unsupported forecast for %s", s.Key)
	}
	lines := strings.Split(s.Forecast, "|")
	if len(lines) != phases {
		return fmt.Errorf("expected %d forecast phases", phases)
	}
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			return fmt.Errorf("empty forecast")
		}
		for _, field := range strings.Fields(fields) {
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
	s := r.storyTurn(stage, b)
	u := s.lord
	if u == nil {
		return ""
	}
	switch s.Key {
	case "hunt", "echo", "cry", "dayNight", "wrath", "stone", "repeat", "swallow", "devour":
		if u.HP <= 0 {
			return ""
		}
	}
	lines := strings.Split(s.Forecast, "|")
	line := lines[(b.Round-1)%len(lines)]
	switch s.Key {
	case "hunt", "echo":
		u = s.prefer(nil)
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
	case "stone":
		count := s.neighbors()
		line = strings.ReplaceAll(line, "{count}", strconv.Itoa(count))
		line = strings.ReplaceAll(line, "{total}", strconv.Itoa(count*s.Pct))
	}
	if u == nil {
		return ""
	}
	return strings.NewReplacer("{now}", strconv.Itoa(u.Rage), "{speed}", strconv.Itoa(u.Speed), "{target}", u.Name, "{stock}", strconv.Itoa(b.Mana[0])).Replace(line)
}
