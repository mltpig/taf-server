package pvp

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func getPuzzle(t *testing.T, r *Rules, mode string, now time.Time) *StoryPuzzle {
	t.Helper()
	p, err := r.NewStoryPuzzle(mode, now)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestStoryPuzzlePeriod(t *testing.T) {
	r := rules(t)
	// Sunday evening UTC, just before Monday in the configured zone.
	midnight := time.Date(2026, time.December, 27, 16, 0, 0, 0, time.UTC)
	for _, mode := range []string{"daily", "weekly"} {
		p := getPuzzle(t, r, mode, midnight.Add(-time.Nanosecond))
		same := getPuzzle(t, r, mode, midnight.Add(-time.Hour))
		next := getPuzzle(t, r, mode, midnight)
		if !bytes.Equal(encode(t, p), encode(t, same)) || next.Key == p.Key || next.Puzzle.ID == p.Puzzle.ID || next.Date != "2026-12-28" {
			t.Fatalf("period mismatch %s %s %s", p.Key, same.Key, next.Key)
		}
		prior := getPuzzle(t, r, mode, midnight.AddDate(0, 0, -6))
		if (mode == "weekly") != (prior.Key == p.Key) {
			t.Fatalf("bad cadence: %s %s", p.Key, prior.Key)
		}
	}
	if _, err := r.NewStoryPuzzle("replay", midnight); err == nil {
		t.Fatal("invalid cadence")
	}
	for _, q := range []puzzleRow{{Anchor: "2026-12-21", Zone: "invalid"}, {Anchor: "2026-12-22", Zone: "UTC"}} {
		if _, _, err := puzzlePeriod("daily", midnight, []puzzleRow{q}); err == nil {
			t.Fatal("invalid timezone or anchor allowed")
		}
	}
}

func TestStoryPuzzleVariants(t *testing.T) {
	r := rules(t)
	live, err := r.WithMediums()
	if err != nil {
		t.Fatal(err)
	}
	original := encode(t, r)
	// Each question has a losing hold line and at least two distinct valid
	// opening skills. No winning transcript is shipped with the table.
	lines := [][2][]Order{
		{{{3, -6}, {2, 10007}}, {{4, 10001}, {}}},
		{{{2, 10001}}, {{3, -2}}},
		{{{2, 10007}, {}}, {{3, -3}, {4, 10007}}},
		{{{2, 10002}, {3, -5}, {3, -5}}, {{3, -5}, {2, 10002}, {3, -5}}},
		{{{1, -5}, {}, {4, 10001}}, {{3, -2}, {}, {4, 10010}}},
		{{{1, -5}, {}}, {{3, -5}, {1, -5}}},
		{{{2, 10002}}, {{3, -3}}},
	}
	anchor := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	for i, pair := range lines {
		date := anchor.AddDate(0, 0, i)
		p := getPuzzle(t, r, "daily", date)
		fromCampaign := getPuzzle(t, live, "daily", date)
		if fromCampaign.Rules.Automatic() || !live.Automatic() || *fromCampaign.Rules.Story != *p.Rules.Story ||
			!bytes.Equal(encode(t, fromCampaign.Battle), encode(t, p.Battle)) {
			t.Fatalf("%s did not preserve the fixed command puzzle", p.Key)
		}
		w := getPuzzle(t, r, "weekly", anchor.AddDate(0, 0, 7*i))
		v := p.View()
		if p.Puzzle.ID != i+1 || v.Title != w.View().Title || v.Hint == "" || !bytes.Equal(encode(t, p.Battle), encode(t, w.Battle)) ||
			v.Used != 0 || v.Done || v.Battle.Round != v.Opening || len(v.Battle.Rounds) != 0 || v.Battle.Mana[0] != p.Puzzle.Mana ||
			v.Previous == nil || v.Previous.Round != v.Opening-1 || strings.Contains(v.Goal, "{") || len(v.Numbers) != 9 {
			t.Fatalf("incorrect opening for %s", p.Key)
		}
		start := encode(t, p)
		for j, path := range [][]Order{nil, pair[0], pair[1]} {
			if err := p.Restart(); err != nil || !bytes.Equal(start, encode(t, p)) {
				t.Fatalf("restart %s: %v", p.Key, err)
			}
			for step := 0; step < v.Budget && !p.Done; step++ {
				var o Order
				if path != nil {
					o = path[step]
				}
				if err := p.Play(v.Opening+step, o); err != nil {
					t.Fatalf("play %s %v: %v", p.Key, path, err)
				}
				out := p.View()
				if out.Previous != nil || out.Used != step+1 || out.Battle.Rounds[step].Orders[0] != o || len(out.Battle.Rounds[step].Events) == 0 || out.Battle.Round > 20 {
					t.Fatalf("missing report %s round %d", p.Key, step)
				}
			}
			if !p.Done || p.Won != (j != 0) || p.Play(p.Battle.Round, Order{}) == nil {
				t.Fatalf("wrong result %s %v", p.Key, path)
			}
		}
		t.Logf("%s %s / %s: %v or %v", p.Key, v.Title, v.Goal, pair[0], pair[1])
	}
	if !bytes.Equal(original, encode(t, r)) {
		t.Fatal("puzzle changed shared duel rules")
	}
}

func TestStoryPuzzleRestore(t *testing.T) {
	r := rules(t)
	now := time.Date(2026, time.December, 21, 15, 59, 59, 0, time.UTC)
	p := getPuzzle(t, r, "daily", now)
	start := encode(t, p)
	public := encode(t, p.View())
	for _, forbidden := range []string{`"Enemy"`, `"Rules"`, `"Puzzle"`, `"enemy":`, `"rules":`} {
		if strings.Contains(string(public), forbidden) {
			t.Fatal("private key leaked: " + forbidden)
		}
	}
	for _, tc := range []struct {
		round int
		order Order
	}{
		{1, Order{}}, {3, Order{}}, {2, Order{1, 10002}}, {2, Order{2, -6}}, {2, Order{1, -99}}, {2, Order{0, 10002}},
	} {
		if err := p.Play(tc.round, tc.order); err == nil || !bytes.Equal(start, encode(t, p)) {
			t.Fatalf("accepted %v or mutated snapshot", tc)
		}
	}
	enemy := p.Enemy
	if err := p.Play(2, Order{4, 10001}); err != nil || p.Done || p.View().Battle.Rounds[0].Orders[1] != enemy {
		t.Fatalf("first turn: %v", err)
	}
	saved := encode(t, p)
	var resumed StoryPuzzle
	if err := json.Unmarshal(saved, &resumed); err != nil {
		t.Fatal(err)
	}
	if resumed.Play(2, Order{}) == nil || resumed.Play(3, Order{2, 10001}) == nil || !bytes.Equal(saved, encode(t, &resumed)) {
		t.Fatal("duplicate or unaffordable order")
	}
	next := getPuzzle(t, r, "daily", now.Add(time.Second))
	if next.Key == resumed.Key || p.Play(3, Order{}) != nil || resumed.Play(3, Order{}) != nil || !resumed.Won || !bytes.Equal(encode(t, p), encode(t, &resumed)) {
		t.Fatal("restore changed an open puzzle across midnight")
	}
	if resumed.Restart() != nil || !bytes.Equal(start, encode(t, &resumed)) {
		t.Fatal("restarting lost frozen puzzle")
	}
	if resumed.Rules.Story == nil || resumed.Rules.Story == &storyStages[resumed.Puzzle.Stage] || r.Story != nil {
		t.Fatal("missing private story snapshot")
	}
	var bad StoryPuzzle
	if err := json.Unmarshal(start, &bad); err != nil {
		t.Fatal(err)
	}
	bad.Rules.Story.Version = 999
	if bad.Restart() == nil || bad.Play(2, Order{}) == nil || bad.View().Key != "" {
		t.Fatal("unknown story snapshot allowed")
	}
	bad.Rules.Story = nil
	if bad.Restart() == nil || bad.Play(2, Order{}) == nil {
		t.Fatal("missing story snapshot adopted new stage")
	}
	for _, change := range []func(*puzzleRow){
		func(q *puzzleRow) { q.Opening = 0 }, func(q *puzzleRow) { q.Budget = 20 },
		func(q *puzzleRow) { q.Mana = r.ManaMax + 1 }, func(q *puzzleRow) { q.Objective = "win" },
		func(q *puzzleRow) { q.Survivors = 0 }, func(q *puzzleRow) { q.Spirit = -1 },
		func(q *puzzleRow) { q.Stage = -1 }, func(q *puzzleRow) { q.Team = q.Team[:2] },
	} {
		bad := resumed
		change(&bad.Puzzle)
		if bad.Restart() == nil {
			t.Fatal("invalid puzzle snapshot accepted")
		}
	}
}
