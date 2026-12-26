package pvp

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func practiceFixture(t *testing.T, stage int) (*Rules, *Practice, *Battle) {
	t.Helper()
	r, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	r, err = r.ForStory(stage)
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewPractice(stage, r.Default)
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.StartStory(stage, r.Default)
	if err != nil {
		t.Fatal(err)
	}
	for b.Reason == "pending" {
		if err = r.ResolveStory(stage, &b, [2]Order{{}, r.StoryOrder(stage, &b)}, [2]bool{}); err != nil {
			t.Fatal(err)
		}
	}
	return r, p, &b
}

func TestPracticeRebuild(t *testing.T) {
	for stage := range StoryStages() {
		r, p, b := practiceFixture(t, stage)
		summary, _ := p.Summarize(r, stage, b)
		if summary == nil || summary.Round < 1 {
			t.Fatal(stage, "no reproducible round")
		}
		before, _ := json.Marshal(b)
		for i, log := range b.Rounds {
			c, err := p.Compare(r, stage, b, i+1, &log.Orders[0])
			if err != nil || !reflect.DeepEqual(c.Original, *c.Trial) || !reflect.DeepEqual(log, c.Trial.Log) {
				t.Fatal(stage, i, err)
			}
		}
		after, _ := json.Marshal(b)
		if !bytes.Equal(before, after) {
			t.Fatal("mutated official story")
		}
	}
}

func TestPracticeOutcomes(t *testing.T) {
	for _, tc := range []struct {
		stage, round int
		order        Order
		kind         string
	}{
		{0, 2, Order{2, 10002}, "absorb"}, {2, 1, Order{1, -3}, "bypass"}, {5, 3, Order{3, -6}, "interrupt"},
	} {
		r, p, b := practiceFixture(t, tc.stage)
		c, err := p.Compare(r, tc.stage, b, tc.round, &tc.order)
		if err != nil {
			t.Fatal(err)
		}
		if c.Trial.Seal == nil || c.Trial.Seal.Kind != tc.kind || c.Original.Seal != nil ||
			c.Trial.Log.Orders[1] != c.Original.Log.Orders[1] {
			t.Fatalf("%+v seal %+v / %+v", tc, c.Trial.Seal, c.Original.Seal)
		}
		sum := func(turn PracticeTurn) (damage, absorbed int) {
			for _, e := range turn.Log.Events {
				if tc.stage == 0 && e.Target == 10002 || tc.stage == 2 && e.Target == -3 || tc.stage == 5 && e.Hero == -6 {
					for _, h := range e.Hits {
						damage += h.Damage
						absorbed += h.Absorbed
					}
				}
			}
			return
		}
		old, _ := sum(c.Original)
		now, abs := sum(*c.Trial)
		t.Logf("stage %d round %d: damage %d -> %d, absorbed %d, interceptions %v", tc.stage+1, tc.round, old, now, abs, c.Trial.Protected)
		if tc.stage == 0 && (abs != 358 || now != 0 || old != abs || len(c.Trial.Protected) == 0) ||
			tc.stage == 2 && (old != 0 || now != 326) || tc.stage == 5 && (old != 941 || now != 178) {
			t.Fatal(tc)
		}
		// A real ward on an untouched ally cannot pass the absorb predicate.
		if tc.stage == 0 {
			missed, err := p.Compare(r, tc.stage, b, 2, &Order{2, 10006})
			if err != nil || missed.Trial.Seal != nil {
				t.Fatal("unused shield credited", err)
			}
		}
	}
}

func TestPracticeReject(t *testing.T) {
	r, p, b := practiceFixture(t, 0)
	for _, n := range []int{-1, 0, len(b.Rounds) + 1} {
		if _, err := p.Compare(r, 0, b, n, nil); !errors.Is(err, ErrPracticeHistory) {
			t.Fatal(n, err)
		}
	}
	for _, o := range []Order{{1, 10002}, {2, -1}, {3, -99}, {0, 1}, {99, 0}} {
		if _, err := p.Compare(r, 0, b, 2, &o); !errors.Is(err, ErrPracticeOrder) {
			t.Fatal(o, err)
		}
	}
	r.Default.Team[0] = 10003
	if _, err := p.Compare(r, 0, b, 2, nil); err != nil {
		t.Fatal("current party leaked into history")
	}
	p.Rule.Version++
	if _, err := p.Compare(r, 0, b, 2, nil); !errors.Is(err, ErrPracticeHistory) {
		t.Fatal("wrong version")
	}
	p.Rule.Version--
	p.Rule.Events = []string{"fake"}
	if _, err := p.Compare(r, 0, b, 2, nil); !errors.Is(err, ErrPracticeHistory) {
		t.Fatal("unknown event")
	}
	p.Rule.Events = []string{"absorb"}
	b.Rounds[0].Events[0].Hits[0].Damage++
	if _, err := p.Compare(r, 0, b, 2, &Order{}); !errors.Is(err, ErrPracticeHistory) {
		t.Fatal("forged earlier round")
	}
	if _, err := (*Practice)(nil).Compare(r, 0, b, 1, nil); !errors.Is(err, ErrPracticeHistory) {
		t.Fatal("legacy")
	}
	r, p, b = practiceFixture(t, 0)
	r.StartMana = 0
	if _, err := p.Compare(r, 0, b, 1, &Order{2, 10002}); !errors.Is(err, ErrPracticeOrder) {
		t.Fatal("overspent", err)
	}
}

func TestPracticeLoss(t *testing.T) {
	for _, stage := range []int{8, 11} {
		r, p, b := practiceFixture(t, stage)
		h, _ := p.Summarize(r, stage, b)
		if h == nil || b.Winner != 1 {
			t.Fatal("missing loss fixture", stage)
		}
		a := b.Rounds[h.Round-1].Events[h.Index]
		if a.Hero >= 0 || a.Target <= 0 || a.Hits[len(a.Hits)-1].HP != 0 {
			t.Fatal("highlight did not explain knockout", stage)
		}
		c, err := p.Compare(r, stage, b, h.Round, &Order{2, a.Target})
		if err != nil {
			t.Fatal(err)
		}
		var damage, changed, absorbed int
		for _, hit := range a.Hits {
			damage += hit.Damage
		}
		for _, e := range c.Trial.Log.Events {
			if e.Target == a.Target {
				for _, hit := range e.Hits {
					absorbed += hit.Absorbed
					if e.Hero == a.Hero {
						changed += hit.Damage
					}
				}
			}
		}
		if absorbed == 0 {
			t.Fatal("ward did not matter")
		}
		t.Logf("stage %d round %d %s -> %s, lethal cast %d, trial cast %d, absorbed %d in round", stage+1, h.Round, b.unit(a.Hero).Name, b.unit(a.Target).Name, damage, changed, absorbed)
	}
}
