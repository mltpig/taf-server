package app

import (
	"cmp"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"taf-server/internal/arena"
	"taf-server/internal/jade"
	"taf-server/internal/pvp"
	"taf-server/internal/roster"
)

type searchPolicy struct {
	ID                    string
	InitialGap, ExpandGap int
	BuildGapPct           []int
}

func (p searchPolicy) apply(base arena.MatchRules) arena.MatchRules {
	base.BuildGapPct, base.InitialGap, base.ExpandGap = p.BuildGapPct, p.InitialGap, p.ExpandGap
	return base
}

type queueSample struct {
	power, health int
	games, wins   int
	time          int64
	patience      int
}

// Real item and growth math, synthetic account. Inventory never leaves memory.
func measureSample(t *testing.T, tb *jade.Tables, r arena.MatchRules, rng *rand.Rand, eligible []int) queueSample {
	f := tb.Five.Default
	f.Team = make([]int, len(f.Team))
	indices := rng.Perm(len(eligible))
	ledger := &jade.Ledger{}
	growth := pvp.DuelGrowth{}
	// Uniformly sample six roster bands. Include split sets and mixed star ranks.
	stars := roster.Config()
	band := rng.IntN(6)
	pieces := []int{0, 2, 4, 4, 6, 6}[band]
	grade := []int{0, 0, 0, 1, 1, 2}[band]
	level := []int{0, 0, 0, 3, 6, 9}[band]
	for i := range f.Team {
		id := eligible[indices[i]]
		f.Team[i] = id
		steps := max(0, min(len(stars.Costs)*stars.Steps, band*stars.Steps+rng.IntN(5)-2))
		growth[id] = steps * stars.StepBP
		idx := rng.IntN(len(tb.Jade.Sets))
		mixed := pieces == 6 && rng.IntN(2) == 0
		for j := 0; j < pieces; j++ {
			item := jade.Jade{UID: len(ledger.Bag) + 1, Owner: id, Set: idx, Grade: grade, Level: level, Slot: j}
			if mixed && j >= 4 {
				item.Set = (idx + 1) % len(tb.Jade.Sets)
			}
			item.Sub = rng.Perm(len(tb.Jade.Stats))[:tb.Jade.Grades[grade].Sub]
			for range item.Sub {
				item.Roll = append(item.Roll, tb.Jade.Boost)
			}
			for range level / tb.Jade.BoostEvery {
				item.Roll[rng.IntN(len(item.Roll))] += tb.Jade.Boost
			}
			ledger.Bag = append(ledger.Bag, item)
		}
	}
	if err := tb.CheckItems(ledger.Bag); err != nil {
		t.Fatal(err)
	}
	a := admission{Rules: r, Formation: f, Build: &duelBuild{Growth: growth, Equipment: tb.FreezeDuel(f.Team, tb.Bonuses(ledger), false)}}
	a.measure(tb.Five)
	if !a.valid() || !tb.Five.ValidFormation(f) {
		t.Fatal("invalid sample")
	}
	games, wins := rng.IntN(61), 0
	for range games {
		wins += rng.IntN(2)
	}
	return queueSample{power: a.Power, health: a.Health, games: games, wins: wins}
}

type queueActor struct {
	arenaTicket
	uid        int
	next, exit int64
	measured   bool
}

type queueStats struct {
	n, fast, normal, paired, canceled, expired, large int
	gaps, games, wait                                 []int
}

func (s *queueStats) matched(a, b *queueActor, now int64, r arena.MatchRules) {
	if !a.measured {
		return
	}
	elapsed := int(now - a.Started)
	if elapsed >= r.TimeoutSeconds*1000 || now >= a.exit {
		panic("matched expired ticket")
	}
	s.paired++
	if elapsed <= r.ExpandSeconds*1000 {
		s.fast++
	}
	if elapsed <= r.SuggestSeconds*1000 {
		s.normal++
	}
	delta := func(x, y int) int { return ((max(x, y)-min(x, y))*10000 + min(x, y) - 1) / min(x, y) }
	gap := max(delta(a.Health, b.Health), delta(a.Power, b.Power))
	if gap > min(a.buildGap(now), b.buildGap(now))*100 {
		panic("mismatched power")
	}
	if gap > 400 {
		s.large++
	}
	s.gaps = append(s.gaps, gap)
	s.games = append(s.games, max(a.Games, b.Games)-min(a.Games, b.Games))
	s.wait = append(s.wait, elapsed)
}

