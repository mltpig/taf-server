package pvp

import "fmt"

// Duels and arena lessons freeze the same four orders and costs.
// Only live rooms enforce the decision clock.
type Tactics struct {
	FirstMs      int `json:"firstMs"`
	DecisionMs   int `json:"decisionMs"`
	RestBonus    int `json:"restBonus"`
	CounterBonus int `json:"counterBonus"`
	Cooldown     int `json:"cooldown"`
}

// Indexed by issuing seat, including Rage (the signed change it inflicted).
type TacticResult struct {
	Before  [2]int  `json:"before"`
	After   [2]int  `json:"after"`
	Blocked [2]bool `json:"blocked"`
	Rage    [2]int  `json:"rage"`
}

func (r *Rules) loadTactics() error {
	var rows []struct {
		ID int
		Tactics
	}
	if err := load("tbtactics", &rows); err != nil {
		return err
	}
	if len(rows) != 1 || rows[0].ID != 1 {
		return fmt.Errorf("pvp: expected one tactics rule")
	}
	t := &rows[0].Tactics
	if t.FirstMs < 1000 || t.DecisionMs < 1000 || t.Cooldown < 0 || t.Cooldown >= r.RoundLimit ||
		t.RestBonus < 0 || t.RestBonus > r.ManaMax || t.CounterBonus < 0 || t.CounterBonus > r.ManaMax {
		return fmt.Errorf("pvp: invalid duel tactics %+v", t)
	}
	var skills []Skill
	if err := load("tbtacticskill", &skills); err != nil {
		return err
	}
	if err := r.validateSkills(skills); err != nil {
		return err
	}
	for _, s := range skills {
		if s.Cost == 0 || s.Mode == "focus" && s.Value > teamSize ||
			(s.Mode == "charge" || s.Mode == "drain") && s.Value > r.RageMax {
			return fmt.Errorf("pvp: invalid duel tactic %d", s.ID)
		}
	}
	formatOrderHints(skills)
	r.Lab.Tactics, r.Lab.TacticSkills = t, skills
	return nil
}

// Determine counters before applying either effect. For a shared target,
// only the winner affects it. Both seats pay and enter cooldown regardless.
func (r *Rules) revealTactics(b *Battle, log *Round) [2]plan {
	var plans [2]plan
	out := &TacticResult{Before: b.Mana}
	log.Tactic = out
	orders := log.Orders
	skills := [2]Skill{lookupSkill(b.Skills, orders[0].Skill), lookupSkill(b.Skills, orders[1].Skill)}
	if orders[0].Target == orders[1].Target {
		for i, s := range skills {
			other := skills[1-i].Mode
			out.Blocked[1-i] = s.Mode == "ward" && (other == "focus" || other == "drain") ||
				s.Mode == "drain" && other == "charge"
		}
	}
	for i, s := range skills {
		gain := r.ManaGain
		if s.ID == 0 && !log.Auto[i] {
			gain += b.Tactics.RestBonus
		}
		if out.Blocked[1-i] {
			gain += b.Tactics.CounterBonus
		}
		b.Mana[i] = min(b.ManaMax, b.Mana[i]-s.Cost+gain)
		if s.ID == 0 || out.Blocked[i] {
			continue
		}
		u := b.unit(orders[i].Target)
		switch s.Mode {
		case "focus":
			plans[i].focus, plans[i].charges = u, s.Value
		case "ward":
			u.Shield += s.Value
		case "drain":
			out.Rage[i] = -min(u.Rage, s.Value)
			u.Rage += out.Rage[i]
		case "charge":
			out.Rage[i] = min(r.RageMax-u.Rage, s.Value)
			u.Rage += out.Rage[i]
			plans[i].first = u
		}
	}
	out.After = b.Mana
	return plans
}

// Move the chosen actors to the front in original queue order, after all
// speed ties have been resolved. This changes neither speed nor turn count.
func promoteCharged(queue []*Unit, plans [2]plan) {
	next := 0
	for i, actor := range queue {
		if plans[side(actor.ID)].first == actor {
			copy(queue[next+1:i+1], queue[next:i])
			queue[next] = actor
			next++
		}
	}
}
