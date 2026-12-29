package jade

import (
	"encoding/json"
	"reflect"
	"testing"
)

func presetStrategy(tb *Tables, mode string, ids ...int) Strategy {
	s := Strategy{Mode: mode, Skills: ids}
	for _, id := range ids {
		s.Rules = append(s.Rules, tb.Battle.Spells[id-1].Rule)
	}
	return s
}

func TestManualStrategyReplay(t *testing.T) {
	tb := ledgerTables(t)
	plan := presetStrategy(tb, "manual", 7, 12, 15)
	run := func(tbl *Tables, commands ...Command) (Battle, error) {
		return tbl.SimulateStrategy("manual", tb.Progression.Starters, nil, 0, 0, nil, 1, plan, commands)
	}
	first, err := run(tb)
	if err != nil || first.Reason != "pending" || first.Win || len(first.Events) != 1 || first.Decision == nil ||
		first.Decision.Mana != 30 || first.Decision.Next != 10001 || len(first.Decision.Choices) != 2 {
		t.Fatal("incorrect opening decision", err, first.Decision)
	}
	bad := []Command{{Skill: -1}, {Skill: 16}, {Skill: 1}, {Skill: 7}, {Skill: 7, Target: -1}, {Skill: 7, Target: 10001, Swap: 10006},
		{Skill: 12, Target: 10001, Swap: 10001}, {Skill: 12, Target: 10001, Swap: -1}, {Skill: 15, Target: 10001},
		{Auto: true, Skill: 7, Target: 10001}, {Target: 10001}}
	for _, cmd := range bad {
		if _, err := run(tb, cmd); err == nil {
			t.Fatalf("accepted invalid command %+v", cmd)
		}
	}
	skip, err := run(tb, Command{})
	if err != nil || skip.Decision == nil || skip.Decision.Mana != 40 || len(skip.Events) != 2 {
		t.Fatal("pass did not advance exactly one window", err)
	}
	gift := Command{Skill: 7, Target: 10001}
	next, err := run(tb, gift)
	if err != nil || next.Decision == nil || next.Decision.Round != 2 || next.Decision.Cooldowns[0] != 1 ||
		!reflect.DeepEqual(first.Events, next.Events[:1]) || next.Events[1].Channel.State[0].Rage != 70 ||
		next.Events[1].Channel.Mana != 10 {
		t.Fatal("bad gift or command replay", err, next.Decision)
	}
	swap, err := run(tb, Command{Skill: 12, Target: 10001, Swap: 10007})
	if err != nil || swap.Events[1].Channel.State[0].Cell != first.Cells[3] || swap.Events[1].Channel.State[3].Cell != first.Cells[0] {
		t.Fatal("swap did not take effect before attack", err)
	}
	raw, err := json.Marshal(tb)
	if err != nil {
		t.Fatal(err)
	}
	var restored Tables
	if err = json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	if err = restored.Restore(); err != nil {
		t.Fatal(err)
	}
	resumed, err := run(&restored, gift)
	if err != nil || !reflect.DeepEqual(next, resumed) {
		t.Fatal("frozen tables produced a different timeline", err)
	}
	handoff, err := run(tb, Command{Auto: true})
	if err != nil || handoff.Decision != nil || handoff.Reason == "pending" {
		t.Fatal("handoff did not complete", err)
	}
	if _, err := run(tb, Command{Auto: true}, Command{}); err == nil {
		t.Fatal("command accepted after handoff")
	}
	plan.Mode = "auto"
	full, err := run(tb)
	if err != nil || !reflect.DeepEqual(full.Events, handoff.Events) {
		t.Fatal("auto and handoff diverged")
	}
	if _, err = run(tb, Command{}); err == nil {
		t.Fatal("accepted commands for auto")
	}
}