// Same two-pass filtering as candidates/pair. Assume each live peer polls
// on schedule and is never under a competing SQL lock.
func selectPeer(active []*queueActor, a *queueActor, now int64) *queueActor {
	loP, hiP := band(a.Power, a.buildGap(now))
	loH, hiH := band(a.Health, a.buildGap(now))
	var candidates []*queueActor
	for _, b := range active {
		if b.exit <= now || b.Last+int64(b.Rules.OnlineSeconds)*1000 <= now ||
			b.Power < loP || b.Power > hiP || b.Health < loH || b.Health > hiH ||
			max(a.Games, b.Games)-min(a.Games, b.Games) > a.gap(now) {
			continue
		}
		candidates = append(candidates, b)
	}
	rating := func(q *queueActor) float64 { return float64(q.Wins+1) / float64(q.Games+2) }
	dist := func(q *queueActor) int { return max(a.Games, q.Games) - min(a.Games, q.Games) }
	slices.SortFunc(candidates, func(x, y *queueActor) int {
		return cmp.Or(cmp.Compare(math.Abs(rating(x)-rating(a)), math.Abs(rating(y)-rating(a))),
			cmp.Compare(dist(x), dist(y)), cmp.Compare(x.Started, y.Started), cmp.Compare(x.uid, y.uid))
	})
	for _, b := range candidates[:min(32, len(candidates))] {
		if dist(b) <= min(a.gap(now), b.gap(now)) && a.compatible(&b.arenaTicket, now) {
			return b
		}
	}
	return nil
}

func evaluateQueue(stream []queueSample, r arena.MatchRules, optOut bool, s *queueStats) {
	var active []*queueActor
	order := func(a, b *queueActor) int { return cmp.Or(cmp.Compare(a.next, b.next), cmp.Compare(a.uid, b.uid)) }
	begin := stream[0].time + int64(r.TimeoutSeconds)*1000
	end := stream[len(stream)-1].time - int64(r.TimeoutSeconds)*1000
	// Include arrivals before and after the measured interval to avoid truncation.
	for id := 0; id < len(stream) || len(active) > 0; {
		var a *queueActor
		if id < len(stream) && (len(active) == 0 || stream[id].time < active[0].next) {
			x := stream[id]
			a = &queueActor{uid: id, next: x.time, measured: x.time >= begin && x.time < end}
			a.Started, a.Games, a.Wins, a.Power, a.Health, a.Rules = x.time, x.games, x.wins, x.power, x.health, r
			a.Deadline = x.time + int64(r.TimeoutSeconds)*1000
			a.exit = a.Deadline
			if optOut {
				a.exit = min(a.exit, x.time+int64(x.patience)*1000)
			}
			if a.measured {
				s.n++
			}
			id++
		} else {
			a = active[0]
			active = active[1:]
		}
		now := a.next
		if now >= a.exit {
			if a.measured {
				if a.exit < a.Deadline {
					s.canceled++
				} else {
					s.expired++
				}
			}
			continue
		}
		a.Last = now
		if b := selectPeer(active, a, now); b != nil {
			s.matched(a, b, now, r)
			s.matched(b, a, now, r)
			idx := slices.Index(active, b)
			active = slices.Delete(active, idx, idx+1)
		} else {
			a.next = min(a.exit, now+int64(r.PollMs))
			k, _ := slices.BinarySearchFunc(active, a, order)
			active = slices.Insert(active, k, a)
		}
	}
}

