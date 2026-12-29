package pvp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The generator supplies temporary Luban output. This also works when no
// story JSON has been installed yet, as long as the shared roster is present.
func TestStorySourceTables(t *testing.T) {
	dir := os.Getenv("STORY_TABLES_DIR")
	if dir == "" {
		dir = "luban"
	}
	r, err := loadDuelRules()
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string, v any) error {
		f, err := os.Open(filepath.Join(dir, name+".json"))
		if err != nil {
			return err
		}
		defer f.Close()
		d := json.NewDecoder(f)
		d.DisallowUnknownFields()
		return d.Decode(v)
	}
	for _, table := range []string{"tbrematch", "tborderrematch"} {
		if _, err := readRematch(read, table); err != nil {
			t.Fatal(err)
		}
	}
	for _, source := range []storySource{liveStory, orderStory, legacyStory} {
		stages, err := readStory(read, source)
		if err != nil {
			t.Fatal(err)
		}
		for i := range stages {
			if err := stages[i].validate(r); err != nil {
				t.Fatalf("story %s stage %d: %v", source, i, err)
			}
		}
	}
}

func TestStoryRejectsBrokenTables(t *testing.T) {
	r := rules(t)
	for _, name := range []string{"tbstorybeast", "tbbeastskill", "tbstorystage"} {
		_, err := readStory(func(file string, v any) error {
			if file == name {
				return fmt.Errorf("%s: %w", file, os.ErrNotExist)
			}
			return load(file, v)
		}, liveStory)
		if !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), name) {
			t.Fatal("missing file ignored", name)
		}
	}
	for _, fail := range []string{"missing", "duplicate"} {
		_, err := readStory(func(file string, v any) error {
			if err := load(file, v); err != nil {
				return err
			}
			if rows, ok := v.(*[]storyOrderStrength); ok {
				if fail == "missing" {
					*rows = (*rows)[1:]
				} else {
					(*rows)[1].ID = (*rows)[0].ID
				}
			}
			return nil
		}, orderStory)
		if err == nil {
			t.Fatalf("accepted %s command strength", fail)
		}
	}
	for name, breakRow := range map[string]func(*storyRow){
		"negative id":  func(s *storyRow) { s.ID = -1 },
		"duplicate id": func(s *storyRow) { s.ID = 0 },
		"short team":   func(s *storyRow) { s.Foes = s.Foes[:4] },
		"long board":   func(s *storyRow) { s.Cells = append(s.Cells, 1) },
		"bad species":  func(s *storyRow) { s.Foes[0] = storyCount },
		"wrong hint":   func(s *storyRow) { s.Hint = "{bogus}" },
	} {
		_, err := readStory(func(file string, v any) error {
			if err := load(file, v); err != nil {
				return err
			}
			if rows, ok := v.(*[]storyRow); ok {
				breakRow(&(*rows)[1])
			}
			return nil
		}, liveStory)
		if err == nil {
			t.Fatalf("accepted %s", name)
		}
	}
	for name, breakRow := range map[string]func(*storySnapshot){
		"wrong skill hint":    func(s *storySnapshot) { s.BeastSkills[1].Hint = "?" },
		"bad target cap":      func(s *storySnapshot) { s.Beasts[0].Skill.Targets = 0 },
		"invalid skill value": func(s *storySnapshot) { s.Beasts[0].Skill.Value = -1 },
		"wrong lord":          func(s *storySnapshot) { s.Foes[0] = 0 },
		"duplicate foe":       func(s *storySnapshot) { s.Foes[1] = s.Foes[0]; s.Beasts[1] = s.Beasts[0] },
		"duplicate cell":      func(s *storySnapshot) { s.Cells[0] = s.Cells[1] },
		"bad cell":            func(s *storySnapshot) { s.Cells[0] = 9 },
		"missing spirit":      func(s *storySnapshot) { s.Spirit = 0 },
		"unknown spirit":      func(s *storySnapshot) { s.Spirit = 12345 },
		"unknown passive":     func(s *storySnapshot) { s.Beasts[0].PassiveHero = 0 },
		"bad rage":            func(s *storySnapshot) { s.LordRage = r.RageMax + 1 },
		"impossible quorum":   func(s *storySnapshot) { s.Quorum = teamSize + 1 },
		"missing quorum":      func(s *storySnapshot) { s.Quorum = 0 },
		"wrong phase":         func(s *storySnapshot) { s.Forecast = "wait|{remaining}|interrupted" },
		"bad speed":           func(s *storySnapshot) { s.Beasts[0].Speed = 0 },
		"unknown key":         func(s *storySnapshot) { s.Key = "thunder" },
		"zero period":         func(s *storySnapshot) { s.Period = 0 },
		"zero power":          func(s *storySnapshot) { s.Power = 0 },
		"extra parameter":     func(s *storySnapshot) { s.Mana = 1 },
		"unbounded reduction": func(s *storySnapshot) { s.Key = "stone"; s.Period = 0; s.Pct = 25; s.Rage = 0 },
		"hidden order":        func(s *storySnapshot) { s.Key = "wrath"; s.Period = 0; s.Forecast = "{enemy}" },
		"bad forecast cycle":  func(s *storySnapshot) { s.Key = "flood"; s.Period = 0; s.Pct = 20; s.Rage = 0; s.Forecast = "one|two" },
	} {
		row := storyStages[5]
		breakRow(&row)
		if err := row.validate(r); err == nil {
			t.Fatalf("accepted %s", name)
		}
	}
}

