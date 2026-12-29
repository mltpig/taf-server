// This overlay changes only the clock on a private copy of a resolved hunt.
// The original report is retained for scoring. There are no database writes.
package jade

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"taf-server/internal/pvp"
)

type tempoPoint struct{ ID, NormalMs, UltimateMs int }
type huntSchedule struct {
	curve         []tempoPoint
	openMs, artMs int
}

func loadHuntSchedule(t *testing.T, r *pvp.Rules) huntSchedule {
	t.Helper()
	var hero []struct{ ID, AwakenMs int }
	var rows []tempoPoint
	for name, out := range map[string]any{"tbreplaytempo": &rows, "tbawakensource": &hero} {
		data, err := os.ReadFile(filepath.Join(os.Getenv("MEDIUM_DIR"), name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(data, out); err != nil {
			t.Fatal(err)
		}
	}
	if len(hero) != 1 || hero[0].ID != r.Lab.Hero.ID || hero[0].AwakenMs <= r.Lab.Rule.OpenMs || len(rows) < 2 || rows[0].NormalMs != r.NormalMs || rows[0].UltimateMs != r.UltimateMs {
		t.Fatal("inconsistent tempo source")
	}
	for index, p := range rows {
		if p.ID <= 0 || p.NormalMs*2 < r.NormalMs || p.UltimateMs*2 < r.UltimateMs || p.UltimateMs < p.NormalMs {
			t.Fatal("invalid action length", p)
		}
		if index > 0 {
			last := rows[index-1]
			if p.ID <= last.ID || p.NormalMs > last.NormalMs || p.UltimateMs > last.UltimateMs {
				t.Fatal("unordered tempo curve")
			}
		}
	}
	return huntSchedule{rows, r.Lab.Rule.OpenMs, hero[0].AwakenMs}
}

func (s huntSchedule) at(ms int) tempoPoint {
	if ms <= s.curve[0].ID {
		return s.curve[0]
	}
	for i := 1; i < len(s.curve); i++ {
		a, b := s.curve[i-1], s.curve[i]
		if ms <= b.ID {
			span := b.ID - a.ID
			mix := func(u, v int) int { return (u*(b.ID-ms) + v*(ms-a.ID) + span/2) / span }
			return tempoPoint{ms, mix(a.NormalMs, b.NormalMs), mix(a.UltimateMs, b.UltimateMs)}
		}
	}
	return s.curve[len(s.curve)-1]
}

// Keep all hit cues (including equal-time echo pairs), insert the entire
// awakening unscaled, and leave the server's first clear completely alone.
func (s huntSchedule) replay(src Battle, cleared bool) (Battle, int) {
	if !cleared {
		return src, src.DurationMs
	}
	full := src.DurationMs
	opened := false
	prev := 0
	for _, e := range src.Events {
		if e.At != prev {
			if e.At-prev != s.openMs || opened {
				panic("unexpected opening gap")
			}
			opened = true
			full += s.artMs - s.openMs
		}
		prev = e.End
	}
	tempo := s.at(full)
	out := src
	out.Events = slices.Clone(src.Events)
	out.DurationMs = 0
	prev = 0
	for i, e := range src.Events {
		dst := &out.Events[i]
		dst.At = out.DurationMs
		if e.At != prev {
			dst.At += s.artMs
		}
		span := tempo.NormalMs
		if e.Kind == "ultimate" {
			span = tempo.UltimateMs
		}
		dst.End = dst.At + span
		dst.Hits = slices.Clone(e.Hits)
		old := e.End - e.At
		for j, h := range e.Hits {
			dst.Hits[j].At = dst.At + ((h.At-e.At)*span+old/2)/old
		}
		out.DurationMs = dst.End
		prev = e.End
	}
	return out, full
}

// Verify combat fields independently of animation length, including actual
// shielding and the original stamp of each tide step. No gains on repeat.
func (s huntSchedule) check(t *testing.T, b, next Battle, full int) {
	source, candidate := b, next
	source.Events, candidate.Events, candidate.DurationMs = nil, nil, b.DurationMs
	if !reflect.DeepEqual(source, candidate) || b.RoundLimit != 20 || len(b.Events) == 0 ||
		len(b.Events) != len(next.Events) || next.DurationMs > full || next.DurationMs != next.Events[len(next.Events)-1].End {
		t.Fatal("report drift")
	}
	last := 0
	for i, e := range next.Events {
		old := b.Events[i]
		a, c := old, e
		a.Hits, c.Hits, c.At, c.End = nil, nil, a.At, a.End
		if !reflect.DeepEqual(a, c) || e.At != last && e.At-last != s.artMs || e.End <= e.At ||
			e.Round > b.RoundLimit || len(e.Hits) != len(old.Hits) {
			t.Fatal("cast drift")
		}
		for j, h := range e.Hits {
			if h.At < e.At || h.At > e.End || j > 0 && (h.At < e.Hits[j-1].At || (h.At == e.Hits[j-1].At) != (old.Hits[j].At == old.Hits[j-1].At)) {
				t.Fatal("hit order")
			}
			h.At = old.Hits[j].At
			if h != old.Hits[j] {
				t.Fatal("hit drift")
			}
		}
		last = e.End
	}
}

type timeGroup struct {
	server, full, repeat, wins []int
	opened, fast               int
}

func (g *timeGroup) add(b, next Battle, full int) {
	g.server = append(g.server, b.DurationMs)
	g.full = append(g.full, full)
	g.repeat = append(g.repeat, next.DurationMs)
	if full > b.DurationMs {
		g.opened++
	}
	if next.Win {
		g.wins = append(g.wins, next.DurationMs)
		if next.Events[len(next.Events)-1].Round < 3 {
			g.fast++
		}
	}
}

func (g *timeGroup) emit(t *testing.T, write func(...any), name string, region, tier int, kind string, team string, gate bool) {
	p := labQuantile(g.repeat, 50)
	q := labQuantile(g.repeat, 90)
	wp := labQuantile(g.wins, 50)
	wq := labQuantile(g.wins, 90)
	write(name, region+1, tier+1, kind, team, len(g.repeat), len(g.wins), g.opened, g.fast, labQuantile(g.server, 50), labQuantile(g.server, 90), labQuantile(g.full, 50), labQuantile(g.full, 90), p, q, wp, wq, gate)
	if team == "none" && g.opened != 0 {
		t.Fatal("unexpected awakening")
	}
	// Cross-tier fast kills can run short. The upper bounds apply even there.
	if gate && (p < 18000 || wp < 18000) || os.Getenv("MEDIUM_PROBE") != "1" && (p > 22000 || q > 26000 || wp > 22000 || wq > 26000) {
		t.Errorf("out of bounds %s %d %d %s ALL=%d/%d WIN=%d/%d", name, region, tier, team, p, q, wp, wq)
	}
}

// Reuse the reference roster, PCG draw order and slot convention across studies.
func huntPool(r *pvp.Rules) []int {
	var pool []int
	for id := range r.Heroes {
		if id != r.Lab.Hero.ID {
			pool = append(pool, id)
		}
	}
	slices.Sort(pool)
	return pool
}

func huntDraw(rng *rand.Rand, pool []int) ([]int, []int) {
	squad := rng.Perm(len(pool))[:5]
	for j, id := range squad {
		squad[j] = pool[id]
	}
	return squad, rng.Perm(9)[:5]
}

// Keep every original cell comparable with the previous 60,000 battles.
func compareHuntBaseline(t *testing.T, dir string) {
	t.Helper()
	read := func(path string) []map[string]string {
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		table, err := csv.NewReader(f).ReadAll()
		if err != nil || len(table) < 2 {
			t.Fatal("empty baseline", path, err)
		}
		var out []map[string]string
		for _, row := range table[1:] {
			m := map[string]string{}
			for i, v := range row {
				m[table[0][i]] = v
			}
			out = append(out, m)
		}
		return out
	}
	key := func(row map[string]string) [4]string {
		gear := row["gear"]
		if gear == "standard" {
			gear = map[string]string{"1": "bare", "2": "basic2", "3": "basic6"}[row["tier"]]
		}
		return [4]string{row["region"], row["tier"], row["team"], gear}
	}
	original := map[[4]string]map[string]string{}
	for _, row := range read(filepath.Join("..", "..", "docs", "journey", "medium-design", "hunt.csv")) {
		original[key(row)] = row
	}
	for _, row := range read(filepath.Join(dir, "timing.csv")) {
		if row["sample"] != "311" {
			continue
		}
		id := key(row)
		ref := original[id]
		for name, prior := range map[string]string{"wins": "wins", "games": "games", "opened": "open", "wonBeforeR3": "killsBeforeR3", "originalP50": "P50AllMs", "originalP90": "P90AllMs"} {
			if row[name] != ref[prior] {
				t.Fatal("baseline drift", id, name, row[name], ref[prior])
			}
		}
		delete(original, id)
	}
	if len(original) > 0 {
		t.Fatal("missing baseline groups", len(original))
	}
}

func TestBalanceHuntClock(t *testing.T) {
	tb := mediumTables(t)
	r := tb.Five
	s := loadHuntSchedule(t, r)
	dir := os.Getenv("MEDIUM_DIR")
	// Registered before labCSV, so the comparison runs after it flushes.
	if os.Getenv("MEDIUM_PROBE") != "1" {
		t.Cleanup(func() { compareHuntBaseline(t, dir) })
	}
	write := labCSV(t, "timing", "sample", "region", "tier", "gear", "team", "games", "wins", "opened", "wonBeforeR3", "originalP50", "originalP90", "withAwakenP50", "withAwakenP90", "repeatP50", "repeatP90", "repeatWinP50", "repeatWinP90", "gate")
	cue, err := os.Create(filepath.Join(dir, "cues.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cue != nil {
			cue.Close()
		}
	}()
	enc := json.NewEncoder(cue)
	send := func(sample string, b Battle) {
		t.Helper()
		raw, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		replay, err := tb.Replay(raw)
		if err != nil || !bytes.Equal(raw, replay) {
			t.Fatal("frozen report drift", err)
		}
		if err := enc.Encode(map[string]any{"sample": sample, "battle": replay}); err != nil {
			t.Fatal(err)
		}
	}
	series := labCSV(t, "series", "region", "tier", "team", "firstOriginalMs", "repeats", "wins", "sumOriginalMs", "sumRepeatMs", "P50", "P90")
	pool := huntPool(r)
	maximum := labTiers(t, tb)[2]
	probe := os.Getenv("MEDIUM_PROBE") == "1"
	n := 200
	if probe {
		n = 50
	}
	for region, hunt := range tb.Hunts {
		for tier, pieces := range []int{0, 2, 6} {
			for _, jiang := range []bool{false, true} {
				team := "none"
				if jiang {
					team = "jiang"
				}
				// One seat substitution with the original four holding the other cells.
				ids := slices.Clone(hunt.Team)
				if jiang {
					ids[3] = r.Lab.Hero.ID
				}
				kits := frostKit(tb, ids, pieces, 0, 0)
				var rec timeGroup
				for _, seed := range []string{"a", "d"} {
					b := tb.SimulateFive(seed, ids, hunt.Cells, region, tier, kits)
					first, _ := s.replay(b, false)
					if !b.Win || !reflect.DeepEqual(first, b) {
						t.Fatal("recommendation lost or first-clear drift", region, tier, team, seed)
					}
					fresh, full := s.replay(b, true)
					s.check(t, b, fresh, full)
					rec.add(b, fresh, full)
					send("recommended", fresh)
				}
				rec.emit(t, write, "recommended", region, tier, "standard", team, true)
				// A new battle for each repeat, simulated on a monotonic in-memory clock.
				// Never compress the first-clear timeline or reuse a transformed report.
				var repeats []int
				var total, original, firstMs int
				won := false
				for i := range 11 {
					b := tb.SimulateFive(fmt.Sprintf("%032x", i+1), ids, hunt.Cells, region, tier, kits)
					next, full := s.replay(b, won)
					if !b.Win {
						t.Fatal("failed chain", region, tier, team, i)
					}
					if !won {
						firstMs = b.DurationMs
						won = true
						continue
					}
					s.check(t, b, next, full)
					repeats = append(repeats, next.DurationMs)
					total += next.DurationMs
					original += b.DurationMs
					send("chain", next)
				}
				med, tail := labQuantile(repeats, 50), labQuantile(repeats, 90)
				if med < 18000 || med > 22000 || tail > 26000 {
					t.Fatal("series out of bounds", region, tier, team, med, tail)
				}
				series(region+1, tier+1, team, firstMs, len(repeats), len(repeats), original, total, med, tail)
				for _, seed := range [][2]uint64{{311, 966}, {33117, 891}, {80427, 521}} {
					if probe && seed[0] != 311 {
						continue
					}
					for _, kit := range []balanceTier{
						{tag: "standard", pieces: pieces}, {tag: "bare"}, {tag: "basic2", pieces: 2},
						{tag: "basic4", pieces: 4}, {tag: "basic6", pieces: 6},
						{tag: "full6", pieces: 6, grade: len(tb.Jade.Grades) - 1, level: len(tb.Jade.Cost), bp: maximum.bp},
					} {
						if kit.tag != "standard" && kit.bp == 0 && kit.pieces == pieces {
							continue
						}
						if seed[0] != 311 && kit.tag != "standard" {
							continue
						}
						var all, noGuard timeGroup
						rng := rand.New(rand.NewPCG(seed[0], seed[1]))
						for i := range n {
							squad, cells := huntDraw(rng, pool)
							if jiang {
								j := i % 5
								if r.Numbers[cells[j]] == r.GuardSeat && r.Heroes[squad[j]].Guard {
									j = (j + 1) % 5
								}
								squad[j] = r.Lab.Hero.ID
							}
							protected := false
							for j, id := range squad {
								if r.Numbers[cells[j]] == r.GuardSeat && r.Heroes[id].Guard {
									protected = true
								}
							}
							local := *tb
							if kit.bp > 0 {
								local.Five = r.WithGrowth(squad, func(int) int { return kit.bp })
							}
							gear := frostKit(tb, squad, kit.pieces, kit.grade, kit.level)
							for _, starter := range []string{"a", "d"} {
								b := local.SimulateFive(starter, squad, cells, region, tier, gear)
								next, full := s.replay(b, true)
								s.check(t, b, next, full)
								all.add(b, next, full)
								if !protected {
									noGuard.add(b, next, full)
								}
								if i < 2 && seed[0] == 311 {
									send("random-"+kit.tag, next)
								}
							}
						}
						gate := kit.tag == "standard" && !probe
						all.emit(t, write, fmt.Sprint(seed[0]), region, tier, kit.tag, team, gate)
						if kit.tag == "standard" {
							noGuard.emit(t, write, fmt.Sprintf("%d.noGuard", seed[0]), region, tier, kit.tag, team, gate)
						}
						if seed[0] == 311 && kit.tag == "standard" {
							t.Logf("R%d T%d %s: %d/%d -> %d/%d", region+1, tier+1, team, labQuantile(all.server, 50), labQuantile(all.server, 90), labQuantile(all.repeat, 50), labQuantile(all.repeat, 90))
						}
					}
				}
			}
		}
	}
	f := labForm(r, 10007)
	local := *tb
	local.Five = r.WithGrowth(f.Team, func(int) int { return maximum.bp })
	kits := map[int]Bonus{}
	for i, id := range f.Team {
		kits[id] = maximum.sets[6][i]
	}
	fast := local.SimulateFive("a", f.Team, f.Cells, 0, 0, kits)
	quick, full := s.replay(fast, true)
	s.check(t, fast, quick, full)
	if !fast.Win || fast.Events[len(fast.Events)-1].Round >= 3 || !reflect.DeepEqual(quick, fast) {
		t.Fatal("early victory changed")
	}
	send("early", quick)
	if err = cue.Close(); err != nil {
		t.Fatal(err)
	}
	cue = nil
	script := filepath.Join("..", "..", "docs", "journey", "medium-design", "balance", "hunt", "clock.cjs")
	if output, err := exec.Command("node", script).CombinedOutput(); err != nil {
		t.Fatalf("client clock: %v %s", err, output)
	}
}
