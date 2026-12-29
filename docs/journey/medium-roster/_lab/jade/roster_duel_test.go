// This file is mounted in internal/jade by the six-medium experiment only.
package jade

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"taf-server/internal/pvp"
)

// A draw fixes the five owned slots, spirit and equipment roll before ANY
// substitution. Rotate which non-guard is replaced. On odd draws redistribute
// the four non-guards over the other eight squares. Keep the same gear and
// layout on a source team even when it moves from A to B or guest to host.
type rosterDraw struct {
	f            pvp.Formation
	slot, offset int
}

func rosterDraws(t *testing.T, base *pvp.Rules, sets, n int, seed [2]uint64) [][2]rosterDraw {
	rng := rand.New(rand.NewPCG(seed[0], seed[1]))
	out := make([][2]rosterDraw, n)
	guard := slices.Index(base.Numbers, base.GuardSeat)
	for i, pair := range balanceTeams(base, n, rng) {
		for side, f := range pair {
			f.Cells = slices.Clone(f.Cells)
			var slots, squares []int
			for j, cell := range f.Cells {
				if cell != guard {
					slots = append(slots, j)
				}
			}
			for j := range base.Numbers {
				if j != guard {
					squares = append(squares, j)
				}
			}
			if len(slots) != 4 {
				t.Fatal("expected exactly one guard", f)
			}
			if i%2 == 1 {
				rng.Shuffle(len(squares), func(j, k int) { squares[j], squares[k] = squares[k], squares[j] })
				for j, pos := range slots {
					f.Cells[pos] = squares[j]
				}
			}
			out[i][side] = rosterDraw{f, slots[(i/2+side)%len(slots)], rng.IntN(sets)}
		}
	}
	return out
}

type rosterFighter struct {
	open, action, procs int
	cast, earlyDeath    bool
}
type rosterResult struct {
	winner, rounds int
	limit          bool
	team           [2]rosterFighter
	final          [2][5][3]int // HP, rage and passive meter, normalized to A/B slot order
}

type rosterDuelRow struct {
	seed  [2]uint64
	mode  string
	ids   [2]int
	tiers [2]rosterTier
	gap   *rosterGap
	stats rosterDuelStats
}

type rosterGap struct {
	ID, StarBP, GearBP, AllHpPct int
}

