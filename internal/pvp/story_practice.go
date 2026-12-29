package pvp

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
)

// Only the schedule and the deployed party are extra private state. The match
// already owns its rules snapshot and the canonical history of revealed orders.
type Practice struct {
	Rule  PracticeRule
	Party Formation
}

type PracticeRule struct {
	RescueRounds int      `json:"rescueRounds,omitempty"`
	ID           int      `json:"id"`
	Version      int      `json:"version"`
	Highlight    int      `json:"highlight"`
	Threat       string   `json:"threat,omitempty"`
	Events       []string `json:"events"`
	Name         string   `json:"name"`
	Goal         string   `json:"goal"`
	Next         string   `json:"next"`
}

func (p PracticeRule) valid(stage int) bool {
	if p.RescueRounds < 0 || p.RescueRounds > 20 || p.ID != stage+1 || p.Version != 1 || p.Highlight < 0 || p.Highlight > 20 ||
		p.Name == "" || p.Goal == "" || p.Next == "" || len(p.Events) == 0 {
		return false
	}
	switch p.Threat {
	case "", "lord", "fire", "drum":
	default:
		return false
	}
	for _, kind := range p.Events {
		switch kind {
		case "reposition":
			if p.Threat != "fire" {
				return false
			}
		case "absorb", "bypass", "interrupt", "earlyKO", "lordKO", "lordUlt", "accelerate":
		default:
			return false
		}
	}
	return true
}

var practiceRules = sync.OnceValues(func() ([]PracticeRule, error) {
	var rows []PracticeRule
	if err := load("tbpractice", &rows); err != nil {
		return nil, err
	}
	if len(rows) != len(StoryStages()) {
		return nil, errors.New("practice: incomplete stage list")
	}
	for i, row := range rows {
		if !row.valid(i) {
			return nil, fmt.Errorf("practice: bad stage %d", i+1)
		}
	}
	return rows, nil
})

func NewPractice(stage int, party Formation) (*Practice, error) {
	rules, err := practiceRules()
	if err != nil {
		return nil, err
	}
	if stage < 0 || stage >= len(rules) {
		return nil, ErrPracticeHistory
	}
	party.Team, party.Cells = slices.Clone(party.Team), slices.Clone(party.Cells)
	rule := rules[stage]
	rule.Events = slices.Clone(rule.Events)
	return &Practice{rule, party}, nil
}

var (
	ErrPracticeHistory = errors.New("story history is read-only")
	ErrPracticeOrder   = errors.New("invalid practice order")
)

// Evidence points into the exact round of the first success. The baseline
// attack is retained when the claim itself requires a comparison.
type Evidence struct {
	Kind     string  `json:"kind"`
	Index    int     `json:"index"`
	Baseline *Attack `json:"baseline,omitempty"`
}

type PracticeTurn struct {
	Log Round `json:"log"`
	// Original targets before interception. A guard can also be the natural target.
	Protected map[int]int `json:"protected,omitempty"`
	Seal      *Evidence   `json:"seal,omitempty"`
}

type Comparison struct {
	Result     *PracticeEnding `json:"result,omitempty"`
	Projection *PracticeEnding `json:"projection,omitempty"`
	Rule       PracticeRule    `json:"rule"`
	Before     []Unit          `json:"before"`
	Mana       int             `json:"mana"`
	RageMax    int             `json:"rageMax"`
	Skills     []Skill         `json:"skills"`
	Numbers    []int           `json:"numbers"`
	Original   PracticeTurn    `json:"original"`
	Trial      *PracticeTurn   `json:"trial,omitempty"`
}

func practiceCopy(b Battle) Battle {
	b.Units = slices.Clone(b.Units)
	b.Rounds = slices.Clip(b.Rounds)
	return b
}

func (r *Rules) practiceTurn(stage int, before Battle, log Round, rule PracticeRule) PracticeTurn {
	result := PracticeTurn{Log: log, Protected: map[int]int{}}
	for i := range log.Events {
		if target := r.StoryGuardOrigin(stage, before.Rounds, log, i); target != 0 {
			result.Protected[i] = target
		}
	}
	o := log.Orders[0]
	s := r.skill(o.Skill)
	// Prove that drain/charge changed a cast, or that a living guard would
	// have intercepted focus. Merely submitting an order never earns a seal.
	var baseline []Attack
	if o.Skill != 0 && s.Mode != "ward" {
		pass := practiceCopy(before)
		if r.ResolveStory(stage, &pass, [2]Order{{}, log.Orders[1]}, [2]bool{false, log.Auto[1]}) == nil {
			baseline = pass.Rounds[log.Round-1].Events
		}
	}
	for _, kind := range rule.Events {
		for i, e := range log.Events {
			var damage, absorbed int
			for _, h := range e.Hits {
				damage += h.Damage
				absorbed += h.Absorbed
			}
			old := actionOf(baseline, e.Hero)
			ok := false
			var proof *Attack
			switch kind {
			case "reposition":
				ok = e.Hero > 0 && r.movedFromRear(&before, e.Hero)
			case "absorb":
				ok = s.Mode == "ward" && e.Target == o.Target && absorbed > 0
			case "bypass":
				ok = s.Mode == "focus" && o.Target == -1-stage && e.Target == o.Target && !e.Guard && damage > 0 &&
					old != nil && old.Guard && old.Target != e.Target
				proof = old
			case "interrupt":
				ok = s.Mode == "drain" && e.Hero == o.Target && e.Kind == "normal" && old != nil && old.Kind == "ultimate"
				proof = old
			case "accelerate":
				ok = s.Mode == "charge" && e.Hero == o.Target && e.Kind == "ultimate" && old != nil && old.Kind == "normal"
				proof = old
			case "earlyKO", "lordKO":
				ok = (kind == "earlyKO" || e.Target == -stage-1) && e.Hero > 0 && damage > 0 && e.Hits[len(e.Hits)-1].HP == 0 && actionOf(log.Events[:i], e.Target) == nil
			case "lordUlt":
				ok = e.Hero > 0 && e.Target == -stage-1 && e.Kind == "ultimate" && damage > 0
			}
			if ok && r.answersThreat(rule.Threat, stage, kind, &before, log, e, old) {
				result.Seal = &Evidence{Kind: kind, Index: i, Baseline: proof}
				return result
			}
		}
	}
	return result
}

