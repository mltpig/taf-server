package jade

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
)

// Pose and stage are client-only resources and stay out of the server binary.
//
//go:embed luban/tbboard.json luban/tbbattle.json luban/tbenemy.json luban/tbskill.json luban/tbtier.json
var battleTables embed.FS

// Luban's JSON target emits arrays, including for mode=one and mode=map.
func loadLuban(t *Tables) error {
	var rules []struct {
		ID int
		battleConfig
	}
	var board []struct {
		ID                           int
		DefaultCells, Columns, Lanes []int
	}
	var skills []struct {
		ID int
		skill
	}
	var enemies []struct {
		ID int
		enemy
	}
	var tiers []struct {
		ID         int
		Name       string
		EnemyScale float64
	}
	for file, dst := range map[string]any{
		"tbboard": &board, "tbbattle": &rules, "tbskill": &skills, "tbenemy": &enemies, "tbtier": &tiers,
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
	if len(rules) != 1 || rules[0].ID != 1 {
		return fmt.Errorf("tbbattle: expected a single row with id=1")
	}
	if len(board) != 1 || board[0].ID != 1 {
		return fmt.Errorf("tbboard: expected a single row with id=1")
	}
	b := rules[0].battleConfig
	b.DefaultCells, b.Columns, b.Lanes = board[0].DefaultCells, board[0].Columns, board[0].Lanes
	b.Skills = make(map[int]skill, len(skills))
	for _, r := range skills {
		if _, ok := b.Skills[r.ID]; ok || !t.Published(r.ID) {
			return fmt.Errorf("tbskill: unpublished or repeated hero %d", r.ID)
		}
		b.Skills[r.ID] = r.skill
	}
	if len(enemies) != 1 || enemies[0].ID != 1 {
		return fmt.Errorf("tbenemy: expected a single lord with id=1")
	}
	b.Lord = enemies[0].enemy
	b.EnemyScale = make([]float64, len(tiers))
	for _, r := range tiers {
		if r.ID < 1 || r.ID > len(tiers) || b.EnemyScale[r.ID-1] != 0 || r.EnemyScale <= 0 {
			return fmt.Errorf("tbtier: invalid or repeated tier %d", r.ID)
		}
		b.EnemyScale[r.ID-1] = r.EnemyScale
	}
	t.Battle = b
	return nil
}
