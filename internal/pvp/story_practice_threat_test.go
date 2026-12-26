package pvp

import (
	"bytes"
	"encoding/json"
	"testing"
)

type journeyAuditCase struct {
	skillMode string
	target    int
}

func journeyAuditOrder(t *testing.T, r *Rules, o journeyAuditCase) Order {
	t.Helper()
	if o.skillMode == "" {
		return Order{}
	}
	for _, skill := range r.Skills {
		if skill.Mode == o.skillMode {
			return Order{Skill: skill.ID, Target: o.target}
		}
	}
	t.Fatalf("missing %s skill", o.skillMode)
	return Order{}
}

func journeyAuditBattle(t *testing.T, stage int, choice func(*Rules, *Battle) Order) (*Rules, *Practice, *Battle) {
	t.Helper()
	rules, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	r, err := rules.ForStory(stage)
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
		o := Order{}
		if choice != nil {
			o = choice(r, &b)
		}
		if !r.ValidOrder(&b, 0, o) {
			t.Fatalf("stage %d round %d invalid order %+v", stage+1, b.Round, o)
		}
		orders := [2]Order{o, r.StoryOrder(stage, &b)}
		if err = r.ResolveStory(stage, &b, orders, [2]bool{}); err != nil {
			t.Fatal(err)
		}
	}
	return r, p, &b
}

// An earlier natural kill of a side unit cannot prove that the advertised
// threat was handled. The actual target must fail to cast its ultimate.
func TestJourneyAuditValorInterrupt(t *testing.T) {
	const stage = 4
	r, p, b := journeyAuditBattle(t, stage, nil)
	for _, round := range []int{3, 5} {
		o := journeyAuditOrder(t, r, journeyAuditCase{"drain", -5})
		c, err := p.Compare(r, stage, b, round, &o)
		if err != nil {
			t.Fatal(err)
		}
		if a := actionOf(c.Original.Log.Events, -5); a == nil || a.Kind != "ultimate" {
			t.Fatalf("reference cast changed in round %d", round)
		}
		if seal := c.Original.Seal; seal != nil {
			t.Errorf("round %d: seal %q despite unopposed lord ultimate, event target %d", round, seal.Kind, c.Original.Log.Events[seal.Index].Target)
		}
		if seal := c.Trial.Seal; seal == nil || seal.Kind != "interrupt" || c.Trial.Log.Events[seal.Index].Hero != -5 {
			t.Errorf("round %d: genuine interrupt went uncredited: %+v", round, seal)
		}
	}
}

// For the first drum, check *when* action happened. Holding through the drum
// cannot be credited by a later natural kill. Earlier incidental absorption
// also cannot count. Preserve distinct winning answers in that same window.
func TestJourneyAuditFirstDrum(t *testing.T) {
	const stage = 5
	r, p, b := journeyAuditBattle(t, stage, nil)
	if len(b.Rounds) < 4 {
		t.Fatal("first drum fixture no longer reaches round 4")
	}
	if a := actionOf(b.Rounds[2].Events, -6); a == nil || a.Kind != "ultimate" || a.Target != 10001 {
		t.Fatal("reference drum no longer strikes Shen")
	}
	t.Run("late_unassisted_kill", func(t *testing.T) {
		s, proof := p.Summarize(r, stage, b)
		if s == nil {
			t.Fatal("missing summary")
		}
		if proof != nil || s.SealRound != 0 {
			t.Errorf("first drum was ignored but later credited in round %d", s.SealRound)
		}
		c, err := p.Compare(r, stage, b, 4, nil)
		if err != nil {
			t.Fatal(err)
		}
		if c.Original.Seal != nil {
			t.Errorf("round 4: late seal %+v", c.Original.Seal)
		}
	})
	for _, tc := range []struct {
		name  string
		round int
		order journeyAuditCase
		want  string
	}{
		{"unrelated_early_ward", 1, journeyAuditCase{"ward", 10007}, ""},
		{"unrelated_late_ward", 4, journeyAuditCase{"ward", 10002}, ""},
		{"drain_lord", 3, journeyAuditCase{"drain", -6}, "interrupt"},
		{"ward_shen", 3, journeyAuditCase{"ward", 10001}, "absorb"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := journeyAuditOrder(t, r, tc.order)
			c, err := p.Compare(r, stage, b, tc.round, &o)
			if err != nil {
				t.Fatal(err)
			}
			if c.Trial == nil || c.Trial.Log.Orders[1] != c.Original.Log.Orders[1] {
				t.Fatal("lost original enemy order")
			}
			got := ""
			if c.Trial.Seal != nil {
				got = c.Trial.Seal.Kind
			}
			if got != tc.want {
				t.Errorf("round %d: got %q want %q", tc.round, got, tc.want)
			}
		})
	}
	t.Run("preempt_before_cast", func(t *testing.T) {
		r, p, b := journeyAuditBattle(t, stage, func(r *Rules, b *Battle) Order {
			if b.Round == 1 {
				return journeyAuditOrder(t, r, journeyAuditCase{"focus", -6})
			}
			if b.Round == 2 {
				return journeyAuditOrder(t, r, journeyAuditCase{"charge", 10001})
			}
			return Order{}
		})
		s, proof := p.Summarize(r, stage, b)
		if s == nil || proof == nil || s.SealRound != 3 || proof.Seal.Kind != "lordKO" || actionOf(proof.Log.Events, -6) != nil {
			t.Fatalf("focus then charge should defeat the lord before it acts: %+v", s)
		}
	})
}

