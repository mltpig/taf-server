// Package mediumroster builds deterministic five-on-five replays for the paper
// art trial. No live roster, account, matchmaking or reward path imports it.
package mediumroster

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"

	"taf-server/internal/pvp"
)

//go:embed luban/tbmediumroster.json
var heroData []byte

//go:embed luban/tbtrial.json
var trialData []byte

//go:embed luban/tbspread.json
var spreadData []byte

type spread struct{ ID, TotalBP, PrimaryBP int }
type spreads []spread

// Round once for the full cast and once for the primary. Remaining points
// go to the last displayed secondary seats to conserve the exact sum.
func (rows spreads) split(base, count int) []int {
	row := rows[count-1]
	scale := func(n, bp int) int { return int((int64(n)*int64(bp) + 5000) / 10000) }
	power := make([]int, count)
	budget := scale(base, row.TotalBP)
	power[0] = scale(budget, row.PrimaryBP)
	for i := 1; i < count; i++ {
		power[i] = (budget - power[0] + i - 1) / (count - 1)
	}
	return power
}

type Hero struct {
	ID             int     `json:"id"`
	Name           string  `json:"name"`
	Profession     string  `json:"profession"`
	ProfessionName string  `json:"professionName"`
	Role           string  `json:"role"`
	HP             int     `json:"hp"`
	Rage           int     `json:"rage"`
	Speed          int     `json:"speed"`
	NormalName     string  `json:"normalName"`
	Normal         float64 `json:"normal"`
	Ultimate       string  `json:"ultimate"`
	Damage         float64 `json:"damage"`
	Beats          int     `json:"beats"`
	FX             string  `json:"fx"`
	Spirit         string  `json:"spirit"`
	Act            int     `json:"act"`
	Bonus          int     `json:"bonus"`
	Threshold      int     `json:"threshold"`
	AwakenMs       int     `json:"awakenMs"`
	Version        string  `json:"version"`
	Trait          string  `json:"trait"`
	Trigger        string  `json:"trigger"`
	Benefit        string  `json:"benefit"`
	ProcName       string  `json:"procName"`
	Passive        string  `json:"passive"`
	Effect         string  `json:"effect"`
	Condition      string  `json:"condition"`
	Initial        int     `json:"initial"`
	Gain           int     `json:"gain"`
	DamageFlat     int     `json:"damageFlat"`
	Limit          int     `json:"limit"`
	BattleMax      int     `json:"battleMax"`
	GateRage       int     `json:"gateRage"`
	Drain          int     `json:"drain"`
	ResistRounds   int     `json:"resistRounds"`
	HPBP           int     `json:"hpBP"`
	HealBP         int     `json:"healBP"`
	NormalHealBP   int     `json:"normalHealBP"`
	NormalMax      int     `json:"normalMax"`
}

type trial struct {
	Route                          string
	Team, Cells, Enemy, EnemyCells []int
	GuardHPPct, Priority           int
}

func decode(data []byte, dst any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	return d.Decode(dst)
}

func (h Hero) validField(r *pvp.Rules) bool {
	switch h.Trait {
	case "crit", "focus":
		return h.DamageFlat > 0
	case "rage":
		return h.GateRage > h.Drain && h.GateRage < r.RageMax && h.Drain > 0 && h.Drain < r.RageAttack && h.ResistRounds > 0
	case "heal":
		return h.HPBP > 0 && h.HPBP < 10000 && h.HealBP > 0 && h.NormalHealBP > 0 && h.NormalMax > 0 && h.BattleMax > 0 &&
			h.HealBP*h.BattleMax+h.NormalHealBP*h.NormalMax < 10000
	case "danger":
		return h.HPBP > 0 && h.HPBP < 10000 && h.DamageFlat > 0 && h.BattleMax > 0
	}
	return false
}

