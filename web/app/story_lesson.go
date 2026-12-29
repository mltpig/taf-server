package app

import (
	"fmt"
	"slices"

	"taf-server/internal/onboarding"
	"taf-server/internal/pvp"
)

var guidance, guidanceErr = onboarding.Load()

func validateGuidance(r *pvp.Rules) error {
	if guidanceErr != nil {
		return guidanceErr
	}
	for _, goal := range guidance.Goals {
		if goal.Stage >= len(pvp.StoryStages()) {
			return fmt.Errorf("unknown story goal stage %d", goal.Stage)
		}
	}
	// The scripted lessons use orders, including the original thunder drum.
	lessons := *r
	lessons.Lab = nil
	for _, l := range guidance.Lessons {
		level, err := lessons.ForStory(l.Stage)
		if err != nil {
			return err
		}
		if l.Period > 0 && l.Period != level.Story.Period ||
			l.Level == "clock" && level.Story.Key != "drum" ||
			l.Level == "cells" && level.Story.Key != "fire" {
			return fmt.Errorf("lesson %q does not match the stage mechanism", l.ID)
		}
		if _, ok := r.Heroes[l.Subject]; l.Subject != 0 && !ok {
			return fmt.Errorf("unknown lesson subject %d", l.Subject)
		}
	}
	return nil
}

// Track and Detour are frozen at start. Only Step and Note are public.
// On reconnect the server never runs trigger selection a second time.
type storyGuide struct {
	Track  []onboarding.Lesson
	Detour *onboarding.Goal
	Step   *lessonStep
	Note   *lessonNote
}

type lessonStep struct {
	ID        string     `json:"id"`
	Round     int        `json:"round"`
	Copy      string     `json:"copy"`
	Level     string     `json:"level"`
	Paused    bool       `json:"paused"`
	Remaining int        `json:"remainingMs,omitempty"`
	Target    int        `json:"target,omitempty"`
	Other     int        `json:"other,omitempty"`
	Skill     int        `json:"skill,omitempty"`
	Cost      int        `json:"cost,omitempty"`
	Count     int        `json:"count,omitempty"`
	Cells     []int      `json:"cells,omitempty"`
	Preview   *pvp.Order `json:"preview,omitempty"`
}

type lessonNote struct {
	Event  string `json:"event"`
	Round  int    `json:"round"`
	Target int    `json:"target,omitempty"`
	From   int    `json:"from,omitempty"`
	Index  int    `json:"index"`
	Count  int    `json:"count,omitempty"`
}

func (s *storyBook) showGuidance(out object) {
	event, stage := "selected", s.Stage
	if stage < len(s.Best) {
		event = "cleared"
	}
	if m := s.Match; m != nil {
		event, stage = "playing", m.Stage
		if m.Battle.Reason != "pending" {
			event = "settled"
		}
		if g := m.Guide; g != nil && !s.Skipped {
			room := out["room"].(object)
			if g.Step != nil {
				room["lesson"] = g.Step
			}
			if g.Note != nil {
				room["lessonNote"] = g.Note
			}
			if event == "settled" && m.Battle.Winner == 0 && g.Detour != nil {
				out["detour"] = g.Detour
			}
			if event == "settled" && m.Battle.Winner == 0 && s.Stage == len(s.Best) {
				for _, next := range guidance.Track(s.Stage) {
					if next.Level == "cells" && !s.Seen[next.ID] {
						out["arrangeNext"] = true
					}
				}
			}
		}
	} else if !s.Skipped && event == "selected" {
		for _, step := range guidance.Track(stage) {
			if step.Level == "cells" {
				out["danger"] = step.Cells
			}
			out["canSkip"] = true
		}
	}
	out["skipped"] = s.Skipped
	out["goal"] = guidance.Goal(stage, event, s.Skipped)
}

func (s *storyBook) startGuide() {
	m := s.Match
	if s.Skipped || m.Stage != len(s.Best) {
		return
	}
	steps := guidance.Track(m.Stage)
	detour := guidance.Goal(m.Stage, "firstWin", false)
	if len(steps) == 0 && detour == nil {
		return
	}
	m.Guide = &storyGuide{Track: steps, Detour: detour}
	s.beginLesson()
}

func (m *storyMatch) paused() bool {
	return m.Guide != nil && m.Guide.Step != nil && m.Guide.Step.Paused
}

func (s *storyBook) validClock() bool {
	m := s.Match
	if m == nil {
		return true
	}
	if !m.paused() {
		return m.Battle.Reason != "pending" || m.Deadline > 0
	}
	step := m.Guide.Step
	return !s.Skipped && m.Stage < 2 && m.Battle.Reason == "pending" && m.Deadline == 0 && step.Remaining > 0 && step.Round == m.Battle.Round
}

func (s *storyBook) dismissLesson(id string, skip bool, now int64) error {
	m := s.Match
	if m == nil {
		if !skip || id != "" || s.Skipped {
			return storyStale
		}
	} else {
		if m.ID != id || m.Battle.Reason != "pending" || m.Guide == nil || !skip && !m.paused() {
			return storyStale
		}
		if m.paused() {
			step := m.Guide.Step
			m.Deadline = now + int64(step.Remaining)
			step.Paused, step.Remaining = false, 0
		}
		if skip {
			m.Guide = nil
		}
	}
	if skip {
		s.Skipped = true
	}
	return nil
}

