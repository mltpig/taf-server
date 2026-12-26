//go:build ignore

// Run explicitly with go run ./scripts/pvp-balance.go [-quick] [-compare].
// All numbers are from engine simulations, never production player data.
package main

import (
	"flag"
	"fmt"
	"math/rand/v2"
	"slices"

	"taf-server/internal/pvp"
)

type sample struct {
	teams    [2]pvp.Formation
	priority int
	plan     [20][2][2]int // skill and preferred target index per round and seat
}

func draw(rng *rand.Rand, pool []int, n int) []int {
	ids := make([]int, 0, n)
	for _, i := range rng.Perm(len(pool))[:n] {
		ids = append(ids, pool[i])
	}
	return ids
}

// Both variants start with the same allies, opponents, initiative, cells,
// spirits and instructions. Replace only seat zero's first roster member.
func makeSample(rng *rand.Rand, r *pvp.Rules, ids, allies []int, a, b, priority int, mode string) sample {
	n := len(r.Default.Team)
	spirit := func() int { return r.Spirits[rng.IntN(len(r.Spirits))].ID }
	f := sample{priority: priority}
	f.teams[0] = pvp.Formation{Team: append([]int{a}, draw(rng, allies, n-1)...), Cells: rng.Perm(len(r.Numbers))[:n], Spirit: spirit()}
	f.teams[1] = pvp.Formation{Team: draw(rng, ids, n), Cells: rng.Perm(len(r.Numbers))[:n], Spirit: spirit()}
	for i := range f.plan {
		for side := range f.teams {
			f.plan[i][side] = [2]int{rng.IntN(len(r.Skills) + 1), rng.IntN(n)}
		}
	}
	switch mode {
	case "pass":
		clear(f.plan[:])
	case "guarded":
		guardCell := slices.Index(r.Numbers, r.GuardSeat)
		for seat := range f.teams {
			var guards, others []int
			for _, id := range ids {
				if r.Heroes[id].Guard {
					guards = append(guards, id)
				} else if seat == 1 || id != a && id != b {
					others = append(others, id)
				}
			}
			holder := guards[rng.IntN(len(guards))]
			team := &f.teams[seat]
			team.Team = append(draw(rng, others, n-1), holder)
			if i := slices.Index(team.Cells, guardCell); i >= 0 {
				team.Cells[i] = team.Cells[n-1]
			}
			team.Cells[n-1] = guardCell
		}
	}
	return f
}

type outcome struct {
	score           float64
	gains, triggers int
}

func (f *sample) battle(r *pvp.Rules, id int, disabled bool, spirit int) pvp.Battle {
	teams := f.teams
	teams[0].Team[0] = id
	if spirit != 0 {
		teams[0].Spirit = spirit
	}
	b, err := r.Start(teams, f.priority)
	if err != nil {
		panic(err)
	}
	if disabled {
		b.Units[0].Passive, b.Units[0].Meter = nil, 0
	}
	n := len(teams[0].Team)
	for b.Reason == "pending" {
		var orders [2]pvp.Order
		for seat, params := range f.plan[b.Round-1] {
			if params[0] == 0 {
				continue
			}
			skill := r.Skills[params[0]-1]
			side := seat
			if skill.Aim == "enemy" {
				side = 1 - seat
			}
			// Follow the same target preference after a KO, and pass
			// if the chosen order is unaffordable.
			for j := 0; j < n; j++ {
				u := b.Units[side*n+(params[1]+j)%n]
				if u.HP <= 0 {
					continue
				}
				order := pvp.Order{Skill: skill.ID, Target: u.ID}
				if r.ValidOrder(&b, seat, order) {
					orders[seat] = order
				}
				break
			}
		}
		if err := r.Resolve(&b, orders, [2]bool{}, [32]byte{}); err != nil {
			panic(err)
		}
	}
	return b
}

func score(winner int) float64 {
	if winner == 0 {
		return 1
	}
	if winner == 1 {
		return 0
	}
	return .5
}

