// Resolve the entire cast against the pre-existing fields, then open both
// eligible fields at one boundary. Everything mutable belongs to this battle.
package pvp

type ChannelState struct {
	Owner, Value, OpenRound, OpenAction, Procs int
	Paid                                       bool
	Used, Herbs, Lamp                          int
	Mark, ResistUntil                          [width * width]int  // target cell on the opposing board
	Danger                                     [width * width]bool // friend already credited for this crisis
}

type Change struct {
	Side     int    `json:"side"`
	Source   int    `json:"source"`
	Target   int    `json:"target"`
	Reason   string `json:"reason"`
	Amount   int    `json:"amount"`
	Absorbed int    `json:"absorbed,omitempty"`
}

type ActionState struct {
	ID     int `json:"id"`
	HP     int `json:"hp"`
	Rage   int `json:"rage"`
	Shield int `json:"shield"`
	Meter  int `json:"meter"`
}

type RosterFrame struct {
	Beast     *BeastSkillInfo `json:"beast,omitempty"`
	After     []ActionState   `json:"after,omitempty"`
	Version   string          `json:"version"`
	Round     int             `json:"round"`
	Action    int             `json:"action"`
	Actor     int             `json:"actor"`
	Target    int             `json:"target"`
	Kind      string          `json:"kind"`
	At        int             `json:"at"`
	End       int             `json:"end"`
	Events    []Attack        `json:"events"`
	Changes   []Change        `json:"changes"`
	Value     [2]int          `json:"value"`
	Procs     [2]int          `json:"procs"`
	Opened    []int           `json:"opened"`
	PreOpened []int           `json:"preOpened,omitempty"`
}

func (r *Rules) beginRoster(b *Battle, log *Round) {
	for i := range b.Units {
		u := &b.Units[i]
		if len(b.Units) == teamSize+1 {
			u.Shield = 0
		} // Encounter has no resolveMoves cleanup.
		if _, ok := r.Lab.Fields[abs(u.ID)]; ok {
			b.Channel[side(u.ID)].Owner = u.ID
		}
	}
	for i := range b.Channel {
		s := &b.Channel[i]
		s.Paid, s.Used, s.Mark = false, 0, [width * width]int{}
	}
	// Synthetic unseal/revival tests can unfreeze a full meter between rounds.
	if b.Round > 1 {
		log.PreOpened = r.rosterOpen(b, log)
	}
}

func (r *Rules) rosterOpen(b *Battle, log *Round) []int {
	if r.Lab.NoField {
		return nil
	}
	var opened []int
	for _, team := range [2]int{b.Priority, 1 - b.Priority} {
		s := &b.Channel[team]
		if s.OpenRound != 0 || s.Owner == 0 || s.Value < r.Lab.Rule.Threshold || r.Lab.Sealed[team] {
			continue
		}
		owner := b.unit(s.Owner)
		if owner == nil || owner.HP == 0 {
			continue
		}
		var live bool
		for i := range b.Units {
			if u := &b.Units[i]; u.HP > 0 && side(u.ID) != team {
				live = true
				break
			}
		}
		if !live || (b.Round >= b.RoundLimit && len(log.Events) > 0 && allActed(b, log)) {
			return nil
		}
		s.OpenRound, s.OpenAction = b.Round, b.Actions
		opened = append(opened, owner.ID)
		log.DurationMs += r.Lab.Rule.OpenMs
	}
	return opened
}

func allActed(b *Battle, log *Round) bool {
	for _, u := range b.Units {
		if u.HP > 0 && actionOf(log.Events, u.ID) == nil {
			return false
		}
	}
	return true
}

// A meter condition sees direct loss only. Echoes and fixed follow-ups may
// still kill the unit, which is checked before any reward or heal.
func directLoss(a Attack) int {
	loss := 0
	for _, h := range a.Hits {
		if h.Kind == a.Kind {
			loss += h.Damage
		}
	}
	return loss
}