func TestStrategyValidation(t *testing.T) {
	tb := ledgerTables(t)
	for _, s := range []Strategy{
		{}, {"auto", []int{1, 2, 1}, []string{"negative", "closed", "open"}},
		{"manual", []int{1, 2, 3}, []string{"always", "x", "open"}},
		{"manual", []int{1, 2}, []string{"always", "closed"}},
		{"auto", []int{-1, 2, 3}, []string{"always", "closed", "open"}},
		{"manual", []int{1, 2, 3}, []string{"always"}},
		{"custom", []int{1, 2, 3}, []string{"always", "closed", "open"}},
	} {
		if tb.ValidStrategy(s) {
			t.Fatalf("accepted %+v", s)
		}
	}
	for _, edit := range []func(r *battleConfig){
		func(r *battleConfig) { r.Spells[0].Target = "fallen" },
		func(r *battleConfig) { r.Channel.Initial = r.Channel.Cap + 1 },
		func(r *battleConfig) { r.Intents[0].Turns = 0 },
		func(r *battleConfig) { r.Presets[0].Skills[0] = 0 },
		func(r *battleConfig) { r.Conditions[0].Key = "other" },
	} {
		tbl := ledgerTables(t)
		edit(&tbl.Battle)
		if tbl.Restore() == nil {
			t.Fatal("accepted invalid channel config")
		}
	}
}

