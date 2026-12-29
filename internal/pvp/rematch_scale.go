package pvp

import (
	"fmt"
	"slices"
)

// Shown only when selecting an unlocked rematch. A running battle stores the
// resulting numbers, so a new table never rescales a resumed encounter.
type RematchScale struct {
	HPPct     int `json:"hpPct"`
	DamagePct int `json:"damagePct"`
}
type rematchBand struct {
	UntilStage int
	RematchScale
}

var (
	rematchScales, rematchErr           = readRematch(load, "tbrematch")
	orderRematchScales, orderRematchErr = readRematch(load, "tborderrematch")
)

func readRematch(read func(string, any) error, table string) ([]RematchScale, error) {
	var bands []rematchBand
	if err := read(table, &bands); err != nil {
		return nil, err
	}
	return expandRematch(bands, storyCount)
}

func expandRematch(bands []rematchBand, n int) ([]RematchScale, error) {
	result := make([]RematchScale, 0, n)
	for _, row := range bands {
		if row.UntilStage <= len(result) || row.UntilStage > n || row.HPPct < 100 || row.HPPct > 500 || row.DamagePct < 100 || row.DamagePct > 500 {
			return nil, fmt.Errorf("invalid rematch scale at stage %d", row.UntilStage)
		}
		for len(result) < row.UntilStage {
			result = append(result, row.RematchScale)
		}
	}
	if len(result) != n {
		return nil, fmt.Errorf("rematch covers %d of %d stages", len(result), n)
	}
	return result, nil
}

func (r *Rules) rematchScales() []RematchScale {
	if !r.Automatic() {
		return orderRematchScales
	}
	return rematchScales
}

func (r *Rules) RematchScales(unlocked int) []RematchScale {
	return slices.Clone(r.rematchScales()[:unlocked])
}

// StartRematch is only for a new, already authorized equipped story. Apply
// damage to a private snapshot; normal story and duels share no mutable rows.
func (r *Rules) StartRematch(stage int, f Formation) (*Rules, Battle, error) {
	scales := r.rematchScales()
	if r.Story != nil || stage < 0 || stage >= len(scales) {
		return nil, Battle{}, fmt.Errorf("invalid new rematch stage %d", stage)
	}
	rules, err := r.ForStory(stage)
	if err != nil {
		return nil, Battle{}, err
	}
	s, d := rules.Story, scales[stage]
	for _, power := range []*int{&s.Normal, &s.LordNormal, &s.Power, &s.LordPower} {
		*power = (*power*d.DamagePct + 50) / 100
	}
	if err = s.validate(rules); err != nil {
		return nil, Battle{}, err
	}
	b, err := rules.StartStory(stage, f)
	if err != nil {
		return nil, Battle{}, err
	}
	for i := range b.Units {
		u := &b.Units[i]
		if u.ID < 0 {
			u.MaxHP = (u.MaxHP*d.HPPct + 50) / 100
			u.HP = u.MaxHP
		}
	}
	return rules, b, nil
}