// Rebuild an independent board from the frozen opening. Never take Round.Start
// as the pre-order state, nor consult the pending opponent or today's AI.
func (p *Practice) reconstruct(r *Rules, stage int, b *Battle, through int, visit func(Battle, Round)) error {
	if p == nil || r == nil || r.Story == nil || b == nil || !p.Rule.valid(stage) || through < 1 || through > len(b.Rounds) ||
		len(b.Rounds) > r.RoundLimit || r.RoundLimit > 20 || r.RoundLimit != b.RoundLimit ||
		len(b.Units) != 2*teamSize || b.RageMax != r.RageMax || !slices.Equal(b.Skills, r.Skills) {
		return ErrPracticeHistory
	}
	board, err := r.StartStory(stage, p.Party)
	if err != nil || !slices.Equal(board.Spirits, b.Spirits) {
		return ErrPracticeHistory
	}
	for i, record := range b.Rounds[:through] {
		before := practiceCopy(board)
		if record.Round != i+1 || r.ResolveStory(stage, &board, record.Orders, record.Auto) != nil ||
			!reflect.DeepEqual(record, board.Rounds[i]) {
			return ErrPracticeHistory
		}
		visit(before, record)
	}
	return nil
}

func (p *Practice) Compare(r *Rules, stage int, b *Battle, round int, order *Order) (*Comparison, error) {
	var before Battle
	var log Round
	err := p.reconstruct(r, stage, b, round, func(start Battle, record Round) { before, log = start, record })
	if err != nil {
		return nil, err
	}
	c := &Comparison{Rule: p.Rule, Before: before.Units, Mana: before.Mana[0], RageMax: before.RageMax, Skills: before.Skills, Numbers: r.Numbers,
		Original: r.practiceTurn(stage, before, log, p.Rule)}
	if order == nil {
		return c, nil
	}
	if finishedForPractice(b) {
		c.Result = practiceEnding(b)
	}
	trial := practiceCopy(before)
	if !r.ValidOrder(&trial, 0, *order) {
		return nil, ErrPracticeOrder
	}
	if err = r.ResolveStory(stage, &trial, [2]Order{*order, log.Orders[1]}, [2]bool{false, log.Auto[1]}); err != nil {
		return nil, ErrPracticeHistory
	}
	changed := r.practiceTurn(stage, before, trial.Rounds[round-1], p.Rule)
	c.Trial = &changed
	if c.Result != nil {
		c.Projection = r.projectStory(stage, b, trial)
	}
	return c, nil
}

// Select a concrete turn for the result sheet. Prefer the configured lesson
// when available. On a loss highlight pressure on our team, on a win a seal
// or decisive strike. The returned index always refers to a revealed attack.
type PracticeSummary struct {
	RescueRound int    `json:"rescueRound,omitempty"`
	Protected   int    `json:"protected,omitempty"`
	Round       int    `json:"round"`
	Index       int    `json:"index"`
	SealRound   int    `json:"sealRound,omitempty"`
	Name        string `json:"name"`
	Goal        string `json:"goal"`
	Next        string `json:"next"`
}

func (p *Practice) Summarize(r *Rules, stage int, b *Battle) (*PracticeSummary, *PracticeTurn) {
	if p == nil || b == nil {
		return nil, nil
	}
	summary := &PracticeSummary{Name: p.Rule.Name, Goal: p.Rule.Goal, Next: p.Rule.Next}
	var first *PracticeTurn
	// Compare criteria in order. An unrelated opening attack must never
	// outrank the knockout that explains a loss, even in a lesson stage.
	var best []int
	flag := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	err := p.reconstruct(r, stage, b, len(b.Rounds), func(before Battle, t Round) {
		turn := r.practiceTurn(stage, before, t, p.Rule)
		if summary.RescueRound == 0 && finishedForPractice(b) && b.Winner != 0 && t.Round <= p.Rule.RescueRounds && r.canReverse(stage, b, before, t) {
			summary.RescueRound = t.Round
		}
		if turn.Seal != nil && first == nil {
			first = &turn
			summary.SealRound = t.Round
		}
		for i, e := range t.Events {
			damage, absorbed := 0, 0
			for _, h := range e.Hits {
				damage += h.Damage
				absorbed += h.Absorbed
			}
			ko := e.Hits[len(e.Hits)-1].HP == 0
			ult := e.Kind == "ultimate"
			lesson := t.Round == p.Rule.Highlight
			earned := turn.Seal != nil && turn.Seal.Index == i
			lord := e.Hero == -stage-1
			rank := []int{flag(lesson), flag(earned), flag(lord && ult), flag(e.Hero > 0), flag(ko), flag(ult), damage + absorbed}
			if b.Winner != 0 {
				rank = []int{flag(e.Hero < 0 && damage > 0), flag(lesson && lord && ult), flag(ko), flag(ult), damage}
			}
			if slices.Compare(rank, best) > 0 {
				best, summary.Round, summary.Index = rank, t.Round, i
				summary.Protected = turn.Protected[i]
			}
		}
	})
	if err != nil || best == nil {
		return nil, nil
	}
	return summary, first
}
