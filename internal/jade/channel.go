package jade

import (
	"errors"
	"math"
	"slices"
)

var errCommand = errors.New("invalid spirit command")

// The participant owns an independent set of fighters. Target selection never
// trusts a unit ID from a command until it belongs to this side's choice list.
type participant struct {
	units   []Unit
	maxHP   map[int]int
	shields map[int]int
	marks   map[int]int
	immune  int
}

func newParticipant(units []Unit) *participant {
	p := &participant{units: units, maxHP: map[int]int{}, shields: map[int]int{}, marks: map[int]int{}}
	for _, u := range units {
		p.maxHP[u.ID] = u.HP
	}
	return p
}

func (p *participant) unit(id int) *Unit {
	for i := range p.units {
		if p.units[i].ID == id {
			return &p.units[i]
		}
	}
	return nil
}

func (p *participant) injured(percent int) bool {
	return slices.ContainsFunc(p.units, func(u Unit) bool { return u.HP > 0 && u.HP*100 <= p.maxHP[u.ID]*percent })
}

func (p *participant) marked() bool {
	return slices.ContainsFunc(p.units, func(u Unit) bool { return u.HP > 0 && p.marks[u.ID] > 0 })
}

type channelState struct {
	rules           *battleConfig
	owner, opponent *participant
	plan            Strategy
	auto            bool
	mana, used      int
	ready           map[int]int
	effects         map[string]spell
	encounter       encounter
	commands        []Command
}

func newChannel(t *Tables, heroes, foes []Unit, region, tier int, bonuses map[int]Bonus, s Strategy, cmds []Command) *channelState {
	r := &t.Battle
	return &channelState{
		rules: r, owner: newParticipant(heroes), opponent: newParticipant(foes),
		plan: s, auto: s.Mode == "auto", mana: r.Channel.Initial, commands: cmds,
		ready: map[int]int{}, effects: map[string]spell{},
		encounter: encounter{intent: r.Intents[region], bonuses: bonuses, tier: tier},
	}
}

func (c *channelState) status(acted []int, region, companion int) *Tactic {
	a := c.rules.status(c.owner.units, acted, region, companion)
	a.ArmorBreak += c.effects["armor"].Value
	a.ResistBreak += c.effects["resist"].Value
	a.Weaken += c.effects["weaken"].Value
	c.rules.resolveWard(a, c.owner.units, region)
	return a
}

func (c *channelState) targets(s spell, queue []*Unit, a *Tactic) []int {
	p := c.owner
	enemy := &c.opponent.units[0]
	switch s.Effect {
	case "rend":
		if !a.Open || p.unit(queue[0].ID) == nil {
			return nil
		}
	case "silence":
		if enemy.Rage < c.rules.RageMax || c.opponent.immune > 0 {
			return nil
		}
	case "delay":
		i := slices.Index(queue, enemy)
		if i < 0 || c.opponent.immune > 0 || !slices.ContainsFunc(queue[i+1:], func(u *Unit) bool { return u.HP > 0 }) {
			return nil
		}
	case "cleanse":
		if !p.marked() {
			return nil
		}
	case "heal":
		if !slices.ContainsFunc(p.units, func(u Unit) bool { return u.HP > 0 && u.HP < p.maxHP[u.ID] }) {
			return nil
		}
	case "drum":
		if !slices.ContainsFunc(p.units, func(u Unit) bool { return u.HP > 0 && (c.rules.CarryRage || u.Rage < c.rules.RageMax) }) {
			return nil
		}
	}
	if s.Target == "none" {
		return []int{0}
	}
	var ids []int
	for _, u := range p.units {
		if (u.HP <= 0) != (s.Target == "fallen") || s.Effect == "gift" && !c.rules.CarryRage && u.Rage >= c.rules.RageMax {
			continue
		}
		ids = append(ids, u.ID)
	}
	if s.Target == "pair" && len(ids) < 2 {
		return nil
	}
	return ids
}

func (c *channelState) triggered(key string, a *Tactic) bool {
	r, p := c.rules, c.owner
	foe := c.opponent.units[0]
	switch key {
	case "always":
		return true
	case "danger":
		return p.injured(r.Channel.Danger)
	case "wounded":
		return p.injured(r.Channel.Wounded)
	case "fallen":
		return slices.ContainsFunc(p.units, func(u Unit) bool { return u.HP == 0 })
	case "negative":
		return p.marked()
	case "ultimate":
		return foe.Rage >= r.RageMax
	case "rage":
		return foe.Rage*100 >= r.RageMax*r.Channel.Rage
	case "open":
		return a.Open
	case "closed":
		return !a.Open
	}
	return false
}

