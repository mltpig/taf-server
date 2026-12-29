// Package tinglan assembles a private, deterministic preview from Luban data.
// Nothing here is registered in the live roster or HTTP handlers.
package tinglan

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"

	"taf-server/internal/pvp"
)

//go:embed luban/tbtinglan.json
var heroData []byte

//go:embed luban/tbtrial.json
var trialData []byte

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
	Guard          int     `json:"guard"`
	Threshold      int     `json:"threshold"`
	ShieldPct      int     `json:"shieldPct"`
	AwakenMs       int     `json:"awakenMs"`
}

type trial struct {
	Route                          string
	Team, Cells, Enemy, EnemyCells []int
	EnemyGuardHPPct, Priority      int
}

func decode(data []byte, dst any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	return d.Decode(dst)
}

func (h Hero) install(r *pvp.Rules) error {
	u, exists := r.Heroes[h.ID]
	if exists || h.ID <= 0 || h.Name == "" || h.Profession != "medium" || h.ProfessionName == "" ||
		h.Role != "ranged" || h.HP <= 0 || h.Rage < 0 || h.Rage > r.RageMax || h.Speed <= 0 ||
		h.NormalName == "" || h.Normal <= 0 || h.Ultimate == "" || h.Damage <= 0 || h.Beats <= 0 ||
		h.FX == "" || h.Spirit == "" || h.Act <= 0 || h.Guard < 0 || h.Threshold <= 0 ||
		h.ShieldPct <= 0 || h.ShieldPct > 100 || h.AwakenMs <= 0 {
		return fmt.Errorf("tinglan: invalid or occupied hero %d", h.ID)
	}
	u.Unit = pvp.Unit{ID: h.ID, Name: h.Name, Ranged: true, Ultimate: h.Ultimate,
		HP: h.HP, MaxHP: h.HP, Speed: h.Speed, Rage: h.Rage}
	u.NormalDamage = int(math.Round(h.Normal * float64(r.NormalPower)))
	u.UltimateDamage = int(math.Round(h.Damage * float64(r.UltimatePower*h.Beats)))
	u.FX, u.Beats = h.FX, h.Beats
	if u.NormalDamage < 1 || u.UltimateDamage < h.Beats {
		return fmt.Errorf("tinglan: damage below one per hit")
	}
	r.Heroes[h.ID] = u
	return nil
}

func Preview() (Report, error) {
	r, err := pvp.Load()
	if err != nil {
		return Report{}, err
	}
	var heroes []Hero
	var trials []trial
	if err := decode(heroData, &heroes); err != nil {
		return Report{}, err
	}
	if err := decode(trialData, &trials); err != nil {
		return Report{}, err
	}
	if len(heroes) != 1 || len(trials) == 0 {
		return Report{}, fmt.Errorf("tinglan: expected one medium and at least one trial")
	}
	if err := heroes[0].install(r); err != nil {
		return Report{}, err
	}
	report := Report{Hero: heroes[0], Numbers: r.Numbers, RageMax: r.RageMax, RoundLimit: r.RoundLimit}
	for _, t := range trials {
		b, err := r.Start([2]pvp.Formation{{Team: t.Team, Cells: t.Cells}, {Team: t.Enemy, Cells: t.EnemyCells}}, t.Priority)
		if err != nil || t.Route == "" || t.EnemyGuardHPPct <= 0 {
			return Report{}, fmt.Errorf("tinglan: invalid trial %q", t.Route)
		}
		for i := range b.Units {
			u := &b.Units[i]
			if u.ID < 0 && u.Guard {
				u.MaxHP = (u.MaxHP*t.EnemyGuardHPPct + 50) / 100
				u.HP = u.MaxHP
			}
		}
		report.Battles = append(report.Battles, report.Hero.play(r, &b, t.Route))
	}
	return report, nil
}
