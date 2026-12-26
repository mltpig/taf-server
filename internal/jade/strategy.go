package jade

import (
	"fmt"
	"slices"
)

// Strategy belongs to a single participant. Rule order matches skill order.
// Commands reference unit IDs rather than cells, which may change mid-fight.
type Strategy struct {
	Mode   string   `json:"mode"`
	Skills []int    `json:"skills"`
	Rules  []string `json:"rules"`
}

type Command struct {
	Skill  int  `json:"skill"`
	Target int  `json:"target,omitempty"`
	Swap   int  `json:"swap,omitempty"`
	Auto   bool `json:"auto,omitempty"`
}

type Decision struct {
	Mana      int      `json:"mana"`
	Round     int      `json:"round"`
	Next      int      `json:"next"`
	Choices   []Choice `json:"choices"`
	Cooldowns []int    `json:"cooldowns"`
	Intent    Intent   `json:"intent"`
}

type Choice struct {
	Skill   int   `json:"skill"`
	Targets []int `json:"targets"`
}

// State is captured after the command, before the ordinary action.
// Mana already includes the income earned by completing that action.
type Channel struct {
	Mana   int         `json:"mana"`
	Cast   *Command    `json:"cast,omitempty"`
	Intent Intent      `json:"intent"`
	State  []FieldUnit `json:"state"`
}

type FieldUnit struct {
	ID       int    `json:"id"`
	HP       int    `json:"hp"`
	Rage     int    `json:"rage"`
	Cell     int    `json:"cell"`
	Shield   int    `json:"shield"`
	Negative string `json:"negative,omitempty"`
}

type Intent struct {
	ID        int  `json:"id"`
	Target    int  `json:"target"`
	Ultimate  bool `json:"ultimate"`
	Countered bool `json:"countered"`
	Active    bool `json:"active"`
	Stacks    int  `json:"stacks"`
}

type spell struct {
	ID, Cost, Cooldown, Value, Turns, Extra int
	Name, Effect, Target, Rule, Desc        string
}

type channelRule struct {
	ID, Initial, Gain, Cap, Slots, Danger, Wounded, Rage, Resist int
}

type condition struct {
	ID              int
	Key, Name, Desc string
}

type preset struct {
	ID     int
	Name   string
	Skills []int
}

type intentRule struct {
	ID, Value, Turns, Extra     int
	Name, Effect, Desc, Counter string
	Skills                      []int
}

func (r *battleConfig) validSkills(ids []int) bool {
	if len(ids) != r.Channel.Slots {
		return false
	}
	for i, id := range ids {
		if id <= 0 || id > len(r.Spells) || slices.Contains(ids[:i], id) {
			return false
		}
	}
	return true
}

func (r *battleConfig) validRule(key string) bool {
	return slices.ContainsFunc(r.Conditions, func(c condition) bool { return c.Key == key })
}

func (t *Tables) ValidStrategy(s Strategy) bool {
	r := &t.Battle
	if s.Mode != "auto" && s.Mode != "manual" || !r.validSkills(s.Skills) || len(s.Rules) != len(s.Skills) {
		return false
	}
	for _, key := range s.Rules {
		if !r.validRule(key) {
			return false
		}
	}
	return true
}

func (r *battleConfig) validateChannel() error {
	c := r.Channel
	if c.ID != 1 || c.Initial < 0 || c.Initial > c.Cap || c.Gain <= 0 || c.Slots < 1 || c.Slots > len(r.Spells) || c.Danger < 1 || c.Danger > c.Wounded || c.Wounded > 100 || c.Rage < 1 || c.Rage > 100 || c.Resist < 1 {
		return fmt.Errorf("invalid channel rules")
	}
	keys := []string{"always", "danger", "wounded", "ultimate", "closed", "open", "negative", "fallen", "rage"}
	if len(r.Conditions) != len(keys) || len(r.Intents) != len(r.Wards) || len(r.Presets) == 0 {
		return fmt.Errorf("incomplete channel tables")
	}
	for _, k := range keys {
		if !r.validRule(k) {
			return fmt.Errorf("missing condition %s", k)
		}
	}
	for i, row := range r.Conditions {
		if row.ID != i+1 || row.Name == "" || row.Desc == "" {
			return fmt.Errorf("invalid condition %d", row.ID)
		}
	}
	for i, p := range r.Presets {
		if p.ID != i+1 || p.Name == "" || !r.validSkills(p.Skills) {
			return fmt.Errorf("invalid preset %d", p.ID)
		}
	}
	for i, w := range r.Intents {
		if w.ID != i+1 || w.Turns <= 0 || w.Value <= 0 || w.Name == "" || w.Counter == "" || w.Desc == "" || !r.validSkills(w.Skills) ||
			!slices.Contains([]string{"ice", "burn", "thunder", "fury", "charm"}, w.Effect) ||
			w.Effect == "charm" && w.Value > 100 || w.Effect == "fury" && (w.Extra <= 0 || w.Extra > 100) {
			return fmt.Errorf("invalid intent %d", w.ID)
		}
	}
	for i, s := range r.Spells {
		target := "none"
		switch s.Effect {
		case "gift":
			target = "ally"
		case "swap":
			target = "pair"
		case "revive":
			target = "fallen"
		case "drum", "heal", "shield", "cleanse", "delay", "silence", "rend", "weaken", "pierce", "armor", "resist", "gamble":
		default:
			return fmt.Errorf("unknown spell effect %q", s.Effect)
		}
		if s.ID != i+1 || s.Target != target || s.Cost < 1 || s.Cost > c.Cap || s.Cooldown < 0 || s.Turns < 0 || s.Value < 0 || s.Extra < 0 ||
			s.Name == "" || s.Desc == "" || !r.validRule(s.Rule) ||
			s.Turns == 0 && slices.Contains([]string{"armor", "resist", "pierce", "weaken", "gamble"}, s.Effect) ||
			s.Value == 0 && !slices.Contains([]string{"swap", "silence", "delay"}, s.Effect) ||
			s.Effect == "rend" && s.Extra == 0 || s.Effect == "revive" && (s.Extra > r.RageMax || s.Cooldown != 0) ||
			slices.Contains([]string{"revive", "pierce", "shield", "heal", "rend"}, s.Effect) && s.Value > 100 {
			return fmt.Errorf("invalid channel spell %d", s.ID)
		}
	}
	return nil
}