func (c *channelState) automatic(opt Choice) Command {
	p := c.owner
	cmd := Command{Skill: opt.Skill, Target: opt.Targets[0]}
	s := c.rules.Spells[opt.Skill-1]
	switch s.Effect {
	case "gift":
		// Prioritize filling the next ultimate, including for charged heroes.
		score := func(id int) int {
			gain := p.unit(id).Rage%c.rules.RageMax + s.Value
			if gain >= c.rules.RageMax {
				return c.rules.RageMax*3 - gain
			}
			return gain
		}
		for _, id := range opt.Targets[1:] {
			if score(id) > score(cmd.Target) {
				cmd.Target = id
			}
		}
	case "swap":
		// Return a surviving guard to the guard cell if occupied. Otherwise
		// exchange the threatened hero for the healthiest available ally.
		seat, front := 0, 0
		for _, id := range opt.Targets {
			if c.rules.Numbers[p.unit(id).Cell] == c.rules.GuardSeat {
				seat = id
			}
			if c.rules.Disciplines[id].Passive == "guard" {
				front = id
			}
		}
		if seat != 0 && front != 0 && seat != front {
			cmd.Target, cmd.Swap = seat, front
			break
		}
		for _, id := range opt.Targets {
			if p.unit(id).HP < p.unit(cmd.Target).HP {
				cmd.Target = id
			}
		}
		for _, id := range opt.Targets {
			if id != cmd.Target && (cmd.Swap == 0 || p.unit(id).HP > p.unit(cmd.Swap).HP) {
				cmd.Swap = id
			}
		}
	}
	return cmd
}

func (d *Decision) accepts(cmd Command, pair bool) bool {
	if cmd.Skill == 0 {
		return cmd.Target == 0 && cmd.Swap == 0
	}
	if cmd.Auto {
		return false
	}
	for _, opt := range d.Choices {
		if opt.Skill == cmd.Skill && slices.Contains(opt.Targets, cmd.Target) {
			if pair {
				return cmd.Target != cmd.Swap && slices.Contains(opt.Targets, cmd.Swap)
			}
			return cmd.Swap == 0
		}
	}
	return false
}

// decide runs strictly between ordinary actions. The simulation stops before
// the next actor if there is a legal choice but no command at this boundary.
func (c *channelState) decide(round int, queue []*Unit, a *Tactic) (*Decision, *Command, error) {
	if c.used == round {
		return nil, nil, nil
	}
	d := &Decision{Round: round, Next: queue[0].ID, Mana: c.mana}
	var cmd Command
	for i, id := range c.plan.Skills {
		s := c.rules.Spells[id-1]
		cd := max(0, c.ready[id]-round)
		d.Cooldowns = append(d.Cooldowns, cd)
		if cd > 0 || s.Cost > c.mana {
			continue
		}
		ids := c.targets(s, queue, a)
		if len(ids) == 0 {
			continue
		}
		opt := Choice{Skill: id, Targets: ids}
		d.Choices = append(d.Choices, opt)
		if cmd.Skill == 0 && c.triggered(c.plan.Rules[i], a) {
			cmd = c.automatic(opt)
		}
	}
	if len(d.Choices) == 0 {
		return nil, nil, nil
	}
	if !c.auto {
		if len(c.commands) == 0 {
			d.Intent = c.forecast(round, a)
			return d, nil, nil
		}
		in := c.commands[0]
		c.commands = c.commands[1:]
		if in.Skill < 0 || in.Skill > len(c.rules.Spells) || !d.accepts(in, in.Skill != 0 && c.rules.Spells[in.Skill-1].Target == "pair") {
			return nil, nil, errCommand
		}
		c.auto = in.Auto
		if !c.auto {
			cmd = in
		}
	}
	if cmd.Skill == 0 {
		return nil, nil, nil
	}
	c.cast(round, queue, cmd)
	return nil, &cmd, nil
}

