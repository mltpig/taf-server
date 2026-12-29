package pvp

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func tacticsRules(t *testing.T) *Rules {
	t.Helper()
	r, err := rules(t).WithMediums()
	if err != nil {
		t.Fatal(err)
	}
	// Same starter lineup as the live game, including Jiang Tinglan.
	r.Default.Team = slices.Clone(r.Default.Team)
	r.Default.Team[2] = 10034
	return r
}

func TestTacticsScope(t *testing.T) {
	r := tacticsRules(t)
	b := mirror(t, r, 0)
	p := r.Public()
	if !r.Automatic() || p["automatic"] != true || p["missLimit"] != 0 || p["firstSeconds"] != 30 ||
		p["turnSeconds"] != 16 || p["tactics"] != r.Lab.Tactics || b.Tactics == nil ||
		*b.Tactics != (Tactics{FirstMs: 30000, DecisionMs: 16000, RestBonus: 1, CounterBonus: 1, Cooldown: 1}) ||
		len(b.Skills) != 4 || !slices.Equal(b.Skills, p["tacticSkills"].([]Skill)) || b.ManaMax != 5 || b.Mana != [2]int{3, 3} {
		t.Fatal("live rules or opening snapshot missing")
	}
	for i, name := range []string{"破阵", "护心", "截脉", "抢势"} {
		s := lookupSkill(b.Skills, i+1)
		if s.Name != name || strings.Contains(s.Hint, "{value}") {
			t.Fatalf("unexpected tactic %+v", s)
		}
	}
	r.Lab.Tactics.Cooldown = 3
	r.Lab.TacticSkills[0].Cost = 5
	if b.Tactics.Cooldown != 1 || b.Skills[0].Cost != 2 {
		t.Fatal("published live battle uses mutable lobby data")
	}
	story, err := r.StartStory(0, r.Default)
	if err != nil || story.Tactics != nil || len(story.Skills) != 0 || story.ManaMax != 0 || r.ValidOrder(&story, 0, Order{4, 10034}) {
		t.Fatal("duel orders leaked into campaign", err)
	}
	// A room frozen before the update must keep automatic progression.
	r.Lab.Tactics, r.Lab.TacticSkills = nil, nil
	old := mirror(t, r, 0)
	if old.Tactics != nil || r.ValidOrder(&old, 0, Order{4, 10034}) || play(t, r, &old, Order{}, Order{}).Tactic != nil {
		t.Fatal("old duel changed")
	}
	manual := rules(t)
	legacy := mirror(t, manual, 0)
	if legacy.Tactics != nil || legacy.Skills[0].Name != "点杀" || play(t, manual, &legacy, Order{4, 10010}, Order{3, 10010}).Tactic != nil {
		t.Fatal("legacy manual rules changed")
	}
}

func TestTacticsCountersAndTargeting(t *testing.T) {
	r := tacticsRules(t)
	for _, sign := range []int{1, -1} {
		seat := side(sign)
		target, guard := -sign*10010, -sign*10002
		for _, tc := range []struct {
			attack, reply Order
			blocked       int // 0 attacker, 1 defender, -1 neither
			rage, shield  int
			mana          [2]int
		}{
			{Order{1, target}, Order{2, target}, 0, 90, 450, [2]int{2, 3}},
			{Order{3, target}, Order{2, target}, 0, 90, 450, [2]int{3, 3}},
			{Order{3, target}, Order{4, target}, 1, 50, 0, [2]int{4, 2}},
			{Order{1, target}, Order{2, guard}, -1, 90, 0, [2]int{2, 2}},
			{Order{3, guard}, Order{4, target}, -1, 125, 0, [2]int{3, 2}},
		} {
			b := mirror(t, r, seat)
			b.unit(target).Rage = 90
			var orders [2]Order
			orders[seat], orders[1-seat] = tc.attack, tc.reply
			log := play(t, r, &b, orders[0], orders[1])
			start := Battle{Units: log.Start}
			v := log.Tactic
			if log.Orders != orders || v.Before != [2]int{3, 3} || v.After != b.Mana ||
				v.Blocked[seat] != (tc.blocked == 0) || v.Blocked[1-seat] != (tc.blocked == 1) ||
				v.After[seat] != tc.mana[0] || v.After[1-seat] != tc.mana[1] ||
				start.unit(target).Rage != tc.rage || start.unit(target).Shield != tc.shield || b.unit(target).Shield != 0 {
				t.Fatalf("seat %d, orders %+v: incorrect reveal %+v", seat, orders, v)
			}
			switch {
			case tc.attack.Skill == 1 && tc.blocked == -1:
				var strikes []Attack
				for _, e := range log.Events {
					if side(e.Hero) == seat {
						strikes = append(strikes, e)
					}
				}
				if strikes[0].Target != target || strikes[1].Target != target || strikes[0].Guard || strikes[1].Guard ||
					!strikes[2].Guard || !strikes[3].Guard || strikes[4].Guard || strikes[2].Hits[0].Absorbed <= 0 {
					t.Fatal("focus consumed intercepts, failed to bypass or erased ward")
				}
			case tc.blocked == 0:
				if !log.Events[0].Guard || log.Events[0].Target != guard || v.Rage != [2]int{} {
					t.Fatal("ward did not restore normal targeting or cancel drain")
				}
			case tc.blocked == 1:
				if v.Rage[seat] != -40 || v.Rage[1-seat] != 0 || log.Queue[0] == target {
					t.Fatal("drain did not cancel both charge effects")
				}
			default:
				if v.Rage[seat] != -20 || v.Rage[1-seat] != 35 || log.Queue[0] != target || log.Actions[0].Kind != "ultimate" || log.Events[0].Rage != 25 {
					t.Fatal("missed counter changed charge, wrong actual rage delta")
				}
			}
		}
	}
}

