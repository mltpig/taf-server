package arena

import (
	"errors"
	"slices"

	"taf-server/internal/pvp"
)

const (
	stages          = 3
	snapshotVersion = 2
)

var (
	ErrPhase    = errors.New("arena: action unavailable in this phase")
	ErrOrder    = errors.New("arena: invalid lesson order")
	errSnapshot = errors.New("arena: invalid or unsupported lesson snapshot")
)

// Drill is a private snapshot. Only View may be sent to a client.
// History contains finished lessons before the current one, excluding retries.
type Drill struct {
	Version  int
	Rules    *pvp.Rules
	Mirror   pvp.Formation
	Scripts  []script
	History  []Summary
	Battle   pvp.Battle
	Previous *Summary
}

type View struct {
	Stage      int        `json:"stage"`
	Side       int        `json:"side"`
	Done       bool       `json:"done"`
	CanRetry   bool       `json:"canRetry"`
	HasNext    bool       `json:"hasNext"`
	Battle     pvp.Battle `json:"battle"`
	Allowed    []int      `json:"allowed"`
	Candidates []int      `json:"candidates,omitempty"`
	TieFirst   []int      `json:"tieFirst,omitempty"`
	Enemy      *pvp.Order `json:"enemy,omitempty"`
	Hint       *pvp.Order `json:"hint,omitempty"`
	History    []Summary  `json:"history"`
	Result     *Summary   `json:"result,omitempty"`
	Previous   *Summary   `json:"previous,omitempty"`
}

type Summary struct {
	Stage    int               `json:"stage"`
	Side     int               `json:"side"`
	Orders   [2]pvp.Order      `json:"orders"`
	Attacker int               `json:"attacker"`
	Blocked  bool              `json:"blocked"`
	Tactic   *pvp.TacticResult `json:"tactic"`
	First    int               `json:"first"`
	Hits     []Action          `json:"hits"`
}

type Action struct {
	Hero     int  `json:"hero"`
	Target   int  `json:"target"`
	Guard    bool `json:"guard"`
	Damage   int  `json:"damage"`
	Absorbed int  `json:"absorbed"`
}

func (l lesson) start(r *pvp.Rules, f pvp.Formation) (pvp.Battle, error) {
	b, err := r.Start([2]pvp.Formation{f, f}, l.Priority)
	// All possible targets and their mirrors start equally close to a
	// full ultimate. Never derive the visible opening from the sealed pick.
	if err == nil && l.CandidateRage > 0 {
		for i, u := range b.Units {
			if slices.Contains(l.Targets, u.ID) || slices.Contains(l.Targets, -u.ID) {
				b.Units[i].Rage = l.CandidateRage
			}
		}
	}
	return b, err
}

func (t *Tables) Start() (*Drill, error) {
	d := &Drill{Version: snapshotVersion, Rules: t.rules, Mirror: t.mirror, History: []Summary{}}
	for _, row := range t.rows {
		s, err := row.choose()
		if err != nil {
			return nil, err
		}
		d.Scripts = append(d.Scripts, s)
	}
	b, err := d.current().start(d.Rules, d.Mirror)
	if err != nil {
		return nil, err
	}
	d.Battle = b
	return d, nil
}

// Validate checks a restored document against its frozen rules alone.
func (d *Drill) Validate() error {
	return d.validate(snapshotVersion)
}

