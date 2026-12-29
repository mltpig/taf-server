// Private overlay only. No account writes, settlement, or UI simulation.
package jade

import (
	"encoding/json"
	"fmt"
	"hash/crc32"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"taf-server/internal/pvp"
	"taf-server/internal/roster"
)

var modeIDs = []int{0, 10034, 10035, 10036, 10037, 10038, 10039}
var modeSeeds = [][2]uint64{{47511, 65318}, {89027, 92261}, {318707, 452333}}

func modeParty(source pvp.Formation, id, slot int) pvp.Formation {
	f := source
	if id != 0 {
		f.Team = slices.Clone(f.Team)
		f.Team[slot] = id
	}
	return f
}

// Kits are validated by balanceKit before mapping the same seat rolls to
// each owned roster. An attachment to a hero follows that hero across edits.
type modeGear struct {
	name  string
	bp    int
	seats []Bonus
}

func modeBuilds(t *testing.T, tb *Tables) []modeGear {
	tiers := rosterTiers(t, tb)
	if tb.Jade.Sets[0].Name != "凝霜" || tb.Jade.Sets[6].Name != "修罗" {
		t.Fatal("jade indices changed")
	}
	var builds []modeGear
	for i, label := range []string{"mid", "high"} {
		k := tiers[i+1]
		builds = append(builds, modeGear{label + "Frost", k.bp, k.sets[0]}, modeGear{label + "Asura", k.bp, k.sets[6]})
	}
	return builds
}

func (g modeGear) freeze(t *testing.T, tb *Tables, f pvp.Formation) (*Tables, map[int]Bonus) {
	private := *tb
	// Use a synthetic owner with just this team. The unreleased IDs stay
	// out of the published pool. Consult the same profile methods as PvE.
	cfg := roster.Config()
	progress := g.bp / cfg.StepBP
	owner := roster.Profile{Heroes: make(map[int]roster.Hero, len(f.Team))}
	kits := make(map[int]Bonus, len(f.Team))
	for i, id := range f.Team {
		owner.Heroes[id] = roster.Hero{ID: id, Stars: 1 + progress/cfg.Steps, Step: progress % cfg.Steps}
		kits[id] = g.seats[i]
	}
	for _, id := range f.Team {
		if !owner.Owns(id) || owner.BonusBP(id) != g.bp || owner.Heroes[id].Stars > len(cfg.Costs)+1 {
			t.Fatal("invalid owned build", id, g.name)
		}
	}
	private.Five = tb.Five.WithGrowth(f.Team, owner.BonusBP)
	return &private, kits
}

type modeStats struct {
	rounds, open, actions                      []int
	wins, third, effective, procs, limit, last int
	firstLoss                                  string
}

func (s *modeStats) add(t *testing.T, key string, id, rounds, open, action, procs int, win bool, reason string) {
	if rounds < 1 || rounds > 20 || (reason == "limit" && rounds != 20) ||
		(id == 0 && open != 0) || open > rounds || (open == 0 && (procs != 0 || action != 0)) ||
		(open != 0 && action < 1) {
		t.Fatal("round, field or action drift", key, id, rounds, open, action, procs, reason)
	}
	s.rounds = append(s.rounds, rounds)
	if open > 0 {
		s.open = append(s.open, open)
		s.actions = append(s.actions, action)
	}
	if open == 3 {
		s.third++
	}
	if win {
		s.wins++
	} else if s.firstLoss == "" {
		s.firstLoss = key
	}
	if procs > 0 {
		s.effective++
	}
	s.procs += procs
	if reason == "limit" {
		s.limit++
	}
	if rounds == 20 {
		s.last++
	}
}