func loadRosterGap(t *testing.T) *rosterGap {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(os.Getenv("ROSTER_DIR"), "tbgap.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []rosterGap
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != 1 || rows[0].StarBP <= 0 || rows[0].StarBP > 10000 ||
		rows[0].GearBP <= 0 || rows[0].GearBP > 10000 || rows[0].AllHpPct <= 0 || rows[0].AllHpPct > 100 {
		t.Fatalf("invalid gap control %+v", rows)
	}
	return &rows[0]
}

func rosterScaled(n, bp int) int {
	return int((int64(n)*int64(bp) + 5000) / 10000)
}

// Keep ownership, item stats, trigger checks and history intact. The gap
// control scales the resulting increments after freezing each signed hero.
func (g *rosterGap) growth(bp int) int {
	if g == nil {
		return bp
	}
	return rosterScaled(bp, g.StarBP)
}

func (g *rosterGap) adapter(gear Equipment) func([]pvp.Unit, pvp.Attack, pvp.Move) pvp.Move {
	if g == nil {
		return gear.Move
	}
	return func(allies []pvp.Unit, a pvp.Attack, m pvp.Move) pvp.Move {
		base := m.Power
		m = gear.Move(allies, a, m)
		m.Power = base + rosterScaled(m.Power-base, g.GearBP)
		for i := range m.Followups {
			f := &m.Followups[i]
			f.RateBP = rosterScaled(f.RateBP, g.GearBP)
		}
		return m
	}
}

// priority always denotes an A/B index. sw=1 physically swaps formations,
// signed growth, equipment, and the priority seat, then maps results back.
func (row *rosterDuelRow) play(t *testing.T, tb *Tables, pair [2]pvp.Formation, kits [2]map[int]Bonus, priority, sw int) rosterResult {
	r := tb.Five
	b, err := r.Start([2]pvp.Formation{pair[sw], pair[1-sw]}, priority^sw)
	if err != nil {
		t.Fatal(err)
	}
	growth, gear := pvp.DuelGrowth{}, Equipment{}
	for j, f := range pair {
		profile := rosterOwner(t, f, row.tiers[j].bp)
		for id, h := range tb.FreezeDuel(f.Team, kits[j], j^sw == 1) {
			growth[id], gear[id] = row.gap.growth(profile.BonusBP(max(id, -id))), h
		}
	}
	if err = r.ApplyOpening(&b, growth); err != nil {
		t.Fatal(err)
	}
	for _, u := range b.Units {
		id := max(u.ID, -u.ID)
		bp := row.tiers[sw].bp
		if u.ID < 0 {
			bp = row.tiers[1-sw].bp
		}
		if u.MaxHP != pvp.GrowthValue(r.Heroes[id].MaxHP, row.gap.growth(bp)) || u.HP != u.MaxHP || gear[u.ID] == nil {
			t.Fatal("ownership or growth drift", u.ID, bp)
		}
	}
	mana := b.Mana
	move := row.gap.adapter(gear)
	var out rosterResult
	for b.Reason == "pending" {
		if b.Round > 20 || b.RoundLimit != 20 {
			t.Fatal("round limit drift", b.Round, b.RoundLimit)
		}
		if err = r.ResolveDuel(&b, [2]pvp.Order{}, [2]bool{}, [32]byte{}, growth, move); err != nil {
			t.Fatal(err)
		}
		last := &b.Rounds[len(b.Rounds)-1]
		if b.Mana != mana || last.Orders != [2]pvp.Order{} {
			t.Fatal("unexpected manual order or mana change")
		}
		for _, a := range last.Events {
			j := sw
			if a.Hero < 0 {
				j ^= 1
			}
			if a.Kind == "ultimate" && row.ids[j] == max(a.Hero, -a.Hero) {
				out.team[j].cast = true
			}
		}
	}
	out.winner, out.rounds, out.limit = b.Winner, len(b.Rounds), b.Reason == "limit"
	if out.winner >= 0 {
		out.winner ^= sw
	}
	for j, id := range row.ids {
		c, q := b.Channel[j^sw], &out.team[j]
		q.open, q.action, q.procs = c.OpenRound, c.OpenAction, c.Procs
		if q.open < 0 || q.open > out.rounds || (q.open == 0) != (q.action == 0) || q.open == 0 && q.procs != 0 ||
			(id == 0 || r.Lab.NoField) && q.open != 0 {
			t.Fatalf("invalid field %+v id=%d mode=%s", q, id, row.mode)
		}
		for k := range pair[j].Team {
			u := b.Units[5*(j^sw)+k]
			out.final[j][k] = [3]int{u.HP, u.Rage, u.Meter}
			if max(u.ID, -u.ID) == id && u.HP == 0 && q.open == 0 && !r.Lab.NoField {
				q.earlyDeath = true
			}
		}
	}
	return out
}

type rosterSideStats struct {
	wins, winsFirst, r3, procGames, procs, cast, earlyDeath int
	opens, actions                                          []int
}
type rosterDuelStats struct {
	games, draws, priorityWins, flips, ties, tieFirst, multi, multiFirst, r20, limit int
	rounds                                                                           []int
	team                                                                             [2]rosterSideStats
	sePP                                                                             float64
	firstFlip, firstLoss, firstEarlyDeath                                            string
}

func (s *rosterDuelStats) add(x rosterResult, priority, ties int) {
	s.games++
	s.rounds = append(s.rounds, x.rounds)
	if x.rounds == 20 {
		s.r20++
	}
	if x.limit {
		s.limit++
	}
	if x.winner < 0 {
		s.draws++
	} else {
		s.team[x.winner].wins++
	}
	if ties >= 1 {
		s.ties++
	}
	if ties >= 2 {
		s.multi++
	}
	if x.winner == priority {
		s.priorityWins++
		s.team[priority].winsFirst++
		if ties >= 1 {
			s.tieFirst++
		}
		if ties >= 2 {
			s.multiFirst++
		}
	}
	for j, q := range x.team {
		side := &s.team[j]
		if q.open > 0 {
			side.opens = append(side.opens, q.open)
			side.actions = append(side.actions, q.action)
			if q.open == 3 {
				side.r3++
			}
		}
		if q.procs > 0 {
			side.procGames++
		}
		side.procs += q.procs
		if q.cast {
			side.cast++
		}
		if q.earlyDeath {
			side.earlyDeath++
		}
	}
}

// Count distinct shared speed bands on the starting board. Whether both
// actors survived until their action is a post-treatment variable.
func rosterSharedSpeeds(r *pvp.Rules, pair [2]pvp.Formation) int {
	seen := map[int]bool{}
	for _, id := range pair[0].Team {
		seen[r.Heroes[id].Speed] = true
	}
	n := 0
	for _, id := range pair[1].Team {
		speed := r.Heroes[id].Speed
		if seen[speed] {
			n++
			delete(seen, speed)
		}
	}
	return n
}

func (row *rosterDuelRow) run(t *testing.T, base *Tables, sample [][2]rosterDraw) {
	tb := *base
	r := *base.Five
	lab := *r.Lab
	tb.Five, r.Lab = &r, &lab
	if row.gap != nil {
		r.Heroes = maps.Clone(r.Heroes)
		for id, h := range r.Heroes {
			h.MaxHP = rosterScaled(h.MaxHP, row.gap.AllHpPct*100)
			h.HP = h.MaxHP
			r.Heroes[id] = h
		}
	}
	lab.Duel, lab.SplitTies, lab.NoField = true, row.mode != "legacy" && row.mode != "mirrorLegacy", row.mode == "noField"
	s := &row.stats
	var sumSquares float64
	for i, src := range sample {
		before := s.team[0].wins
		for rev := range 2 {
			var pair [2]pvp.Formation
			var kits [2]map[int]Bonus
			for j, id := range row.ids {
				x := src[j^rev]
				if row.mode == "mirror" || row.mode == "mirrorLegacy" {
					x = src[rev]
				}
				f := x.f
				if id != 0 {
					f.Team = slices.Clone(f.Team)
					f.Team[x.slot] = id
				}
				pair[j], kits[j] = f, row.tiers[j].kits(f, x.offset)
			}
			ties := rosterSharedSpeeds(&r, pair)
			var first int
			for pr := range 2 {
				x := row.play(t, &tb, pair, kits, pr, 0)
				if y := row.play(t, &tb, pair, kits, pr, 1); x != y {
					t.Fatalf("side mismatch seed=%v draw=%d mode=%s ids=%v reverse=%d priority=%d %+v vs %+v", row.seed, i, row.mode, row.ids, rev, pr, x, y)
				}
				if pr == 1 && x.winner != first {
					if ties == 0 {
						t.Fatal("priority changed outcome without any shared speed", pair)
					}
					s.flips++
					if s.firstFlip == "" {
						s.firstFlip = fmt.Sprintf("%d/%d", i, rev)
					}
				}
				if x.winner == 1 && s.firstLoss == "" {
					s.firstLoss = fmt.Sprintf("%d/%d/%d", i, rev, pr)
				}
				if x.team[0].earlyDeath && s.firstEarlyDeath == "" {
					s.firstEarlyDeath = fmt.Sprintf("%d/%d/%d", i, rev, pr)
				}
				first = x.winner
				s.add(x, pr, ties)
			}
		}
		sumSquares += math.Pow(float64(s.team[0].wins-before)/4, 2)
	}
	if row.ids[0] == row.ids[1] && row.tiers[0].name == row.tiers[1].name && s.team[0].wins != s.team[1].wins {
		t.Fatal("asymmetric control", row.seed, row.ids, row.mode)
	}
	// Treat all four permutations of one draw as a single cluster.
	n := float64(len(sample))
	mean := float64(s.team[0].wins) / float64(s.games)
	s.sePP = 100 * math.Sqrt(max(0, sumSquares-n*mean*mean)/(n*(n-1)))
}

func TestRosterDuel(t *testing.T) {
	tb := rosterTables(t)
	base := ledgerTables(t).Five
	tiers := rosterTiers(t, tb)
	ids := []int{0, 10034, 10035, 10036, 10037, 10038, 10039}
	seeds := [][2]uint64{{64183, 9199}, {917353, 3191}}
	n := 420
	probe := os.Getenv("ROSTER_PROBE") == "1"
	var gap *rosterGap
	if probe {
		seeds = [][2]uint64{{8107, 971}}
		n = 384
	} else if tb.Five.Lab.Rule.Version == "MR8" {
		seeds = [][2]uint64{{2055833, 61517}, {709423, 11593}}
		n = 1152
		gap = loadRosterGap(t)
	} else if tb.Five.Lab.Rule.Version == "MR7" {
		seeds = [][2]uint64{{807723, 31271}, {681473, 90619}}
		n = 800
		gap = loadRosterGap(t)
	}
	var rows []*rosterDuelRow
	t.Run("series", func(t *testing.T) {
		for _, seed := range seeds {
			sample := rosterDraws(t, base, len(tb.Jade.Sets), n, seed)
			add := func(mode string, a, b int, ta, tbIdx int) {
				row := &rosterDuelRow{seed: seed, mode: mode, ids: [2]int{a, b}, tiers: [2]rosterTier{tiers[ta], tiers[tbIdx]}}
				if mode == "normalizedGap" || mode == "normalized" {
					row.gap = gap
				}
				rows = append(rows, row)
				t.Run(fmt.Sprintf("%d_%s_%d_%d_%d_%d", seed[0], mode, a, b, ta, tbIdx), func(t *testing.T) {
					t.Parallel()
					row.run(t, tb, sample)
				})
			}
			for i, a := range ids {
				for k := range tiers {
					for _, b := range ids[:i+1] {
						if !probe || b == 0 {
							add("rotate", a, b, k, k)
						}
					}
					if probe {
						if a != 0 {
							add("noField", a, 0, k, k)
						}
						continue
					}
					add("legacy", a, a, k, k)
					if a != 0 {
						add("noField", a, 0, k, k)
					}
				}
				if probe {
					continue
				}
				add("gap", a, a, 2, 1)
				if a != 0 {
					add("gap", a, 0, 2, 1)
				}
				add("mirror", a, a, 2, 2)
				add("mirrorLegacy", a, a, 2, 2)
				if gap != nil {
					add("normalizedGap", a, a, 2, 1)
					add("normalized", a, 0, 2, 2)
				}
			}
		}
	})
	if t.Failed() {
		return
	}
	header := []string{"seed", "stream", "mode", "A", "B", "tierA", "tierB", "pairs", "games", "sideChecks", "draws", "priorityWins", "priorityFlips", "ties", "tiePriorityWins", "multiTies", "multiPriorityWins", "roundsP50", "roundsP90", "round20", "limit", "winSEppA"}
	for _, side := range []string{"A", "B"} {
		for _, name := range []string{"wins", "winPct", "winsFirst", "winsSecond", "open", "r3", "openRoundP50", "openRoundP90", "openActionP50", "openActionP90", "procGames", "procs", "cast", "earlyDeath"} {
			header = append(header, name+side)
		}
	}
	header = append(header, "firstFlip", "firstLossA", "firstEarlyDeathA")
	write := rosterCSV(t, "duel", header...)
	q := rosterQuantile
	for _, row := range rows {
		s := &row.stats
		fields := []any{row.seed[0], row.seed[1], row.mode, row.ids[0], row.ids[1], row.tiers[0].name, row.tiers[1].name, n, s.games, s.games, s.draws, s.priorityWins, s.flips, s.ties, s.tieFirst, s.multi, s.multiFirst, q(s.rounds, 50), q(s.rounds, 90), s.r20, s.limit, fmt.Sprintf("%.3f", s.sePP)}
		for _, x := range s.team {
			fields = append(fields, x.wins, fmt.Sprintf("%.3f", 100*float64(x.wins)/float64(s.games)), x.winsFirst, x.wins-x.winsFirst, len(x.opens), x.r3, q(x.opens, 50), q(x.opens, 90), q(x.actions, 50), q(x.actions, 90), x.procGames, x.procs, x.cast, x.earlyDeath)
		}
		write(append(fields, s.firstFlip, s.firstLoss, s.firstEarlyDeath)...)
	}
	t.Logf("duel: %d rows × %d draws × 4 permutations, each physically swapped once", len(rows), n)
}