func (f *sample) play(r *pvp.Rules, id int, disabled bool, spirit int) outcome {
	b := f.battle(r, id, disabled, spirit)
	out := outcome{score: score(b.Winner)}
	// Each Attack holds one result regardless of hit count. Positive IDs
	// select only our copy, even when the opposing lineup mirrors it.
	for _, rr := range b.Rounds {
		for _, e := range rr.Events {
			if e.Hero == id && e.HeroMeter != nil {
				out.gains++
				if e.Crit {
					out.triggers++
				}
			}
			if e.Target == id && e.TargetMeter != nil {
				out.gains++
				if e.Block || e.Dodge || e.Immune {
					out.triggers++
				}
			}
		}
	}
	return out
}

// Final integer stats of the seven heroes in the previous release. Other
// seats may contain them too, so restore the entire roster for -compare.
var previous = map[int]struct{ hp, normal, ultimate int }{
	10004: {2035, 217, 791}, 10011: {2090, 240, 810}, 10017: {1815, 217, 820},
	10021: {1925, 226, 799}, 10024: {1892, 219, 803}, 10025: {2057, 216, 767}, 10029: {2090, 200, 771},
}

type result struct {
	count                                                           int
	focus, reference, disabled, matched                             float64
	gains, triggers, active, matchGains, matchTriggers, matchActive int
}

func (s *result) add(focus, reference, disabled, matched outcome) {
	s.count++
	s.focus += focus.score
	s.reference += reference.score
	s.disabled += disabled.score
	s.matched += matched.score
	s.gains += focus.gains
	s.triggers += focus.triggers
	s.matchGains += matched.gains
	s.matchTriggers += matched.triggers
	if focus.triggers != 0 {
		s.active++
	}
	if matched.triggers != 0 {
		s.matchActive++
	}
}

func (s *result) print(label string, old bool) {
	n := float64(s.count)
	fmt.Printf("%s n=%d new=%.2f old12=%.2f gap=%+.2f", label, s.count, 100*s.focus/n, 100*s.reference/n, 100*(s.focus-s.reference)/n)
	if !old {
		fmt.Printf(" disabled=%.2f matched=%.2f gains=%.3f triggers=%.3f active=%.2f matchedGains=%.3f matchedTriggers=%.3f matchedActive=%.2f",
			100*s.disabled/n, 100*s.matched/n, float64(s.gains)/n, float64(s.triggers)/n, 100*float64(s.active)/n,
			float64(s.matchGains)/n, float64(s.matchTriggers)/n, 100*float64(s.matchActive)/n)
	}
	fmt.Println()
}

func trial(r *pvp.Rules, f sample, a, b, matching int, sinks ...*result) {
	base, ref := f.play(r, a, false, 0), f.play(r, b, false, 0)
	var off, match outcome
	if matching != 0 {
		off = f.play(r, a, true, 0)
		match = base
		if f.teams[0].Spirit != matching {
			match = f.play(r, a, false, matching)
		}
	}
	for _, s := range sinks {
		s.add(base, ref, off, match)
	}
}

func compare(r *pvp.Rules, mode string, repeats int, old bool) {
	rng := rand.New(rand.NewPCG(7391, 20261226))
	var ids, newcomers, incumbents []int
	for id := range r.Heroes {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		if (mode == "guarded" || mode == "front") && r.Heroes[id].Guard {
			continue
		}
		if _, ok := previous[id]; ok {
			newcomers = append(newcomers, id)
		} else {
			incumbents = append(incumbents, id)
		}
	}
	if len(newcomers) != len(previous) || len(incumbents) == 0 {
		panic("missing comparison roster")
	}
	var total result
	for _, a := range newcomers {
		if mode == "front" && a != 10029 {
			continue
		}
		h := r.Heroes[a]
		matching := 0
		if !old {
			if h.Passive == nil {
				panic("new hero has no passive")
			}
			for _, s := range r.Spirits {
				if s.Effect == h.Passive.Effect {
					matching = s.ID
				}
			}
			if matching == 0 {
				panic("no matching spirit")
			}
		}
		var hero, rear result
		for _, b := range incumbents {
			var allies []int
			for _, id := range ids {
				if id != a && id != b {
					allies = append(allies, id)
				}
			}
			for i := range repeats {
				if mode == "front" {
					// Keep every other cell identical. Use opposite ends
					// of the same lane with both guards in seat one.
					f := makeSample(rng, r, ids, allies, a, b, i%2, "guarded")
					back := 6 * ((i / 2) % 2)
					cells := f.teams[0].Cells
					available := slices.DeleteFunc(rng.Perm(len(r.Numbers)), func(cell int) bool {
						return cell == back || cell == back+2 || cell == cells[4]
					})
					copy(cells[1:4], available)
					cells[0] = back
					trial(r, f, a, b, matching, &rear)
					cells[0] = back + 2
					trial(r, f, a, b, matching, &hero)
					continue
				}
				f := makeSample(rng, r, ids, allies, a, b, i%2, mode)
				trial(r, f, a, b, matching, &hero, &total)
			}
		}
		hero.print(fmt.Sprintf("%s %d %s", mode, a, h.Name), old)
		if mode == "front" {
			rear.print(fmt.Sprintf("back %d %s", a, h.Name), old)
			return
		}

	}
	total.print(mode+" total", old)
}