func modeStory(t *testing.T, tb *Tables, stage int, f pvp.Formation, g modeGear) pvp.Battle {
	r := tb.Five
	var b pvp.Battle
	var gear Equipment
	var err error
	if g.seats == nil {
		b, err = r.StartStory(stage, f)
	} else {
		frozen, kit := g.freeze(t, tb, f)
		r, b, err = frozen.Five.StartRematch(stage, f)
		gear = frozen.FreezeEquipment(f.Team, kit)
	}
	if err != nil {
		t.Fatal("start story", stage+1, f, err)
	}
	if b.RoundLimit != 20 {
		t.Fatal("round limit")
	}
	for i, id := range f.Team {
		if b.Units[i].ID != id || b.Units[i].MaxHP != pvp.GrowthValue(tb.Five.Heroes[id].MaxHP, g.bp) {
			t.Fatal("owner or growth drift", id, g.name)
		}
	}
	mana := b.Mana
	for b.Reason == "pending" {
		var orders [2]pvp.Order
		if g.name == "legacy" {
			orders[1] = r.StoryOrder(stage, &b)
		}
		if gear == nil {
			err = r.ResolveStory(stage, &b, orders, [2]bool{})
		} else {
			err = r.ResolveEquippedStory(stage, &b, orders, [2]bool{}, gear.Move)
		}
		if err != nil {
			t.Fatal("story resolution", stage+1, f, err)
		}
		if g.name != "legacy" && (b.Mana != mana || b.Rounds[len(b.Rounds)-1].Orders != [2]pvp.Order{}) {
			t.Fatal("order or mana changed", stage+1)
		}
	}
	return b
}

// Ten swaps and twenty moves to empty cells. Rebuild the state and gear
// from scratch for each test. An edit changes no hero, star, jade or spirit.
func modeEdits(t *testing.T, tb *Tables, stage int, f pvp.Formation, g modeGear) (int, string) {
	count, checked, first := 0, 0, ""
	for i, from := range f.Cells {
		for to := range tb.Five.Numbers {
			j := slices.Index(f.Cells, to)
			if j >= 0 && j <= i {
				continue
			}
			alt := f
			alt.Cells = slices.Clone(f.Cells)
			alt.Cells[i] = to
			if j >= 0 {
				alt.Cells[j] = from
			}
			checked++
			if modeStory(t, tb, stage, alt, g).Winner == 0 {
				count++
				if first == "" {
					first = fmt.Sprintf("%d>%d", tb.Five.Numbers[from], tb.Five.Numbers[to])
				}
			}
		}
	}
	if checked != 30 {
		t.Fatal("incomplete seat search", checked)
	}
	return count, first
}

func TestRosterModesStory(t *testing.T) {
	tb, legacy := rosterTables(t), ledgerTables(t)
	probe := os.Getenv("ROSTER_PROBE") == "1"
	stages := pvp.StoryStages()
	if len(stages) != 50 {
		t.Fatal("expected 50 stages")
	}
	write := rosterCSV(t, "story", "sample", "gear", "id", "stage", "games", "wins", "opened", "r3", "openRoundP50", "openActionP50", "effective", "procs", "roundsP50", "limit", "r20", "winningEdits", "firstEdit", "firstLoss")
	emit := func(sample, gear string, id, stage int, s modeStats, edits int, first string) {
		write(sample, gear, id, stage, len(s.rounds), s.wins, len(s.open), s.third, rosterQuantile(s.open, 50), rosterQuantile(s.actions, 50), s.effective, s.procs, rosterQuantile(s.rounds, 50), s.limit, s.last, edits, first, s.firstLoss)
	}
	n := 12
	if probe {
		n = 1
	}
	for _, g := range append([]modeGear{{name: "legacy"}, {name: "normal"}}, modeBuilds(t, tb)...) {
		active := tb
		if g.name == "legacy" {
			active = legacy
		}
		for _, id := range modeIDs {
			if g.name == "legacy" && id != 0 {
				continue
			}
			add := func(s *modeStats, sample, stage int, f pvp.Formation) {
				b := modeStory(t, active, stage, f, g)
				x := b.Channel[0]
				s.add(t, fmt.Sprintf("%d/%d", sample, stage+1), id, len(b.Rounds), x.OpenRound, x.OpenAction, x.Procs, b.Winner == 0, b.Reason)
			}
			f := modeParty(active.Five.Default, id, 2)
			for stage := range stages {
				var s modeStats
				add(&s, 0, stage, f)
				edits, first := -1, ""
				if !probe && s.wins == 0 && (g.name == "normal" || g.name == "highFrost") {
					edits, first = modeEdits(t, active, stage, f, g)
				}
				emit("fixed", g.name, id, stage+1, s, edits, first)
			}
			if g.name == "legacy" {
				continue
			}
			for _, seed := range evaluationSeeds(tb.Five) {
				var s modeStats
				pairs := balanceTeams(legacy.Five, n, rand.New(rand.NewPCG(seed[0], seed[1])))
				for i, pair := range pairs {
					f := modeParty(pair[0], id, i%4)
					if g.name != "normal" {
						f.Spirit = tb.Five.Default.Spirit
					}
					for stage := range stages {
						add(&s, i, stage, f)
					}
				}
				emit(fmt.Sprint(seed[0]), g.name, id, 0, s, -1, "")
			}
		}
	}
}

