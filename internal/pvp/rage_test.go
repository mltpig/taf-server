package pvp

import (
	"encoding/json"
	"testing"
)

// Keep hit gains out of this sample so both teams can spend exactly 200 in
// two turns, including the lord, companion beasts and a five-target medium.
func TestRageCarriesAcrossRoundsAndRestore(t *testing.T) {
	r, err := tacticsRules(t).ForStory(0)
	if err != nil {
		t.Fatal(err)
	}
	r.RageHit = 0
	r.Story.InitialRage, r.Story.LordRage = 2*r.RageMax, 2*r.RageMax
	if err := r.Story.validate(r); err != nil {
		t.Fatal(err)
	}
	for _, id := range r.Default.Team {
		h := r.Heroes[id]
		h.Rage = 2 * r.RageMax
		r.Heroes[id] = h
	}
	if err := r.validate(); err != nil {
		t.Fatal(err)
	}
	b, err := r.StartStory(0, r.Default)
	if err != nil {
		t.Fatal(err)
	}
	for i := range b.Units {
		b.Units[i].HP, b.Units[i].MaxHP = 100000, 100000
	}
	for i, want := range []int{r.RageMax, 0, r.RageAttack} {
		if i == 1 {
			var saved Rules
			var restored Battle
			if err := json.Unmarshal(encode(t, r), &saved); err != nil || !saved.CarryRage {
				t.Fatal("missing rage rule after saving", err)
			}
			if err := json.Unmarshal(encode(t, b), &restored); err != nil {
				t.Fatal(err)
			}
			r, b = &saved, restored
		}
		if err := r.ResolveStory(0, &b, [2]Order{}, [2]bool{}); err != nil {
			t.Fatal(err)
		}
		log := b.Rounds[i]
		if len(log.Actions) != len(b.Units) {
			t.Fatal("banked rage changed the number of turns")
		}
		for _, f := range log.Actions {
			targets, kind := 1, "normal"
			if i < 2 {
				kind = "ultimate"
				switch f.Actor {
				case 10034:
					targets = teamSize
				case -2: // two heroes share the firebird's target lane
					targets = 2
				}
			}
			if f.Kind != kind || len(f.Events) != targets || b.unit(f.Actor).Rage != want {
				t.Fatalf("round %d actor %d: got %s, %d targets, %d rage", i+1, f.Actor, f.Kind, len(f.Events), b.unit(f.Actor).Rage)
			}
			for _, e := range f.Events {
				if e.Rage != want {
					t.Fatalf("unexpected secondary cast rage: %d, want %d", e.Rage, want)
				}
			}
		}
	}
}

func TestRageOnHitAndOldSnapshots(t *testing.T) {
	r := tacticsRules(t)
	// Fresh rooms take the cost from the frozen rule, not a literal 100.
	r.RageMax = 90
	before := *r
	before.CarryRage = false
	var saved Rules
	if err := json.Unmarshal(encode(t, before), &saved); err != nil {
		t.Fatal(err)
	}
	for _, rule := range []*Rules{r, &saved} {
		actor, victim := rule.Heroes[10019].Unit, rule.Heroes[10007].Unit
		actor.Rage, victim.Rage = rule.RageMax-1, rule.RageMax-1
		victim.ID, victim.Passive = -victim.ID, nil
		wantActor, wantVictim := rule.RageMax, rule.RageMax
		if rule == r {
			wantActor, wantVictim = actor.Rage+rule.RageAttack, victim.Rage+rule.RageHit
		}
		normal := rule.strike(&actor, &victim, 1, 0, false, roundEffects{})
		if normal.Kind != "normal" || normal.Rage != wantActor || normal.Hits[0].Rage != wantVictim {
			t.Fatalf("carry=%v: wrong attack or hit gains %+v", rule.CarryRage, normal)
		}
		ult := rule.strike(&actor, &victim, 2, 0, false, roundEffects{})
		if ult.Kind != "ultimate" || ult.Rage != wantActor-rule.RageMax || len(ult.Hits) != rule.Heroes[10019].Beats {
			t.Fatalf("carry=%v: wrong cost or hits %+v", rule.CarryRage, ult)
		}
		if rule == r {
			wantVictim += rule.RageHit
		}
		for _, h := range ult.Hits {
			if h.Rage != wantVictim {
				t.Fatalf("carry=%v: multi-hit rage %d, want %d", rule.CarryRage, h.Rage, wantVictim)
			}
		}
	}
}

func TestStoryRageTransfersAboveCost(t *testing.T) {
	s := beastSpreadTurn(t, "all", teamSize)
	s.Key, s.Rage = "siphon", 20
	u := &s.b.Units[0]
	s.lord.Rage, u.Rage = 220, 13
	s.open()
	if s.lord.Rage != 233 || u.Rage != 0 {
		t.Fatal("siphon must not reverse or create rage above the cost")
	}
	s.Key = "devour"
	s.b.Rounds = []Round{{Events: []Attack{{Hero: s.lord.ID, Hits: []Hit{{HP: 0}}}}}}
	s.open()
	if s.lord.Rage != 233 {
		t.Fatal("full-rage effect discarded a banked ultimate")
	}
}
