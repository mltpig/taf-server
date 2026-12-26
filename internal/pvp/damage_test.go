package pvp

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
)

// Both attack kinds use one outcome, even for a 15-contact ultimate. Choose
// an exact total so shield use, guard stacking and rounding are observable.
func TestDamageOutcomes(t *testing.T) {
	r := rules(t)
	h := r.Heroes[10019]
	h.NormalDamage, h.UltimateDamage = 789, 789
	r.Heroes[h.ID] = h
	for _, tc := range []struct {
		name    string
		defense string
		crit    bool
		want    Attack
		power   int
	}{
		{"ordinary", "", false, Attack{}, 789},
		{"immune first", "immune", true, Attack{Guard: true, Immune: true}, 0},
		{"dodge", "dodge", true, Attack{Dodge: true}, 0},
		{"block", "block", false, Attack{Block: true}, 473},
		{"critical", "", true, Attack{Crit: true}, 1184},
		{"critical blocked", "block", true, Attack{Block: true, Crit: true}, 710},
		{"critical blocked by guard", "block", true, Attack{Guard: true, Block: true, Crit: true}, 497},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, major := range []bool{false, true} {
				actor, target := h.Unit, r.Heroes[10002].Unit
				target.Passive, actor.Passive = nil, nil
				target.Meter, actor.Meter = 0, 0
				if tc.defense != "" {
					target.Passive = &Passive{Effect: tc.defense, Condition: "incomingMelee", Gain: 50}
					target.Meter = 50
				}
				if tc.crit {
					actor.Passive = &Passive{Effect: "crit", Condition: "faster", Gain: 50}
					actor.Speed, actor.Meter = target.Speed+1, 50
				}
				target.ID, target.Shield = -target.ID, 87
				beats, rage := 1, actor.Rage+r.RageAttack
				if major {
					actor.Rage, beats, rage = r.RageMax, h.Beats, 0
				}
				before := target
				act := r.strike(&actor, &target, 1, 0, tc.want.Guard, roundEffects{})
				if act.Immune != tc.want.Immune || act.Dodge != tc.want.Dodge || act.Block != tc.want.Block || act.Crit != tc.want.Crit || act.Guard != tc.want.Guard ||
					len(act.Hits) != beats || act.Rage != rage || actor.Rage != rage {
					t.Fatalf("incorrect outcome or attacker state %+v", act)
				}
				damage, absorbed := 0, 0
				for _, hit := range act.Hits {
					damage += hit.Damage
					absorbed += hit.Absorbed
					if hit.HP != before.HP-damage {
						t.Fatal("inconsistent HP")
					}
				}
				if absorbed != min(before.Shield, tc.power) || damage+absorbed != tc.power || target.Shield != before.Shield-absorbed {
					t.Fatalf("damage %d absorbed %d target %+v", damage, absorbed, target)
				}
				if tc.power == 0 && (target.HP != before.HP || target.Rage != before.Rage || actor.Meter != 50 || act.HeroMeter != nil) ||
					tc.power > 0 && target.Rage != before.Rage+r.RageHit {
					t.Fatalf("wrong recipient %+v", target)
				}
			}
		})
	}
}

func TestAllHeroUltimateTimelines(t *testing.T) {
	r := rules(t)
	for id, h := range r.Heroes {
		for _, avoid := range []bool{true, false} {
			actor, target := h.Unit, r.Heroes[10002].Unit
			actor.Rage, actor.Passive = r.RageMax, nil
			if avoid {
				target = r.Heroes[10010].Unit
			}
			target.ID = -target.ID
			a := r.strike(&actor, &target, 2, 620, false, roundEffects{spirits: [2]Spirit{{}, r.spirit(3)}})
			if a.Kind != "ultimate" || a.Immune != avoid || a.Rage != 0 || len(a.Hits) != h.Beats || a.End-a.At != 1050 || a.Hits[0].At-a.At != 510 {
				t.Fatalf("hero %d timeline %+v", id, a)
			}
			last := a.At
			for _, hit := range a.Hits {
				if hit.At <= last || hit.At > a.End-250 || hit.FX != h.FX {
					t.Fatalf("hero %d, hit %+v", id, hit)
				}
				last = hit.At
			}
			expected := h.UltimateDamage
			if avoid {
				expected = 0
			}
			if target.MaxHP-target.HP != expected {
				t.Fatalf("hero %d damage %d", id, target.MaxHP-target.HP)
			}
		}
	}
}