func (d *Drill) validate(version int) error {
	if d == nil || d.Version != version || d.Rules == nil || len(d.Scripts) != stages ||
		(d.Battle.Tactics != nil) != (version == snapshotVersion) || d.Rules.Automatic() != (version == snapshotVersion) ||
		d.Rules.RoundLimit < 1 || d.Rules.RoundLimit > 20 ||
		d.History == nil || len(d.History) >= stages || d.Mirror.Spirit <= 0 || len(d.Battle.Rounds) > 1 ||
		len(d.Battle.Units) != 2*len(d.Mirror.Team) || d.Battle.RoundLimit != d.Rules.RoundLimit {
		return errSnapshot
	}
	for i, s := range d.Scripts {
		b, err := s.start(d.Rules, d.Mirror)
		if err != nil || !s.valid(d.Rules, &b, i+1) || !s.validEnemy(d.Rules, &b, s.Enemy) {
			return errSnapshot
		}
		for _, target := range s.Targets {
			if !s.validEnemy(d.Rules, &b, pvp.Order{Skill: s.Enemy.Skill, Target: target}) {
				return errSnapshot
			}
		}
		if i < len(d.History) && !s.matches(d.History[i]) {
			return errSnapshot
		}
	}
	s := d.current()
	if d.Previous != nil && (!s.Retry || !s.matches(*d.Previous)) {
		return errSnapshot
	}
	if d.done() {
		log := d.Battle.Rounds[0]
		if log.Round != 1 || log.Orders[1-s.Side] != s.Enemy ||
			version == snapshotVersion && (log.Tactic == nil || len(log.Queue) == 0 || len(log.Actions) == 0) {
			return errSnapshot
		}
		for _, a := range log.Actions {
			if len(a.Events) == 0 {
				return errSnapshot
			}
		}
	} else if d.Battle.Round != 1 || d.Battle.Reason != "pending" || d.Battle.Priority != s.Priority {
		return errSnapshot
	}
	return nil
}

func (s script) matches(v Summary) bool {
	return v.Stage == s.Stage && v.Side == s.Side && v.Attacker == s.Attacker && v.Orders[1-s.Side] == s.Enemy
}

func (d *Drill) current() script { return d.Scripts[len(d.History)] }
func (d *Drill) done() bool      { return len(d.Battle.Rounds) > 0 }

func (d *Drill) View() View {
	s := d.current()
	v := View{Stage: s.Stage, Side: s.Side, Done: d.done(), CanRetry: d.done() && s.Retry,
		HasNext: s.Stage < len(d.Scripts), Battle: d.Battle, Allowed: s.Allowed, History: d.History}
	if !s.Visible {
		v.Candidates = s.Targets
		if !v.Done {
			v.TieFirst = d.Rules.MirrorFirst(&d.Battle, v.Candidates)
		}
	}
	if s.Visible || v.Done {
		v.Enemy = &s.Enemy
	}
	if s.HintSkill != 0 {
		h := s.hint()
		v.Hint = &h
	}
	if v.Done {
		v.Result = d.summary()
		v.Previous = d.Previous
	}
	return v
}

func (d *Drill) Order(o pvp.Order) error {
	if d.done() {
		return ErrPhase
	}
	s := d.current()
	if !slices.Contains(s.Allowed, o.Skill) || !d.Rules.ValidOrder(&d.Battle, s.Side, o) {
		return ErrOrder
	}
	var orders [2]pvp.Order
	orders[s.Side], orders[1-s.Side] = o, s.Enemy
	return d.Rules.Resolve(&d.Battle, orders, [2]bool{}, [32]byte{})
}

func (d *Drill) Next() error {
	if !d.done() || d.current().Stage == len(d.Scripts) {
		return ErrPhase
	}
	next := d.Scripts[len(d.History)+1]
	b, err := next.start(d.Rules, d.Mirror)
	if err != nil {
		return err
	}
	d.History = append(d.History, *d.summary())
	d.Previous, d.Battle = nil, b
	return nil
}

func (d *Drill) Retry() error {
	s := d.current()
	if !d.done() || !s.Retry {
		return ErrPhase
	}
	b, err := s.start(d.Rules, d.Mirror)
	if err != nil {
		return err
	}
	d.Previous, d.Battle = d.summary(), b
	return nil
}

// Keep one summary per actor. A multi-target ultimate counts once, with
// its primary target and the total damage and absorption across all victims.
func (d *Drill) summary() *Summary {
	s := d.current()
	round := d.Battle.Rounds[0]
	out := &Summary{Stage: s.Stage, Side: s.Side, Attacker: s.Attacker, Orders: round.Orders,
		Blocked: round.Tactic.Blocked[s.Attacker], Tactic: round.Tactic, First: round.Queue[0]}
	for _, a := range round.Actions {
		if (a.Actor < 0) != (s.Attacker == 1) {
			continue
		}
		action := Action{Hero: a.Actor, Target: a.Target, Guard: a.Events[0].Guard}
		for _, e := range a.Events {
			for _, hit := range e.Hits {
				action.Damage += hit.Damage
				action.Absorbed += hit.Absorbed
			}
		}
		out.Hits = append(out.Hits, action)
		if len(out.Hits) == s.Actions {
			break
		}
	}
	return out
}
