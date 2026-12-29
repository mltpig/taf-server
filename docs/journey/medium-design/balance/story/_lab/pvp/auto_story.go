// Installed only in the isolated mountain-and-sea study.
package pvp

import (
	"fmt"
	"slices"
)

type AutoBand struct {
	UntilStage, NormalHpPct, NormalDamagePct, HardHpPct, HardDamagePct, Pieces, Grade, Level int
}

type Reaction struct {
	Stage, Period, Lane, Count, Rage, Shield, Pct int
	Key, Name, Hint, Counter                      string
}

type ReactionEvent struct {
	Round, Target, Value int
}

type AutoStory struct {
	Reaction
	Hard   RematchScale
	Events []ReactionEvent
}

// Freeze separate normal and rematch percentages against the same original
// stage. A rematch must never inherit a second copy of the normal multiplier.
func (r *Rules) AutoStage(stage int, band AutoBand, reaction Reaction, hard bool) (*Rules, error) {
	if reaction.Stage != 0 && (stage+1 != reaction.Stage || r.story(stage).Key != reaction.Key) {
		return nil, fmt.Errorf("reaction/stage mismatch %+v", reaction)
	}
	x := *r
	x.Auto = &AutoStory{Reaction: reaction, Hard: RematchScale{HPPct: band.HardHpPct, DamagePct: band.HardDamagePct}}
	if hard {
		return &x, nil
	}
	out, err := x.ForStory(stage)
	if err != nil {
		return nil, err
	}
	s := out.Story
	for _, v := range []*int{&s.Normal, &s.LordNormal, &s.Power, &s.LordPower} {
		*v = (*v*band.NormalDamagePct + 50) / 100
	}
	for _, v := range []*int{&s.HP, &s.LordHP, &s.GuardHP, &s.MeleeHP} {
		*v = (*v*band.NormalHpPct + 50) / 100
	}
	return out, nil
}

func (a *AutoStory) emit(round, target, value int) {
	if value != 0 {
		a.Events = append(a.Events, ReactionEvent{round, target, value})
	}
}
func (s storyTurn) autoRage(u *Unit, n int) {
	before := u.Rage
	s.rage(u, n)
	s.r.Auto.emit(s.b.Round, u.ID, u.Rage-before)
}

// The base overlay stores every contact of a cast consecutively with its own
// hits, primary first. Only the primary can advance an auto-story reaction.
func primaryHistory(events []Attack, visit func(*Attack)) {
	for i := range events {
		e := &events[i]
		if e.Hero < 0 || i > 0 && events[i-1].At == e.At {
			continue
		}
		visit(e)
	}
}
func primaryHit(e *Attack, id int) bool {
	return e.Target == id && slices.ContainsFunc(e.Hits, injured)
}
func (s storyTurn) autoOpen() {
	a := s.r.Auto
	b := s.b
	if a.Key == "" || b.Round == 1 {
		return
	}
	prev := s.previous().Events
	switch a.Key {
	case "spring", "chime":
		casts := 0
		primaryHistory(prev, func(e *Attack) {
			if e.Kind == "ultimate" {
				casts++
			}
		})
		if a.Key == "spring" && casts == 0 {
			u := highest(s.living(0), func(u *Unit) int { return -u.Rage })
			if u != nil {
				s.autoRage(u, a.Rage)
			}
		} else if a.Key == "chime" && casts >= a.Count {
			u := highest(s.living(1), func(u *Unit) int { return -u.HP })
			if u != nil {
				u.Shield += a.Shield
				a.emit(b.Round, u.ID, a.Shield)
			}
		}
	case "swallow":
		if s.lord.HP > 0 && b.Round%a.Period == 0 {
			u := highest(s.living(0), func(u *Unit) int { return u.Rage })
			if u != nil {
				amount := min(a.Rage, u.Rage, b.RageMax-s.lord.Rage)
				s.autoRage(u, -amount)
				s.autoRage(s.lord, amount)
			}
		}
	case "insight":
		for _, u := range s.living(1) {
			count := 0
			primaryHistory(prev, func(e *Attack) {
				if primaryHit(e, u.ID) {
					count++
				}
			})
			if count >= a.Count {
				u.Shield += a.Shield
				a.emit(b.Round, u.ID, a.Shield)
			}
		}
	}
}

func (s storyTurn) autoAfter(e Attack, current []Attack) {
	a := s.r.Auto
	if e.Hero < 0 || s.lord.HP <= 0 {
		return
	}
	switch a.Key {
	case "wrath":
		sameLane := func(x *Attack) bool { return primaryHit(x, s.lord.ID) && s.b.unit(x.Hero).SameLane(*s.lord) }
		if !sameLane(&e) {
			return
		}
		count := 1
		primaryHistory(current, func(x *Attack) {
			if sameLane(x) {
				count++
			}
		})
		if count == a.Count {
			s.autoRage(s.lord, a.Rage)
		}
	case "repeat":
		repeated := func(x *Attack) bool {
			prior := actionOf(s.previous().Events, x.Hero)
			return prior != nil && primaryHit(prior, x.Target) && primaryHit(x, x.Target)
		}
		if !repeated(&e) {
			return
		}
		paid := false
		primaryHistory(current, func(x *Attack) { paid = paid || repeated(x) })
		if !paid {
			s.autoRage(s.lord, a.Rage)
		}
	case "muster":
		if e.Kind != "ultimate" {
			return
		}
		paid := false
		primaryHistory(current, func(x *Attack) { paid = paid || x.Kind == "ultimate" })
		if !paid {
			for _, u := range s.living(1) {
				s.autoRage(u, a.Rage)
			}
		}
	}
}
func (s storyTurn) autoEclipse(actor *Unit, ultimate bool) int {
	a := s.r.Auto
	if a.Key == "eclipse" && actor.ID > 0 && ultimate && s.b.Round%a.Period == 0 && actor.Cell/width+1 == a.Lane {
		// Per target, without touching echo/follow-up values a second time.
		a.emit(s.b.Round, actor.ID, -a.Pct)
		return 100 - a.Pct
	}
	return 100
}
func (r *Rules) autoNormal(actor *Unit, round int) int {
	base := min(r.RageMax, actor.Rage+r.RageAttack)
	if a := r.Auto; a != nil && a.Key == "drought" && actor.ID > 0 && round >= a.Period {
		reduced := min(r.RageMax, actor.Rage+max(0, r.RageAttack-a.Rage))
		a.emit(round, actor.ID, reduced-base)
		return reduced
	}
	return base
}
func (s storyTurn) autoSummons(fallback *Unit) *Unit {
	if s.r.Auto.Key == "summons" {
		last := 0
		primaryHistory(s.previous().Events, func(e *Attack) { last = e.Hero })
		if u := s.b.unit(last); u != nil && u.HP > 0 {
			if u != fallback {
				s.r.Auto.emit(s.b.Round, u.ID, fallback.ID)
			}
			return u
		}
	}
	return fallback
}