func legacyRules(t *testing.T) *Rules {
	t.Helper()
	r := rules(t)
	r.SpiritMax, r.Default.Spirit, r.Spirits = 0, 0, nil
	for id, h := range r.Heroes {
		h.Meter, h.Passive = 0, nil
		r.Heroes[id] = h
	}
	return r
}

func TestLegacyAttackRollsDependOnRoomAndRound(t *testing.T) {
	r := legacyRules(t)
	// Hold actors, orders and priority constant to isolate the seed and
	// round. Comparing only the four flags excludes timestamps and IDs.
	outcomes := func(round int, seed [32]byte) [][4]bool {
		b := mirror(t, r, 0)
		b.Round = round
		for i := range b.Units {
			b.Units[i].Chances = Chances{ImmunePct: 20, DodgePct: 30, BlockPct: 50, CritPct: 50}
		}
		log := playSeed(t, r, &b, seed, Order{}, Order{})
		var rolls [][4]bool
		for _, e := range log.Events {
			rolls = append(rolls, [4]bool{e.Immune, e.Dodge, e.Block, e.Crit})
		}
		return rolls
	}
	first := outcomes(1, [32]byte{31: 1})
	if !slices.Equal(first, outcomes(1, [32]byte{31: 1})) ||
		slices.Equal(first, outcomes(1, [32]byte{31: 2})) ||
		slices.Equal(first, outcomes(2, [32]byte{31: 1})) {
		t.Fatal("rolls must be repeatable for exactly the same room seed and round")
	}
}

// Recorded with the pre-passive engine, mirrored default formation,
// two pass orders and seed 1. Resume after the first sealed round.
func TestLegacyRandomRoomRecovery(t *testing.T) {
	r := legacyRules(t)
	old := map[int]Chances{
		10001: {2, 7, 10, 21},
		10010: {4, 7, 9, 17},
		10006: {1, 8, 7, 24},
		10007: {1, 14, 8, 16},
		10002: {3, 3, 24, 10},
	}
	for id, chances := range old {
		h := r.Heroes[id]
		h.Chances = chances
		r.Heroes[id] = h
	}
	b := mirror(t, r, 0)
	seed := [32]byte{31: 1}
	first := playSeed(t, r, &b, seed, Order{}, Order{})
	if !first.Events[5].Block || !first.Events[5].Crit || !first.Events[8].Dodge {
		t.Fatal("legacy opening changed")
	}
	var saved Rules
	var restored Battle
	if err := json.Unmarshal(encode(t, r), &saved); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encode(t, b), &restored); err != nil {
		t.Fatal(err)
	}
	second := playSeed(t, &saved, &restored, seed, Order{}, Order{})
	if !second.Events[3].Immune || !second.Events[6].Block || !second.Events[6].Crit ||
		restored.unit(10002).HP != 584 || restored.unit(-10002).HP != 525 ||
		!bytes.Equal(encode(t, first), encode(t, restored.Rounds[0])) {
		t.Fatal("legacy restart changed the original report or the next attack stream")
	}
}

func TestFrozenLegacyRules(t *testing.T) {
	r := legacyRules(t)
	// Recreate the shape of pre-upgrade private and public JSON.
	r.UltimateMs, r.UltimateHitMs, r.RecoverMs = 960, 410, 180
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(encode(t, r), &raw); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"CritDamagePct", "BlockReductionPct", "UltimateHoldMs", "SpiritMax", "Spirits"} {
		delete(raw, name)
	}
	var frozen Rules
	if err := json.Unmarshal(encode(t, raw), &frozen); err != nil {
		t.Fatal(err)
	}
	b := mirror(t, &frozen, 1)
	first := play(t, &frozen, &b, Order{}, Order{})
	first.PlaybackMs = 0
	prefix := encode(t, first)
	if bytes.Contains(prefix, []byte("Pct")) || bytes.Contains(prefix, []byte("playbackMs")) {
		t.Fatal("legacy timeline gained new fields")
	}
	b.Rounds[0] = first
	b.unit(-10010).Rage = frozen.RageMax
	next := play(t, &frozen, &b, Order{}, Order{})
	if !bytes.Equal(prefix, encode(t, b.Rounds[0])) || next.PlaybackMs != next.DurationMs {
		t.Fatal("rewrote legacy timeline or changed time budget")
	}
	for _, e := range next.Events {
		if e.Crit || e.Block || e.Immune || e.Dodge || e.Kind == "ultimate" && e.End-e.At != 960 {
			t.Fatalf("legacy attack %+v", e)
		}
	}
}
