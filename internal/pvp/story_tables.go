package pvp

import "fmt"

// StoryStage describes the public map. The first of five zero-based species
// indexes is the lord. Never expose the private tuning or the AI's next order.
type StoryStage struct {
	BeastSkills [teamSize]BeastSkillInfo `json:"beastSkills,omitzero"`
	Name        string                   `json:"name"`
	Mechanic    string                   `json:"mechanic"`
	Hint        string                   `json:"hint"`
	Tip         string                   `json:"tip"`
	Foes        [teamSize]int            `json:"foes"`
	Cells       [teamSize]int            `json:"cells"`
	Spirit      int                      `json:"spirit"`
}

type storyBeast struct {
	Skill                           beastSkill `json:",omitzero"`
	ID, Speed, Beats, PassiveHero   int
	Name, Ultimate, FX, PassiveName string
	Ranged                          bool
}

type storyMechanic struct {
	Key, Forecast                                string
	Period, Pct, AltPct, HPPct, Rage, Ward, Mana int
	Quorum                                       int `json:",omitempty"`
}

type storyTuning struct {
	storyMechanic
	Opening                                             string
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

// Fixed command puzzles and lessons depend on exact damage and rage timings.
// Only stages with a different trigger need a complete mechanic override.
type storyOrderStrength struct {
	storyMechanic
	Mechanic, Hint, Tip                          string
	ID, HP, Normal, Power, InitialRage, LordRage int
}

type storySource string

const (
	storyCount                   = 50
	legacyStoryCount             = 30 // The V1 migration table is frozen.
	liveStory        storySource = "live"
	orderStory       storySource = "orders"
	legacyStory      storySource = "v1"
)

var (
	storyStages, storyErr   = readStory(load, liveStory)
	orderStages, orderErr   = readStory(load, orderStory)
	legacyStages, legacyErr = readStory(load, legacyStory)
)

func readStory(read func(string, any) error, source storySource) ([]storySnapshot, error) {
	count, version, suffix := storyCount, 2, ""
	if source == legacyStory {
		count, version, suffix = legacyStoryCount, 1, "v1"
	}
	var beasts []storyBeast
	var rows []storyRow
	if err := read("tbstorybeast"+suffix, &beasts); err != nil {
		return nil, err
	}
	if err := read("tbstorystage"+suffix, &rows); err != nil {
		return nil, err
	}
	if len(rows) != count || len(beasts) != count {
		return nil, fmt.Errorf("story%s: expected %d stages and beasts, got %d and %d", suffix, count, len(rows), len(beasts))
	}
	if source == orderStory {
		var strengths []storyOrderStrength
		if err := read("tbstoryorders", &strengths); err != nil {
			return nil, err
		}
		if len(strengths) != count {
			return nil, fmt.Errorf("story orders: expected %d stages, got %d", count, len(strengths))
		}
		byID := make(map[int]storyOrderStrength, count)
		for _, v := range strengths {
			byID[v.ID] = v
		}
		for i := range rows {
			s := &rows[i]
			v, ok := byID[s.ID]
			if !ok {
				return nil, fmt.Errorf("story orders: missing stage %d", s.ID)
			}
			s.HP, s.Normal, s.Power = v.HP, v.Normal, v.Power
			s.InitialRage, s.LordRage = v.InitialRage, v.LordRage
			if v.Key != "" {
				s.storyMechanic = v.storyMechanic
				s.Mechanic, s.Hint, s.Tip = v.Mechanic, v.Hint, v.Tip
			}
		}
	}
	indexed := make([]storyBeast, count)
	for _, b := range beasts {
		if b.ID < 0 || b.ID >= count || indexed[b.ID].Name != "" || b.Name == "" {
			return nil, fmt.Errorf("story%s: invalid or duplicate beast %d", suffix, b.ID)
		}
		indexed[b.ID] = b
	}
	if source == liveStory {
		if err := readBeastSkills(read, indexed); err != nil {
			return nil, err
		}
	}
	levels := make([]storySnapshot, count)
	for _, row := range rows {
		s := row.storySnapshot
		if s.ID < 0 || s.ID >= count || levels[s.ID].Version != 0 || len(row.Foes) != teamSize || len(row.Cells) != teamSize {
			return nil, fmt.Errorf("story%s: invalid id, duplicate stage or invalid team size at id %d", suffix, s.ID)
		}
		s.Version = version
		for i, id := range row.Foes {
			if id < 0 || id >= len(indexed) {
				return nil, fmt.Errorf("story%s: stage %d unknown beast %d", suffix, s.ID, id)
			}
			s.Foes[i], s.Cells[i], s.Beasts[i] = id, row.Cells[i], indexed[id]
			s.BeastSkills[i] = s.Beasts[i].info()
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

func (r *Rules) stages() []storySnapshot {
	if !r.Automatic() {
		return orderStages
	}
	return storyStages
}

func StoryStages() []StoryStage { return publicStages(storyStages) }

// Stage hints interpolate the lord's starting rage for the selected mode.
func (r *Rules) StoryStages() []StoryStage { return publicStages(r.stages()) }

func publicStages(stages []storySnapshot) []StoryStage {
	levels := make([]StoryStage, len(stages))
	for i := range stages {
		levels[i] = stages[i].StoryStage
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
		if r.Story.ID != stage || r.Story.Version == 1 && stage >= legacyStoryCount || (r.Story.Version != 1 && r.Story.Version != 2) {
			return nil
		}
		return r.Story
	}
	return &r.stages()[stage]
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
