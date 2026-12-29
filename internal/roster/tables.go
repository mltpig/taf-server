// Package roster owns the turn-based recruitment and training ledger.
package roster

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"slices"
)

//go:embed luban/tbroster*.json
var data embed.FS

type Talent struct {
	Level int `json:"level"`
	Stars int `json:"stars"`
	Cost  int `json:"cost"`
	Rage  int `json:"rage"` // Cumulative opening bonus, not an increment per rank.
}

type Offer struct {
	ID    int `json:"id"`
	Pills int `json:"pills"`
	Dust  int `json:"dust"`
}

type Rules struct {
	InitialTickets int      `json:"initialTickets"`
	Mediums        []int    `json:"mediums"`
	Starters       []int    `json:"starters"`
	StorySupport   []int    `json:"storySupport"`
	StoryBorrow    int      `json:"storyBorrow"`
	FirstStage     int      `json:"firstStage"`
	FirstTickets   int      `json:"firstTickets"`
	Batch          int      `json:"batch"`
	ChoiceEvery    int      `json:"choiceEvery"`
	WishShards     int      `json:"wishShards"`
	Compose        int      `json:"compose"`
	Duplicate      int      `json:"duplicate"`
	Exchange       int      `json:"exchange"`
	Steps          int      `json:"steps"`
	StepBP         int      `json:"stepBP"`
	CardPct        int      `json:"cardPct"`
	LargePct       int      `json:"largePct"`
	LargeShards    int      `json:"largeShards"`
	SmallShards    int      `json:"smallShards"`
	Pool           []int    `json:"pool"`
	Costs          []int    `json:"costs"`
	Talents        []Talent `json:"talents"`
	Shop           []Offer  `json:"shop"`
}

const teamSize = 5

var config, configErr = loadRules()

// Config exposes the public parts of the embedded, immutable rule set.
func Config() Rules {
	c := config
	c.Pool = slices.Clone(c.Pool)
	c.Mediums = slices.Clone(c.Mediums)
	c.Costs = slices.Clone(c.Costs)
	c.Talents = slices.Clone(c.Talents)
	c.Shop = slices.Clone(c.Shop)
	c.Starters = slices.Clone(c.Starters)
	c.StorySupport = slices.Clone(c.StorySupport)
	return c
}

func loadRules() (Rules, error) {
	var list []Rules
	var pool []struct {
		ID     int
		Medium bool
	}
	var stars []struct{ Star, Cost int }
	var talents []Talent
	var shop []Offer
	for name, dest := range map[string]any{
		"tbrosterrule": &list, "tbrosterpool": &pool, "tbrosterstar": &stars,
		"tbrostertalent": &talents, "tbrostershop": &shop,
	} {
		raw, err := data.ReadFile("luban/" + name + ".json")
		if err != nil {
			return Rules{}, err
		}
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		if err = d.Decode(dest); err != nil {
			return Rules{}, fmt.Errorf("roster %s: %w", name, err)
		}
	}
	if len(list) != 1 {
		return Rules{}, fmt.Errorf("roster: expected one rule")
	}
	c := list[0]
	c.Talents = talents
	c.Shop = shop
	for _, h := range pool {
		if h.ID <= 0 || slices.Contains(c.Pool, h.ID) {
			return Rules{}, fmt.Errorf("roster: invalid hero %d", h.ID)
		}
		c.Pool = append(c.Pool, h.ID)
		if h.Medium {
			c.Mediums = append(c.Mediums, h.ID)
		}
	}
	for _, s := range stars {
		if s.Star != len(c.Costs)+1 || s.Cost <= 0 {
			return Rules{}, fmt.Errorf("roster: invalid star %d", s.Star)
		}
		c.Costs = append(c.Costs, s.Cost)
	}
	return c, c.validate()
}

func (c Rules) validate() error {
	if len(c.Talents) == 0 || len(c.Shop) == 0 {
		return fmt.Errorf("roster: missing talent levels or shop offers")
	}
	for i, row := range c.Shop {
		if row.ID != i+1 || row.Pills <= 0 || row.Dust <= 0 {
			return fmt.Errorf("roster: invalid offer %d", row.ID)
		}
	}
	previous, stars := 0, 1
	for i, row := range c.Talents {
		if row.Level != i+1 || row.Cost <= 0 || row.Rage <= previous || row.Stars <= stars || row.Stars > len(c.Costs)+1 {
			return fmt.Errorf("roster: invalid talent level %d", row.Level)
		}
		previous, stars = row.Rage, row.Stars
	}
	if len(c.Starters) != teamSize || c.InitialTickets < 0 || len(c.Pool) < teamSize || c.StoryBorrow < 0 || c.StoryBorrow >= teamSize {
		return fmt.Errorf("roster: invalid initial team or borrowing limit")
	}
	mediums := 0
	for _, id := range c.Starters {
		if slices.Contains(c.Mediums, id) {
			mediums++
		}
	}
	if mediums != 1 {
		return fmt.Errorf("roster: starters must contain one medium")
	}
	ids := slices.Concat(c.Starters, c.StorySupport)
	for i, id := range ids {
		if !slices.Contains(c.Pool, id) || slices.Contains(ids[:i], id) {
			return fmt.Errorf("roster: invalid starter or support %d", id)
		}
	}
	if c.FirstStage < 1 || c.Batch < 2 || c.FirstTickets < c.Batch || c.ChoiceEvery < c.Batch || c.ChoiceEvery%c.Batch != 0 ||
		c.Compose < 1 || c.Duplicate < 1 || c.Exchange < 1 || c.WishShards < 1 || c.Steps < 1 || c.StepBP < 1 || len(c.Costs) == 0 ||
		c.CardPct < 0 || c.LargePct < 0 || c.CardPct+c.LargePct > 100 || c.LargeShards <= c.SmallShards || c.SmallShards < 1 {
		return fmt.Errorf("roster: invalid recruitment or training rule")
	}
	return nil
}

// Validate is called before serving any requests. The lobby cannot advertise
// an unavailable fighter or an unreachable first-clear reward.
func Validate(ids []int, slots, stages int) error {
	if configErr != nil {
		return configErr
	}
	if slots != teamSize || stages < config.FirstStage || len(ids) != len(config.Pool) {
		return fmt.Errorf("roster: inconsistent team size, roster or story")
	}
	for _, id := range config.Pool {
		if !slices.Contains(ids, id) {
			return fmt.Errorf("roster: unsupported hero %d", id)
		}
	}
	return nil
}
