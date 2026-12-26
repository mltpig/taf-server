package pvp

import "fmt"

// StoryStage describes the public map. The first of five zero-based species
// indexes is the lord. Never expose the private tuning or the AI's next order.
type StoryStage struct {
	Name     string        `json:"name"`
	Mechanic string        `json:"mechanic"`
	Hint     string        `json:"hint"`
	Tip      string        `json:"tip"`
	Foes     [teamSize]int `json:"foes"`
	Cells    [teamSize]int `json:"cells"`
	Spirit   int           `json:"spirit"`
}

type storyBeast struct {
	ID, Speed, Beats, PassiveHero   int
	Name, Ultimate, FX, PassiveName string
	Ranged                          bool
}

type storyTuning struct {
	Key, Opening, Forecast                              string
	Period, Pct, AltPct, HPPct, Rage, Ward, Mana        int
	HP, LordHP, MeleeHP, GuardHP, InitialRage, LordRage int
	Normal, LordNormal, Power, LordPower                int
	DrainPhase, FinishHP, WardDivisor                   int
}

// Value fields make it safe to pin one independent stage per saved match.
// Version describes the snapshot schema. V1 is the pre-Luban compatibility set.
type storySnapshot struct {
	Version, ID int
	StoryStage
	storyTuning
	Beasts [teamSize]storyBeast
}

type storyRow struct {
	storySnapshot
	// Decode as slices first. encoding/json silently truncates fixed arrays.
	Foes      []int `json:"foes"`
	Cells     []int `json:"cells"`
	LordSpeed int
}

const storyCount = 30

var (
	storyStages, storyErr   = readStory(load, "", 2)
	legacyStages, legacyErr = readStory(load, "v1", 1)
)

func readStory(read func(string, any) error, suffix string, version int) ([]storySnapshot, error) {
	var beasts []storyBeast
	var rows []storyRow
	if err := read("tbstorybeast"+suffix, &beasts); err != nil {
		return nil, err
	}
	if err := read("tbstorystage"+suffix, &rows); err != nil {
		return nil, err
	}
	if len(rows) != storyCount || len(beasts) != storyCount {
		return nil, fmt.Errorf("story%s: expected %d stages and beasts, got %d and %d", suffix, storyCount, len(rows), len(beasts))
	}
	indexed := make([]storyBeast, storyCount)
	for _, b := range beasts {
		if b.ID < 0 || b.ID >= storyCount || indexed[b.ID].Name != "" || b.Name == "" {
			return nil, fmt.Errorf("story%s: invalid or duplicate beast %d", suffix, b.ID)
		}
		indexed[b.ID] = b
	}
	levels := make([]storySnapshot, storyCount)
	for _, row := range rows {
		s := row.storySnapshot
		if s.ID < 0 || s.ID >= storyCount || levels[s.ID].Version != 0 || len(row.Foes) != teamSize || len(row.Cells) != teamSize {
			return nil, fmt.Errorf("story%s: invalid id, duplicate stage or invalid team size at id %d", suffix, s.ID)
		}
		s.Version = version
		for i, id := range row.Foes {
			if id < 0 || id >= len(indexed) {
				return nil, fmt.Errorf("story%s: stage %d unknown beast %d", suffix, s.ID, id)
			}
			s.Foes[i], s.Cells[i], s.Beasts[i] = id, row.Cells[i], indexed[id]
		}
		if row.LordSpeed != 0 {
			s.Beasts[0].Speed = row.LordSpeed
		}
		if err := s.formatHints(); err != nil {
			return nil, fmt.Errorf("story%s: stage %d: %w", suffix, s.ID, err)
		}
		levels[s.ID] = s
	}
	return levels, nil
}

func StoryStages() []StoryStage {
	levels := make([]StoryStage, len(storyStages))
	for i := range storyStages {
		levels[i] = storyStages[i].StoryStage
	}
	return levels
}

func StoryBeasts() []string {
	names := make([]string, len(storyStages))
	for i := range storyStages {
		names[i] = storyStages[i].Beasts[0].Name
	}
	return names
}

func (r *Rules) story(stage int) *storySnapshot {
	if stage < 0 || stage >= len(storyStages) {
		return nil
	}
	if r.Story != nil {
		if r.Story.ID != stage || (r.Story.Version != 1 && r.Story.Version != 2) {
			return nil
		}
		return r.Story
	}
	return &storyStages[stage]
}

// ForStory returns a private rules copy to persist alongside the battle.
// A replay of an already pinned match must never rebind to the current table.
func (r *Rules) ForStory(stage int) (*Rules, error) {
	s := r.story(stage)
	if s == nil {
		return nil, fmt.Errorf("story: invalid stage or snapshot %d", stage)
	}
	if err := s.validate(r); err != nil {
		return nil, fmt.Errorf("story: stage %d: %w", stage, err)
	}
	frozen, level := *r, *s
	frozen.Story = &level
	return &frozen, nil
}

// RestoreStory is for persisted matches only. A missing Story in the original
// private snapshot predates table-driven stages and uses the frozen V1 rows.
func (r *Rules) RestoreStory(stage int) (*Rules, error) {
	if r.Story == nil {
		if stage < 0 || stage >= len(legacyStages) {
			return nil, fmt.Errorf("story: unknown legacy stage %d", stage)
		}
		old := *r
		old.Story = &legacyStages[stage]
		return old.ForStory(stage)
	}
	return r.ForStory(stage)
}
