// Package pvp resolves a duel between two human-controlled formations.
// Starting priority, formations and player orders determine all combat
// outcomes. The engine has no access to accounts, PvE sessions or the clock.
package pvp

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

const (
	teamSize = 5
	width    = 3
)

//go:embed luban/*.json
var tables embed.FS

// Rules contains all data needed to finish a match after a table update.
// The room persists this private, immutable snapshot when it opens.
type Rules struct {
	// RageMax is the cost of one ultimate. Snapshots predating CarryRage
	// also used it as a cap, discarding excess rage before a cast.
	CarryRage                                                   bool       `json:"carryRage,omitempty"`
	Lab                                                         *RosterLab `json:"medium,omitempty"`
	DuelGear                                                    *DuelGear  `json:",omitempty"`
	ID, RoomMs, FirstMs, DecisionMs, TimeoutLimit               int
	RoundLimit, RageMax, RageAttack, RageHit                    int
	ManaMax, StartMana, ManaGain                                int
	NormalPower, UltimatePower                                  int
	NormalMs, NormalHitMs, UltimateMs, UltimateHitMs, RecoverMs int
	UltimateHoldMs, BlockReductionPct, CritDamagePct            int
	SpiritMax                                                   int
	Spirits                                                     []Spirit
	Default                                                     Formation
	Numbers                                                     []int
	GuardSeat, GuardHits, GuardPct                              int
	Skills                                                      []Skill
	Heroes                                                      map[int]hero
	Story                                                       *storySnapshot `json:",omitempty"`
	rematchMove                                                 func([]Unit, Attack, Move) Move
}

type rosterUnit struct {
	Unit
	NormalDamage   int `json:"normalDamage"`
	UltimateDamage int `json:"ultimateDamage"`
}

type hero struct {
	rosterUnit
	FX    string
	Beats int
}

type Formation struct {
	Team   []int `json:"team"`
	Cells  []int `json:"cells"`
	Spirit int   `json:"spirit,omitempty"`
}

type Skill struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Cost  int    `json:"cost"`
	Mode  string `json:"mode"`
	Aim   string `json:"aim"`
	Value int    `json:"value"`
	Hint  string `json:"hint"`
}

func load(file string, dst any) error {
	raw, err := tables.ReadFile("luban/" + file + ".json")
	if err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return nil
}

func Load() (*Rules, error) {
	r, err := loadDuelRules()
	if err != nil {
		return nil, err
	}
	if rematchErr != nil {
		return nil, rematchErr
	}
	if orderRematchErr != nil {
		return nil, orderRematchErr
	}
	if err := r.validateStory(); err != nil {
		return nil, err
	}
	return r, nil
}