// A shift requires consecutive normal + ultimate actions by the same hero
// against the same targets in both runs. Count games, not individual hits.
func shifted(ordinary, hawk pvp.Battle) bool {
	type pair struct{ normal, ultimate *pvp.Attack }
	find := func(rr pvp.Round, id int) *pvp.Attack {
		for i := range rr.Events {
			if rr.Events[i].Hero == id {
				return &rr.Events[i]
			}
		}
		return nil
	}
	sequence := func(b pvp.Battle, i, id int) pair {
		return pair{find(b.Rounds[i-1], id), find(b.Rounds[i], id)}
	}
	for i := 1; i < min(len(ordinary.Rounds), len(hawk.Rounds)); i++ {
		for _, e := range ordinary.Rounds[i].Events {
			if e.Hero <= 0 || e.Kind != "ultimate" || !e.Crit {
				continue
			}
			a, b := sequence(ordinary, i, e.Hero), sequence(hawk, i, e.Hero)
			if a.normal == nil || b.normal == nil || b.ultimate == nil ||
				a.normal.Kind != "normal" || b.normal.Kind != "normal" || b.ultimate.Kind != "ultimate" ||
				a.normal.Target != b.normal.Target || a.ultimate.Target != b.ultimate.Target {
				continue
			}
			if !a.normal.Crit && b.normal.Crit && !b.ultimate.Crit &&
				a.normal.HeroMeter != nil && b.ultimate.HeroMeter != nil {
				return true
			}
		}
	}
	return false
}

type stackStats struct {
	points, fasterPoints                 float64
	faster, normal, ultimate, shiftGames int
}

func (s *stackStats) add(b, hawk pvp.Battle, vsHawk bool) {
	s.points += score(b.Winner)
	speed := 0
	for _, u := range b.Units {
		if u.ID > 0 {
			speed += u.Speed
		} else {
			speed -= u.Speed
		}
	}
	if speed > 0 {
		s.faster++
		s.fasterPoints += score(b.Winner)
	}
	for _, rr := range b.Rounds {
		for _, a := range rr.Events {
			if a.Hero < 0 || !a.Crit {
				continue
			}
			if a.Kind == "normal" {
				s.normal++
			} else {
				s.ultimate++
			}
		}
	}
	if vsHawk && shifted(b, hawk) {
		s.shiftGames++
	}
}

func percent(points float64, n int) string {
	if n == 0 {
		return "-"
	}
	return fmt.Sprintf("%.2f", 100*points/float64(n))
}

