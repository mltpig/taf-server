package roster

import (
	"encoding/json"
	"maps"
	"math"
	"reflect"
	"slices"
	"testing"

	"taf-server/internal/pvp"
)

func TestRosterRulesAndStarters(t *testing.T) {
	rules, err := pvp.Load()
	if err != nil {
		t.Fatal(err)
	}
	rules, err = rules.WithMediums()
	if err != nil {
		t.Fatal(err)
	}
	if err = Validate(slices.Collect(maps.Keys(rules.Heroes)), len(rules.Default.Team), len(pvp.StoryStages())); err != nil {
		t.Fatal(err)
	}
	c := Config()
	if !slices.Equal(c.Starters, []int{10001, 10010, 10034, 10007, 10002}) || c.InitialTickets != 50 || !slices.Equal(c.StorySupport, []int{10006}) || c.StoryBorrow != 1 ||
		!slices.Equal(c.Costs, []int{2, 4, 6, 8, 12}) || c.Steps != 5 || c.StepBP != 40 || len(c.Pool) != 25 || len(c.Mediums) != 6 {
		t.Fatal(c)
	}
	c.StorySupport[0] = 10001
	if c.validate() == nil || config.StorySupport[0] != 10006 {
		t.Fatal("overlap or shared table")
	}
	for _, change := range []func(*Rules){
		func(r *Rules) { r.InitialTickets = -1 }, func(r *Rules) { r.Starters = r.Starters[:4] },
		func(r *Rules) { r.Starters[2] = 10003 }, func(r *Rules) { r.Starters[1] = 10035 },
		func(r *Rules) { r.Batch = 0 }, func(r *Rules) { r.ChoiceEvery = 31 }, func(r *Rules) { r.CardPct = 91 },
		func(r *Rules) { r.Steps = 0 }, func(r *Rules) { r.Exchange = -1 }, func(r *Rules) { r.StoryBorrow = 5 },
	} {
		c := Config()
		change(&c)
		if c.validate() == nil {
			t.Fatal("invalid configuration accepted")
		}
	}
	p := New()
	if len(p.Heroes) != len(c.Pool) || p.First || p.Tickets != 50 || p.GrantFirst(1) || !p.GrantFirst(2) || p.GrantFirst(30) || p.Tickets != 60 {
		t.Fatal("first clear not exactly once", p)
	}
	if p.Count() != 5 || !slices.Equal(p.Team(config.Starters), config.Starters) || p.Signin != 0 {
		t.Fatal("fresh account")
	}
	for _, id := range config.Pool {
		if p.Owns(id) != slices.Contains(config.Starters, id) {
			t.Fatal("unexpected ownership", id)
		}
	}

}

func deterministic(t *testing.T, p *Profile, a Action, roll func(int) int) []Result {
	t.Helper()
	out, err := p.apply(a, roll)
	if err != nil {
		t.Fatalf("action %+v: %v", a, err)
	}
	return out
}

func assertRejected(t *testing.T, p *Profile, a Action) {
	t.Helper()
	before, _ := json.Marshal(p)
	if _, err := p.Apply(a); err == nil {
		t.Fatalf("accepted %+v", a)
	}
	after, _ := json.Marshal(p)
	if !slices.Equal(before, after) {
		t.Fatal("rejection mutated profile")
	}
}

func lastRoll(n int) int { return n - 1 }

func TestRosterStarterTicketsOnce(t *testing.T) {
	p := New()
	p.Rev = 1
	for batch := 1; batch <= 5; batch++ {
		deterministic(t, p, Action{Op: "draw", Count: 10}, lastRoll)
		saved, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		p = &Profile{}
		if err = json.Unmarshal(saved, p); err != nil {
			t.Fatal(err)
		}
		if err = p.Restore(); err != nil || p.Tickets != 50-batch*10 || p.Draws != batch*10 || p.First {
			t.Fatal("restoring must not replenish tickets or change lifetime draws", err, p)
		}
	}
	if p.Choices != 2 || p.Wishes != 5 || !p.FirstChoice {
		t.Fatal("starter draws lost normal guarantees", p)
	}
	assertRejected(t, p, Action{Op: "draw", Count: 1})
	if !p.GrantFirst(2) || p.GrantFirst(2) || p.Tickets != 10 {
		t.Fatal("first clear independent of starter tickets", p)
	}
}

