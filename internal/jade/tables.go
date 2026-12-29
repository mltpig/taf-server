// Package jade implements the authoritative turn-based abyss and jade inventory.
package jade

import (
	"embed"
	"encoding/json"
	"fmt"
	"slices"

	"taf-server/internal/pvp"
	"taf-server/internal/roster"
)

//go:embed config/*.json
var files embed.FS

type Technique struct {
	Pieces         int     `json:"pieces,omitempty"`
	CooldownRounds int     `json:"cooldownRounds,omitempty"`
	Mode           string  `json:"mode"`
	FX             string  `json:"fx"`
	Cooldown       float64 `json:"cooldown"`
	Targets        int     `json:"targets"`
	Radius         float64 `json:"radius"`
	Damage         float64 `json:"damage"`
	Freeze         float64 `json:"freeze"`
	Beats          int     `json:"beats"`
	Interval       float64 `json:"interval"`
	Hint           string  `json:"hint,omitempty"`
}

type JadeConfig struct {
	Slots  []string
	Stats  []struct{ ID string }
	Grades []struct{ Main, Sub, Dust, Price int }
	Sets   []struct {
		Name    string
		Bonus   float64
		Effects []Technique
	}
	Thresholds, Cost                                          []int
	BoostEvery, Boost, Starter, Profiles, BaseKit, StarterSet int
}

type AbyssConfig struct {
	Seconds int
	Seats   [][]int
	Regions []struct {
		Chapter int
		Sets    []int
	}
	Tiers []struct {
		HP, Drops, Dust int
		Weights         []int
	}
}

type skill struct {
	Name, Ultimate, FX, Combo, Role string
	HP, Rage, Speed, Beats          int
	Normal, Damage                  float64
}

type enemy struct {
	Name, Skin, Ultimate, FX, Role string
	Rage, Speed, Beats, Cell       int
	HPScale, Normal, Damage        float64
}

type battleConfig struct {
	// Four-hero sessions re-simulate the whole command log. A frozen
	// snapshot without this flag must reproduce its original capped rage.
	CarryRage                                                   bool `json:",omitempty"`
	Channel                                                     channelRule
	Spells                                                      []spell
	Intents                                                     []intentRule
	Conditions                                                  []condition
	Presets                                                     []preset
	DefenseBase, BreakCap, WeakenCap, GuardSeat, FinishPct      int
	EnemyPower                                                  float64
	Numbers, ClosedPct                                          []int
	JadeTriggers                                                []bool `json:",omitempty"`
	Disciplines                                                 map[int]discipline
	Spirits                                                     []spirit
	Wards                                                       []ward
	RageMax, RageAttack, RageHit                                int
	RoundLimit                                                  int
	DefaultCells, Columns, Lanes                                []int
	NormalMs, UltimateMs, NormalHitMs, UltimateHitMs, RecoverMs int
	AttackScale                                                 float64
	EnemyScale                                                  []float64
	Skills                                                      map[int]skill
	Lords                                                       []enemy
}

type combo struct {
	Count            int
	Interval, Damage float64
}

type Tables struct {
	FirstReward         FirstReward `json:"-"`
	Five                *pvp.Rules  `json:"-"`
	Hunts               []HuntRule  `json:"-"`
	JadeJSON, AbyssJSON json.RawMessage
	Jade                JadeConfig
	Abyss               AbyssConfig
	Roster              map[int]struct {
		Ultimate []json.RawMessage
	}
	Progression struct {
		Starters                          []int
		Pairs                             [][2]int // The third column is a display name.
		AttackBase, AttackFloor, Ultimate float64
	}
	Chapters []struct {
		ID   int
		Cast []int
	}
	Effects   struct{ Combos map[string]json.RawMessage }
	Battle    battleConfig
	bosses    map[int]int
	combos    map[string]combo
	comboRank int
}