func (h Hero) install(r *pvp.Rules) error {
	u, exists := r.Heroes[h.ID]
	if exists || h.ID <= 0 || h.Name == "" || h.Profession != "medium" || h.ProfessionName == "" ||
		(h.Role != "ranged" && h.Role != "melee") || h.HP <= 0 || h.Rage < 0 || h.Rage > r.RageMax ||
		h.Speed <= 0 || h.NormalName == "" || h.Normal <= 0 || h.Ultimate == "" || h.Damage <= 0 ||
		h.Beats <= 0 || h.FX == "" || h.Spirit == "" || h.Act <= 0 || h.Bonus <= 0 || h.Threshold <= 0 ||
		h.AwakenMs <= 0 || h.Version == "" || h.Trigger == "" || h.Benefit == "" || h.ProcName == "" ||
		h.BattleMax < 0 || h.Limit <= 0 || !h.validField(r) {
		return fmt.Errorf("mediumroster: invalid or occupied hero %d", h.ID)
	}
	u.Unit = pvp.Unit{ID: h.ID, Name: h.Name, Ranged: h.Role == "ranged", Ultimate: h.Ultimate,
		HP: h.HP, MaxHP: h.HP, Speed: h.Speed, Rage: h.Rage, Meter: h.Initial,
		Passive: &pvp.Passive{Name: h.Passive, Effect: h.Effect, Condition: h.Condition, Hint: h.Condition, Initial: h.Initial, Gain: h.Gain}}
	u.NormalDamage = int(math.Round(h.Normal * float64(r.NormalPower)))
	u.UltimateDamage = int(math.Round(h.Damage * float64(r.UltimatePower*h.Beats)))
	u.FX, u.Beats = h.FX, h.Beats
	if u.NormalDamage < 1 || u.UltimateDamage < h.Beats {
		return fmt.Errorf("mediumroster: damage below one per hit")
	}
	r.Heroes[h.ID] = u
	return nil
}

type configuration struct {
	rules  *pvp.Rules
	heroes []Hero
	trials []trial
	rows   spreads
}

func load() (*configuration, error) {
	r, err := pvp.Load()
	if err != nil {
		return nil, err
	}
	var heroes []Hero
	var trials []trial
	if err := decode(heroData, &heroes); err != nil {
		return nil, err
	}
	if err := decode(trialData, &trials); err != nil {
		return nil, err
	}
	if len(heroes) == 0 || len(trials) == 0 {
		return nil, fmt.Errorf("mediumroster: empty tables")
	}
	common := heroes[0]
	for _, h := range heroes {
		if h.Act != common.Act || h.Bonus != common.Bonus || h.Threshold != common.Threshold || h.Version != common.Version {
			return nil, fmt.Errorf("mediumroster: inconsistent common rules for %d", h.ID)
		}
		if err := h.install(r); err != nil {
			return nil, err
		}
	}
	var rows spreads
	if err := decode(spreadData, &rows); err != nil {
		return nil, err
	}
	if len(rows) != len(r.Default.Team) {
		return nil, fmt.Errorf("mediumroster: incomplete spread table")
	}
	for i, row := range rows {
		if row.ID != i+1 || row.TotalBP < 10000 || row.PrimaryBP < 1 || row.PrimaryBP > 10000 ||
			i == 0 && (row.TotalBP != 10000 || row.PrimaryBP != 10000) || i > 0 && row.PrimaryBP == 10000 {
			return nil, fmt.Errorf("mediumroster: invalid spread %d", row.ID)
		}
	}
	return &configuration{r, heroes, trials, rows}, nil
}

func Preview() (Report, error) {
	cfg, err := load()
	if err != nil {
		return Report{}, err
	}
	r := cfg.rules
	report := Report{Version: cfg.heroes[0].Version, Heroes: cfg.heroes, Numbers: r.Numbers, RageMax: r.RageMax, RoundLimit: r.RoundLimit}
	for _, t := range cfg.trials {
		b, err := cfg.play(t)
		if err != nil {
			return Report{}, err
		}
		report.Battles = append(report.Battles, b)
	}
	return report, nil
}