func TestRosterStarterRecruitment(t *testing.T) {
	p := New()
	remaining := len(config.Pool) - len(config.Starters)
	for i := 0; i < remaining; i++ {
		tmp := New()
		deterministic(t, tmp, Action{Op: "signin"}, func(n int) int {
			if n != remaining {
				t.Fatal("wrong signup pool", n)
			}
			return i
		})
		if tmp.Count() != 6 || !tmp.Owns(tmp.Signin) || slices.Contains(config.Starters, tmp.Signin) {
			t.Fatal(tmp.Signin)
		}
		assertRejected(t, tmp, Action{Op: "signin"})
	}
	p.GrantFirst(2)
	rolls := deterministic(t, p, Action{Op: "draw", Count: 10}, lastRoll)
	if len(rolls) != 11 || rolls[9].Kind != "choice" || rolls[10].Kind != "wish" || p.Draws != 10 || p.Tickets != 50 || p.Choices != 1 || !p.FirstChoice || p.Wishes != 1 || p.Count() != 5 {
		t.Fatal(rolls, p)
	}
	assertRejected(t, p, Action{Op: "choose", ID: 10001})
	deterministic(t, p, Action{Op: "choose", ID: 10039}, lastRoll)
	if p.Count() != 6 || p.Heroes[10039].Shards != 18 || p.FirstChoice {
		t.Fatal("card must retain existing shards")
	}
	idx := slices.Index(p.missing(false), 10029)
	deterministic(t, p, Action{Op: "signin"}, func(int) int { return idx })
	if p.Signin == 10039 || p.Count() != 7 {
		t.Fatal("late signin did not fill roster")
	}
	deterministic(t, p, Action{Op: "wish", ID: 10001}, lastRoll)
	deterministic(t, p, Action{Op: "train", ID: 10001}, lastRoll)
	if p.BonusBP(10001) != 200 || p.BonusBP(10039) != 0 {
		t.Fatal("training leaked")
	}
	want := []int{10001, 10010, 10007, 10039, 10002}
	if got := p.Team([]int{10001, 10010, 10006, 10039, 10002}); !slices.Equal(got, want) {
		t.Fatal("owned replacement positions", got)
	}
	if got := p.Team([]int{10001, 10001, 999}); len(got) != 5 || !slices.Contains(got, 10002) {
		t.Fatal("duplicate/unknown id", got)
	}
}

func TestRosterOddsAndLifetimeMilestones(t *testing.T) {
	seen := map[Result]int{}
	for v := range 100 {
		p := New()
		p.Tickets = 1
		out := deterministic(t, p, Action{Op: "draw", Count: 1}, func(n int) int {
			if n == 100 {
				return v
			}
			return 2 // 10003, initially missing
		})
		seen[out[0]]++
	}
	if seen[Result{"card", 10003, 1}] != 5 || seen[Result{"shard", 10003, 5}] != 15 || seen[Result{"shard", 10003, 2}] != 80 {
		t.Fatal(seen)
	}
	var left, right []Result
	a, b := New(), New()
	a.Tickets, b.Tickets = 100, 100
	for range 10 {
		left = append(left, deterministic(t, a, Action{Op: "draw", Count: 10}, lastRoll)...)
	}
	for range 100 {
		right = append(right, deterministic(t, b, Action{Op: "draw", Count: 1}, lastRoll)...)
	}
	if !reflect.DeepEqual(a, b) || !slices.Equal(left, right) || a.Choices != 4 || !a.FirstChoice || a.Wishes != 10 || a.Draws != 100 || a.Tickets != 0 {
		t.Fatal("milestones differ between batch and single", a, b)
	}
	for i := 1; i <= 10; i++ {
		want := "duplicate"
		if i == 1 || i%3 == 0 {
			want = "choice"
		} else if i == 2 {
			want = "card"
		}
		if got := left[i*11-2].Kind; got != want {
			t.Fatalf("draw %d got %s", i*10, got)
		}
	}
	assertRejected(t, a, Action{Op: "choose", ID: 10001})
	deterministic(t, a, Action{Op: "choose", ID: 10004}, lastRoll)
	out := deterministic(t, a, Action{Op: "choose", ID: 10001}, lastRoll)
	if out[0] != (Result{"duplicate", 10001, 20}) {
		t.Fatal(out)
	}
	full := New()
	for _, id := range config.Pool {
		if !full.Owns(id) {
			full.card(id)
		}
	}
	full.refresh()
	assertRejected(t, full, Action{Op: "signin"})
	full.GrantFirst(2)
	deterministic(t, full, Action{Op: "draw", Count: 10}, lastRoll)
	if full.FirstChoice {
		t.Fatal("full roster cannot choose")
	}
	deterministic(t, full, Action{Op: "choose", ID: 10001}, lastRoll)
}