func (c *channelState) cast(round int, queue []*Unit, cmd Command) {
	r, p := c.rules, c.owner
	s := r.Spells[cmd.Skill-1]
	c.mana -= s.Cost
	c.used = round
	c.ready[s.ID] = round + s.Cooldown
	if s.Cooldown == 0 {
		c.ready[s.ID] = r.RoundLimit + 1
	}
	target := p.unit(cmd.Target)
	switch s.Effect {
	case "drum", "shield", "heal", "cleanse":
		for i := range p.units {
			u := &p.units[i]
			if u.HP == 0 {
				continue
			}
			hp := p.maxHP[u.ID]
			switch s.Effect {
			case "drum":
				r.gainRage(u, s.Value)
			case "heal":
				u.HP = min(hp, u.HP+hp*s.Value/100)
			case "shield":
				p.shields[u.ID] = max(p.shields[u.ID], hp*s.Value/100)
			case "cleanse":
				delete(p.marks, u.ID)
			}
		}
	case "gift":
		r.gainRage(target, s.Value)
	case "swap":
		other := p.unit(cmd.Swap)
		target.Cell, other.Cell = other.Cell, target.Cell
	case "revive":
		target.HP = max(1, p.maxHP[target.ID]*s.Value/100)
		target.Rage = s.Extra
		delete(p.marks, target.ID)
	case "delay":
		enemy := &c.opponent.units[0]
		i := slices.Index(queue, enemy)
		copy(queue[i:], queue[i+1:])
		queue[len(queue)-1] = enemy
		c.opponent.immune = r.Channel.Resist + 1
	case "silence":
		c.opponent.immune = r.Channel.Resist + 1
		c.effects[s.Effect] = s
	default:
		c.effects[s.Effect] = s
	}
}

func (c *channelState) tick(key string) {
	if s, ok := c.effects[key]; ok {
		s.Turns--
		if s.Turns <= 0 {
			delete(c.effects, key)
		} else {
			c.effects[key] = s
		}
	}
}

// impact is transient, outside the replay. Every shield charge and HP change
// is committed by action() exactly once, including multihits and shadow hits.
type impact struct {
	factor float64
	bonus  int
	shield int
}

func (c *channelState) prepare(t *Tables, round int, actor, target *Unit, a *Tactic, cast *Command) (*Channel, *impact) {
	out := &Channel{Cast: cast, Intent: c.forecast(round, a)}
	p := c.owner
	effect := &impact{factor: 1, shield: p.shields[target.ID]}
	if p.unit(actor.ID) != nil {
		effect.factor *= pct(100 + c.effects["gamble"].Value)
		if s, ok := c.effects["pierce"]; ok {
			a.Armor = int(math.Round(float64(a.Armor) * pct(100-s.Value)))
			a.Resist = int(math.Round(float64(a.Resist) * pct(100-s.Value)))
		}
		if s, ok := c.effects["rend"]; ok {
			base := math.Max(t.Progression.AttackBase, t.Progression.AttackFloor) * t.Battle.AttackScale
			effect.bonus = min(c.opponent.maxHP[target.ID]*s.Value/100, int(math.Round(base*float64(s.Extra))))
		}
	} else {
		effect.factor *= pct(100 + c.effects["gamble"].Extra)
		if _, ok := c.effects["silence"]; ok {
			actor.Rage = 0
			out.Intent.Countered = true
		}
	}
	c.modify(&out.Intent, actor, a, effect)
	for _, side := range []*participant{p, c.opponent} {
		for _, u := range side.units {
			state := FieldUnit{ID: u.ID, HP: u.HP, Rage: u.Rage, Cell: u.Cell, Shield: side.shields[u.ID]}
			if side.marks[u.ID] > 0 {
				state.Negative = c.encounter.intent.Effect
			}
			out.State = append(out.State, state)
		}
	}
	return out, effect
}

func (c *channelState) finish(a *Attack, actor, target *Unit, effect *impact) {
	if c.owner.unit(actor.ID) != nil {
		c.mana = min(c.rules.Channel.Cap, c.mana+c.rules.Channel.Gain)
		for _, k := range []string{"armor", "resist", "pierce", "rend"} {
			c.tick(k)
		}
	} else {
		c.owner.shields[target.ID] = effect.shield
		if _, ok := c.effects["silence"]; ok {
			actor.Rage, a.Rage = 0, 0
			delete(c.effects, "silence")
		}
		c.opponent.immune = max(0, c.opponent.immune-1)
		c.tick("weaken")
	}
	a.Channel.Mana = c.mana
	c.resolveIntent(a, actor, target)
}