func stack(r *pvp.Rules, repeats int) {
	rng := rand.New(rand.NewPCG(7391, 20261226))
	var ids []int
	for id := range r.Heroes {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	// Keep these groups fixed when -compare restores the older passives.
	oldCrit := []int{10001, 10003, 10006}
	newCrit := []int{10017, 10021, 10024}
	all := append(slices.Clone(oldCrit), newCrit...)
	hawk := slices.IndexFunc(r.Spirits, func(s pvp.Spirit) bool { return s.Effect == "crit" })
	if hawk < 0 {
		panic("no crit spirit")
	}
	labels := []string{"five", "fourGuard", "old3Guard", "new3Guard", "twoBalanced"}
	stats := make([][]stackStats, len(labels))
	for i := range stats {
		stats[i] = make([]stackStats, len(r.Spirits))
	}
	for i := range repeats {
		f := makeSample(rng, r, ids, ids, 10001, 10017, i%2, "guarded")
		guard := f.teams[0].Team[4]
		dodge := draw(rng, []int{10007, 10018, 10027, 10004}, 1)[0]
		immune := draw(rng, []int{10009, 10010, 10030, 10025}, 1)[0]
		defender := []int{dodge, immune}[(i/2)%2]
		five := draw(rng, all, 5)
		early, late := draw(rng, oldCrit, 3), draw(rng, newCrit, 3)
		teams := [][]int{
			five,
			append(slices.Clone(five[:4]), guard),
			append(early, defender, guard),
			append(late, defender, guard),
			{early[0], late[0], dodge, immune, guard},
		}
		for j, lineup := range teams {
			f.teams[0].Team = lineup
			crit := f.battle(r, lineup[0], false, r.Spirits[hawk].ID)
			for k, s := range r.Spirits {
				b := crit
				if k != hawk {
					b = f.battle(r, lineup[0], false, s.ID)
				}
				stats[j][k].add(b, crit, k != hawk)
			}
		}
	}
	fmt.Println("stack: fixed team vs one guard and four random non-guards. All four spirits face identical opponents, formations, plans and initiative.")
	fmt.Println("win, fasterWin and otherWin are %. fasterN uses strictly higher total speed. normalCrit and ultCrit are team means per game. shiftToNormal is % of games where changing to crit spirit moves a crit from an ultimate to the preceding normal hit.")
	for j, label := range labels {
		for k, s := range r.Spirits {
			a := stats[j][k]
			shift := "-"
			if k != hawk {
				shift = percent(float64(a.shiftGames), repeats)
			}
			fmt.Printf("%s %s n=%d win=%s fasterN=%d fasterWin=%s otherWin=%s normalCrit=%.3f ultCrit=%.3f shiftToNormal=%s\n",
				label, s.Name, repeats, percent(a.points, repeats), a.faster, percent(a.fasterPoints, a.faster), percent(a.points-a.fasterPoints, repeats-a.faster), float64(a.normal)/float64(repeats), float64(a.ultimate)/float64(repeats), shift)
		}
	}
}

func run(old, quick bool, only string) {
	r, err := pvp.Load()
	if err != nil {
		panic(err)
	}
	if old {
		for id, stats := range previous {
			h := r.Heroes[id]
			h.HP, h.MaxHP, h.NormalDamage, h.UltimateDamage = stats.hp, stats.hp, stats.normal, stats.ultimate
			h.Passive, h.Meter = nil, 0
			r.Heroes[id] = h
		}
		fmt.Println("before: 7 heroes without passives, 110% HP and previous damage")
	} else {
		fmt.Println("current: all 19 passives")
	}
	if only == "stack" || only == "front" {
		n := 500
		if quick {
			n = 50
		}
		if only == "stack" {
			stack(r, 4*n)
		} else {
			compare(r, only, n, old)
		}
		return
	}
	for _, scenario := range []struct {
		mode    string
		repeats int
	}{{"mixed", 400}, {"guarded", 500}, {"pass", 200}} {
		if only != "" && only != scenario.mode {
			continue
		}
		if quick {
			scenario.repeats /= 10
		}
		compare(r, scenario.mode, scenario.repeats, old)
	}
}

func main() {
	history := flag.Bool("compare", false, "also restore the previous seven hero stats for matching samples")
	quick := flag.Bool("quick", false, "run one tenth of each sample")
	mode := flag.String("mode", "", "mixed, guarded, pass, front (10029 in front/back) or stack (crit teams with all spirits)")
	flag.Parse()
	if !slices.Contains([]string{"", "mixed", "guarded", "pass", "front", "stack"}, *mode) {
		panic("unknown mode")
	}
	if *mode != "stack" {
		fmt.Println("new / old12 = left win % with a newcomer / incumbent in the same slot. gap = new minus old12, in percentage points.")
		fmt.Println("disabled and matched = new win % without its passive or with its matching team spirit. gains and triggers = mean per battle. active = % of battles with at least one trigger.")
	}
	run(false, *quick, *mode)
	if *history {
		run(true, *quick, *mode)
	}
}