func (r *Rules) rosterCast(b *Battle, log *Round, actor, target *Unit, guard bool, fx roundEffects) {
	l := r.Lab
	team := side(actor.ID)
	s, d := &b.Channel[team], &b.Channel[1-team]
	attack, defend := l.Fields[abs(s.Owner)], l.Fields[abs(d.Owner)]
	beforeRage := target.Rage
	casts := r.rosterTargets(b, actor, target, guard, log.DurationMs, fx)
	a := casts[0]
	log.Events = append(log.Events, casts...)
	log.DurationMs = a.End
	b.Actions++
	var changes []Change
	record := func(t, source, id int, reason string, amount, absorbed int) {
		if l.Live || l.Observe != nil {
			changes = append(changes, Change{t, source, id, reason, amount, absorbed})
		}
	}
	var beast *BeastSkillInfo
	if fx.story != nil && actor.ID < 0 && a.Kind == "ultimate" {
		if i := fx.story.beastIndex(actor.ID); i >= 0 && fx.story.BeastSkills[i].Targets > 0 {
			info := fx.story.BeastSkills[i]
			beast = &info
			fx.story.finishBeast(fx.story.Beasts[i].Skill, actor, target, casts, record)
		}
	}
	gain := func(t, source, id int, reason string) {
		c := &b.Channel[t]
		n := l.Rule.Act
		if reason != "act" {
			if c.Paid {
				return
			}
			c.Paid = true
			n = l.Rule.Bonus
		}
		n = min(n, l.Rule.Threshold-c.Value)
		if n > 0 {
			c.Value += n
			record(t, source, id, reason, n, 0)
		}
	}
	can := func(c *ChannelState, f FieldRule) bool {
		cap := f.RoundMax
		if l.Duel {
			cap = f.DuelMax
		}
		return c.OpenRound > 0 && c.Used < cap && (f.BattleMax == 0 || c.Procs < f.BattleMax)
	}
	proc := func(c *ChannelState) { c.Used++; c.Procs++ }
	heal := func(u *Unit, bp int, reason string) bool {
		if u.HP == 0 {
			return false
		}
		amount := min(u.MaxHP-u.HP, u.MaxHP*bp/10000)
		if amount <= 0 {
			return false
		}
		u.HP += amount
		t := side(u.ID)
		record(t, b.Channel[t].Owner, u.ID, reason, amount, 0)
		return true
	}
	extra := func(reason string, power int) {
		if attack.DirectBP > 0 {
			power = min(power, max(1, (directLoss(a)*attack.DirectBP+5000)/10000))
		}
		absorb := min(target.Shield, power)
		target.Shield -= absorb
		loss := min(target.HP, power-absorb)
		target.HP -= loss
		proc(s)
		record(team, s.Owner, target.ID, reason, -loss, absorb)
	}
	if _, ok := r.Heroes[abs(actor.ID)]; ok {
		gain(team, actor.ID, target.ID, "act")
	}
	if guard && defend.Trigger == "guard" {
		gain(1-team, target.ID, actor.ID, defend.Trigger)
	}
	direct := directLoss(a) > 0
	// Only the primary may trigger an offensive field. Resolve the old field
	// once even for a fully charged multi-target ultimate.
	switch attack.Trigger {
	case "guard":
		if a.Kind == "ultimate" && can(s, attack) {
			for i := range b.Units {
				u := &b.Units[i]
				if side(u.ID) == team && u.HP > 0 && r.Numbers[u.Cell] == attack.Seat {
					amount := u.MaxHP * attack.ShieldBP / 10000
					u.Shield += amount
					proc(s)
					record(team, s.Owner, u.ID, "shield", amount, 0)
					break
				}
			}
		}
	case "crit":
		if a.Crit && direct {
			gain(team, actor.ID, target.ID, "crit")
			if target.HP > 0 && can(s, attack) {
				extra(attack.Effect, attack.Damage)
			}
		}
	case "rage":
		if direct && beforeRage >= attack.GateRage {
			gain(team, actor.ID, target.ID, "rage")
			if target.HP > 0 && can(s, attack) {
				boss := len(b.Units) == teamSize+1 || fx.story != nil && fx.story.lord == target
				if boss {
					extra("bell", attack.BossDamage)
				} else if target.Rage < r.RageMax && s.ResistUntil[target.Cell] < b.Round {
					target.Rage -= attack.Drain
					s.ResistUntil[target.Cell] = b.Round + attack.ResistRounds
					proc(s)
					record(team, s.Owner, target.ID, "drain", -attack.Drain, 0)
				}
			}
		}
	case "heal":
		if actor.ID == s.Owner && a.Kind == "normal" && direct && s.Herbs < attack.NormalMax {
			var low *Unit
			for i := range b.Units {
				u := &b.Units[i]
				if u.HP <= 0 || u.HP == u.MaxHP || side(u.ID) != team {
					continue
				}
				if low == nil || u.HP*low.MaxHP < low.HP*u.MaxHP || (u.HP*low.MaxHP == low.HP*u.MaxHP && r.Numbers[u.Cell] < r.Numbers[low.Cell]) {
					low = u
				}
			}
			if low != nil && heal(low, attack.NormalHealBP, "herb") {
				s.Herbs++
				gain(team, actor.ID, low.ID, "heal")
			}
		}
	case "focus":
		if direct {
			if mark := s.Mark[target.Cell]; mark != 0 && mark != actor.ID {
				gain(team, actor.ID, target.ID, "focus")
				if target.HP > 0 && can(s, attack) {
					extra(attack.Effect, attack.Damage)
				}
			}
			s.Mark[target.Cell] = actor.ID
		}
	case "danger":
		if s.Lamp != 0 && direct && target.HP > 0 && can(s, attack) {
			if u := b.unit(s.Lamp); u != nil && u.HP > 0 {
				extra(attack.Effect, attack.Damage)
			}
			s.Lamp = 0
		}
	}
	// No derived effect can itself start the danger, healing or crit loop.
	// Prioritize the primary, then ascending secondary display number.
	if defend.Trigger == "danger" || (defend.Trigger == "heal" && can(d, defend)) {
		for _, hit := range casts {
			u := b.unit(hit.Target)
			loss := directLoss(hit)
			if loss == 0 {
				continue
			}
			before := hit.Hits[0].HP + hit.Hits[0].Damage
			low := (before-loss)*10000 <= u.MaxHP*defend.HPBP
			if defend.Trigger == "heal" {
				if low && u.HP > 0 && can(d, defend) && heal(u, defend.HealBP, "spring") {
					proc(d)
				}
			} else if u.ID != d.Owner && !d.Danger[u.Cell] && low && (before*10000 > u.MaxHP*defend.HPBP || before == loss) {
				d.Danger[u.Cell] = true
				gain(1-team, u.ID, actor.ID, "danger")
				if u.HP > 0 && can(d, defend) && d.Lamp == 0 {
					d.Lamp = u.ID
					record(1-team, d.Owner, u.ID, "light", 1, 0)
				}
			}
		}
	}
	if d.Lamp != 0 && b.unit(d.Lamp).HP == 0 {
		record(1-team, d.Owner, d.Lamp, "extinguish", -1, 0)
		d.Lamp = 0
	}
	opened := r.rosterOpen(b, log)
	if l.Live || l.Observe != nil {
		var pre []int
		if len(log.Events) == len(casts) {
			pre = log.PreOpened
		}
		frame := RosterFrame{Beast: beast, PreOpened: pre, Version: l.Rule.Version, Round: b.Round, Action: b.Actions, Actor: actor.ID, Target: target.ID, Kind: a.Kind, At: a.At, End: a.End, Events: casts, Changes: changes, Opened: opened,
			Value: [2]int{b.Channel[0].Value, b.Channel[1].Value}, Procs: [2]int{b.Channel[0].Procs, b.Channel[1].Procs}}
		if l.Live {
			frame.After = make([]ActionState, len(b.Units))
			for i, u := range b.Units {
				frame.After[i] = ActionState{ID: u.ID, HP: u.HP, Rage: u.Rage, Shield: u.Shield, Meter: u.Meter}
			}
			log.Actions = append(log.Actions, frame)
		}
		if l.Observe != nil {
			l.Observe(frame)
		}
	}
}