// A repeated clear may shorten only animation windows. The battle always
// runs at server timing. Keep the entire in-place awakening between actions.
type modeTempo []struct{ ID, NormalMs, UltimateMs int }

func loadModeTempo(t *testing.T, r *pvp.Rules) modeTempo {
	data, err := os.ReadFile(filepath.Join(os.Getenv("ROSTER_DIR"), "tbreplaytempo.json"))
	if err != nil {
		t.Fatal(err)
	}
	var curve modeTempo
	if err := json.Unmarshal(data, &curve); err != nil {
		t.Fatal(err)
	}
	if len(curve) < 2 || curve[0].NormalMs != r.NormalMs || curve[0].UltimateMs != r.UltimateMs {
		t.Fatal("initial timing drift")
	}
	for i, p := range curve {
		if p.ID <= 0 || p.NormalMs <= 0 || p.UltimateMs < p.NormalMs ||
			i > 0 && (p.ID <= curve[i-1].ID || p.NormalMs > curve[i-1].NormalMs || p.UltimateMs > curve[i-1].UltimateMs) {
			t.Fatal("invalid tempo progression", i)
		}
	}
	return curve
}

func (c modeTempo) estimate(t *testing.T, b Battle, awake int) int {
	ms := b.DurationMs
	last := c[len(c)-1]
	normal, ultimate := last.NormalMs, last.UltimateMs
	for i := 1; i < len(c); i++ {
		lo, hi := c[i-1], c[i]
		if ms > hi.ID {
			continue
		}
		span, pos := hi.ID-lo.ID, max(0, ms-lo.ID)
		mix := func(a, b int) int { return (a*(span-pos) + b*pos + span/2) / span }
		normal, ultimate = mix(lo.NormalMs, hi.NormalMs), mix(lo.UltimateMs, hi.UltimateMs)
		break
	}
	prev, gap, out := 0, 0, 0
	for _, a := range b.Events {
		if a.At != prev {
			if gap != 0 || a.At-prev != awake {
				t.Fatal("unexpected pause", a.At, prev, awake)
			}
			gap = awake
		}
		window := normal
		if a.Kind == "ultimate" {
			window = ultimate
		}
		span := a.End - a.At
		if span < window {
			t.Fatal("lengthened cast", a)
		}
		// Equal-time echoes stay simultaneous. Distinct contact instants
		// must not collapse during integer rounding of a repeat window.
		prior := -1
		for j, h := range a.Hits {
			cue := ((h.At-a.At)*window + span/2) / span
			if cue < 0 || cue > window || cue < prior || j > 0 && (h.At == a.Hits[j-1].At) != (cue == prior) {
				t.Fatal("hit timing drift", a)
			}
			prior = cue
		}
		out += window
		prev = a.End
	}
	if gap != awake || prev != ms {
		t.Fatal("missing awakening or final action", gap, awake, prev, ms)
	}
	return out + gap
}

type huntModeStats struct {
	modeStats
	full, repeat, winFull, winRepeat []int
	fast                             int
}