func Load() (*Tables, error) {
	t := new(Tables)
	for name, dst := range map[string]any{
		"modu_jade": &t.Jade, "modu_abyss": &t.Abyss, "modu_roster": &t.Roster,
		"modu_progression": &t.Progression, "modu_chapters": &t.Chapters,
		"modu_effects": &t.Effects,
	} {
		data, err := files.ReadFile("config/" + name + ".json")
		if err != nil {
			return nil, err
		}
		if err = json.Unmarshal(data, dst); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		switch name {
		case "modu_jade":
			t.JadeJSON = data
		case "modu_abyss":
			t.AbyssJSON = data
		}
	}
	if err := loadLuban(t); err != nil {
		return nil, fmt.Errorf("load abyss battle tables: %w", err)
	}
	t.Battle.CarryRage = true
	if err := t.validate(); err != nil {
		return nil, err
	}
	if err := t.loadFive(); err != nil {
		return nil, err
	}
	return t, nil
}

// Restore rebuilds derived lookup tables from a frozen server snapshot.
func (t *Tables) Restore() error { return t.validate() }

// LoadGame extends the shared five-seat engine after validating the older
// four-seat tables. The latter still own their archived roster and equipment.
func LoadGame() (*Tables, error) {
	t, err := Load()
	if err != nil {
		return nil, err
	}
	t.Five, err = t.Five.WithMediums()
	if err != nil {
		return nil, err
	}
	// All live modes use the permanent starter party in formation cell
	// order. Keep the original lineup for fixed drills and legacy replays.
	t.Five.Default.Team = roster.Config().Starters
	if !t.Five.ValidFormation(t.Five.Default) {
		return nil, fmt.Errorf("invalid five-seat starter formation")
	}
	return t, nil
}

func (t *Tables) Published(id int) bool {
	return len(t.Roster[id].Ultimate) > 0 || (t.Five.Automatic() && t.Five.Lab.Fields[id].ID > 0)
}

