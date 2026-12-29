// Private Go overlay. No registration in the shared roster or persisted Rules.
package pvp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
)

type ChannelRule struct {
	ID, Threshold, Act, Bonus, MaxCasters, OpenMs int
	Version                                       string
}
type MediumHero struct {
	ID, HP, Rage, Speed, Beats, Initial, Gain                                    int
	Name, Profession, NormalName, Ultimate, FX, Role, Passive, Effect, Condition string
	Normal, Damage                                                               float64
}
type FieldRule struct {
	ID, RoundMax, DuelMax, BattleMax, Seat, ShieldBP, Damage, GateRage, Drain, ResistRounds, BossDamage, HPBP, HealBP, NormalHealBP, NormalMax, DirectBP int
	Name, Trigger, Effect                                                                                                                                string
}
type Spread struct{ ID, TotalBP, PrimaryBP int }
type RosterLab struct {
	Rule                     ChannelRule
	Fields                   map[int]FieldRule
	Spread                   []Spread
	Duel, SplitTies, NoField bool
	Sealed                   [2]bool
	Observe                  func(RosterFrame)
}

func (f FieldRule) valid(r *Rules) bool {
	if f.DirectBP < 0 || f.DirectBP > 10000 || f.Name == "" || f.DuelMax < 1 || f.RoundMax < 1 || f.BattleMax < 0 {
		return false
	}
	switch f.Trigger {
	case "guard":
		return f.Effect == "shield" && f.Seat == r.GuardSeat && f.ShieldBP > 0 && f.ShieldBP*max(f.RoundMax, f.DuelMax) <= 10000
	case "crit":
		return f.Effect == "feather" && f.Damage > 0
	case "rage":
		return f.Effect == "bell" && f.GateRage < r.RageMax && f.Drain > 0 && f.Drain < f.GateRage && f.Drain < r.RageAttack && f.ResistRounds >= 1 && f.BossDamage > 0
	case "heal":
		return f.Effect == "spring" && f.HPBP > 0 && f.HPBP < 10000 && f.BattleMax > 0 && f.HealBP > 0 && f.NormalMax > 0 && f.NormalHealBP > 0 && f.BattleMax*f.HealBP+f.NormalMax*f.NormalHealBP < 10000
	case "focus":
		return f.Effect == "thunder" && f.Damage > 0
	case "danger":
		return f.Effect == "lamp" && f.HPBP > 0 && f.HPBP < 10000 && f.Damage > 0 && f.BattleMax > 0
	}
	return false
}

func RosterRules(r *Rules, dir string) (*Rules, error) {
	var rules []ChannelRule
	var heroes []MediumHero
	var fields []FieldRule
	var spread []Spread
	for file, dst := range map[string]any{"tbchannel": &rules, "tbmedium": &heroes, "tbfield": &fields, "tbspread": &spread} {
		data, err := os.ReadFile(filepath.Join(dir, file+".json"))
		if err != nil {
			return nil, err
		}
		d := json.NewDecoder(bytes.NewReader(data))
		d.DisallowUnknownFields()
		if err = d.Decode(dst); err != nil {
			return nil, err
		}
	}
	if len(rules) != 1 || len(heroes) != 6 || len(fields) != len(heroes) || len(spread) != teamSize {
		return nil, fmt.Errorf("incomplete six-medium tables")
	}
	c := rules[0]
	if c.Version == "" || c.ID != 1 || c.Threshold <= 0 || c.Act <= 0 || c.Bonus <= 0 || c.MaxCasters != 1 || c.OpenMs <= 0 {
		return nil, fmt.Errorf("invalid resonance %+v", c)
	}
	for i, row := range spread {
		if row.ID != i+1 || row.TotalBP < 10000 || row.TotalBP > 20000 || row.PrimaryBP < 1 || row.PrimaryBP > 10000 ||
			i == 0 && (row.PrimaryBP != 10000 || row.TotalBP != 10000) || i > 0 && row.PrimaryBP == 10000 {
			return nil, fmt.Errorf("invalid split %+v", row)
		}
	}
	out := r.WithGrowth(nil, nil)
	out.Lab = &RosterLab{Rule: c, Fields: map[int]FieldRule{}, Spread: spread}
	seen := map[string]bool{}
	for _, f := range fields {
		if !f.valid(r) || seen[f.Trigger] || out.Lab.Fields[f.ID].ID != 0 {
			return nil, fmt.Errorf("invalid or duplicate field %+v", f)
		}
		seen[f.Trigger] = true
		out.Lab.Fields[f.ID] = f
	}
	for _, h := range heroes {
		if h.ID < 10034 || h.ID > 10039 || out.Heroes[h.ID].ID != 0 || out.Lab.Fields[h.ID].ID != h.ID || h.Profession != "medium" || h.NormalName == "" || h.Role != "ranged" && h.Role != "melee" {
			return nil, fmt.Errorf("bad medium or collision %d", h.ID)
		}
		p := &Passive{Name: h.Passive, Effect: h.Effect, Condition: h.Condition, Hint: h.Condition, Initial: h.Initial, Gain: h.Gain}
		u := Unit{ID: h.ID, Name: h.Name, Ultimate: h.Ultimate, Ranged: h.Role == "ranged", HP: h.HP, MaxHP: h.HP, Rage: h.Rage, Speed: h.Speed, Passive: p, Meter: h.Initial}
		out.Heroes[h.ID] = hero{rosterUnit: rosterUnit{Unit: u, NormalDamage: int(math.Round(h.Normal * float64(r.NormalPower))), UltimateDamage: int(math.Round(h.Damage * float64(r.UltimatePower*h.Beats)))}, FX: h.FX, Beats: h.Beats}
	}
	if err := out.validate(); err != nil {
		return nil, err
	}
	return out, nil
}
