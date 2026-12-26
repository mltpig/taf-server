package pvp

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Allowed positive parameters by mechanism. All unused columns must be zero.
// Damage modifiers are magnitudes, with the sign supplied by the mechanism.
var storyParams = map[string]string{
	"weakest": "", "fire": "period pct", "rain": "ward", "armor": "pct altPct", "valor": "rage", "drum": "period rage",
	"hunt": "", "tide": "rage", "dayNight": "pct", "wrath": "rage", "stone": "pct", "cry": "rage",
	"barrier": "pct", "wounded": "hpPct pct", "spring": "mana", "refraction": "pct altPct", "swallow": "period mana rage", "poison": "rage",
	"repeat": "", "chorus": "rage", "eclipse": "pct", "echo": "", "drought": "period mana", "flood": "pct",
	"wail": "rage", "devour": "", "swap": "", "gate": "pct", "insight": "ward", "storm": "ward rage pct",
}

func (s *storySnapshot) parameters() map[string]int {
	return map[string]int{"period": s.Period, "pct": s.Pct, "altPct": s.AltPct, "hpPct": s.HPPct, "rage": s.Rage, "ward": s.Ward, "mana": s.Mana}
}

func (s *storySnapshot) formatHints() error {
	s.Hint = strings.ReplaceAll(s.Hint, "{lordRage}", strconv.Itoa(s.LordRage))
	for k, v := range s.parameters() {
		if v == 0 {
			continue
		}
		for _, field := range []*string{&s.Hint, &s.Tip, &s.Forecast} {
			*field = strings.ReplaceAll(*field, "{"+k+"}", strconv.Itoa(v))
		}
	}
	if strings.ContainsAny(s.Hint+s.Tip, "{}") {
		return fmt.Errorf("unknown hint parameter")
	}
	return nil
}

func (s *storySnapshot) validate(r *Rules) error {
	if err := s.validateForecast(); err != nil {
		return err
	}
	if s.Name == "" || s.Mechanic == "" || s.Hint == "" || s.Tip == "" || s.ID != s.Foes[0] || s.Spirit <= 0 || r.spirit(s.Spirit).ID == 0 {
		return fmt.Errorf("invalid metadata, lord or spirit %d", s.Spirit)
	}
	for i, b := range s.Beasts {
		cell := s.Cells[i]
		if cell < 0 || cell >= len(r.Numbers) || slices.Contains(s.Cells[:i], cell) {
			return fmt.Errorf("invalid or duplicate cell %d", cell)
		}
		if b.ID != s.Foes[i] || b.ID < 0 || b.ID >= storyCount || slices.Contains(s.Foes[:i], b.ID) || b.Name == "" || b.Ultimate == "" || b.FX == "" ||
			b.Speed <= 0 || b.Speed > 1000 || b.Beats < 1 || b.Beats > 15 || b.PassiveName == "" {
			return fmt.Errorf("invalid or duplicate beast %d", b.ID)
		}
		if p := r.Heroes[b.PassiveHero].Passive; p == nil || p.Condition == "guard" && r.Numbers[cell] != r.GuardSeat {
			return fmt.Errorf("beast %d incompatible passive hero %d at cell %d", b.ID, b.PassiveHero, cell)
		}
	}
	if s.HP < 1 || s.Normal < 1 || s.Power < 1 || s.FinishHP < 1 || s.WardDivisor < 2 || s.WardDivisor > 100 ||
		s.InitialRage < 0 || s.InitialRage > r.RageMax || s.LordRage < 0 || s.LordRage > r.RageMax ||
		s.DrainPhase < 0 || s.DrainPhase >= 3 || !slices.Contains([]string{"hold", "ward", "focus"}, s.Opening) {
		return fmt.Errorf("invalid difficulty or opening")
	}
	for _, n := range []int{s.HP, s.LordHP, s.MeleeHP, s.GuardHP, s.Normal, s.LordNormal, s.Power, s.LordPower, s.FinishHP} {
		if n < 0 || n > 100000 {
			return fmt.Errorf("invalid strength %d", n)
		}
	}
	args, ok := storyParams[s.Key]
	if !ok {
		return fmt.Errorf("unknown mechanic %q", s.Key)
	}
	limits := map[string]int{"period": r.RoundLimit, "pct": 200, "altPct": 200, "hpPct": 100, "rage": r.RageMax, "ward": 10000, "mana": r.ManaMax}
	switch s.Key {
	case "stone":
		limits["pct"] = 99 / (teamSize - 1)
	case "armor", "eclipse", "gate":
		limits["pct"] = 99
	case "refraction":
		limits["altPct"] = 99
	}
	for k, v := range s.parameters() {
		if v < 0 || v > limits[k] || (v > 0) != slices.Contains(strings.Fields(args), k) {
			return fmt.Errorf("%s: invalid %s=%d", s.Key, k, v)
		}
	}
	return nil
}

func (r *Rules) validateStory() error {
	if storyErr != nil {
		return storyErr
	}
	if legacyErr != nil {
		return legacyErr
	}
	for _, set := range [][]storySnapshot{storyStages, legacyStages} {
		for i := range set {
			if err := set[i].validate(r); err != nil {
				return fmt.Errorf("story v%d stage %d: %w", set[i].Version, i, err)
			}
		}
	}
	return nil
}