func TestOrderedSpells(t *testing.T) {
	tb := ledgerTables(t)
	plan := Strategy{"auto", []int{1, 2, 3}, []string{"always", "always", "always"}}
	run := func() Battle {
		b, err := tb.SimulateStrategy("ordered", tb.Progression.Starters, nil, 0, 0, nil, 1, plan, nil)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	b := run()
	if b.Events[1].Channel.Cast.Skill != 1 || b.Events[1].Tactic.ArmorBreak != 80 || b.Events[2].Tactic.ArmorBreak != 80 || b.Events[3].Tactic.ArmorBreak != 68 {
		t.Fatal("armor spell duration or cap")
	}
	plan.Skills[0], plan.Skills[1] = 2, 1
	b = run()
	if b.Events[1].Channel.Cast.Skill != 2 || b.Events[1].Tactic.ResistBreak != 20 || b.Events[2].Tactic.ResistBreak != 60 || b.Events[3].Tactic.ResistBreak != 40 {
		t.Fatal("resist priority or duration")
	}
	plan.Skills, plan.Rules = []int{4, 5, 6}, []string{"open", "open", "always"}
	b = run()
	baseline := tb.Simulate("normal", tb.Progression.Starters, nil, 0, 0, nil)
	if b.Events[2].Channel.Cast.Skill != 4 || b.Events[2].Hits[0].Damage <= baseline.Events[2].Hits[0].Damage {
		t.Fatal("rend did not add damage")
	}
}

func TestControlAndShield(t *testing.T) {
	tb := ledgerTables(t)
	tb.Battle.Channel.Initial = 100
	tb.Battle.Lords[0].Rage = tb.Battle.RageMax
	play := func(id int) Battle {
		b, err := tb.SimulateStrategy("control", tb.Progression.Starters, nil, 0, 2, nil, 1, Strategy{"auto", []int{id, 1, 2}, []string{"always", "fallen", "fallen"}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	silenced := play(8)
	if a := silenced.Events[3]; a.Hero != -1 || a.Kind != "normal" || a.Rage != 0 || !a.Channel.Intent.Countered {
		t.Fatal("silence did not drain and redirect ultimate", a)
	}
	delayed := play(9)
	if delayed.Events[4].Hero != -1 || delayed.Events[3].Hero != 10006 || delayed.Events[7].Hero != -1 || delayed.Events[8].Hero != 10006 {
		t.Fatal("delay must move only this round's action to the end")
	}
	shield := play(10)
	first := shield.Events[3]
	var absorbed, damage int
	for _, h := range first.Hits {
		absorbed += h.Absorbed
		damage += h.Damage
	}
	if first.Hero != -1 || absorbed != shield.Units[1].HP/5 || damage != shield.Units[1].HP || first.Hits[len(first.Hits)-1].HP != 0 {
		t.Fatal("shield damage was not charged exactly once", first)
	}
}

func TestSpellResources(t *testing.T) {
	tb := ledgerTables(t)
	w := tb.Battle.Wards[0]
	units := tb.lineup(w.Team, w.Cells, 9000, 0)
	c := newChannel(tb, units[:4], units[4:], 0, 0, nil, presetStrategy(tb, "manual", 7, 8, 15), nil)
	p := c.owner
	owner, foe := &units[0], &units[4]
	q := []*Unit{owner, foe, &units[1]}
	cast := func(id int) {
		c.mana = 100
		c.cast(1, q, Command{Skill: id, Target: owner.ID})
	}
	owner.HP = 0
	cast(15)
	if owner.HP != 700 || owner.Rage != 50 || c.mana != 0 || c.ready[15] <= tb.Battle.RoundLimit {
		t.Fatal("revive failed")
	}
	cast(11)
	if owner.HP != 1060 || units[1].HP != p.maxHP[units[1].ID] {
		t.Fatal("heal amount or clamp")
	}
	cast(6)
	if owner.Rage != 90 || units[1].Rage != 60 {
		t.Fatal("party rage")
	}
	p.marks[owner.ID] = 2
	cast(13)
	if p.marked() {
		t.Fatal("cleanse failed")
	}
	cast(3)
	if c.status(w.Team, 0, 1).Weaken != 25 {
		t.Fatal("weaken failed")
	}
	cast(5)
	cast(14)
	a := c.status(w.Team, 0, 1)
	before := a.Armor
	_, mod := c.prepare(tb, 1, owner, foe, a, nil)
	if a.Armor*2 < before || a.Armor*2 > before+1 || mod.factor != 1.4 {
		t.Fatal("pierce or outgoing gamble", a, mod)
	}
	_, mod = c.prepare(tb, 1, foe, owner, a, nil)
	if mod.factor != 1.2 {
		t.Fatal("incoming gamble", mod)
	}
	foe.Rage = 100
	cast(8)
	for i := 0; i < 3; i++ {
		if targets := c.targets(tb.Battle.Spells[8], q, a); targets != nil {
			t.Fatal("control immunity expired early")
		}
		c.finish(&Attack{Channel: &Channel{}}, foe, owner, mod)
	}
	if targets := c.targets(tb.Battle.Spells[8], q, a); targets == nil {
		t.Fatal("control immunity never expired")
	}
}

func TestRegionalIntentAndCounter(t *testing.T) {
	tb := ledgerTables(t)
	for region, w := range tb.Battle.Wards {
		initial := tb.lineup(w.Team, w.Cells, 9000, region)
		c := newChannel(tb, initial[:4], initial[4:], region, 0, nil, presetStrategy(tb, "manual", 1, 3, 13), nil)
		rule := c.encounter.intent
		if c.forecast(1, c.status(w.Team, region, w.Spirit)).Active {
			t.Fatal("premature intent", rule.Name)
		}
		hero, lord := &initial[0], &initial[4]
		a := c.status(w.Team, region, w.Spirit)
		target := c.rules.bossTarget(lord, c.owner.units, a)
		round := 1
		counter := 3
		switch rule.Effect {
		case "ice":
			round, counter = rule.Turns, 1
		case "burn":
			c.owner.marks[target.ID] = rule.Turns - 1
			counter = 10
		case "thunder":
			c.encounter.strikes = rule.Turns
		case "fury":
			lord.HP = 4500
		case "charm":
			c.encounter.moves = rule.Turns - 1
			counter = 13
		}
		before := a.Armor
		channel, m := c.prepare(tb, round, lord, target, a, nil)
		if !channel.Intent.Active || channel.Intent.Countered || channel.Intent.ID != region+1 {
			t.Fatal("missing forecast", rule.Name, channel.Intent)
		}
		switch rule.Effect {
		case "ice":
			if a.Armor != before+rule.Value {
				t.Fatal("ice missing")
			}
		case "charm":
			c.resolveIntent(&Attack{Channel: channel}, lord, target)
			hero = c.owner.unit(channel.Intent.Target)
			if hero == nil || !c.owner.marked() {
				t.Fatal("charm missing")
			}
			_, hit := c.prepare(tb, round, hero, lord, a, nil)
			if hit.factor != pct(100-rule.Value) {
				t.Fatal("charm ignored")
			}
		default:
			if m.factor != pct(100+rule.Value) {
				t.Fatal("missing damage modifier", rule.Name)
			}
		}
		c.mana = 100
		c.cast(round, nil, Command{Skill: counter})
		a = c.status(w.Team, region, w.Spirit)
		if rule.Effect == "charm" {
			_, hit := c.prepare(tb, round, hero, lord, a, nil)
			if c.owner.marked() || hit.factor != 1 {
				t.Fatal("uncleansed charm")
			}
		} else {
			channel, m = c.prepare(tb, round, lord, target, a, nil)
			if !channel.Intent.Countered || m.factor != 1 || a.Armor > before {
				t.Fatal("failed counter", rule.Name)
			}
		}
	}
}

func TestStrategyTimelines(t *testing.T) {
	tb := ledgerTables(t)
	for region, w := range tb.Battle.Wards {
		for tier := range tb.Abyss.Tiers {
			loadouts := [][]int{tb.Battle.Intents[region].Skills}
			for _, p := range tb.Battle.Presets {
				loadouts = append(loadouts, p.Skills)
			}
			for i, ids := range loadouts {
				s := presetStrategy(tb, "auto", ids...)
				b, err := tb.SimulateStrategy("presets", w.Team, w.Cells, region, tier, nil, w.Spirit, s, nil)
				if err != nil || b.Decision != nil || b.Strategy == nil || b.Reason == "pending" {
					t.Fatal("unfinished auto", region, i, err)
				}
				if i == 0 && tier == 0 {
					t.Logf("%s: %s after %dms", tb.Battle.Lords[region].Name, b.Reason, b.DurationMs)
				}
				mana, castRound := tb.Battle.Channel.Initial, 0
				for _, a := range b.Events {
					ch := a.Channel
					if ch == nil || len(ch.State) != len(b.Units) || ch.Intent.ID != region+1 {
						t.Fatal("missing channel")
					}
					if cast := ch.Cast; cast != nil {
						if castRound == a.Round {
							t.Fatal("multiple spells in one round")
						}
						castRound = a.Round
						mana -= tb.Battle.Spells[cast.Skill-1].Cost
						if mana < 0 {
							t.Fatal("spent unavailable mana")
						}
					}
					if a.Hero > 0 {
						mana = min(tb.Battle.Channel.Cap, mana+tb.Battle.Channel.Gain)
					}
					if ch.Mana != mana {
						t.Fatal("incorrect mana")
					}
					var hp, shield int
					for _, u := range ch.State {
						if u.ID == a.Target {
							hp, shield = u.HP, u.Shield
						}
					}
					for _, h := range a.Hits {
						hp -= h.Damage
						shield -= h.Absorbed
						if h.HP != hp || hp < 0 || shield < 0 || h.Damage+h.Absorbed <= 0 {
							t.Fatal("bad health or shield", h)
						}
					}
				}
			}
		}
	}
}

// Simulate the client echo verifier. Rend is a single command even if the
// first direct hit has a paired shadow. It must not duplicate mana or bonus.
func TestRendMirror(t *testing.T) {
	tb := ledgerTables(t)
	s := presetStrategy(tb, "manual", 4, 14, 15)
	kits := map[int]Bonus{10010: {Effects: []Technique{{Mode: "echo"}}}}
	b, err := tb.SimulateStrategy("mirror", tb.Progression.Starters, nil, 0, 0, kits, 1, s, []Command{{Skill: 4}})
	if err != nil {
		t.Fatal(err)
	}
	a := b.Events[2]
	if a.Hero != 10010 || a.Channel.Cast == nil || a.Channel.Cast.Skill != 4 || a.Channel.Mana != 10 || len(a.Hits) != 2 {
		t.Fatal("missing mirror or duplicate income", a)
	}
	hit, echo := a.Hits[0], a.Hits[1]
	if echo.Kind != "jade" || echo.FX != "echo" || echo.At != hit.At || echo.Damage != min(hit.HP, hit.Damage) || echo.HP != hit.HP-echo.Damage {
		t.Fatal("mirror diverged", a)
	}
	base := tb.Simulate("reference", tb.Progression.Starters, nil, 0, 0, kits)
	extra := hit.Damage + echo.Damage - 2*base.Events[2].Hits[0].Damage
	cap := min(float64(b.HP*tb.Battle.Spells[3].Value/100), tb.Progression.AttackBase*tb.Battle.AttackScale*float64(tb.Battle.Spells[3].Extra))
	if diff := float64(extra) - cap; diff > 1 || diff < -2 {
		t.Fatal("rend exceeded or fell below single budget", extra, cap)
	}
}

// Exercise a late, targeted command with the exact network round trip. A
// fallen fighter can be chosen only after the spell is funded, once per run.
func TestManualReviveTimeline(t *testing.T) {
	tb := ledgerTables(t)
	s := presetStrategy(tb, "manual", 15, 14, 4)
	var cmds []Command
	var previous Battle
	revived := 0
	for step := 0; step <= tb.Battle.RoundLimit*5; step++ {
		b, err := tb.SimulateStrategy("late", tb.Progression.Starters, nil, 3, 2, nil, 1, s, cmds)
		if err != nil {
			t.Fatal(err)
		}
		n := len(previous.Events)
		if n >= len(b.Events) || n > 0 && !reflect.DeepEqual(previous.Events, b.Events[:n]) {
			t.Fatal("a committed event changed")
		}
		if n > 0 && cmds[len(cmds)-1].Skill == 15 {
			a := b.Events[n]
			if a.Channel.Cast == nil || a.Channel.Cast.Skill != 15 || a.Channel.Mana > tb.Battle.Channel.Gain {
				t.Fatal("revival did not consume the full cost")
			}
			for i, u := range a.Channel.State {
				if u.ID == revived && (u.HP != b.Units[i].HP*35/100 || u.Rage != 50) {
					t.Fatal("invalid revival", u)
				}
			}
		}
		if b.Decision == nil {
			if revived == 0 {
				t.Fatal("no revival window reached")
			}
			return
		}
		cmd := Command{}
		for _, opt := range b.Decision.Choices {
			if opt.Skill == 15 {
				if revived != 0 || b.Decision.Mana != 100 {
					t.Fatal("illegal revival window")
				}
				revived = opt.Targets[0]
				cmd = Command{Skill: 15, Target: revived}
			}
		}
		cmds = append(cmds, cmd)
		raw, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		previous = Battle{}
		if err = json.Unmarshal(raw, &previous); err != nil {
			t.Fatal(err)
		}
	}
	t.Fatal("manual replay never terminated")
}

func TestStoredRageSpellTargets(t *testing.T) {
	tb := ledgerTables(t)
	w := tb.Battle.Wards[0]
	units := tb.lineup(w.Team, w.Cells, 9000, 0)
	c := newChannel(tb, units[:4], units[4:], 0, 0, nil, Strategy{}, nil)
	r := &tb.Battle
	drum, gift := r.Spells[5], r.Spells[6]
	for i := range c.owner.units {
		c.owner.units[i].Rage = r.RageMax
	}
	first := &units[0]
	first.Rage = 2*r.RageMax - gift.Value
	if len(c.targets(drum, nil, nil)) != 1 || len(c.targets(gift, nil, nil)) != len(w.Team) {
		t.Fatal("already charged allies unavailable")
	}
	c.mana = r.Channel.Cap
	c.cast(1, nil, Command{Skill: gift.ID, Target: first.ID})
	c.cast(2, nil, Command{Skill: drum.ID})
	if first.Rage != 2*r.RageMax+drum.Value || units[1].Rage != r.RageMax+drum.Value {
		t.Fatal("gift or drum discarded surplus rage")
	}
	// The same choices weren't legal in a pending pre-carry battle.
	r.CarryRage = false
	for i := range c.owner.units {
		c.owner.units[i].Rage = r.RageMax
	}
	if len(c.targets(drum, nil, nil)) != 0 || len(c.targets(gift, nil, nil)) != 0 {
		t.Fatal("legacy decision gained new targets")
	}
	first.Rage--
	c.cast(3, nil, Command{Skill: gift.ID, Target: first.ID})
	if first.Rage != r.RageMax {
		t.Fatal("legacy command exceeded its original cap")
	}
}
