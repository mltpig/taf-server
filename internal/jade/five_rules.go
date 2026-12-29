package jade

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"

	"taf-server/internal/pvp"
)

//go:embed luban/tbhunt.json
var huntTable []byte

type HuntRule struct {
	Tide      *TideRule `json:"tide,omitempty"`
	ID        int       `json:"id"`
	Team      []int     `json:"team"`
	Cells     []int     `json:"cells"`
	Advice    string    `json:"advice"`
	AttackPct []int     `json:"attackPct"`
}

// Only new battles read these tables. Four-hero saves restore their own snapshot.
func (t *Tables) loadFive() error {
	rules, err := pvp.Load()
	if err != nil {
		return err
	}
	if !slices.Equal(t.Battle.Numbers, rules.Numbers) || t.Battle.GuardSeat != rules.GuardSeat || len(t.Battle.Skills) != len(rules.Heroes) {
		return fmt.Errorf("abyss: roster or board incompatible with duels")
	}
	for id, h := range rules.Heroes {
		if s, ok := t.Battle.Skills[id]; !ok || !t.Published(id) || s.Name != h.Name || s.Ultimate != h.Ultimate || s.Beats != h.Beats || h.Passive == nil {
			return fmt.Errorf("abyss: incompatible hero %d", id)
		}
	}
	var rows []HuntRule
	d := json.NewDecoder(bytes.NewReader(huntTable))
	d.DisallowUnknownFields()
	if err = d.Decode(&rows); err != nil {
		return err
	}
	if len(rows) != len(t.Abyss.Regions) {
		return fmt.Errorf("abyss: expected one five-hero lineup per region")
	}
	t.Hunts = make([]HuntRule, len(rows))
	for _, row := range rows {
		if row.ID < 1 || row.ID > len(rows) || t.Hunts[row.ID-1].ID != 0 || row.Advice == "" ||
			!rules.ValidFormation(pvp.Formation{Team: row.Team, Cells: row.Cells}) ||
			len(row.AttackPct) != len(t.Abyss.Tiers) || !slices.IsSorted(row.AttackPct) || row.AttackPct[0] <= 0 {
			return fmt.Errorf("abyss: invalid hunt row %d", row.ID)
		}
		t.Hunts[row.ID-1] = row
	}
	if err := t.loadTides(rules); err != nil {
		return err
	}
	if err := t.checkDuelGear(rules); err != nil {
		return err
	}
	t.Five = rules
	return nil
}

// Share the duel roster and combat constants. Do not expose commands, mana or
// a default guardian to the abyss client, even when the duel lobby changes.
func (t *Tables) FivePublic() map[string]any {
	r := t.Five
	public := r.Public()
	out := map[string]any{
		"heroes": public["heroes"], "team": r.Default.Team, "cells": r.Default.Cells, "regions": t.Hunts,
		"guardSeat": r.GuardSeat, "guardHits": r.GuardHits, "guardPct": r.GuardPct,
		"roundLimit": r.RoundLimit, "rageMax": r.RageMax, "rageAttack": r.RageAttack, "rageHit": r.RageHit,
		"spiritMax": r.SpiritMax, "blockReductionPct": r.BlockReductionPct, "critDamagePct": r.CritDamagePct,
	}
	if r.Automatic() {
		for _, key := range []string{"automatic", "channelMax", "maxCasters", "openMs"} {
			out[key] = public[key]
		}
	}
	return out
}
