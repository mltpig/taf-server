package jade

// Only the encounter owns abyss-specific behavior. Spell targets, resources,
// ordering and control immunity are resolved separately by participant.
type encounter struct {
	intent               intentRule
	bonuses              map[int]Bonus
	tier, strikes, moves int
}

func (c *channelState) strongest() int {
	var attack float64
	id := 0
	for _, u := range c.owner.units {
		if u.HP == 0 {
			continue
		}
		base := float64(c.rules.Disciplines[u.ID].Power) * c.rules.Skills[u.ID].Normal
		if d := base * (1 + c.encounter.bonuses[u.ID].Stats.Attack); d > attack {
			id, attack = u.ID, d
		}
	}
	return id
}

func (c *channelState) forecast(round int, a *Tactic) Intent {
	boss := &c.opponent.units[0]
	preview := *a
	source := *boss
	if c.effects["silence"].Effect != "" {
		source.Rage = 0
	}
	target := c.rules.bossTarget(&source, c.owner.units, &preview)
	e := c.encounter
	rule := e.intent
	v := Intent{ID: rule.ID, Target: target.ID, Ultimate: boss.Rage >= c.rules.RageMax}
	switch rule.Effect {
	case "ice":
		v.Stacks = 1 + (round-1)%rule.Turns
		v.Active = v.Stacks == rule.Turns
		v.Countered = v.Active && (c.effects["armor"].Value+c.effects["resist"].Value+c.effects["pierce"].Value > 0)
	case "burn":
		v.Stacks = c.owner.marks[target.ID]
		v.Active = v.Stacks+1 >= rule.Turns
		v.Countered = v.Active && c.owner.shields[target.ID] > 0
	case "thunder":
		v.Stacks = e.strikes
		v.Active = v.Stacks >= rule.Turns
		v.Countered = v.Active && c.effects["weaken"].Value > 0
	case "fury":
		v.Active = boss.HP*100 <= rule.Extra*c.opponent.maxHP[boss.ID]
		v.Countered = v.Active && c.effects["weaken"].Value > 0
	case "charm":
		v.Stacks = e.moves % rule.Turns
		v.Active = v.Stacks+1 >= rule.Turns
		if v.Active {
			v.Target = c.strongest()
		}
	}
	return v
}

func (c *channelState) modify(v *Intent, actor *Unit, a *Tactic, m *impact) {
	rule := c.encounter.intent
	if rule.Effect == "charm" && c.owner.marks[actor.ID] > 0 {
		m.factor *= pct(100 - rule.Value)
	}
	if !v.Active || v.Countered {
		return
	}
	switch rule.Effect {
	case "ice":
		a.Armor += rule.Value
		a.Resist += rule.Value
	case "burn", "thunder", "fury":
		if c.opponent.unit(actor.ID) != nil {
			m.factor *= pct(100 + rule.Value)
		}
	}
}

func (c *channelState) resolveIntent(a *Attack, actor, target *Unit) {
	e := &c.encounter
	if c.owner.unit(actor.ID) != nil {
		if e.intent.Effect == "thunder" {
			for _, hit := range a.Hits {
				if hit.Kind != "jade" || c.rules.jadeTriggers(e.tier) {
					e.strikes++
				}
			}
		}
		if e.intent.Effect == "charm" {
			delete(c.owner.marks, actor.ID)
		}
		return
	}
	e.moves++
	e.strikes = 0
	if target.HP == 0 {
		delete(c.owner.marks, target.ID)
	}
	switch e.intent.Effect {
	case "burn":
		if a.Channel.Intent.Active {
			delete(c.owner.marks, target.ID)
		} else if target.HP > 0 {
			c.owner.marks[target.ID]++
		}
	case "charm":
		if a.Channel.Intent.Active && !a.Channel.Intent.Countered {
			if id := c.strongest(); id != 0 {
				c.owner.marks[id] = 1
			}
		}
	}
}