func (s *huntModeStats) play(t *testing.T, tb *Tables, curve modeTempo, f pvp.Formation, g modeGear, id, region, layer int, labels []string, chain bool) {
	local, kit := g.freeze(t, tb, f)
	r := local.Five
	defer func() { r.Lab.Observe = nil }()
	cleared := !chain
	for _, key := range labels {
		open, action, procs, seen := 0, 0, 0, 0
		r.Lab.Observe = func(x pvp.RosterFrame) {
			seen++
			procs = x.Procs[0]
			if len(x.Opened) > 0 {
				if len(x.Opened) != 1 || x.Opened[0] != id || open != 0 {
					t.Fatal("boss field ownership", x.Opened)
				}
				open, action = x.Round, x.Action
			}
		}
		b := local.SimulateFive(key, f.Team, f.Cells, region, layer, kit)
		if b.RoundLimit != 20 || len(b.Units) != 6 || b.Spirit != 0 || b.Strategy != nil || b.Decision != nil ||
			len(b.Events) == 0 || len(b.Events) != seen || b.Units[5].ID != -1 || b.Win != (b.Reason == "kill") {
			t.Fatal("invalid direct boss report", region, layer, key)
		}
		for i, hero := range f.Team {
			if b.Units[i].ID != hero || b.Units[i].HP != pvp.GrowthValue(tb.Five.Heroes[hero].MaxHP, g.bp) {
				t.Fatal("growth or party drift", hero, g.name)
			}
		}
		if !cleared {
			// Exclude the unmodified first clear and any attempts before it.
			cleared = b.Win
			continue
		}
		rounds := b.Events[len(b.Events)-1].Round
		s.add(t, fmt.Sprintf("%d/%s", len(s.rounds), key), id, rounds, open, action, procs, b.Win, b.Reason)
		awake := 0
		if open > 0 {
			awake = r.Lab.Rule.OpenMs
		}
		repeat := curve.estimate(t, b, awake)
		s.full = append(s.full, b.DurationMs)
		s.repeat = append(s.repeat, repeat)
		if b.Win {
			s.winFull = append(s.winFull, b.DurationMs)
			s.winRepeat = append(s.winRepeat, repeat)
			if rounds < 3 {
				s.fast++
			}
		}
	}
}

func TestRosterModesHunt(t *testing.T) {
	tb := rosterTables(t)
	r := tb.Five
	curve := loadModeTempo(t, r)
	write := rosterCSV(t, "hunt", "sample", "gear", "id", "region", "tier", "games", "wins", "opened", "r3", "openRoundP50", "openActionP50", "effective", "procs", "roundsP50", "limit", "r20", "wonBeforeR3", "fullP50", "fullP90", "fullWinP50", "fullWinP90", "repeatP50", "repeatP90", "repeatWinP50", "repeatWinP90", "firstLoss")
	emit := func(sample, gear string, id, region, tier int, s huntModeStats) {
		write(sample, gear, id, region+1, tier+1, len(s.rounds), s.wins, len(s.open), s.third, rosterQuantile(s.open, 50), rosterQuantile(s.actions, 50), s.effective, s.procs, rosterQuantile(s.rounds, 50), s.limit, s.last, s.fast,
			rosterQuantile(s.full, 50), rosterQuantile(s.full, 90), rosterQuantile(s.winFull, 50), rosterQuantile(s.winFull, 90),
			rosterQuantile(s.repeat, 50), rosterQuantile(s.repeat, 90), rosterQuantile(s.winRepeat, 50), rosterQuantile(s.winRepeat, 90), s.firstLoss)
	}
	if crc32.ChecksumIEEE([]byte("a"))&1 == crc32.ChecksumIEEE([]byte("d"))&1 {
		t.Fatal("missing second priority")
	}
	var chain []string
	for i := range 11 {
		chain = append(chain, fmt.Sprintf("%032x", i+1))
	}
	var pool []int
	for id := range ledgerTables(t).Five.Heroes {
		pool = append(pool, id)
	}
	slices.Sort(pool)
	n := 64
	if os.Getenv("ROSTER_PROBE") == "1" {
		n = 2
	}
	builds := modeBuilds(t, tb)
	for tier, pieces := range []int{0, tb.Jade.Thresholds[0], tb.Jade.Thresholds[2]} {
		standard := modeGear{fmt.Sprintf("base%d", pieces), 0, balanceKit(t, tb, balanceTier{pieces: pieces}, tb.Jade.StarterSet)}
		for region, hunt := range tb.Hunts {
			for _, id := range modeIDs {
				f := modeParty(pvp.Formation{Team: hunt.Team, Cells: hunt.Cells}, id, 3)
				var rec, series huntModeStats
				rec.play(t, tb, curve, f, standard, id, region, tier, []string{"a", "d"}, false)
				series.play(t, tb, curve, f, standard, id, region, tier, chain, true)
				emit("recommended", standard.name, id, region, tier, rec)
				emit("chain", standard.name, id, region, tier, series)
				for _, seed := range evaluationSeeds(tb.Five) {
					for _, g := range append([]modeGear{standard}, builds...) {
						rng := rand.New(rand.NewPCG(seed[0], seed[1]))
						var group huntModeStats
						for i := range n {
							team := rng.Perm(len(pool))[:len(f.Team)]
							for j, k := range team {
								team[j] = pool[k]
							}
							cells := rng.Perm(len(r.Numbers))[:len(team)]
							slot := i % len(team)
							if r.Numbers[cells[slot]] == r.GuardSeat && r.Heroes[team[slot]].Guard {
								slot = (slot + 1) % len(team)
							}
							alt := modeParty(pvp.Formation{Team: team, Cells: cells}, id, slot)
							group.play(t, tb, curve, alt, g, id, region, tier, []string{"a", "d"}, false)
						}
						emit(fmt.Sprint(seed[0]), g.name, id, region, tier, group)
					}
				}
			}
		}
	}
}

