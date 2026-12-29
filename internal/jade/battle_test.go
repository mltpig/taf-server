package jade

import (
	"cmp"
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

func TestAbyssProgression(t *testing.T) {
	tables := ledgerTables(t)
	// Isolate the equipment progression and animation budgets from the new
	// regional counters. Vary the boss (including its hit count) while
	// holding the defenses and ward condition at the opening region.
	for i := range tables.Battle.Wards {
		tables.Battle.Wards[i] = tables.Battle.Wards[0]
	}
	for _, stage := range []struct {
		name         string
		grade, level int
		want         [3]string
	}{
		{"initial", -1, 0, [3]string{"kill", "wipe", "wipe"}},
		{"basic", 0, 0, [3]string{"kill", "kill", "kill"}},
		{"advanced", 2, 5, [3]string{"kill", "kill", "kill"}},
		{"max", len(tables.Jade.Grades) - 1, len(tables.Jade.Cost), [3]string{"kill", "kill", "kill"}},
	} {
		team := tables.Progression.Starters
		var cells []int
		if stage.grade >= 0 {
			team, cells = tables.Battle.Wards[0].Team, tables.Battle.Wards[0].Cells
		}
		d := tables.Fresh()
		if stage.grade >= 0 {
			for _, id := range team {
				for slot := range tables.Jade.Slots {
					// Reproducible equipment without relying on random substats.
					x := Jade{Owner: id, Set: 0, Slot: slot, Grade: stage.grade, Level: stage.level}
					for n := 0; n < tables.Jade.Grades[stage.grade].Sub; n++ {
						x.Sub = append(x.Sub, n)
						x.Roll = append(x.Roll, tables.Jade.Boost)
					}
					x.Roll[slot%len(x.Roll)] += (x.Level / tables.Jade.BoostEvery) * tables.Jade.Boost
					d.add(x)
				}
			}
		}
		kits := tables.Bonuses(d)
		for tier := range tables.Abyss.Tiers {
			b := tables.Simulate("test", team, cells, 0, tier, kits)

			t.Logf("%s tier %d %s %dms %d rounds %d actions", stage.name, tier, b.Reason, b.DurationMs, b.Events[len(b.Events)-1].Round, len(b.Events))
			if stage.grade < 0 && tier == 0 && (b.DurationMs != 18300 || len(b.Events) != 22) {
				t.Error("starter timing")
			}
			if want := stage.want[tier]; want != "" && b.Reason != want {
				t.Errorf("%s tier %d: got %s, want %s", stage.name, tier, b.Reason, want)
			}
			for region := range tables.Abyss.Regions {
				got := tables.Simulate("test", team, cells, region, tier, kits)
				checkReplay(t, tables, got)
				if got.Reason != b.Reason || got.DurationMs != b.DurationMs || len(got.Events) != len(b.Events) {
					t.Fatalf("%s region %d tier %d changed result", stage.name, region, tier)
				}
				for i, a := range b.Events {
					cast := got.Events[i]
					end, other := a.Hits[len(a.Hits)-1], cast.Hits[len(cast.Hits)-1]
					if a.Hero != cast.Hero || a.Target != cast.Target || a.Kind != cast.Kind || end.HP != other.HP || end.HP > 0 && end.Rage != other.Rage {
						t.Fatalf("%s region %d tier %d diverged at action %d", stage.name, region, tier, i)
					}
				}
			}
		}
	}
}

func TestRegionalUltimates(t *testing.T) {
	tables := ledgerTables(t)
	r := tables.Battle
	want := []struct {
		name, skin, skill, fx string
		beats                 int
		ranged                bool
	}{
		{"共工", "gonggong", "怒决天河", "river", 4, true},
		{"毕方", "bifang", "焚羽燎原", "wildfire", 5, true},
		{"夔牛", "kui", "震鼓崩霄", "storm", 2, false},
		{"刑天", "lord", "干戚裂岳", "venom", 3, false},
		{"九尾狐", "jiuwei", "九尾夺魄", "chord", 3, true},
	}
	if len(r.Lords) != len(want) {
		t.Fatal("incorrect number of regions")
	}
	for region, w := range want {
		e := r.Lords[region]
		if e.Name != w.name || e.Skin != w.skin || e.Ultimate != w.skill || e.Beats != w.beats || (e.Role == "ranged") != w.ranged {
			t.Fatalf("wrong identity in region %d: %+v", region, e)
		}
		for tier, total := range []int{750, 900, 1125} {
			boss, target := Unit{ID: -1, Rage: r.RageMax}, Unit{ID: 1, HP: 2000}
			a := tables.action(&boss, &target, nil, 1, 0, region, tier, Bonus{}, nil, nil, nil)
			if len(a.Hits) != w.beats || target.HP != 2000-total || target.Rage != 15 {
				t.Fatal("incorrect ultimate budget", w.name, tier, a)
			}
			for j, h := range a.Hits {
				if h.At != 510+290*j/(w.beats-1) || h.FX != w.fx || h.Kind != "ultimate" {
					t.Fatal("incorrect regional hit", w.name, tier, h)
				}
			}
		}
	}
}

// Replay the public report in order without sharing the simulation state.
func checkReplay(t *testing.T, tables *Tables, b Battle) map[string]bool {
	t.Helper()
	r := tables.Battle
	if !r.ValidSpirit(b.Spirit) || b.Mode != "turn" || len(b.Units) != len(b.Team)+1 || len(b.Events) == 0 || b.RageMax != r.RageMax || b.RoundLimit != r.RoundLimit || len(b.Cells) != len(b.Team) || !tables.ValidCells(b.Cells) {
		t.Fatal("incomplete battle")
	}
	state := map[int]Unit{}
	for i, u := range b.Units {
		if u.Name == "" || u.Skin == "" || u.Ultimate == "" || u.HP <= 0 || u.Speed <= 0 || u.Rage < 0 {
			t.Fatalf("invalid unit %+v", u)
		}
		if i < len(b.Team) {
			s := r.Skills[u.ID]
			if u.ID != b.Team[i] || u.Cell != b.Cells[i] || u.Ranged != (s.Role == "ranged") || u.Speed != s.Speed || u.HP != s.HP || u.Rage != s.Rage {
				t.Fatal("invalid hero", u)
			}
		} else {
			e := r.Lords[b.Region]
			if u.ID != -1 || u.Name != e.Name || u.Ultimate != e.Ultimate || u.Skin != e.Skin || u.Cell != e.Cell || u.Ranged != (e.Role == "ranged") || u.Speed != e.Speed || u.Rage != e.Rage {
				t.Fatal("invalid enemy", u)
			}
		}
		state[u.ID] = u
	}
	if state[-1].HP != b.HP {
		t.Fatal("wrong initial boss health")
	}
	order := slices.Clone(b.Units)
	slices.SortStableFunc(order, func(a, b Unit) int { return cmp.Compare(b.Speed, a.Speed) })
	kinds := map[string]bool{}
	at, index := 0, 0
	reason := "limit"
rounds:
	for round := 1; round <= b.RoundLimit; round++ {
		for _, unit := range order {
			actor := state[unit.ID]
			if actor.HP <= 0 {
				continue
			}
			if index >= len(b.Events) {
				t.Fatalf("missing action in round %d by %d", round, actor.ID)
			}
			a := b.Events[index]
			index++
			if a.Tactic == nil || a.Round != round || a.At != at || a.Hero != actor.ID || len(a.Hits) == 0 || a.Hero*a.Target >= 0 {
				t.Fatal("invalid turn order", a)
			}
			kind, first, end := "normal", at+r.NormalHitMs, at+r.NormalMs
			if actor.Rage >= r.RageMax {
				kind, first, end = "ultimate", at+r.UltimateHitMs, at+r.UltimateMs
				actor.Rage -= b.RageMax
			} else {
				actor.Rage += r.RageAttack
			}
			if a.End != end || a.Kind != kind || a.Rage != actor.Rage {
				t.Fatal("incorrect cast", a)
			}
			state[actor.ID] = actor
			target := state[a.Target]
			last := first
			for j, h := range a.Hits {
				if h.Target != target.ID || h.At < last || h.At > end-r.RecoverMs || h.Damage <= 0 || !validFX(h.FX) || j == 0 && (h.Kind != kind || h.At != first) {
					t.Fatal("invalid hit", h)
				}
				last = h.At
				target.HP -= h.Damage
				gain := r.RageHit
				if h.Kind == "jade" && r.JadeTriggers != nil && !r.JadeTriggers[b.Tier] {
					gain = 0
				}
				if actor.ID < 0 && kind == "ultimate" {
					gain = portion(3*r.RageHit, j, r.Lords[b.Region].Beats)
				}
				target.Rage += gain
				if target.HP < 0 || h.HP != target.HP || h.Rage != target.Rage {
					t.Fatal("incorrect hp or rage", h)
				}
				kinds[h.Kind] = true
			}
			state[target.ID] = target
			at = end
			if state[-1].HP == 0 {
				reason = "kill"
				break rounds
			}
			if !slices.ContainsFunc(b.Team, func(id int) bool { return state[id].HP > 0 }) {
				reason = "wipe"
				break rounds
			}
		}
	}
	if index != len(b.Events) || b.DurationMs != at || b.Win != (reason == "kill") || b.Reason != reason {
		t.Fatal("invalid final state", b.Reason)
	}
	return kinds
}

func TestAllPublishedHeroes(t *testing.T) {
	tables := ledgerTables(t)
	for id := range tables.Roster {
		if !tables.Published(id) {
			continue
		}
		team := []int{id}
		for _, other := range tables.Progression.Starters {
			if other != id && len(team) < len(tables.Abyss.Seats) {
				team = append(team, other)
			}
		}
		if !tables.ValidTeam(team, 0, 0) {
			t.Fatalf("invalid team for %d", id)
		}
		b := tables.Simulate("roster", team, nil, 0, 0, nil)
		checkReplay(t, tables, b)
		if !slices.ContainsFunc(b.Events, func(a Attack) bool { return a.Hero == id }) {
			t.Fatalf("no action taken by hero %d", id)
		}
	}
}

func TestBattleTimeline(t *testing.T) {
	tables := ledgerTables(t)
	team := tables.Progression.Starters
	d := tables.Fresh()
	for slot := range tables.Jade.Slots {
		x := tables.Jade.roll(1, slot, 2)
		x.Owner = team[0]
		d.add(x)
	}
	kits := tables.Bonuses(d)
	for region, area := range tables.Abyss.Regions {
		b := tables.Simulate("battle", team, nil, region, 0, kits)
		chapter := tables.Chapters[area.Chapter-1]
		if b.BossID != chapter.Cast[3] || b.HP != tables.Abyss.Tiers[0].HP {
			t.Fatal("incorrect boss")
		}
		kinds := checkReplay(t, tables, b)
		if len(kinds) != 4 || !kinds["jade"] || !kinds["combo"] || !kinds["ultimate"] || !kinds["normal"] {
			t.Fatal(kinds)
		}
		if !reflect.DeepEqual(b, tables.Simulate("battle", team, nil, region, 0, kits)) {
			t.Fatal("non-deterministic replay")
		}
	}
}

func TestBattleOverrides(t *testing.T) {
	tables := ledgerTables(t)
	team := tables.Progression.Starters
	tables.Battle.RoundLimit = 1
	for id, s := range tables.Battle.Skills {
		s.Speed = 220
		s.Rage = tables.Battle.RageMax
		tables.Battle.Skills[id] = s
	}
	b := tables.Simulate("test", team, nil, 0, 2, nil)
	checkReplay(t, tables, b)
	if b.Reason != "limit" {
		t.Fatal("round limit ignored")
	}
	for i, id := range team {
		if b.Events[i].Hero != id || b.Events[i].Kind != "ultimate" {
			t.Fatal("same-speed order or starting rage ignored")
		}
	}
	tables.Battle.RoundLimit = 0
	if err := tables.validate(); err == nil {
		t.Fatal("accepted zero rounds")
	}
	tables.Battle.RoundLimit = 1
	tables.Battle.NormalHitMs = tables.Battle.NormalMs
	if err := tables.validate(); err == nil {
		t.Fatal("impossible animation timing accepted")
	}
}

func TestBattleEffectsAndPartners(t *testing.T) {
	tables := ledgerTables(t)
	pair := tables.Progression.Pairs[0]
	move := tables.Jade.Sets[0].Effects[0]
	move.CooldownRounds, move.Cooldown = 0, 5 // Simulate a pre-round-cooldown snapshot.
	kit := Bonus{Effects: []Technique{move}}
	heroes := []Unit{{ID: pair[0], HP: 100}, {ID: pair[1], HP: 100}}
	boss := Unit{ID: -1, HP: 1_000_000}
	ready := []int{0}
	run := func(at int) map[string]int {
		heroes[0].Rage = tables.Battle.RageMax
		a := tables.action(&heroes[0], &boss, heroes, 1, at, 0, 0, kit, ready, nil, nil)
		counts := map[string]int{}
		for _, h := range a.Hits {
			counts[h.Kind]++
		}
		return counts
	}
	if hit := run(0); hit["combo"] < 1 || hit["jade"] != move.Beats {
		t.Fatal("incorrect bonus effects", hit)
	}
	heroes[1].HP = 0
	if hit := run(4000); hit["combo"] != 0 || hit["jade"] != 0 {
		t.Fatal("inactive partner or cooling jade triggered", hit)
	}
	if hit := run(5000); hit["jade"] != move.Beats {
		t.Fatal("jade cooldown did not expire", hit)
	}
	boss.HP = 1
	heroes[1].HP = 100
	if hits := run(10000); hits["ultimate"] != 1 || len(hits) != 1 || ready[0] > 11000 {
		t.Fatal("lethal hit must stop combo and jade effects", hits)
	}
}

func TestAbyssInkDouble(t *testing.T) {
	tables := ledgerTables(t)
	team := tables.Progression.Starters
	// Activate an actual set through the inventory instead of hardcoding its index.
	d := tables.Fresh()
	for set, row := range tables.Jade.Sets {
		if row.Effects[0].Mode == "echo" {
			for slot := range tables.Jade.Thresholds[1] {
				x := tables.Jade.roll(set, slot, 0)
				x.Owner = team[0]
				d.add(x)
			}
			break
		}
	}
	kits := tables.Bonuses(d)
	b := tables.Simulate("ink", team, nil, 0, 1, kits)
	checkReplay(t, tables, b)
	for _, u := range b.Units {
		if u.Echo != (u.ID == team[0]) {
			t.Fatal("wrong shadow owner", u)
		}
	}
	// Duplicate sources still yield one shadow. Other set, combo and rage
	// effects must be identical to a cast without it.
	other := tables.Jade.Sets[0].Effects[0]
	kit := kits[team[0]]
	kit.Effects = append(kit.Effects, kit.Effects[0], other)
	pair := tables.Progression.Pairs[0]
	for id := range tables.Battle.Skills {
		for _, rage := range []int{0, tables.Battle.RageMax} {
			play := func(shadow bool, hp int) Attack {
				h := Unit{ID: id, HP: 100, Rage: rage, Echo: shadow}
				foe := Unit{ID: -1, HP: hp}
				effects := kit
				if !shadow {
					effects.Effects = []Technique{other}
				}
				return tables.action(&h, &foe, []Unit{h, {ID: pair[1], HP: 100}}, 1, 100, 0, 0, effects, make([]int, len(effects.Effects)), nil, nil)
			}
			base, doubled := play(false, 1_000_000), play(true, 1_000_000)
			if base.Rage != doubled.Rage || base.End != doubled.End {
				t.Fatal("shadow spent extra time or rage", id)
			}
			i := 0
			for _, h := range base.Hits {
				first := doubled.Hits[i]
				if h.Kind != first.Kind || h.Damage != first.Damage || h.At != first.At || h.Target != first.Target {
					t.Fatal("incorrect owner event", h, first)
				}
				i++
				if h.Kind != base.Kind {
					continue
				}
				copy := doubled.Hits[i]
				if copy.Kind != "jade" || copy.FX != "echo" || copy.At != first.At || copy.Target != first.Target ||
					copy.Damage != first.Damage || copy.HP != first.HP-first.Damage {
					t.Fatal("incorrect double", first, copy)
				}
				i++
			}
			if i != len(doubled.Hits) {
				t.Fatal("extra set or combo hit", doubled)
			}
			if a := play(true, 1); len(a.Hits) != 1 || a.Hits[0].HP != 0 {
				t.Fatal("duplicate hit after lethal", a)
			}
			if a := play(true, base.Hits[0].Damage+1); len(a.Hits) != 2 || a.Hits[1].Damage != 1 || a.Hits[1].HP != 0 {
				t.Fatal("shadow overkill or target change", a)
			}
		}
	}
}

func TestTargeting(t *testing.T) {
	r := ledgerTables(t).Battle
	actor := Unit{Cell: 4}
	enemies := []Unit{{ID: 1, Cell: 3, HP: 1}, {ID: 2, Cell: 7, HP: 1}, {ID: 3, Cell: 5, HP: 1}, {ID: 4, Cell: 2, HP: 1}}
	for _, expected := range []int{3, 1, 4, 2} {
		u := r.target(&actor, enemies)
		if u == nil || u.ID != expected {
			t.Fatalf("target=%v want=%d", u, expected)
		}
		u.HP = 0
	}
	actor.Cell = 2
	if r.target(&actor, []Unit{{ID: 1, HP: 1, Cell: 8}, {ID: 2, HP: 1, Cell: 3}}).ID != 2 {
		t.Fatal("skipped nearest row")
	}
	if r.target(&Unit{Cell: 3}, []Unit{{ID: 1, HP: 1, Cell: 6}, {ID: 2, HP: 1, Cell: 0}}).ID != 1 {
		t.Fatal("tie must use lineup order")
	}
}

func TestLordUltimateTargeting(t *testing.T) {
	r := ledgerTables(t).Battle
	lord := Unit{ID: -1, Cell: 4, Rage: r.RageMax}
	heroes := []Unit{
		{ID: 10001, Cell: 6, HP: 1}, {ID: 10007, Cell: 0, HP: 1},
		{ID: 10010, Cell: 3, HP: 1}, {ID: 10002, Cell: 5, HP: 1},
	}
	// A guard outside seat 1 cannot intercept, nor can a rear-line caster
	// standing on that seat. Ignore both, even in the lord's own lane.
	heroes[2].Cell, heroes[3].Cell = 5, 4
	var unguarded Tactic
	if got := r.bossTarget(&lord, heroes, &unguarded); got != &heroes[0] || unguarded.Guard {
		t.Fatal("unguarded ultimate failed to reach the back line", got)
	}
	heroes[2].Cell, heroes[3].Cell = 3, 5
	// The sentinel intercepts, then the rearmost column wins in order of
	// lane distance. Ties go to the first living hero in lineup order.
	for _, i := range []int{3, 2, 0, 1} {
		var tactic Tactic
		got := r.bossTarget(&lord, heroes, &tactic)
		if got != &heroes[i] || tactic.Guard != (i == 3) {
			t.Fatalf("target %v guard %t, wanted hero %d", got, tactic.Guard, heroes[i].ID)
		}
		got.HP = 0
	}
}

func TestWipeAndLethalHits(t *testing.T) {
	tables := ledgerTables(t)
	e := &tables.Battle.Lords[0]
	e.Speed = 1000
	e.Damage = 1_000_000
	e.Normal = e.Damage
	e.Rage = tables.Battle.RageMax
	b := tables.Simulate("wipe", tables.Progression.Starters, nil, 0, 0, nil)
	checkReplay(t, tables, b)
	if b.Reason != "wipe" {
		t.Fatal("party wipe must end the battle immediately")
	}
	for _, a := range b.Events {
		if a.Hero < 0 && len(a.Hits) != 1 {
			t.Fatal("multi-hit attack switched target after a kill", a)
		}
	}
}

func TestFormationAgainstLord(t *testing.T) {
	tables := ledgerTables(t)
	for _, cells := range [][]int{{}, {0, 1, 2}, {0, 1, 2, 3, 4}, {0, 1, 2, 2}, {0, 1, 2, 9}, {0, 1, 2, -1}} {
		if tables.ValidCells(cells) {
			t.Fatal("invalid formation allowed", cells)
		}
	}
	team := tables.Progression.Starters
	b := tables.Simulate("test", team, nil, 0, 0, nil)
	if !slices.Equal(b.Cells, tables.Battle.DefaultCells) {
		t.Fatal("missing default formation")
	}
	engage := map[int]int{}
	ult := map[int]bool{}
	combo := map[int]bool{}
	for _, a := range b.Events {
		if a.Round == 1 {
			engage[a.Hero] = a.Target
		}
		if a.Kind == "ultimate" {
			ult[a.Hero] = true
		}
		for _, h := range a.Hits {
			if h.Kind == "combo" {
				combo[a.Hero] = true
			}
		}
	}
	if engage[team[0]] != -1 || engage[team[1]] != -1 || engage[team[2]] != -1 || engage[team[3]] != -1 || engage[-1] != team[3] {
		t.Fatal("same-row or front-column preference lost", engage)
	}
	for _, id := range append(slices.Clone(team), -1) {
		if !ult[id] {
			t.Fatal("starter battle never cast ultimate", id)
		}
	}
	if !combo[team[0]] || !combo[team[2]] {
		t.Fatal("starter pair missing", combo)
	}
	for _, tc := range []struct {
		cells []int
		front int
	}{
		{[]int{0, 1, 2, 4}, 3}, {[]int{8, 5, 7, 6}, 1},
		{[]int{3, 6, 4, 8}, 2}, {[]int{5, 3, 6, 2}, 0},
	} {
		custom := tables.Simulate("test", team, tc.cells, 0, 0, nil)
		checkReplay(t, tables, custom)
		first := slices.IndexFunc(custom.Events, func(a Attack) bool { return a.Hero == -1 })
		if !slices.Equal(custom.Cells, tc.cells) || first < 0 || custom.Events[first].Target != team[tc.front] {
			t.Fatalf("formation ignored %v", tc.cells)
		}
	}
}

// Four distinct slots on a 3×3 board have only 3,024 permutations.
// Check every starter formation, including empty rows and stacked columns.
func TestStarterFormations(t *testing.T) {
	tables := ledgerTables(t)
	side := len(tables.Battle.Columns) * len(tables.Battle.Lanes)
	team := tables.Progression.Starters
	wins := make([]int, len(tables.Abyss.Tiers))
	count := 0
	for n := 0; n < side*side*side*side; n++ {
		cells := []int{n % side, n / side % side, n / (side * side) % side, n / (side * side * side)}
		if !tables.ValidCells(cells) {
			continue
		}
		count++
		for tier := range wins {
			b := tables.Simulate("grid", team, cells, 0, tier, nil)
			checkReplay(t, tables, b)
			if b.Win {
				wins[tier]++
			}
		}
	}
	if count != 3024 || wins[0] == 0 || wins[2] != 0 {
		t.Fatalf("unexpected starter balance: %v wins across %d formations", wins, count)
	}
	t.Logf("starter wins by tier: %v of %d", wins, count)
}

func TestTwentyRoundCeiling(t *testing.T) {
	tb := ledgerTables(t)
	if tb.Battle.RoundLimit != 20 {
		t.Fatalf("configured round limit = %d", tb.Battle.RoundLimit)
	}
	// A defensive party that survives all twenty rounds without breaking armor.
	team := []int{10002, 10003, 10024, 10030}
	cells := []int{5, 1, 3, 6}
	battle := tb.SimulateWithSpirit("limit", team, cells, 0, 0, nil, 3)
	if battle.RoundLimit != 20 || battle.Reason != "limit" || battle.Win || battle.Events[len(battle.Events)-1].Round != 20 {
		t.Fatal("expected a completed twenty-round draw counted as a loss")
	}
	checkReplay(t, tb, battle)
	// A recommended party in the second tier can end by knockout after round five.
	w := tb.Battle.Wards[0]
	longer := tb.SimulateWithSpirit("win", w.Team, w.Cells, 0, 1, nil, w.Spirit)
	if !longer.Win || longer.Events[len(longer.Events)-1].Round <= 5 || longer.Events[len(longer.Events)-1].Round >= 20 {
		t.Fatal("expected a victory after the old ceiling")
	}
	checkReplay(t, tb, longer)
	// Existing five-round snapshots retain their exact limit and timeline.
	tb.Battle.RoundLimit = 5
	old := tb.SimulateWithSpirit("before", team, cells, 0, 0, nil, 3)
	tb.Battle.RoundLimit = 20
	raw, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := tb.Replay(raw)
	if err != nil || string(replayed) != string(raw) || old.Reason != "limit" || old.RoundLimit != 5 || !reflect.DeepEqual(old.Events, battle.Events[:len(old.Events)]) {
		t.Fatal("old report was extended or the first five rounds changed", err)
	}
}

func TestFourSeatRageCarry(t *testing.T) {
	tb := ledgerTables(t)
	r := &tb.Battle
	id := tb.Progression.Starters[0]
	h := r.Skills[id]
	h.Rage = 2 * r.RageMax
	r.Skills[id] = h
	r.Lords[0].Rage = 2*r.RageMax + 17
	if err := tb.Restore(); err != nil {
		t.Fatal(err)
	}
	b := tb.Simulate("carry", tb.Progression.Starters, nil, 0, 0, nil)
	checkReplay(t, tb, b)
	checkStoredUltimates(t, b, id)
}

// Both the hero and the boss must get exactly one ultimate per round
// while their extra rage, including any gains from hits, persists.
func checkStoredUltimates(t *testing.T, b Battle, hero int) {
	t.Helper()
	for _, actor := range []int{hero, -1} {
		var rounds []int
		for _, a := range b.Events {
			if a.Hero == actor && a.Round <= 2 {
				if a.Kind != "ultimate" || a.Round == 1 && a.Rage < b.RageMax {
					t.Fatalf("lost second ultimate: %+v", a)
				}
				rounds = append(rounds, a.Round)
			}
		}
		if !slices.Equal(rounds, []int{1, 2}) {
			t.Fatalf("actor %d ultimate rounds %v", actor, rounds)
		}
	}
}
