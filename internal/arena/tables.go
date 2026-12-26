// Package arena runs isolated, one-round lessons using the competitive engine.
package arena

import (
	"bytes"
	"crypto/rand"
	"embed"
	"encoding/json"
	"fmt"
	"math/big"
	"slices"

	"taf-server/internal/pvp"
)

//go:embed luban/*.json
var data embed.FS

type MatchRules struct {
	InitialGap     int `json:"initialGap"`
	ExpandGap      int `json:"expandGap"`
	ExpandSeconds  int `json:"expandSeconds"`
	SuggestSeconds int `json:"suggestSeconds"`
	TimeoutSeconds int `json:"timeoutSeconds"`
	OnlineSeconds  int `json:"onlineSeconds"`
	PollMs         int `json:"pollMs"`
	LossStreak     int `json:"lossStreak"`
}

type Tables struct {
	Match  MatchRules
	rules  *pvp.Rules
	mirror pvp.Formation
	rows   []row
}

type lesson struct {
	Stage, Side, Priority, Attacker, Actions int
	Allowed                                  []int
	HintSkill, HintTarget                    int
	Visible, Retry                           bool
}

type row struct {
	lesson
	EnemySkill       int
	Targets, Weights []int
}

type script struct {
	lesson
	Enemy pvp.Order
}

func Load(r *pvp.Rules) (*Tables, error) {
	var mirrors []struct {
		ID int
		pvp.Formation
	}
	var matches []MatchRules
	t := &Tables{rules: r}
	for name, dest := range map[string]any{"tbmirror": &mirrors, "tbdrill": &t.rows, "tbmatch": &matches} {
		raw, err := data.ReadFile("luban/" + name + ".json")
		if err != nil {
			return nil, err
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err = dec.Decode(dest); err != nil {
			return nil, fmt.Errorf("arena: %s: %w", name, err)
		}
	}
	if len(mirrors) != 1 || mirrors[0].ID != 1 || len(matches) != 1 {
		return nil, fmt.Errorf("arena: expected one mirror and one matching rule")
	}
	t.Match, t.mirror = matches[0], mirrors[0].Formation
	if err := t.validate(); err != nil {
		return nil, err
	}
	return t, nil
}

func (m MatchRules) Validate() error {
	if m.PollMs <= 0 || m.PollMs >= m.OnlineSeconds*1000 || m.LossStreak < 1 ||
		m.InitialGap < 0 || m.ExpandGap <= 0 || m.ExpandSeconds <= 0 || m.ExpandSeconds >= m.TimeoutSeconds ||
		m.SuggestSeconds <= 0 || m.SuggestSeconds >= m.TimeoutSeconds || m.OnlineSeconds <= 0 || m.OnlineSeconds >= m.TimeoutSeconds {
		return fmt.Errorf("arena: invalid matching rules")
	}
	return nil
}

func (t *Tables) validate() error {
	if err := t.Match.Validate(); err != nil {
		return err
	}
	if t.rules == nil || t.mirror.Spirit <= 0 || !t.rules.ValidFormation(t.mirror) || len(t.rows) != stages {
		return fmt.Errorf("arena: expected three lessons and a legal mirror")
	}
	for i, row := range t.rows {
		b, err := start(t.rules, t.mirror, row.Priority)
		if err != nil || !row.valid(t.rules, &b, i+1) || len(row.Targets) == 0 || len(row.Targets) != len(row.Weights) {
			return fmt.Errorf("arena: invalid lesson %d", i+1)
		}
		for j, target := range row.Targets {
			order := pvp.Order{Skill: row.EnemySkill, Target: target}
			if row.Weights[j] <= 0 || slices.Contains(row.Targets[:j], target) || !row.validEnemy(t.rules, &b, order) {
				return fmt.Errorf("arena: invalid enemy choice for lesson %d", i+1)
			}
		}
	}
	return nil
}

func (l lesson) valid(r *pvp.Rules, b *pvp.Battle, stage int) bool {
	if l.Stage != stage || l.Side < 0 || l.Side > 1 || l.Attacker < 0 || l.Attacker > 1 ||
		l.Actions < 1 || l.Actions > len(b.Units)/2 || !slices.Contains(l.Allowed, 0) ||
		l.Visible != (stage < stages) || !l.Visible && l.HintSkill != 0 {
		return false
	}
	for i, id := range l.Allowed {
		if slices.Contains(l.Allowed[:i], id) {
			return false
		}
		if id != 0 && !slices.ContainsFunc(b.Skills, func(s pvp.Skill) bool {
			return s.ID == id && s.Cost <= b.Mana[l.Side]
		}) {
			return false
		}
	}
	return slices.Contains(l.Allowed, l.HintSkill) && r.ValidOrder(b, l.Side, l.hint())
}

// Aim alone cannot distinguish a focus from a drain, or a ward from
// a charge. Keep each script compatible with its lesson after renumbering.
func (l lesson) validEnemy(r *pvp.Rules, b *pvp.Battle, enemy pvp.Order) bool {
	if !r.ValidOrder(b, 1-l.Side, enemy) {
		return false
	}
	mode := func(id int) string {
		for _, s := range b.Skills {
			if s.ID == id {
				return s.Mode
			}
		}
		return ""
	}
	switch l.Stage {
	case 1:
		return l.Attacker == l.Side && mode(l.HintSkill) == "focus" && enemy.Skill == 0
	case 2:
		return l.Attacker != l.Side && mode(l.HintSkill) == "ward" && mode(enemy.Skill) == "focus" && enemy.Target == l.HintTarget
	case 3:
		return l.Attacker == l.Side && mode(enemy.Skill) == "ward"
	}
	return false
}

func (l lesson) hint() pvp.Order {
	return pvp.Order{Skill: l.HintSkill, Target: l.HintTarget}
}

// Choose once, before any player input. Only the chosen order is persisted.
func (row row) choose() (script, error) {
	idx := 0
	if len(row.Weights) > 1 {
		total := 0
		for _, w := range row.Weights {
			total += w
		}
		ticket, err := rand.Int(rand.Reader, big.NewInt(int64(total)))
		if err != nil {
			return script{}, err
		}
		n := int(ticket.Int64())
		for n >= row.Weights[idx] {
			n -= row.Weights[idx]
			idx++
		}
	}
	return script{lesson: row.lesson, Enemy: pvp.Order{Skill: row.EnemySkill, Target: row.Targets[idx]}}, nil
}
