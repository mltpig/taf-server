package roster

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestRosterTalentRules(t *testing.T) {
	c := Config()
	if !slices.Equal(c.Talents, []Talent{{1, 2, 1, 10}, {2, 3, 2, 20}, {3, 4, 4, 40}, {4, 5, 8, 60}, {5, 6, 15, 80}}) ||
		!slices.Equal(c.Shop, []Offer{{1, 1, 3}, {2, 5, 14}, {3, 10, 27}}) {
		t.Fatal("unexpected talent or offer table", c.Talents, c.Shop)
	}
	for _, change := range []func(*Rules){
		func(c *Rules) { c.Talents = nil }, func(c *Rules) { c.Shop = nil },
		func(c *Rules) { c.Talents[0].Cost = 0 }, func(c *Rules) { c.Talents[1].Level = 3 },
		func(c *Rules) { c.Talents[0].Stars = 1 }, func(c *Rules) { c.Talents[1].Stars = 2 },
		func(c *Rules) { c.Talents[4].Stars = 7 }, func(c *Rules) { c.Talents[1].Rage = 10 },
		func(c *Rules) { c.Shop[0].Dust = 0 }, func(c *Rules) { c.Shop[1].Pills = -1 }, func(c *Rules) { c.Shop[2].ID = 1 },
	} {
		invalid := Config()
		change(&invalid)
		if invalid.validate() == nil || config.validate() != nil {
			t.Fatal("accepted invalid rule or leaked a copy")
		}
	}
}

func TestRosterTalentProgression(t *testing.T) {
	p := New()
	p.Rev = 1
	id := config.Starters[2]
	cmd := Action{Op: "talent", ID: id}
	assertRejected(t, p, Action{Op: "talent", ID: config.StorySupport[0]})
	assertRejected(t, p, Action{Op: "talent", ID: id, Count: 1})
	assertRejected(t, p, Action{Op: "buy", ID: 1}) // No wallet supplied.
	if p.Pills != 0 || p.TalentRage(id) != 0 {
		t.Fatal("unexpected initial talent")
	}
	dust := 81
	for range 3 {
		if _, err := p.Buy(Action{Op: "buy", ID: 3}, &dust); err != nil {
			t.Fatal(err)
		}
	}
	if dust != 0 || p.Pills != 30 {
		t.Fatal("wrong bulk price", dust, p.Pills)
	}
	for _, row := range config.Talents {
		assertRejected(t, p, cmd) // Has enough pills but needs the next star.
		pills := p.Pills
		h := p.Heroes[id]
		h.Shards = config.Costs[h.Stars-1] * config.Steps
		p.Heroes[id] = h
		deterministic(t, p, Action{Op: "train", ID: id}, lastRoll)
		before := p.Heroes[id]
		if before.Talent != row.Level-1 || before.Stars != row.Stars || p.Pills != pills {
			t.Fatal("unexpected promotion", before)
		}
		p.Pills = row.Cost - 1
		assertRejected(t, p, cmd)
		p.Pills = pills
		deterministic(t, p, cmd, lastRoll)
		before.Talent++
		if p.Heroes[id] != before || p.Pills != pills-row.Cost || p.TalentRage(id) != row.Rage || p.TalentRage(config.Starters[0]) != 0 {
			t.Fatal("wrong talent bonus, cost or ownership", row, p.Heroes[id], p.Pills)
		}
		data, err := json.Marshal(p)
		p = new(Profile)
		if err != nil || json.Unmarshal(data, p) != nil || p.Restore() != nil || p.TalentRage(id) != row.Rage {
			t.Fatal("talent lost on restore")
		}
	}
	if p.Pills != 0 {
		t.Fatal("unexpected surplus", p.Pills)
	}
	p.Pills = 99
	assertRejected(t, p, cmd)
	for _, level := range []int{-1, 1, len(config.Talents) + 1} {
		p.Heroes[id] = Hero{ID: id, Stars: 1, Talent: level}
		if p.Restore() == nil {
			t.Fatal("invalid level restored", level)
		}
	}
	p.Heroes[id] = Hero{ID: id, Stars: 1}
	p.Pills = -1
	if p.Restore() == nil {
		t.Fatal("negative balance restored")
	}
}