func (t *Tables) validate() error {
	j, a, b := t.Jade, t.Abyss, t.Battle
	if len(j.Slots) == 0 || j.Starter < 0 || j.Starter > len(j.Slots) ||
		j.StarterSet < 0 || j.StarterSet >= len(j.Sets) ||
		j.BoostEvery <= 0 || j.Profiles <= 0 || len(j.Grades) == 0 || len(j.Thresholds) == 0 || !slices.IsSorted(j.Thresholds) {
		return fmt.Errorf("invalid jade configuration")
	}
	for _, stat := range j.Stats {
		switch stat.ID {
		case "attack", "skill", "proc":
		default:
			return fmt.Errorf("unknown jade stat %q", stat.ID)
		}
	}
	for i, g := range j.Grades {
		if g.Sub <= 0 || g.Sub > len(j.Stats) || g.Dust < 0 || g.Price < 0 {
			return fmt.Errorf("invalid grade %d", i)
		}
	}
	for i, set := range j.Sets {
		if len(set.Effects)+1 != len(j.Thresholds) {
			return fmt.Errorf("missing threshold for set %d", i)
		}
		for _, m := range set.Effects {
			// The double inherits its timing and power from the hero's
			// attack. It has no separate pulse effect, damage or cooldown.
			if m.Mode == "echo" {
				continue
			}
			if m.CooldownRounds < 0 || m.CooldownRounds == 0 && m.Cooldown <= 0 || m.Beats <= 0 || m.Damage <= 0 || !validFX(m.FX) {
				return fmt.Errorf("invalid technique for set %d", i)
			}
		}
	}
	if len(a.Regions) == 0 || len(a.Tiers) == 0 ||
		b.RageMax <= 0 || b.RageAttack <= 0 || b.RageHit < 0 ||
		b.RoundLimit <= 0 ||
		b.NormalHitMs <= 0 || b.UltimateHitMs <= 0 || b.RecoverMs <= 0 ||
		b.NormalMs < b.NormalHitMs+b.RecoverMs || b.UltimateMs < b.UltimateHitMs+b.RecoverMs ||
		b.AttackScale <= 0 || len(b.EnemyScale) != len(a.Tiers) ||
		t.Progression.AttackBase <= 0 || t.Progression.Ultimate <= 0 {
		return fmt.Errorf("invalid abyss pacing")
	}
	if len(b.Columns) != 3 || len(b.Lanes) != 3 || len(b.DefaultCells) != 4 || len(b.DefaultCells) != len(t.Progression.Starters) {
		return fmt.Errorf("invalid abyss board dimensions")
	}
	for i, x := range b.Columns {
		if x >= 0 || (i > 0 && (x <= b.Columns[i-1] || b.Lanes[i] >= b.Lanes[i-1])) {
			return fmt.Errorf("invalid abyss grid coordinates at index %d", i)
		}
	}
	for i, cell := range b.DefaultCells {
		if cell < 0 || cell >= len(b.Columns)*len(b.Lanes) || slices.Contains(b.DefaultCells[:i], cell) {
			return fmt.Errorf("invalid starting cell %d", cell)
		}
	}
	t.bosses = map[int]int{}
	for _, c := range t.Chapters {
		if len(c.Cast) > 3 {
			t.bosses[c.ID] = c.Cast[3]
		}
	}
	for i, r := range a.Regions {
		if t.bosses[r.Chapter] <= 0 || len(r.Sets) == 0 || slices.Min(r.Sets) < 0 || slices.Max(r.Sets) >= len(j.Sets) {
			return fmt.Errorf("invalid abyss region %d", i)
		}
	}
	for i, v := range a.Tiers {
		if b.EnemyScale[i] <= 0 || v.HP <= 0 || v.Drops < 0 || v.Dust < 0 || len(v.Weights) != len(j.Grades) || slices.Min(v.Weights) < 0 || slices.Max(v.Weights) == 0 {
			return fmt.Errorf("invalid abyss tier %d", i)
		}
	}
	validRole := func(role string) bool {
		return role == "melee" || role == "ranged"
	}
	for region, e := range b.Lords {
		if e.Cell < 0 || e.Cell >= len(b.Columns)*len(b.Lanes) || !validRole(e.Role) ||
			e.Skin == "" || e.Name == "" || e.Ultimate == "" || e.HPScale != 1 ||
			e.Rage < 0 || e.Speed <= 0 || e.Normal <= 0 || e.Beats <= 0 || e.Damage <= 0 || !validFX(e.FX) {
			return fmt.Errorf("invalid abyss lord for region %d", region)
		}
	}
	for id := range t.Roster {
		if !t.Published(id) {
			continue
		}
		s := b.Skills[id]
		if !validRole(s.Role) || s.Name == "" || s.Ultimate == "" || s.HP <= 0 || s.Rage < 0 || s.Speed <= 0 ||
			s.Normal <= 0 || s.Damage <= 0 || s.Beats <= 0 || !validFX(s.FX) {
			return fmt.Errorf("invalid abyss skill for %d", id)
		}
	}
	if err := json.Unmarshal(t.Effects.Combos["rank"], &t.comboRank); err != nil {
		return fmt.Errorf("invalid combo rank: %w", err)
	}
	t.combos = map[string]combo{}
	for _, pair := range t.Progression.Pairs {
		fx := b.Skills[pair[0]].Combo
		var c combo
		if !t.Published(pair[0]) || !t.Published(pair[1]) || !validFX(fx) ||
			json.Unmarshal(t.Effects.Combos[fx], &c) != nil || c.Damage <= 0 || c.Interval < 0 {
			return fmt.Errorf("invalid combo for %v", pair)
		}
		t.combos[fx] = c
	}
	if err := b.validateTactics(t); err != nil {
		return err
	}
	return b.validateChannel()
}

func validFX(fx string) bool {
	switch fx {
	case "cross", "shatter", "storm", "wildfire", "chord", "echo", "venom", "river":
		return true
	}
	return false
}
