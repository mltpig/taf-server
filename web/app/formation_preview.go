package app

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"

	"taf-server/internal/pvp"
)

// Reading a source lineup must never enter the profile handlers. Those can
// advance deadlines, match a queued player or create/migrate a profile.
func (a *api) formationPreview(r request) (object, error) {
	var in struct {
		Source string `json:"source"`
	}
	dec := json.NewDecoder(bytes.NewReader(r.body))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil {
		return nil, invalid
	}
	rules := a.pvp
	var query string
	switch in.Source {
	case "story":
		query = "SELECT JSON_EXTRACT(CONVERT(UNCOMPRESS(snapshot) USING utf8mb4), '$.Formation') FROM story_profiles WHERE uid=?"
	case "jade":
		query = "SELECT JSON_EXTRACT(CONVERT(snapshot USING utf8mb4), '$.loadout') FROM jade_profiles WHERE uid=?"
		rules = a.jade.Five
	case "pvp":
		query = "SELECT formation FROM pvp_profiles WHERE uid=?"
	default:
		return nil, invalid
	}
	var raw []byte
	if err := a.db.QueryRowContext(r, query, r.uid).Scan(&raw); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	f, err := previewFormation(raw, rules, in.Source != "jade")
	if err != nil {
		return nil, err
	}
	return object{"formation": f}, nil
}

// Decode into the public fields only. Missing rows and legacy jade ledgers
// without a loadout use the same Luban defaults as their own mode.
func previewFormation(raw []byte, rules *pvp.Rules, withSpirit bool) (pvp.Formation, error) {
	var saved *pvp.Formation
	if raw != nil {
		if err := json.Unmarshal(raw, &saved); err != nil {
			return pvp.Formation{}, err
		}
	}
	f := rules.Default
	if saved != nil {
		f = *saved
	}
	if !withSpirit {
		f.Spirit = 0
	} else if f.Spirit == 0 {
		f.Spirit = rules.Default.Spirit
	}
	if !rules.ValidFormation(f) {
		return pvp.Formation{}, problem{409, "可用侠客已变化，请重新保存阵容"}
	}
	return f, nil
}