func TestBalanceQueue(t *testing.T) {
	dir := os.Getenv("MEDIUM_DIR")
	tb, err := jade.Load()
	if err != nil {
		t.Fatal(err)
	}
	tb.Five, err = pvp.MediumRules(tb.Five, dir)
	if err != nil {
		t.Fatal(err)
	}
	ar, err := arena.Load(tb.Five)
	if err != nil {
		t.Fatal(err)
	}
	base := ar.Match
	if base.ExpandSeconds != 5 || base.SuggestSeconds != 15 || base.TimeoutSeconds != 45 {
		t.Fatal("update queue windows")
	}
	var candidates []searchPolicy
	data, err := os.ReadFile(filepath.Join(dir, "tbsearch.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &candidates); err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 3 {
		t.Fatal("missing candidate rows")
	}
	policies := append([]searchPolicy{{"current", base.InitialGap, base.ExpandGap, base.BuildGapPct}}, candidates...)
	for _, p := range policies {
		r := p.apply(base)
		if err := r.Validate(); err != nil {
			t.Fatal(err)
		}
		a, b := arenaTicket{}, arenaTicket{}
		a.Power, a.Health, a.Rules = 10000, 10000, r
		b = a
		b.Power, b.Health = 11000, 11000
		if a.compatible(&b, 15000) != (p.ID == "current") {
			t.Fatal("six-star gap", p.ID)
		}
		for i, ms := range []int64{0, 5000, 15000} {
			b = a
			b.Power += 100 * r.BuildGapPct[i]
			if !a.compatible(&b, ms) {
				t.Fatal("inclusive boundary")
			}
			b.Power++
			if a.compatible(&b, ms) {
				t.Fatal("gap exceeded")
			}
			if i > 0 {
				b.Started = ms
				b.Power--
				if a.compatible(&b, ms) {
					t.Fatal("ignored peer's new ticket")
				}
			}
		}
	}
	var eligible []int
	for id := range tb.Five.Heroes {
		eligible = append(eligible, id)
	}
	slices.Sort(eligible)
	output, err := os.Create(filepath.Join(dir, "queue.csv"))
	if err != nil {
		t.Fatal(err)
	}
	write := csv.NewWriter(output)
	if err := write.Write([]string{"seed", "perMinute", "patience", "policy", "tickets", "by5", "by15", "by45", "cancelled", "expired", "gapAbove400BP", "gapP90BP", "gamesGapP90", "waitP50ms", "waitP90ms"}); err != nil {
		t.Fatal(err)
	}
	quantile := func(v []int, p int) int {
		if len(v) == 0 {
			return -1
		}
		slices.Sort(v)
		return v[(len(v)*p-1)/100]
	}
	n := 4096
	seeds := []uint64{28517, 71209, 139331, 241727}
	if os.Getenv("MEDIUM_PROBE") == "1" {
		n = 1024
		seeds = seeds[:1]
	}
	for _, seed := range seeds {
		rng := rand.New(rand.NewPCG(seed, 719))
		stream := make([]queueSample, n)
		for i := range stream {
			stream[i] = measureSample(t, tb, base, rng, eligible)
			stream[i].patience = 15 * (1 + rng.IntN(3))
		}
		for _, ppm := range []int{6, 30, 120, 480} {
			clock := rand.New(rand.NewPCG(seed, 733))
			elapsed := 0.0
			for i := range stream {
				elapsed += clock.ExpFloat64() * 60000 / float64(ppm)
				stream[i].time = int64(elapsed)
			}
			for _, optOut := range []bool{false, true} {
				for _, p := range policies {
					var x queueStats
					evaluateQueue(stream, p.apply(base), optOut, &x)
					if x.n == 0 || x.paired+x.expired+x.canceled != x.n || !optOut && x.canceled != 0 || p.ID != "current" && x.large != 0 {
						t.Fatal("queue invariant", ppm, p.ID, x.n, x.paired, x.expired, x.canceled, x.large)
					}
					row := []string{fmt.Sprint(seed), fmt.Sprint(ppm), map[bool]string{true: "mixed", false: "patient"}[optOut], p.ID}
					for _, v := range []int{x.n, x.fast, x.normal, x.paired, x.canceled, x.expired, x.large, quantile(x.gaps, 90), quantile(x.games, 90), quantile(x.wait, 50), quantile(x.wait, 90)} {
						row = append(row, fmt.Sprint(v))
					}
					if err := write.Write(row); err != nil {
						t.Fatal(err)
					}
					if seed == seeds[0] && optOut {
						t.Logf("%d/min %s matched by 5/15/45s %d/%d/%d of %d", ppm, p.ID, x.fast, x.normal, x.paired, x.n)
					}
				}
			}
		}
	}
	write.Flush()
	if err := write.Error(); err != nil {
		t.Fatal(err)
	}
	if err := output.Close(); err != nil {
		t.Fatal(err)
	}
}
