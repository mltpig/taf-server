package jade

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
)

// Pose and stage are client-only resources and stay out of the server binary.
//
//go:embed luban/tbboard.json luban/tbbattle.json luban/tbenemy.json luban/tbskill.json luban/tbtier.json luban/tbdiscipline.json luban/tbward.json luban/tbspirit.json luban/tbchannel.json luban/tbspell.json luban/tbintent.json luban/tbcondition.json luban/tbpreset.json luban/tbjadeproc.json
//go:embed luban/tbfirstreward.json
var battleTables embed.FS

// Luban's JSON target emits arrays, including for mode=one and mode=map.
func loadLuban(t *Tables) error {
	var rules []struct {
		ID int
		battleConfig
	}
	var board []struct {
		GuardSeat                             int
		ID                                    int
		DefaultCells, Columns, Lanes, Numbers []int
	}
	var skills []struct {
		ID int
		skill
	}
	var enemies []struct {
		ID, Region int
		enemy
	}
	var disciplines []discipline
	var wards []ward
	var spirits []spirit
	var channels []channelRule
	var spells []spell
	var intents []intentRule
	var conditions []condition
	var presets []preset
	var procs []jadeProc
	var first []FirstReward
	var tiers []struct {
		ClosedPct    int
		JadeTriggers *bool // distinguish a missing column from false
		ID           int
		Name         string
		EnemyScale   float64
	}
	for file, dst := range map[string]any{
		"tbfirstreward": &first,
		"tbjadeproc":    &procs, "tbchannel": &channels, "tbspell": &spells, "tbintent": &intents, "tbcondition": &conditions, "tbpreset": &presets,
		"tbboard": &board, "tbbattle": &rules, "tbskill": &skills, "tbenemy": &enemies, "tbtier": &tiers, "tbdiscipline": &disciplines, "tbward": &wards, "tbspirit": &spirits,
	} {
		data, err := battleTables.ReadFile("luban/" + file + ".json")
		if err != nil {
			return err
		}
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(dst); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
	}
	if len(first) != 1 || !first[0].valid(t) {
		return fmt.Errorf("tbfirstreward: expected one valid reward")
	}
	t.FirstReward = first[0]
	if len(rules) != 1 || rules[0].ID != 1 {
		return fmt.Errorf("tbbattle: expected a single row with id=1")
	}
	if len(board) != 1 || board[0].ID != 1 {
		return fmt.Errorf("tbboard: expected a single row with id=1")
	}
	if len(channels) != 1 {
		return fmt.Errorf("tbchannel: expected one row")
	}
	b := rules[0].battleConfig
	b.Channel, b.Spells, b.Intents, b.Conditions, b.Presets = channels[0], spells, intents, conditions, presets
	b.DefaultCells, b.Columns, b.Lanes = board[0].DefaultCells, board[0].Columns, board[0].Lanes
	b.Numbers, b.GuardSeat = board[0].Numbers, board[0].GuardSeat
	b.Disciplines = make(map[int]discipline, len(disciplines))
	for _, d := range disciplines {
		if _, ok := b.Disciplines[d.ID]; ok {
			return fmt.Errorf("repeated discipline %d", d.ID)
		}
		b.Disciplines[d.ID] = d
	}
	b.Spirits = make([]spirit, len(spirits))
	for _, s := range spirits {
		if s.ID < 1 || s.ID > len(spirits) {
			return fmt.Errorf("invalid spirit id %d", s.ID)
		}
		b.Spirits[s.ID-1] = s
	}
	b.Wards = make([]ward, len(wards))
	for _, w := range wards {
		if w.ID < 1 || w.ID > len(wards) || w.AttackPct == nil {
			return fmt.Errorf("invalid ward id %d", w.ID)
		}
		b.Wards[w.ID-1] = w
	}
	b.ClosedPct = make([]int, len(tiers))
	b.Skills = make(map[int]skill, len(skills))
	for _, r := range skills {
		if _, ok := b.Skills[r.ID]; ok || !t.Published(r.ID) {
			return fmt.Errorf("tbskill: unpublished or repeated hero %d", r.ID)
		}
		b.Skills[r.ID] = r.skill
	}
	if len(enemies) != len(t.Abyss.Regions) {
		return fmt.Errorf("tbenemy: expected one lord per region")
	}
	b.Lords = make([]enemy, len(enemies))
	ids, skins := map[int]bool{}, map[string]bool{}
	for _, r := range enemies {
		if r.Region < 0 || r.Region >= len(b.Lords) || b.Lords[r.Region].Skin != "" ||
			r.ID < 1 || r.ID == 2 || r.ID == 3 || ids[r.ID] || skins[r.Skin] {
			return fmt.Errorf("tbenemy: invalid or repeated region %d, id %d or skin %q", r.Region, r.ID, r.Skin)
		}
		ids[r.ID], skins[r.Skin] = true, true
		b.Lords[r.Region] = r.enemy
	}
	b.EnemyScale = make([]float64, len(tiers))
	b.JadeTriggers = make([]bool, len(tiers))
	for _, r := range tiers {
		if r.ID < 1 || r.ID > len(tiers) || b.EnemyScale[r.ID-1] != 0 || r.EnemyScale <= 0 || r.JadeTriggers == nil {
			return fmt.Errorf("tbtier: invalid or repeated tier %d", r.ID)
		}
		b.EnemyScale[r.ID-1] = r.EnemyScale
		b.ClosedPct[r.ID-1] = r.ClosedPct
		b.JadeTriggers[r.ID-1] = *r.JadeTriggers
	}
	t.Battle = b
	return t.applyJadeProcs(procs)
}

type jadeProc struct {
	Mode, Hint     string
	CooldownRounds int
}

// Merge the encounter rules into the same set data sent by jade/profile.
// Keep inventory names, colors and other client-only fields unchanged.
// Only fresh table loads perform this merge. A restored session already
// includes the exact effects and clock used for its earlier actions.
func (t *Tables) applyJadeProcs(rows []jadeProc) error {
	byMode := make(map[string]jadeProc, len(rows))
	for _, p := range rows {
		if p.Mode == "" || p.Hint == "" || p.CooldownRounds < 0 || (p.Mode == "echo") != (p.CooldownRounds == 0) || byMode[p.Mode].Mode != "" {
			return fmt.Errorf("invalid or duplicate jade trigger %q", p.Mode)
		}
		byMode[p.Mode] = p
	}
	var config map[string]json.RawMessage
	if err := json.Unmarshal(t.JadeJSON, &config); err != nil {
		return err
	}
	var sets []map[string]json.RawMessage
	if err := json.Unmarshal(config["sets"], &sets); err != nil {
		return err
	}
	for i, set := range t.Jade.Sets {
		for k := range set.Effects {
			move := &set.Effects[k]
			if k+1 >= len(t.Jade.Thresholds) {
				return fmt.Errorf("jade set %d: missing threshold", i)
			}
			move.Pieces = t.Jade.Thresholds[k+1]
			proc, ok := byMode[move.Mode]
			if !ok {
				return fmt.Errorf("jade set %d: unknown effect %q", i, move.Mode)
			}
			move.CooldownRounds, move.Hint = proc.CooldownRounds, proc.Hint
		}
		encoded, err := json.Marshal(set.Effects)
		if err != nil {
			return err
		}
		sets[i]["effects"] = encoded
	}
	raw, err := json.Marshal(sets)
	if err != nil {
		return err
	}
	config["sets"] = raw
	t.JadeJSON, err = json.Marshal(config)
	return err
}