func TestStoryAutomaticOpening(t *testing.T) {
	base := rules(t)
	live, err := base.WithMediums()
	if err != nil {
		t.Fatal(err)
	}
	for stage, level := range live.StoryStages() {
		r, err := live.ForStory(stage)
		if err != nil {
			t.Fatal(err)
		}
		s := r.Story
		if s.InitialRage != 50 || s.LordRage != 50 || s.StoryStage != level {
			t.Fatalf("%s: expected 50 base rage for lord and companions", level.Name)
		}
		b, err := r.StartStory(stage, r.Default)
		if err != nil {
			t.Fatal(err)
		}
		// The first round opens immediately after deployment. Harmonic allies
		// and the siphoning lord still receive their configured round-one gains.
		for i, u := range b.Units[teamSize:] {
			want := 50
			switch {
			case s.Key == "chorus" && i != 0 && u.Cell/width == s.Cells[0]/width:
				want += s.Rage
			case s.Key == "siphon" && i == 0:
				highest := 0
				for _, id := range r.Default.Team {
					highest = max(highest, r.Heroes[id].Rage)
				}
				want += min(highest, s.Rage)
			}
			if u.Rage != want {
				t.Fatalf("%s %s: got %d opening rage, want %d", level.Name, u.Name, u.Rage, want)
			}
		}
	}
	if !strings.Contains(live.StoryStages()[9].Hint, "50怒") || !strings.Contains(base.StoryStages()[9].Hint, "40怒") {
		t.Fatal("lord rage hints do not match the active mode")
	}
}

func TestStoryFrozenRules(t *testing.T) {
	current := rules(t)
	// A pre-Luban JSON save has no Story member. Its round one and every
	// subsequent move, including AI, must still use the old red-foot stage.
	const id = 9
	var old Rules
	if err := json.Unmarshal(encode(t, current), &old); err != nil {
		t.Fatal(err)
	}
	v1, err := old.RestoreStory(id)
	if err != nil || v1.Story.Version != 1 {
		t.Fatal(err)
	}
	v2, err := current.ForStory(id)
	if err != nil || v2.Story.Version != 2 || current.Story != nil {
		t.Fatal("shared rules modified", err)
	}
	if bytes.Contains(encode(t, v2.Public()), []byte("DrainPhase")) || !bytes.Equal(encode(t, v2.Public()), encode(t, current.Public())) {
		t.Fatal("story leaked into roster")
	}
	before := storySample(t, v1, id, v1.Story.StoryStage, 1, nil)
	after := storySample(t, v2, id, v2.Story.StoryStage, 1, nil)
	if before.winner != 0 || after.winner != 1 {
		t.Fatal("old rules rebound to new campaign")
	}
	// Simulate a prior revision with different power, animation, AI and a
	// different mechanic. Rebuild the whole match from a JSON round trip.
	v2.Story.storyTuning = v1.Story.storyTuning
	v2.Story.Beasts = v1.Story.Beasts
	v2.Story.Beasts[0].FX = "river"
	v2.Story.Key = "valor"
	v2.Story.Opening = "hold"
	v2.Story.Power += 31
	var saved Rules
	if err = json.Unmarshal(encode(t, v2), &saved); err != nil {
		t.Fatal(err)
	}
	restored, err := saved.RestoreStory(id)
	if err != nil {
		t.Fatal(err)
	}
	var a, b, c bytes.Buffer
	for i, p := range []*Rules{v2, restored, current} {
		storySample(t, p, id, storyStages[id].StoryStage, 1, []*bytes.Buffer{&a, &b, &c}[i])
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) || bytes.Equal(a.Bytes(), c.Bytes()) {
		t.Fatal("snapshot replay diverged or rebound to live rules")
	}
	if _, err = saved.RestoreStory(id + 1); err == nil {
		t.Fatal("cross-stage snapshot accepted")
	}
	saved.Story.Version = 99
	if _, err = saved.RestoreStory(id); err == nil {
		t.Fatal("unknown version accepted")
	}
	if _, err = saved.StartStory(id, saved.Default); err == nil {
		t.Fatal("started with unknown version")
	}
}