// Stage 22's first two attackers can be intercepted. The lord would choose
// the last living hero who hurt it in the preceding round. Compare verifies
// the canonical prior rounds and should keep that context for original and trial.
func TestJourneyAuditEchoGuardOrigin(t *testing.T) {
	const stage = 21
	r, p, b := journeyAuditBattle(t, stage, func(r *Rules, b *Battle) Order {
		o := journeyAuditOrder(t, r, journeyAuditCase{"focus", -22})
		if r.ValidOrder(b, 0, o) {
			return o
		}
		return Order{}
	})
	if len(b.Rounds) < 5 {
		t.Fatal("echo fixture no longer reaches round 5")
	}
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	var restored Battle
	if err = json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	hold := Order{}
	c, err := p.Compare(r, stage, &restored, 5, &hold)
	if err != nil {
		t.Fatal(err)
	}
	for _, turn := range []PracticeTurn{c.Original, *c.Trial} {
		found := false
		for i, e := range turn.Log.Events {
			if e.Hero != -22 || !e.Guard {
				continue
			}
			found = true
			alive := map[int]bool{}
			for _, u := range turn.Log.Start {
				alive[u.ID] = u.HP > 0
			}
			for _, a := range turn.Log.Events[:i] {
				for _, h := range a.Hits {
					alive[h.Target] = h.HP > 0
				}
			}
			prev := restored.Rounds[3].Events
			expected := 0
			for j := len(prev) - 1; j >= 0 && expected == 0; j-- {
				a := prev[j]
				if a.Target != -22 || !alive[a.Hero] {
					continue
				}
				for _, h := range a.Hits {
					if h.Damage > 0 {
						expected = a.Hero
						break
					}
				}
			}
			if expected == 0 || expected == e.Target {
				t.Fatalf("missing distinct prior attacker, check fixture: %d", expected)
			}
			if got := turn.Protected[i]; got != expected {
				t.Errorf("round 5 guard protected %d, want prior living attacker %d", got, expected)
			}
		}
		if !found {
			t.Fatal("echo fixture no longer has an intercepted lord")
		}
	}
	after, err := json.Marshal(&restored)
	if err != nil || !bytes.Equal(raw, after) {
		t.Fatal("practice changed official history")
	}
}

func TestJourneyAuditFireExposure(t *testing.T) {
	const stage = 1
	r, _, _ := practiceFixture(t, stage)
	for _, tc := range []struct {
		name string
		cell int
		want bool
	}{
		{"unchanged", 6, false}, {"move out of rear", 4, true}, {"still in rear", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := r.Default
			f.Cells = append([]int(nil), f.Cells...)
			f.Cells[2] = tc.cell
			p, err := NewPractice(stage, f)
			if err != nil {
				t.Fatal(err)
			}
			b, err := r.StartStory(stage, f)
			if err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 2; i++ {
				if err = r.ResolveStory(stage, &b, [2]Order{{}, r.StoryOrder(stage, &b)}, [2]bool{}); err != nil {
					t.Fatal(err)
				}
				c, err := p.Compare(r, stage, &b, i+1, nil)
				if err != nil {
					t.Fatal(err)
				}
				got := c.Original.Seal
				if (got != nil) != (tc.want && i == 1) || got != nil && got.Kind != "reposition" {
					t.Errorf("round %d: seal %+v", i+1, got)
				}
			}
		})
	}
}
