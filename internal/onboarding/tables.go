// Package onboarding selects story-only guidance. Active matches keep a
// private copy of their rows, including the condition for revealing an order.
package onboarding

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"slices"
)

//go:embed luban/*.json
var files embed.FS

type Lesson struct {
	ID, Trigger, Mode, Level, Reveal, Copy, Feedback string
	Stage, Round, Subject, Period                    int
	Pause                                            bool
	Cells                                            []int
}

type Goal struct {
	ID       string `json:"id"`
	Stage    int    `json:"stage"`
	Trigger  string `json:"trigger"`
	Skip     string `json:"skip"`
	Complete string `json:"complete"`
	Entry    string `json:"entry"`
	Copy     string `json:"copy"`
	Priority int    `json:"priority"`
}

type Tables struct {
	Tasks   []WeekTask
	Week    []WeekRule
	Lessons []Lesson
	Goals   []Goal
}

func Load() (*Tables, error) {
	var t Tables
	for name, dst := range map[string]any{"tblesson": &t.Lessons, "tbgoal": &t.Goals, "tbweeklytask": &t.Tasks, "tbweeklyrule": &t.Week} {
		raw, err := files.ReadFile("luban/" + name + ".json")
		if err != nil {
			return nil, err
		}
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		if err = d.Decode(dst); err != nil {
			return nil, err
		}
	}
	if err := t.validateWeek(); err != nil {
		return nil, err
	}
	return &t, t.validate()
}

func (t *Tables) validate() error {
	// Only this teaching branch may show a sealed, already committed order.
	levels := map[string]string{"opening": "demo", "guard": "choice", "positions": "cells", "screen": "hint", "chargeable": "hint", "reserve": "warning", "full": "warning", "interval": "clock"}
	modes := map[string]string{"opening": "pass", "guard": "ward", "screen": "focus", "chargeable": "charge", "reserve": "drain", "full": "drain"}
	ids := map[string]bool{}
	for _, l := range t.Lessons {
		if l.ID == "" || ids[l.ID] || l.Stage < 0 || l.Stage > 5 || l.Round < 1 || l.Round > 20 || l.Copy == "" ||
			l.Level == "" || l.Level != levels[l.Trigger] || l.Mode != modes[l.Trigger] ||
			l.Pause && l.Stage > 1 || l.Reveal != "" && (l.Stage != 0 || l.Round != 2 || l.Trigger != "guard" || l.Reveal != "charge") ||
			l.Stage == 5 && l.Level != "clock" || l.Trigger == "positions" && len(l.Cells) == 0 ||
			(l.Level == "clock" || l.Level == "cells") && l.Period <= 0 ||
			!slices.Contains([]string{"", "intercept", "absorb", "landings", "ultimate", "rage", "exposure"}, l.Feedback) {
			return fmt.Errorf("invalid story lesson %q", l.ID)
		}
		for i, cell := range l.Cells {
			if cell < 0 || cell >= 9 || slices.Contains(l.Cells[:i], cell) {
				return fmt.Errorf("bad cell in %q", l.ID)
			}
		}
		ids[l.ID] = true
	}
	ids = map[string]bool{}
	for _, g := range t.Goals {
		completion := map[string]string{"playing": "settled", "settled": "leave", "selected": "win", "cleared": "win", "firstWin": "leave"}
		entry := map[string]string{"playing": "resume", "settled": "resume", "selected": "start", "cleared": "start"}
		if g.ID == "" || ids[g.ID] || g.Stage < -1 || g.Copy == "" || g.Priority <= 0 ||
			g.Skip != "never" && g.Skip != "skipped" || g.Complete == "" || g.Complete != completion[g.Trigger] ||
			g.Trigger == "firstWin" && (g.Stage < 0 || g.Entry != "jade" && g.Entry != "arena") ||
			g.Trigger != "firstWin" && g.Entry != entry[g.Trigger] {
			return fmt.Errorf("invalid story goal %q", g.ID)
		}
		ids[g.ID] = true
	}
	if len(t.Lessons) == 0 || len(t.Goals) == 0 {
		return fmt.Errorf("missing story guidance")
	}
	return nil
}

func (t *Tables) Goal(stage int, event string, skipped bool) *Goal {
	var chosen *Goal
	for i, g := range t.Goals {
		if (g.Stage < 0 || g.Stage == stage) && g.Trigger == event && !(skipped && g.Skip == "skipped") &&
			(chosen == nil || chosen.Priority < g.Priority) {
			chosen = &t.Goals[i]
		}
	}
	return chosen
}

func (t *Tables) Track(stage int) (steps []Lesson) {
	for _, l := range t.Lessons {
		if l.Stage == stage {
			steps = append(steps, l)
		}
	}
	return
}