func TestTacticsChargeOrder(t *testing.T) {
	r := tacticsRules(t)
	for priority := range 2 {
		base := mirror(t, r, priority)
		sign := 1 - 2*priority
		// The second speed group reverses the original priority.
		if got := r.MirrorFirst(&base, []int{-10001, -10010}); !slices.Equal(got, []int{-sign * 10001, sign * 10010}) {
			t.Fatal("preview skipped alternating ties", priority, got)
		}
		queue := play(t, r, &base, Order{}, Order{}).Queue
		for _, right := range []int{-10034, -10001} {
			b := mirror(t, r, priority)
			b.unit(10034).Rage = 65
			log := play(t, r, &b, Order{4, 10034}, Order{4, right})
			var first, rest []int
			for _, id := range queue {
				if id == 10034 || id == right {
					first = append(first, id)
				} else {
					rest = append(rest, id)
				}
			}
			if !slices.Equal(log.Queue, append(first, rest...)) || log.Tactic.Rage != [2]int{35, 35} || len(log.Actions) != 10 {
				t.Fatal("charge changed base tie order or action count", log.Queue)
			}
			cast := log.Actions[slices.Index(log.Queue, 10034)]
			if cast.Actor != 10034 || cast.Kind != "ultimate" || len(cast.Events) != teamSize {
				t.Fatal("promoted medium did not cast its multi-target ultimate")
			}
		}
	}
}

func TestTacticsCooldownAndRecovery(t *testing.T) {
	r := tacticsRules(t)
	b := mirror(t, r, 0)
	b.unit(10007).HP = 0
	for _, order := range []Order{{1, 10001}, {2, -10010}, {4, 10007}, {0, 10001}, {3, -999}, {5, 10001}} {
		if r.ValidOrder(&b, 0, order) {
			t.Fatal("invalid order accepted", order)
		}
	}
	b.Mana[0] = 1
	if r.ValidOrder(&b, 0, Order{1, -10010}) || !r.ValidOrder(&b, 0, Order{3, -10010}) {
		t.Fatal("cost not enforced")
	}
	b = mirror(t, r, 0)
	play(t, r, &b, Order{1, -10010}, Order{2, -10010})
	var restored Battle
	if err := json.Unmarshal(encode(t, b), &restored); err != nil {
		t.Fatal(err)
	}
	before := encode(t, restored)
	if r.ValidOrder(&restored, 0, Order{1, -10001}) || r.ValidOrder(&restored, 1, Order{2, -10001}) ||
		!r.ValidOrder(&restored, 1, Order{1, 10001}) || !r.ValidOrder(&restored, 0, Order{2, 10001}) ||
		r.Resolve(&restored, [2]Order{{2, 10001}, {2, -10001}}, [2]bool{}, [32]byte{}) == nil ||
		r.Resolve(&restored, [2]Order{{2, 10001}, {}}, [2]bool{true, false}, [32]byte{}) == nil ||
		!bytes.Equal(before, encode(t, restored)) {
		t.Fatal("countered order not cooling down, or invalid pair changed battle")
	}
	if err := r.Resolve(&restored, [2]Order{}, [2]bool{false, true}, [32]byte{}); err != nil {
		t.Fatal(err)
	}
	if restored.Mana != [2]int{4, 4} || restored.Rounds[1].Tactic.Before != restored.Rounds[0].Tactic.After ||
		!r.ValidOrder(&restored, 0, Order{1, -10010}) || !r.ValidOrder(&restored, 1, Order{2, -10010}) {
		t.Fatal("automatic pass earned bonus, manual pass lost bonus, or cooldown not released")
	}
	if play(t, r, &restored, Order{}, Order{}).Tactic.After != [2]int{5, 5} {
		t.Fatal("mana cap violated")
	}
}

// Change only the opening sealed orders in a mirrored starter duel.
func TestTacticsOpeningSwingsDuel(t *testing.T) {
	r := tacticsRules(t)
	for _, tc := range []struct {
		left, right    Order
		winner, rounds int
	}{
		{Order{}, Order{}, 1, 8},
		{Order{1, -10010}, Order{}, 0, 10},
		{Order{1, -10010}, Order{2, -10010}, 1, 8},
		{Order{4, 10010}, Order{}, 0, 10},
		{Order{4, 10010}, Order{3, 10010}, 1, 8},
	} {
		b := mirror(t, r, 0)
		play(t, r, &b, tc.left, tc.right)
		for b.Reason == "pending" {
			play(t, r, &b, Order{}, Order{})
		}
		if b.Winner != tc.winner || len(b.Rounds) != tc.rounds || b.Rounds[len(b.Rounds)-1].Tactic.After != b.Mana {
			t.Fatalf("opening %+v/%+v: winner %d after %d rounds", tc.left, tc.right, b.Winner, len(b.Rounds))
		}
	}
}