func loadDuelRules() (*Rules, error) {
	var rules []Rules
	var board []struct {
		ID int
		Formation
		Numbers                        []int
		GuardSeat, GuardHits, GuardPct int
	}
	var skills []Skill
	var spirits []Spirit
	var passives []struct {
		ID int
		Passive
	}
	var roster []struct {
		ID, HP, Rage, Speed, Beats      int
		Name, Ultimate, FX, Combo, Role string
		Normal, Damage                  float64
	}
	var scales []struct {
		ID, HPPct, NormalPct, UltimatePct int
		Guard                             bool
	}
	for file, dst := range map[string]any{
		"tbrule": &rules, "tbformation": &board, "tborder": &skills, "tbhero": &roster, "tbscale": &scales,
		"tbspirit": &spirits, "tbpassive": &passives,
	} {
		if err := load(file, dst); err != nil {
			return nil, err
		}
	}
	if len(rules) != 1 || rules[0].ID != 1 || len(board) != 1 || board[0].ID != 1 {
		return nil, fmt.Errorf("pvp: expected one rule and one formation")
	}
	r, f := &rules[0], board[0]
	r.CarryRage = true
	var gearErr error
	if r.DuelGear, gearErr = loadDuelGear(); gearErr != nil {
		return nil, gearErr
	}
	r.Default, r.Numbers = f.Formation, f.Numbers
	r.GuardSeat, r.GuardHits, r.GuardPct = f.GuardSeat, f.GuardHits, f.GuardPct
	r.Skills = skills
	r.Spirits = spirits
	r.Heroes = make(map[int]hero, len(scales))
	// scale.csv is the PvP allow-list. Newly published PvE heroes must first
	// receive an explicit balance row before players can field them here.
	for _, s := range scales {
		if s.ID <= 0 || r.Heroes[s.ID].ID != 0 || s.HPPct <= 0 || s.NormalPct <= 0 || s.UltimatePct <= 0 {
			return nil, fmt.Errorf("pvp: invalid or duplicate balance row %d", s.ID)
		}
		for _, h := range roster {
			if h.ID != s.ID {
				continue
			}
			hp := (h.HP*s.HPPct + 50) / 100
			if h.Role != "ranged" && h.Role != "melee" {
				return nil, fmt.Errorf("pvp: invalid role for hero %d", h.ID)
			}
			r.Heroes[s.ID] = hero{
				rosterUnit: rosterUnit{
					Unit: Unit{
						ID: h.ID, Name: h.Name, Ultimate: h.Ultimate,
						MaxHP: hp, HP: hp, Rage: h.Rage, Speed: h.Speed,
						Guard: s.Guard, Ranged: h.Role == "ranged",
					},
					NormalDamage:   int(math.Round(h.Normal * float64(s.NormalPct*r.NormalPower) / 100)),
					UltimateDamage: int(math.Round(h.Damage * float64(s.UltimatePct*r.UltimatePower*h.Beats) / 100)),
				},
				FX: h.FX, Beats: h.Beats,
			}
			break
		}
		if r.Heroes[s.ID].ID == 0 {
			return nil, fmt.Errorf("pvp: missing common hero %d", s.ID)
		}
	}
	for _, row := range passives {
		h, ok := r.Heroes[row.ID]
		if !ok || h.Passive != nil {
			return nil, fmt.Errorf("pvp: unknown hero or duplicate passive %d", row.ID)
		}
		p := row.Passive
		p.Hint = strings.ReplaceAll(p.Hint, "{threshold}", strconv.Itoa(p.Threshold))
		h.Passive, h.Meter = &p, p.Initial
		r.Heroes[row.ID] = h
	}
	formatOrderHints(skills)
	if err := r.validate(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Rules) validate() error {
	if r.RoomMs < 1000 || r.DecisionMs < 1000 || r.FirstMs < 1000 || r.TimeoutLimit < 1 ||
		r.RoundLimit <= 0 || r.RoundLimit > 20 || r.RageMax <= 0 || r.RageAttack <= 0 || r.RageHit < 0 ||
		r.ManaMax <= 0 || r.StartMana < 0 || r.StartMana > r.ManaMax || r.ManaGain <= 0 ||
		r.NormalHitMs <= 0 || r.UltimateHitMs <= 0 || r.RecoverMs <= 0 || r.UltimateHoldMs < 0 ||
		r.NormalMs <= r.NormalHitMs+r.RecoverMs || r.UltimateMs <= r.UltimateHitMs+r.RecoverMs {
		return fmt.Errorf("pvp: invalid clocks, rage or mana")
	}
	if r.BlockReductionPct <= 0 || r.BlockReductionPct >= 100 || r.CritDamagePct <= 100 {
		return fmt.Errorf("pvp: invalid block or critical multiplier")
	}
	if err := r.validatePassives(); err != nil {
		return err
	}
	if len(r.Numbers) != width*width || !slices.Contains(r.Numbers, r.GuardSeat) ||
		r.GuardHits <= 0 || r.GuardHits > teamSize || r.GuardPct < 0 || r.GuardPct >= 100 || !r.ValidFormation(r.Default) {
		return fmt.Errorf("pvp: invalid formation or guard")
	}
	for i, n := range r.Numbers {
		if n < 1 || n > len(r.Numbers) || slices.Contains(r.Numbers[:i], n) {
			return fmt.Errorf("pvp: invalid board cell %d", n)
		}
	}
	for id, h := range r.Heroes {
		if h.Name == "" || h.Ultimate == "" || h.FX == "" || h.HP <= 0 || h.Rage < 0 ||
			h.Speed <= 0 || h.Beats <= 0 || h.NormalDamage <= 0 || h.UltimateDamage < h.Beats {
			return fmt.Errorf("pvp: invalid hero %d", id)
		}
	}
	return r.validateSkills(r.Skills)
}

func formatOrderHints(skills []Skill) {
	for i, s := range skills {
		skills[i].Hint = strings.ReplaceAll(s.Hint, "{value}", strconv.Itoa(s.Value))
	}
}

func (r *Rules) validateSkills(skills []Skill) error {
	aims := map[string]string{"focus": "enemy", "drain": "enemy", "charge": "ally", "ward": "ally"}
	seen := map[int]bool{}
	for _, s := range skills {
		if s.ID <= 0 || seen[s.ID] || s.Name == "" || s.Hint == "" || s.Cost < 0 || s.Cost > r.ManaMax ||
			s.Value <= 0 || s.Aim == "" || aims[s.Mode] != s.Aim {
			return fmt.Errorf("pvp: invalid order %d", s.ID)
		}
		seen[s.ID] = true
		delete(aims, s.Mode)
	}
	if len(aims) != 0 {
		return fmt.Errorf("pvp: missing order")
	}
	return nil
}

func (r *Rules) TooManyMediums(team []int) bool {
	if !r.Automatic() {
		return false
	}
	count := 0
	for _, id := range team {
		if _, ok := r.Lab.Fields[id]; ok {
			count++
		}
		if count > r.Lab.Rule.MaxCasters {
			return true
		}
	}
	return false
}

func (r *Rules) ValidFormation(f Formation) bool {
	if len(f.Team) != teamSize || len(f.Cells) != teamSize || f.Spirit != 0 && r.spirit(f.Spirit).ID == 0 || r.TooManyMediums(f.Team) {
		return false
	}
	for i, id := range f.Team {
		c := f.Cells[i]
		if r.Heroes[id].ID == 0 || slices.Contains(f.Team[:i], id) || c < 0 || c >= len(r.Numbers) || slices.Contains(f.Cells[:i], c) {
			return false
		}
	}
	return true
}

// Public returns the lobby roster in a stable order. Guard denotes eligibility
// here. In battle, only a guard actually placed in the guard seat has it.
func (r *Rules) Public() map[string]any {
	units := make([]rosterUnit, 0, len(r.Heroes))
	for _, h := range r.Heroes {
		units = append(units, h.rosterUnit)
	}
	slices.SortFunc(units, func(a, b rosterUnit) int { return a.ID - b.ID })
	public := map[string]any{
		"duelGear": r.DuelGear,
		"skills":   r.Skills, "heroes": units, "guardSeat": r.GuardSeat, "guardHits": r.GuardHits, "guardPct": r.GuardPct,
		"numbers": r.Numbers, "roundLimit": r.RoundLimit, "manaGain": r.ManaGain, "manaMax": r.ManaMax, "startMana": r.StartMana,
		"rageMax": r.RageMax, "rageAttack": r.RageAttack, "rageHit": r.RageHit,
		"blockReductionPct": r.BlockReductionPct, "critDamagePct": r.CritDamagePct, "ultimateHoldMs": r.UltimateHoldMs,
		"turnSeconds": r.DecisionMs / 1000, "firstSeconds": r.FirstMs / 1000, "roomSeconds": r.RoomMs / 1000, "missLimit": r.TimeoutLimit,
	}
	if r.Automatic() {
		public["automatic"] = true
		public["skills"] = []Skill{}
		if t := r.Lab.Tactics; t != nil && r.Story == nil {
			public["tactics"], public["tacticSkills"] = t, r.Lab.TacticSkills
			public["firstSeconds"], public["turnSeconds"] = t.FirstMs/1000, t.DecisionMs/1000
			public["missLimit"] = 0 // A missed decision only forfeits the rest bonus.
		}
		public["channelMax"] = r.Lab.Rule.Threshold
		public["maxCasters"] = r.Lab.Rule.MaxCasters
		public["openMs"] = r.Lab.Rule.OpenMs
	}
	if r.SpiritMax > 0 {
		public["spirits"], public["spiritMax"], public["defaultSpirit"] = r.Spirits, r.SpiritMax, r.Default.Spirit
	}
	return public
}