func TestRosterComposeTrainAndOverflow(t *testing.T) {
	p := New()
	p.shards(10003, 23)
	p.Choices, p.FirstChoice = 1, true
	assertRejected(t, p, Action{Op: "choose", ID: 10003})
	assertRejected(t, p, Action{Op: "train", ID: 10003})
	deterministic(t, p, Action{Op: "compose", ID: 10003}, lastRoll)
	if p.Heroes[10003].Shards != 3 || !p.Owns(10003) {
		t.Fatal("compose did not keep surplus")
	}
	assertRejected(t, p, Action{Op: "compose", ID: 10003})
	p.shards(10001, 171)
	for i := 1; i <= 25; i++ {
		deterministic(t, p, Action{Op: "train", ID: 10001, Count: 1}, lastRoll)
		h := p.Heroes[10001]
		if h.BonusBP != 40*i || h.Stars != 1+i/5 || h.Step != i%5 {
			t.Fatal(i, h)
		}
	}
	if p.Heroes[10001].Shards != 11 {
		t.Fatal("wrong six star cost")
	}
	assertRejected(t, p, Action{Op: "train", ID: 10001})
	assertRejected(t, p, Action{Op: "exchange", From: 10001, ID: 10002, Count: math.MaxInt})
	assertRejected(t, p, Action{Op: "exchange", From: 10002, ID: 10003, Count: 1})
	deterministic(t, p, Action{Op: "exchange", From: 10001, ID: 10002, Count: 2}, lastRoll)
	if p.Heroes[10001].Shards != 1 || p.Heroes[10002].Shards != 2 {
		t.Fatal("exchange amount")
	}
	p.shards(10010, 166)
	deterministic(t, p, Action{Op: "train", ID: 10010}, lastRoll)
	if h := p.Heroes[10010]; h.Stars != 6 || h.Shards != 6 || h.BonusBP != 1000 {
		t.Fatal(h)
	}
	assertRejected(t, p, Action{Op: "exchange", From: 10010, ID: 10001, Count: 1})
	p.Rev = 3
	h := p.Heroes[10001]
	h.BonusBP = 99999
	p.Heroes[10001] = h
	if err := p.Restore(); err != nil || p.Heroes[10001].BonusBP != 1000 {
		t.Fatal(err, p.Heroes[10001])
	}
	h.Stars = 7
	p.Heroes[10001] = h
	if p.Restore() == nil {
		t.Fatal("invalid star count")
	}
}

func TestRosterAssignTrainingShards(t *testing.T) {
	p := New()
	p.Rev = 1
	p.TrainingShards = 6
	owned, guest := config.Starters[0], config.StorySupport[0]
	for _, cmd := range []Action{
		{Op: "assign", ID: guest, Count: 1}, {Op: "assign", ID: owned, Count: 7},
		{Op: "assign", ID: owned, Count: 0}, {Op: "assign", ID: owned, Count: -1},
		{Op: "assign", ID: owned, Count: 1, From: guest}, {Op: "assign", ID: 99999, Count: 1},
	} {
		if _, err := p.Apply(cmd); err == nil || p.TrainingShards != 6 || p.Heroes[owned].Shards != 0 || p.Heroes[guest].Shards != 0 {
			t.Fatal("bad assignment accepted or consumed shards", cmd, p)
		}
	}
	if results, err := p.Apply(Action{Op: "assign", ID: owned, Count: 2}); err != nil || !slices.Equal(results, []Result{{"shard", owned, 2}}) || p.TrainingShards != 4 || p.Heroes[owned].Shards != 2 || p.Wishes != 0 {
		t.Fatal("wrong award", results, err, p)
	}
	if _, err := p.Apply(Action{Op: "train", ID: owned, Count: 1}); err != nil || p.Heroes[owned].Shards != 0 || p.Heroes[owned].BonusBP != config.StepBP {
		t.Fatal("assigned shards not usable for training", err, p)
	}
	second := config.Starters[1]
	if _, err := p.Apply(Action{Op: "assign", ID: second, Count: 4}); err != nil || p.Heroes[second].Shards != 4 || p.TrainingShards != 0 {
		t.Fatal("cannot assign rest", err, p)
	}
	p.TrainingShards = -1
	if err := p.Restore(); err == nil {
		t.Fatal("negative training shard balance accepted")
	}
}

func TestMediumOwnershipAndTraining(t *testing.T) {
	p := New()
	ids := config.Mediums
	if len(ids) != 6 || !p.Owns(ids[0]) {
		t.Fatal("initial state")
	}
	p.Choices = 1
	deterministic(t, p, Action{Op: "choose", ID: ids[1]}, lastRoll)
	if p.Count() != 6 || !p.Owns(ids[1]) || slices.Contains(p.Team(nil), ids[1]) {
		t.Fatal("automatic formation included two casters")
	}
	got := p.Team([]int{ids[1], ids[0]})
	if len(got) != 5 || got[0] != ids[1] || slices.Contains(got, ids[0]) {
		t.Fatal("illegal replacement", got)
	}
	p.TrainingShards = config.Costs[0] * config.Steps
	deterministic(t, p, Action{Op: "assign", ID: ids[1], Count: p.TrainingShards}, lastRoll)
	deterministic(t, p, Action{Op: "train", ID: ids[1]}, lastRoll)
	if p.Heroes[ids[1]].Stars != 2 || p.BonusBP(ids[1]) != config.Steps*config.StepBP || p.BonusBP(ids[0]) != 0 {
		t.Fatal("medium growth")
	}
}