func TestStoryRoundLimitAndPvP(t *testing.T) {
	r := rules(t)
	duel := func() []byte {
		b, err := r.Start([2]Formation{r.Default, r.Default}, 1)
		if err != nil {
			t.Fatal(err)
		}
		for b.Reason == "pending" {
			if err = r.Resolve(&b, [2]Order{}, [2]bool{}, [32]byte{}); err != nil {
				t.Fatal(err)
			}
		}
		if b.Winner != 1 || len(b.Rounds) != 9 {
			t.Fatal("duel changed")
		}
		return encode(t, b)
	}
	before := duel()
	p, err := r.ForStory(29)
	if err != nil {
		t.Fatal(err)
	}
	b, err := p.StartStory(29, p.Default)
	if err != nil {
		t.Fatal(err)
	}
	for i := range b.Units {
		b.Units[i].MaxHP, b.Units[i].HP = 100000, 100000
	}
	for range 20 {
		if err = p.ResolveStory(29, &b, [2]Order{{}, p.StoryOrder(29, &b)}, [2]bool{}); err != nil {
			t.Fatal(err)
		}
	}
	if b.Reason != "limit" || b.Round != 20 || len(b.Rounds) != 20 || p.ResolveStory(29, &b, [2]Order{}, [2]bool{}) == nil {
		t.Fatal("round cap lost")
	}
	if !bytes.Equal(before, duel()) {
		t.Fatal("modified PvP state")
	}
}

func TestStoryCounterplay(t *testing.T) {
	r := rules(t)
	for i := range storyStages {
		b, err := r.StartStory(i, r.Default)
		if err != nil {
			t.Fatal(err)
		}
		for b.Reason == "pending" {
			before := encode(t, b)
			hint := r.StoryForecast(i, &b)
			if strings.ContainsAny(hint, "{}|") || !bytes.Equal(before, encode(t, b)) {
				t.Fatalf("stage %d invalid forecast %s", i+1, hint)
			}
			if i == 9 && b.Round == 1 && (!strings.Contains(hint, "40") || !strings.Contains(hint, "60")) {
				t.Fatal(hint)
			}
			if i == 23 && !strings.Contains(hint, []string{"上路涨水", "中路涨水", "下路涨水"}[(b.Round-1)%3]) {
				t.Fatal(hint)
			}
			if err := r.ResolveStory(i, &b, [2]Order{{}, r.StoryOrder(i, &b)}, [2]bool{}); err != nil {
				t.Fatal(err)
			}
		}
		if r.StoryForecast(i, &b) != "" {
			t.Fatal("forecast after settlement")
		}
	}
	for _, o := range []Order{{}, {1, -10}} {
		b, err := r.StartStory(9, r.Default)
		if err != nil {
			t.Fatal(err)
		}
		if err = r.ResolveStory(9, &b, [2]Order{o, r.StoryOrder(9, &b)}, [2]bool{}); err != nil {
			t.Fatal(err)
		}
		first := b.Rounds[0].Events[0]
		if first.Hero != -10 || (first.Kind == "ultimate") != (o.Skill != 0) {
			t.Fatal("wrath timing lost")
		}
		damage := 0
		for _, hit := range first.Hits {
			damage += hit.Damage
		}
		t.Logf("round 1 order %v, Zhu Yan %s -> %d, damage %d", o, first.Kind, first.Target, damage)
	}
}
