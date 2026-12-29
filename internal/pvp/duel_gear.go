package pvp

import "fmt"

// DuelGear is public configuration. Private gear and trigger history live
// in the room's signed equipment snapshot, never in the public rules.
type DuelGear struct {
	MixBP  int       `json:"mixBP"`
	ID     int       `json:"id"`
	PairBP int       `json:"pairBP"`
	SoftBP int       `json:"softBP"`
	SixBP  int       `json:"sixBP"`
	Sets   []DuelSet `json:"sets"`
}

type DuelSet struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Trigger string `json:"trigger"`
	Value   int    `json:"value"`
	BaseBP  int    `json:"baseBP"`
	BurstBP int    `json:"burstBP"`
	FX      string `json:"fx"`
	Hint    string `json:"hint"`
}

func loadDuelGear() (*DuelGear, error) {
	var rows []DuelGear
	var sets []DuelSet
	if err := load("tbduelgear", &rows); err != nil {
		return nil, err
	}
	if err := load("tbduelset", &sets); err != nil {
		return nil, err
	}
	if len(rows) != 1 || rows[0].ID != 1 || len(sets) == 0 {
		return nil, fmt.Errorf("pvp: missing gear rules")
	}
	g := &rows[0]
	if g.MixBP < 10000 || g.MixBP > g.SixBP || g.PairBP <= 0 || g.PairBP > 10000 || g.SoftBP <= 0 || g.SoftBP > 10000 || g.SixBP < 10000 || g.SixBP > 30000 {
		return nil, fmt.Errorf("pvp: invalid gear multipliers")
	}
	g.Sets = make([]DuelSet, len(sets))
	for _, v := range sets {
		valid := false
		switch v.Trigger {
		case "steady", "lane", "counter", "switch", "guard", "ultimate":
			valid = v.Value == 0
		case "cycle", "linked":
			valid = v.Value > 0 && v.Value <= 20
		case "execute", "wounded":
			valid = v.Value > 0 && v.Value <= 100
		}
		if !valid || v.ID < 0 || v.ID >= len(sets) || g.Sets[v.ID].Name != "" || v.Name == "" || v.BaseBP <= 0 || v.BurstBP < v.BaseBP || v.BurstBP > 10000 || v.Hint == "" || v.FX == "" {
			return nil, fmt.Errorf("pvp: invalid duel set %d", v.ID)
		}
		g.Sets[v.ID] = v
	}
	return g, nil
}

func (f Followup) AfterMitigation(direct int) int {
	if f.RateBP == 0 {
		return f.Damage
	}
	return int((int64(direct)*int64(f.RateBP) + 5000) / 10000)
}

func (u Unit) SameLane(other Unit) bool { return u.Cell/width == other.Cell/width }
