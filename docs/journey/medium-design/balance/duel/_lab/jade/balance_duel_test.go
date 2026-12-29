package jade

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"taf-server/internal/pvp"
	"taf-server/internal/roster"
)

type duelCandidate struct {
	ID                                                               string
	StarBP, GearBP, HPPct, NormalPct, UltimatePct, AllHpPct, FrontBP int
	cap                                                              int
}

func loadCandidates(t *testing.T) map[string]duelCandidate {
	raw, err := os.ReadFile(filepath.Join(os.Getenv("MEDIUM_DIR"), "tbdueltrial.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []duelCandidate
	if err = json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	lookup := map[string]duelCandidate{}
	for _, c := range rows {
		if lookup[c.ID].ID != "" || c.StarBP < 1 || c.StarBP > 10000 || c.GearBP < 1 || c.GearBP > 10000 || c.AllHpPct < 1 || c.HPPct < 1 || c.NormalPct < 1 || c.UltimatePct < 1 {
			t.Fatal(c)
		}
		if c.FrontBP < 0 || c.FrontBP > 10000 {
			t.Fatal(c)
		}
		cfg := roster.Config()
		c.cap = cfg.StepBP * cfg.Steps * len(cfg.Costs)
		if c.cap <= 0 || c.growth(0) != 0 || c.growth(c.cap) != bpRound(c.cap, c.StarBP) {
			t.Fatal(c)
		}
		for i := 1; i <= c.cap; i++ {
			if c.growth(i) < c.growth(i-1) {
				t.Fatal("regressive growth", i, c)
			}
		}
		lookup[c.ID] = c
	}
	if lookup["old"].ID == "" || lookup["trial"].ID == "" || lookup["linear"].ID == "" {
		t.Fatal("missing duel study row")
	}
	return lookup
}

// Keep both equipment identities and the engine's trigger/cooldown ledger.
// The PvP coefficient applies to the marginal gain, never to base damage.
func bpRound(n, bp int) int { return (n*bp + 5000) / 10000 }

// y(x) = x + front * x * (1-x), where x is raw progression / its cap.
// Keep one final rounding. Integer arithmetic is bounded by the active cap.
func (cfg duelCandidate) growth(bp int) int {
	u, cap, front := int64(bp), int64(cfg.cap), int64(cfg.FrontBP)
	n := u * int64(cfg.StarBP) * (10000*cap + front*(cap-u))
	d := 10000 * 10000 * cap
	return int((n + d/2) / d)
}

func (cfg duelCandidate) bind(tb *Tables) *Tables {
	out := *tb
	r := tb.Five.WithGrowth(nil, nil)
	lab := *tb.Five.Lab
	r.Lab = &lab
	lab.SplitTies = true
	lab.Hero.RoundCapBP = lab.Hero.DuelCapBP
	h := r.Heroes[lab.Hero.ID]
	h.MaxHP = bpRound(h.MaxHP, cfg.HPPct*100)
	h.HP = h.MaxHP
	h.NormalDamage = bpRound(h.NormalDamage, cfg.NormalPct*100)
	h.UltimateDamage = bpRound(h.UltimateDamage, cfg.UltimatePct*100)
	r.Heroes[lab.Hero.ID] = h
	for id, u := range r.Heroes {
		u.MaxHP = bpRound(u.MaxHP, cfg.AllHpPct*100)
		u.HP = u.MaxHP
		r.Heroes[id] = u
	}
	out.Five = r
	return &out
}

type duelOutcome struct {
	win, turns, paid, blocked                   int
	open, cast, early, frontKO, capped, liveTie bool
}

func playBalanced(t *testing.T, tb *Tables, cfg duelCandidate, pair [2]pvp.Formation, tiers [2]labTier, index, reverse, side, priority int, mirror bool) duelOutcome {
	r := tb.Five
	if side == 1 {
		pair[0], pair[1] = pair[1], pair[0]
	}
	b, err := r.Start(pair, priority)
	if err != nil {
		t.Fatal(err)
	}
	growth := pvp.DuelGrowth{}
	equips := Equipment{}
	for s, f := range pair {
		k := tiers[s^side]
		off := index + 5*(s^side^reverse)
		if mirror {
			off = index
		}
		for id, h := range tb.FreezeDuel(f.Team, k.kits(f, off), s == 1) {
			equips[id] = h
			growth[id] = cfg.growth(k.bp)
		}
	}
	if err := r.ApplyOpening(&b, growth); err != nil {
		t.Fatal(err)
	}
	apply := func(allies []pvp.Unit, a pvp.Attack, m pvp.Move) pvp.Move {
		base := m.Power
		m = equips.Move(allies, a, m)
		m.Power = base + bpRound(m.Power-base, cfg.GearBP)
		for i := range m.Followups {
			f := &m.Followups[i]
			f.RateBP = bpRound(f.RateBP, cfg.GearBP)
		}
		return m
	}
	var x duelOutcome
	id := r.Lab.Hero.ID * (1 - 2*side)
	guard := pair[side].Team[4] * (1 - 2*side)
	for b.Reason == "pending" {
		if err = r.ResolveDuel(&b, [2]pvp.Order{}, [2]bool{}, [32]byte{}, growth, apply); err != nil {
			t.Fatal(err)
		}
		x.paid += b.Channel[side].Granted
		for _, a := range b.Rounds[len(b.Rounds)-1].Events {
			if a.Hero == id && a.Kind == "ultimate" {
				x.cast = true
			}
			if a.Target == guard {
				for _, hit := range a.Hits {
					x.blocked += hit.Absorbed
					if hit.HP == 0 && a.Round <= 2 {
						x.frontKO = true
					}
				}
			}
		}
	}
	// Also count first-round speed collisions where both sides actually acted.
	for i, u := range b.Rounds[0].Events {
		if x.liveTie {
			break
		}
		for _, v := range b.Rounds[0].Events[:i] {
			if u.Hero*v.Hero < 0 && r.Heroes[max(u.Hero, -u.Hero)].Speed == r.Heroes[max(v.Hero, -v.Hero)].Speed {
				x.liveTie = true
				break
			}
		}
	}
	x.open = b.Channel[side].OpenRound != 0
	for _, u := range b.Units {
		if u.ID == id && u.HP == 0 && !x.open {
			x.early = true
		}
	}
	x.win = b.Winner
	if x.win >= 0 {
		x.win ^= side
	}
	x.turns = len(b.Rounds)
	x.capped = b.Reason == "limit"
	return x
}

func duelTiers(t *testing.T, tb *Tables) map[string]labTier {
	tiers := labTiers(t, tb)
	m := map[string]labTier{}
	for _, k := range tiers {
		m[k.name] = k
	}
	maxBP := tiers[2].bp
	for _, b := range []balanceTier{
		{tag: "fourStar6", grade: len(tb.Jade.Grades) - 1, level: len(tb.Jade.Cost), pieces: 6, bp: maxBP * 3 / 5},
		{tag: "mid4", grade: 1, level: 3, pieces: 4, bp: maxBP * 2 / 5},
		{tag: "midMix", grade: 1, level: 6, pieces: 6, bp: maxBP * 3 / 5, mixed: true},
		{tag: "fullMix", grade: len(tb.Jade.Grades) - 1, level: len(tb.Jade.Cost), pieces: 6, bp: maxBP, mixed: true},
		{tag: "stars", bp: maxBP},
	} {
		k := labTier{name: b.tag, bp: b.bp}
		for set := range tb.Jade.Sets {
			k.sets = append(k.sets, balanceKit(t, tb, b, set))
		}
		m[b.tag] = k
	}
	return m
}

type duelAggregate struct {
	games, win, draw, first, ties, tieFirst, live, liveFirst, cap, open, cast, early, paid, used, absorb, frontKO int
	rounds                                                                                                        []int
}

func (s *duelAggregate) add(x duelOutcome, p int, tie bool) {
	s.games++
	if x.win == 0 {
		s.win++
	}
	if x.win < 0 {
		s.draw++
	}
	if x.win == p {
		s.first++
	}
	if tie {
		s.ties++
		if x.win == p {
			s.tieFirst++
		}
	}
	if x.liveTie {
		s.live++
		if x.win == p {
			s.liveFirst++
		}
	}
	if x.capped {
		s.cap++
	}
	if x.open {
		s.open++
	}
	if x.cast {
		s.cast++
	}
	if x.early {
		s.early++
	}
	if x.paid > 0 {
		s.paid++
	}
	if x.blocked > 0 {
		s.used++
	}
	s.absorb += x.blocked
	if x.frontKO {
		s.frontKO++
	}
	s.rounds = append(s.rounds, x.turns)
}

type scenario struct{ mode, a, b, layout string }
type lineups [][2]pvp.Formation

func buildPairs(r *pvp.Rules, n int, seed [2]uint64, layout string) lineups {
	pairs := balanceTeams(r, n, rand.New(rand.NewPCG(seed[0], seed[1])))
	if layout == "spread" {
		rng := rand.New(rand.NewPCG(seed[0]+99, seed[1]))
		for i := range pairs {
			for s := range 2 {
				seats := []int{0, 1, 2, 3, 4, 6, 7, 8}
				rng.Shuffle(len(seats), func(i, j int) { seats[i], seats[j] = seats[j], seats[i] })
				pairs[i][s].Cells = append(seats[:4], 5)
			}
		}
	}
	return pairs
}
func series(t *testing.T, raw *Tables, c duelCandidate, pairs lineups, tiers map[string]labTier, s scenario, swaps int, band *studyBand) duelAggregate {
	tb := c.bind(raw)
	r := tb.Five
	var out duelAggregate
	a, b := tiers[s.a], tiers[s.b]
	if a.name == "" || b.name == "" {
		t.Fatal(s)
	}
	mirror := s.mode == "mirror"
	for i, src := range pairs {
		for rev := range 2 {
			pair := [2]pvp.Formation{src[rev], src[1-rev]}
			if s.mode != "none" {
				for seat := range 2 {
					if seat == 1 && s.mode != "both" {
						continue
					}
					pair[seat].Team = slices.Clone(pair[seat].Team)
					pair[seat].Team[(i+(seat^rev))%4] = r.Lab.Hero.ID
				}
			}
			if mirror {
				pair[1] = pair[0]
			}
			ties := false
			for _, x := range pair[0].Team {
				for _, y := range pair[1].Team {
					if r.Heroes[x].Speed == r.Heroes[y].Speed {
						ties = true
					}
				}
			}
			earliest := 3
			if band != nil {
				earliest = band.eligible(raw, pair, [2]labTier{a, b}, i, rev)
			}
			for pr := range 2 {
				var first duelOutcome
				for side := range 2 {
					if side == 1 && i >= swaps {
						break
					}
					x := playBalanced(t, tb, c, pair, [2]labTier{a, b}, i, rev, side, pr^side, mirror)
					if side == 1 && x != first {
						t.Fatalf("seat bias %+v %+v %+v", s, x, first)
					}
					if side == 1 {
						continue
					}
					first = x
					out.add(x, pr, ties)
					for j := earliest; j < 3; j++ {
						band.n[j]++
						if x.win == 0 {
							band.wins[j]++
						}
					}
				}
			}
		}
	}
	return out
}

func rate(n, d int) float64 { return float64(100*n) / float64(max(1, d)) }

type duelRow struct {
	seed   [2]uint64
	config string
	scenario
	duelAggregate
	swaps int
	band  *studyBand
}

func (x duelRow) check(t *testing.T) {
	t.Helper()
	if x.config != "trial" {
		return
	}
	in := func(n, d, lo, hi int) bool { return d > 0 && 100*n >= lo*d && 100*n <= hi*d }
	if x.cap*100 >= x.games || x.draw != 0 || x.live > x.ties || x.cast > x.games || x.used > x.paid || (x.mode == "none" && (x.open > 0 || x.paid > 0 || x.cast > 0)) {
		t.Errorf("invariants: %v %v draw=%d cap=%d", x.seed, x.scenario, x.draw, x.cap)
	}
	same := x.a == x.b
	near := x.mode == "none" && (x.b == "fourStar6" || x.b == "midMix" || x.b == "fullMix")
	if (same || near) && !in(x.win, x.games, 45, 55) {
		t.Errorf("win: %v %v %.3f", x.seed, x.scenario, rate(x.win, x.games))
	}
	if same && (!in(x.first, x.games, 47, 53) || !in(x.tieFirst, x.ties, 47, 53) || !in(x.liveFirst, x.live, 47, 53)) {
		t.Errorf("priority: %v %v %.3f tie=%.3f live=%.3f", x.seed, x.scenario, rate(x.first, x.games), rate(x.tieFirst, x.ties), rate(x.liveFirst, x.live))
	}
}

func duelStreams() [][2]uint64 {
	return [][2]uint64{{20270103, 8317}, {20270104, 8339}, {20270105, 8353}, {35477, 98171}, {60013, 8023}, {491087, 16333}}
}

func duelPairsPerStream(seed [2]uint64) int {
	switch seed[0] {
	case 35477, 491087:
		return 6000
	case 60013:
		return 8000
	default:
		return 4000
	}
}

func TestBalanceDuel(t *testing.T) {
	raw := mediumTables(t)
	roster := ledgerTables(t).Five
	tiers := duelTiers(t, raw)
	config := loadCandidates(t)
	seeds := duelStreams()
	swaps := 100
	gate := rawBand(t, raw.Five)
	probe := os.Getenv("MEDIUM_PROBE") == "1"
	if probe {
		seeds = [][2]uint64{{12547, 173}}

		swaps = 10
	}
	var rows []*duelRow
	t.Run("batches", func(t *testing.T) {
		for _, seed := range seeds {
			for _, layout := range []string{"default", "spread"} {
				n := duelPairsPerStream(seed)
				hold := n > 4000
				if probe {
					n = 1600
				}
				pairs := buildPairs(roster, n, seed, layout)
				enqueue := func(id, mode, a, b string) {
					if hold && id == "old" {
						return
					}
					row := &duelRow{seed: seed, config: id, scenario: scenario{mode, a, b, layout}, swaps: 4 * swaps}
					if id == "trial" && a != b {
						row.band = &studyBand{rules: gate}
					}
					rows = append(rows, row)
					t.Run(fmt.Sprint(len(rows)), func(t *testing.T) {
						t.Parallel()
						row.duelAggregate = series(t, raw, config[id], pairs, tiers, row.scenario, swaps, row.band)
					})
				}
				for _, level := range []string{"bare", "basic4", "mid4", "midMix", "fullMix", "full6"} {
					for _, mode := range []string{"none", "jiang", "both", "mirror"} {
						enqueue("trial", mode, level, level)
					}
					enqueue("old", "jiang", level, level)
				}
				for _, low := range []string{"mid4", "midMix", "fourStar6"} {
					enqueue("trial", "jiang", low, "full6")
					enqueue("trial", "jiang", "full6", low)
				}
				for _, id := range []string{"old", "trial"} {
					enqueue(id, "none", "stars", "bare")
					for _, low := range []string{"bare", "basic4", "mid4", "midMix", "fullMix", "fourStar6"} {
						enqueue(id, "none", "full6", low)
					}
				}
			}
		}
	})
	if t.Failed() {
		return
	}
	write := labCSV(t, "duels", "seed", "stream", "layout", "config", "mode", "a", "b", "games", "swappedChecked", "wins", "draws", "priorityWins", "ties", "tiePriorityWins", "liveTies", "livePriorityWins", "limit", "open", "cast", "earlyDeath", "granted", "absorbed", "totalAbsorbed", "frontKO2", "roundsP50", "roundsP90")
	power := labCSV(t, "power", "seed", "stream", "layout", "mode", "a", "b", "games", "wins", "pct", "eligible", "eligibleWins")
	for _, x := range rows {
		if x.band != nil {
			for j, pct := range gate.BuildGapPct {
				n, w := x.band.n[j], x.band.wins[j]
				power(x.seed[0], x.seed[1], x.layout, x.mode, x.a, x.b, x.games, x.win, pct, n, w)
				if n >= 4000 && (100*w < 45*n || 100*w > 55*n) {
					t.Errorf("eligible: %v %v %d%% n=%d win %.3f", x.seed, x.scenario, pct, n, rate(w, n))
				}
				if (x.a == "mid4" || x.b == "mid4" || x.b == "bare" || x.b == "basic4") && n != 0 {
					t.Fatal("unexpected wide match")
				}
			}
		}
		write(x.seed[0], x.seed[1], x.layout, x.config, x.mode, x.a, x.b, x.games, x.swaps, x.win, x.draw, x.first, x.ties, x.tieFirst, x.live, x.liveFirst, x.cap, x.open, x.cast, x.early, x.paid, x.used, x.absorb, x.frontKO, labQuantile(x.rounds, 50), labQuantile(x.rounds, 90))
		if probe {
			t.Logf("scan %s %s %s %s %s win=%.2f priority=%.2f open=%.2f guard=%.2f", x.layout, x.config, x.mode, x.a, x.b, rate(x.win, x.games), rate(x.first, x.games), rate(x.open, x.games), rate(x.frontKO, x.games))
		}
		if !probe {
			x.check(t)
		}
	}
}
