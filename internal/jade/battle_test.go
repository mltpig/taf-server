package jade

import (
	"cmp"
	"reflect"
	"slices"
	"testing"
)

func TestAbyssProgression(t *testing.T) {
	tables := ledgerTables(t)
	team := tables.Progression.Starters
	for _, stage := range []struct {
		name         string
		grade, level int
		want         [3]string
	}{
		{"initial", -1, 0, [3]string{"kill", "limit", "limit"}},
		{"basic", 0, 0, [3]string{"kill", "kill", ""}},
		{"advanced", 2, 5, [3]string{"kill", "kill", "kill"}},
	} {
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
		for tier := range tables.Abyss.Tiers {
			b := tables.Simulate("test", team, nil, 0, tier, tables.Bonuses(d))

			t.Logf("%s tier %d %s %dms %d rounds %d actions", stage.name, tier, b.Reason, b.DurationMs, b.Events[len(b.Events)-1].Round, len(b.Events))
			if stage.grade < 0 && tier == 0 && (b.DurationMs != 13500 || len(b.Events) != 16) {
				t.Error("starter timing")
			}
			if want := stage.want[tier]; want != "" && b.Reason != want {
				t.Errorf("expected %s", want)
			}
			checkReplay(t, tables, b)
		}
	}
}

// Replay the public report in order without sharing the simulation state.
func checkReplay(t *testing.T, tables *Tables, b Battle) map[string]bool {
	t.Helper()
	r := tables.Battle
	if b.Mode != "turn" || len(b.Units) != len(b.Team)+1 || len(b.Events) == 0 || b.RageMax != r.RageMax || b.RoundLimit != r.RoundLimit || len(b.Cells) != len(b.Team) || !tables.ValidCells(b.Cells) {
		t.Fatal("incomplete battle")
	}
	state := map[int]Unit{}
	for i, u := range b.Units {
		if u.Name == "" || u.Skin == "" || u.Ultimate == "" || u.HP <= 0 || u.Speed <= 0 || u.Rage < 0 || u.Rage > r.RageMax {
			t.Fatalf("invalid unit %+v", u)
		}
		if i < len(b.Team) {
			s := r.Skills[u.ID]
			if u.ID != b.Team[i] || u.Cell != b.Cells[i] || u.Ranged != (s.Role == "ranged") || u.Speed != s.Speed || u.HP != s.HP || u.Rage != s.Rage {
				t.Fatal("invalid hero", u)
			}
		} else {
			e := r.Lord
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
			if a.Round != round || a.At != at || a.Hero != actor.ID || len(a.Hits) == 0 || a.Hero*a.Target >= 0 {
				t.Fatal("invalid turn order", a)
			}
			kind, first, end := "normal", at+r.NormalHitMs, at+r.NormalMs
			if actor.Rage == r.RageMax {
				kind, first, end = "ultimate", at+r.UltimateHitMs, at+r.UltimateMs
				actor.Rage = 0
			} else {
				actor.Rage = min(b.RageMax, actor.Rage+r.RageAttack)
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
				target.Rage = min(b.RageMax, target.Rage+r.RageHit)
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
		if b.BossID != chapter.Cast[3] || b.Units[4].Name != "刑天" || b.Units[4].Ultimate != "干戚裂岳" || b.HP != tables.Abyss.Tiers[0].HP {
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
	move.Cooldown = 5
	kit := Bonus{Effects: []Technique{move}}
	heroes := []Unit{{ID: pair[0], HP: 100}, {ID: pair[1], HP: 100}}
	boss := Unit{ID: -1, HP: 1_000_000}
	ready := []int{0}
	run := func(at int) map[string]int {
		heroes[0].Rage = tables.Battle.RageMax
		a := tables.action(&heroes[0], &boss, heroes, 1, at, 0, kit, ready)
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
				return tables.action(&h, &foe, []Unit{h, {ID: pair[1], HP: 100}}, 1, 100, 0, effects, make([]int, len(effects.Effects)))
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

func TestWipeAndLethalHits(t *testing.T) {
	tables := ledgerTables(t)
	e := &tables.Battle.Lord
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