func (s *storyBook) beginLesson() {
	m := s.Match
	if m.Guide == nil {
		return
	}
	for _, l := range m.Guide.Track {
		if m.Battle.Round < l.Round || s.Seen[l.ID] ||
			l.Trigger != "interval" && l.Trigger != "chargeable" && l.Trigger != "full" && m.Battle.Round != l.Round {
			continue
		}
		step := m.prompt(l)
		if step == nil {
			continue
		}
		if l.Pause {
			// Playback happens before the prompt. Resume with the decision
			// budget only, never an additional replay or new first turn.
			step.Paused, step.Remaining = true, m.Rules.DecisionMs
			if step.Round == 1 {
				step.Remaining = m.Rules.FirstMs
			}
			m.Deadline = 0
		}
		if l.Trigger != "interval" {
			if s.Seen == nil {
				s.Seen = map[string]bool{}
			}
			s.Seen[l.ID] = true
		}
		m.Guide.Step = step
		return
	}
}

func (m *storyMatch) prompt(l onboarding.Lesson) *lessonStep {
	b := &m.Battle
	step := &lessonStep{ID: l.ID, Round: b.Round, Copy: l.Copy, Level: l.Level}
	var skill pvp.Skill
	for _, a := range b.Skills {
		if a.Mode == l.Mode {
			skill = a
			step.Cost = a.Cost
		}
	}
	var guard, screen, lord, charge *pvp.Unit
	for i := range b.Units {
		u := &b.Units[i]
		if u.HP == 0 {
			continue
		}
		switch {
		case u.ID > 0:
			if u.Guard {
				guard = u
			}
			if l.Trigger == "chargeable" && u.Rage < b.RageMax && u.Rage+skill.Value >= b.RageMax &&
				(charge == nil || u.ID == l.Subject || charge.ID != l.Subject && u.Speed > charge.Speed) {
				charge = u
			}
		case u.ID == b.Units[len(b.Units)/2].ID:
			lord = u
		case u.Guard:
			screen = u
		}
	}
	switch l.Trigger {
	case "opening":
		if guard != nil {
			step.Target = guard.ID
		}
	case "guard":
		if guard == nil || m.Rules.GuardHits == 0 {
			return nil
		}
		step.Target = guard.ID
		for _, a := range b.Skills {
			if l.Reveal != "" && a.Mode == l.Reveal && a.ID == m.Enemy.Skill && m.Rules.ValidOrder(b, 1, m.Enemy) {
				locked := m.Enemy
				step.Preview = &locked
			}
		}
		// Never promise an interception or hint at another hidden order
		// when this composition did not produce the configured preview.
		if step.Preview == nil {
			return nil
		}
	case "positions":
		step.Cells, step.Count = l.Cells, l.Period-b.Round%l.Period
	case "screen":
		if screen == nil || lord == nil || lord.Shield > 0 {
			return nil
		}
		step.Target, step.Other = lord.ID, screen.ID
	case "chargeable":
		if charge == nil || lord == nil || skill.Cost > b.Mana[0] {
			return nil
		}
		step.Target, step.Other = charge.ID, lord.ID
	case "reserve", "full":
		if lord == nil || l.Trigger == "full" && lord.Rage < b.RageMax {
			return nil
		}
		step.Target = lord.ID
	case "interval":
		step.Count = (l.Period - b.Round%l.Period) % l.Period
	default:
		return nil
	}
	if skill.ID != 0 && m.Rules.ValidOrder(b, 0, pvp.Order{Skill: skill.ID, Target: step.Target}) {
		step.Skill = skill.ID
	}
	return step
}

// Note references only a revealed turn. Clients read totals, HP, and landed
// destinations from its actual hits rather than from tutorial examples.
func (m *storyMatch) recordLesson(r pvp.Round) {
	g := m.Guide
	if g == nil {
		return
	}
	step := g.Step
	g.Step, g.Note = nil, nil
	if step == nil || r.Auto[0] {
		return
	}
	var event string
	for _, l := range g.Track {
		if l.ID == step.ID {
			event = l.Feedback
			break
		}
	}
	n := &lessonNote{Event: event, Round: r.Round, Target: step.Target}
	switch event {
	case "intercept":
		for i, e := range r.Events {
			if e.Guard && e.Target > 0 {
				n.Target, n.Index = e.Target, i
				n.From = m.Rules.StoryGuardOrigin(m.Stage, m.Battle.Rounds[:r.Round-1], r, i)
				g.Note = n
				return
			}
		}
		return
	case "exposure":
		for _, u := range r.Start {
			if u.ID > 0 && slices.Contains(step.Cells, u.Cell) {
				n.Count++
			}
		}
	case "landings", "absorb", "ultimate", "rage":
		if step.Skill == 0 || r.Orders[0].Skill != step.Skill {
			return
		}
		n.Target = r.Orders[0].Target
		if event == "landings" {
			for _, a := range m.Battle.Skills {
				if a.ID == step.Skill {
					n.Count = a.Value
				}
			}
		}
	default:
		return
	}
	g.Note = n
}