// Diagnostic HP only. These artificial stalemates never enter the rate
// samples. Equal maxima make the story HP-ratio tiebreak directly auditable.
func TestRosterModesLimit(t *testing.T) {
	const dummyHP = 1_000_000
	tb := rosterTables(t)
	full := modeBuilds(t, tb)[3]
	for _, id := range modeIDs {
		f := modeParty(tb.Five.Default, id, 2)
		local, kit := full.freeze(t, tb, f)
		for _, hard := range []bool{false, true} {
			r := tb.Five
			var b pvp.Battle
			var err error
			var gear Equipment
			if hard {
				r, b, err = local.Five.StartRematch(0, f)
				gear = local.FreezeEquipment(f.Team, kit)
			} else {
				b, err = r.StartStory(0, f)
			}
			if err != nil {
				t.Fatal(err)
			}
			for i := range b.Units {
				b.Units[i].HP, b.Units[i].MaxHP = dummyHP, dummyHP
			}
			for b.Reason == "pending" && len(b.Rounds) < 20 {
				if hard {
					err = r.ResolveEquippedStory(0, &b, [2]pvp.Order{}, [2]bool{}, gear.Move)
				} else {
					err = r.ResolveStory(0, &b, [2]pvp.Order{}, [2]bool{})
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			delta := 0
			for _, u := range b.Units {
				if u.HP <= 0 || u.HP > dummyHP {
					t.Fatal("invalid dummy health", id, u.HP)
				}
				if u.ID > 0 {
					delta += u.HP
				} else {
					delta -= u.HP
				}
			}
			expected := -1
			if delta > 0 {
				expected = 0
			} else if delta < 0 {
				expected = 1
			}
			if b.Reason != "limit" || b.Winner != expected || len(b.Rounds) != 20 || b.Round != 20 ||
				(b.Channel[0].OpenRound > 0) != (id != 0) {
				t.Fatal("story cap", id, hard, b.Reason, b.Round, b.Winner, expected)
			}
		}
		// SimulateFive runs the same twenty rounds even with a 5:1 survivor
		// advantage. An un-killed boss at timeout must never count as a clear.
		local.Abyss.Tiers = slices.Clone(tb.Abyss.Tiers)
		local.Abyss.Tiers[0].HP = dummyHP
		for _, hero := range f.Team {
			h := local.Five.Heroes[hero]
			h.HP, h.MaxHP = dummyHP, dummyHP
			local.Five.Heroes[hero] = h
		}
		b := local.SimulateFive("a", f.Team, f.Cells, 0, 0, kit)
		if b.Win || b.Reason != "limit" || b.RoundLimit != 20 || len(b.Events) != 6*20 || b.Events[len(b.Events)-1].Round != 20 {
			t.Fatal("boss cap", id, b.Reason, len(b.Events))
		}
	}
}

// Keep the final holdout out of the MR7 tuning results.
func evaluationSeeds(r *pvp.Rules) [][2]uint64 {
	if r.Lab.Rule.Version == "MR8" {
		return append(slices.Clone(modeSeeds), [2]uint64{3202447, 20231})
	}
	return modeSeeds
}
