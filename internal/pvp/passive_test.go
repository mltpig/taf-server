package pvp

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestPassiveRoster(t *testing.T) {
	r := rules(t)
	if r.SpiritMax != 100 || r.Default.Spirit != 1 || len(r.Spirits) != 4 {
		t.Fatal("missing spirit configuration")
	}
	f := r.Default
	f.Spirit = 0
	other := r.Default
	other.Spirit = 4
	b, err := r.Start([2]Formation{f, other}, 0)
	if err != nil || !slices.Equal(b.Spirits, []int{1, 4}) {
		t.Fatal("default or chosen spirit lost", err)
	}
	for _, field := range []string{"immunePct", "dodgePct", "blockPct", "critPct"} {
		if bytes.Contains(encode(t, r.Public()), []byte(field)) {
			t.Fatal("published obsolete probability", field)
		}
	}
	names := make(map[string]bool)
	for _, h := range r.Heroes {
		p := h.Passive
		if p == nil || names[p.Name] || strings.Contains(p.Hint, "{") || p.Initial != h.Meter {
			t.Fatalf("missing or duplicate passive, unresolved hint or wrong initial meter %+v", h)
		}
		names[p.Name] = true
	}
	// Frozen rooms may still have untrained heroes. Assigning a guardian
	// never grants those units a new passive.
	actor, target := r.Heroes[10004].Unit, r.Heroes[10011].Unit
	actor.Passive, target.Passive, actor.Meter, target.Meter = nil, nil, 0, 0
	actor.ID = -actor.ID
	actor.Rage = r.RageMax
	a := r.strike(&actor, &target, 1, 0, true, r.effects(&b, [32]byte{}))
	if a.HeroMeter != nil || a.TargetMeter != nil || a.HeroBonus != 0 || a.TargetBonus != 0 ||
		a.Crit || a.Dodge || a.Block || a.Immune {
		t.Fatal("spirit granted a passive to an untrained hero")
	}
}

func TestAllPassiveConditions(t *testing.T) {
	r := rules(t)
	for _, tc := range []struct {
		id, spirit, initial, gain int
		name                      string
	}{
		{10002, 1, 35, 45, "铁壁"}, {10019, 1, 25, 38, "金身"}, {10023, 1, 40, 45, "守拙"},
		{10007, 2, 30, 35, "掠影"}, {10018, 2, 20, 25, "追风"}, {10027, 2, 25, 42, "残影"},
		{10010, 3, 25, 55, "冰魄"}, {10009, 3, 30, 30, "归元"}, {10030, 3, 40, 40, "余音"},
		{10001, 4, 25, 55, "血锋"}, {10003, 4, 20, 30, "穿云"}, {10006, 4, 40, 40, "焚心"},
		{10004, 2, 35, 45, "逆潮"}, {10011, 1, 35, 50, "凝朱"}, {10017, 4, 10, 24, "定羽"},
		{10021, 4, 60, 50, "牵影"}, {10024, 4, 15, 34, "留瘴"}, {10025, 3, 40, 60, "花界"},
		{10029, 1, 25, 25, "镇岸"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u, s := r.Heroes[tc.id].Unit, r.spirit(tc.spirit)
			p := u.Passive
			if p == nil || p.Name != tc.name || p.Initial != tc.initial || p.Gain != tc.gain || p.Effect != s.Effect || s.Bonus != 20 {
				t.Fatalf("unexpected configuration %+v %+v", u, s)
			}
			for _, valid := range []bool{false, true} {
				for _, matching := range []bool{false, true} {
					actor, target := r.Heroes[10004].Unit, r.Heroes[10011].Unit
					actor.Passive, target.Passive = nil, nil
					owner := &target
					if tc.spirit == 4 {
						owner = &actor
					}
					*owner = u
					target.ID, target.MaxHP, target.HP = -target.ID, 10000, 10000
					var effects roundEffects
					guard, major := false, false
					switch tc.id {
					case 10004:
						if valid {
							effects.previous = []Attack{{Hero: target.ID, Kind: "ultimate"}}
						}
					case 10011:
						major = true
						if !valid {
							effects.current = []Attack{{Hero: target.ID, Kind: "normal"}}
						}
					case 10017:
						actor.Cell, target.Cell = 3, 5
						if !valid {
							target.Cell++
						}
					case 10021:
						hit := Hit{Absorbed: 100}
						if valid {
							hit.Damage = 1
						}
						effects.current = []Attack{{Hero: 10001, Target: target.ID, Kind: "ultimate", Hits: []Hit{{Absorbed: 50}, hit}}}
					case 10024:
						effects.previous = []Attack{{Hero: actor.ID, Target: target.ID, Dodge: !valid}}
					case 10025:
						effects.current = []Attack{{Hero: target.ID, Target: actor.ID, Kind: "ultimate", Immune: !valid}}
					case 10029:
						target.Cell = 8
						if !valid {
							target.Cell--
						}
					case 10002:
						guard = valid
					case 10019, 10007:
						major = !valid
					case 10001, 10010:
						major = valid
					case 10018:
						actor.Ranged = valid
					case 10027:
						actor.Ranged = !valid
					case 10006, 10009, 10023:
						target.HP = 5000
						if tc.id == 10023 {
							target.HP = 6000
						}
						if !valid {
							target.HP++ // Damage from this attack cannot qualify itself.
						}
					case 10030:
						target.Rage = 75
						if !valid {
							target.Rage-- // Nor can the incoming hit's rage qualify itself.
						}
					case 10003:
						target.Speed = actor.Speed
						if valid {
							target.Speed--
						}
					}
					if major {
						actor.Rage = r.RageMax
					}
					effects.spirits[side(owner.ID)] = r.spirit(tc.spirit%4 + 1)
					if matching {
						effects.spirits[side(owner.ID)] = s
					}
					a := r.strike(&actor, &target, 1, 0, guard, effects)
					meter, bonus := a.TargetMeter, a.TargetBonus
					if owner == &actor {
						meter, bonus = a.HeroMeter, a.HeroBonus
					}
					want, extra := tc.initial, 0
					if valid {
						if matching {
							extra = 20
						}
						want += tc.gain + extra
					}
					if bonus != extra || (meter != nil) != valid || owner.Meter != want%100 ||
						meter != nil && *meter != owner.Meter || a.Block != (want >= 100 && tc.spirit == 1) ||
						a.Dodge != (want >= 100 && tc.spirit == 2) || a.Immune != (want >= 100 && tc.spirit == 3) || a.Crit != (want >= 100 && tc.spirit == 4) {
						t.Fatalf("condition %t spirit %t meter %d attack %+v", valid, matching, owner.Meter, a)
					}
				}
			}
		})
	}
}

func TestPassiveDuelAndOverflow(t *testing.T) {
	r := rules(t)
	fx := roundEffects{spirits: [2]Spirit{r.spirit(4), r.spirit(3)}}
	actor, target := r.Heroes[10001].Unit, r.Heroes[10010].Unit
	actor.Rage, target.ID, target.Shield = r.RageMax, -target.ID, 500
	a := r.strike(&actor, &target, 1, 0, false, fx)
	// Ice cancels the entire ultimate. Blood Edge keeps its initial 25.
	if !a.Immune || a.HeroMeter != nil || a.HeroBonus != 0 || actor.Meter != 25 || actor.Rage != 0 ||
		target.Shield != 500 || target.Meter != 0 || !bytes.Contains(encode(t, a), []byte(`"targetMeter":0`)) {
		t.Fatalf("immune precedence %+v", a)
	}
	actor.Rage = r.RageMax
	next := r.strike(&actor, &target, 2, 0, false, fx)
	if !next.Crit || next.Immune || *next.TargetMeter != 75 || target.Meter != 75 || actor.Meter != 0 ||
		!bytes.Contains(encode(t, next), []byte(`"heroMeter":0`)) || *a.TargetMeter != 0 {
		t.Fatalf("second attack or prior meter was wrong: %+v", next)
	}
	actor.Rage = r.RageMax
	last := r.strike(&actor, &target, 3, 0, false, fx)
	if !last.Immune || *last.TargetMeter != 50 || *next.TargetMeter != 75 || *a.TargetMeter != 0 {
		t.Fatal("lost overflow or modified a recorded meter")
	}
}

func TestWindAndUnscaledHealth(t *testing.T) {
	r := rules(t)
	for id, hp := range map[int]int{10004: 1850, 10011: 1900, 10017: 1650, 10021: 1750, 10024: 1720, 10025: 1870, 10029: 1900} {
		u := r.Heroes[id].Unit
		if u.Passive == nil || u.HP != hp || u.MaxHP != hp {
			t.Fatalf("unexpected compensation or missing passive on hero %d: %+v", id, u)
		}
	}
	for spirit, firstDodge := range map[int]int{1: 4, 2: 2} {
		actor, target := r.Heroes[10004].Unit, r.Heroes[10018].Unit
		target.ID = -target.ID
		fx := roundEffects{spirits: [2]Spirit{{}, r.spirit(spirit)}}
		for i := 1; i <= firstDodge; i++ {
			actor.Rage = 0
			a := r.strike(&actor, &target, i, 0, false, fx)
			if a.Dodge != (i == firstDodge) {
				t.Fatalf("spirit %d, ranged hit %d, meter %d, dodge %v", spirit, i, target.Meter, a.Dodge)
			}
		}
	}
}

func TestPassivesDoNotUseRandomSeed(t *testing.T) {
	r := rules(t)
	a, b := mirror(t, r, 0), mirror(t, r, 0)
	for a.Reason == "pending" {
		playSeed(t, r, &a, [32]byte{1: 20}, Order{}, Order{})
		playSeed(t, r, &b, [32]byte{2: 18}, Order{}, Order{})
	}
	if !bytes.Equal(encode(t, a), encode(t, b)) {
		t.Fatal("a room seed changed the outcome of a passive battle")
	}
}

// Check the last and current round separately, always from the pre-hit state.
// The mirrored target shares an unsigned hero ID with its attacker.
func TestPassiveHistoryBoundaries(t *testing.T) {
	r := rules(t)
	for _, tc := range []struct {
		name          string
		id            int
		self, other   int
		now, previous []Attack
		want          bool
	}{
		{"tide starts on cast even if avoided", 10004, 1, 7, []Attack{{Hero: -10004, Kind: "ultimate", Dodge: true}}, nil, true},
		{"tide ends at next action", 10004, 1, 7, []Attack{{Hero: -10004, Kind: "normal"}}, []Attack{{Hero: -10004, Kind: "ultimate"}}, false},
		{"opponent's tide does not transfer", 10004, 1, 7, nil, []Attack{{Hero: 10004, Kind: "ultimate"}}, false},
		{"prior action does not close cinnabar window", 10011, 1, 7, nil, []Attack{{Hero: -10011, Kind: "normal"}}, true},
		{"arrow crosses lane", 10017, 2, 3, nil, nil, false},
		{"arrow aligned across columns", 10017, 6, 8, nil, nil, true},
		{"thread follows prior ally", 10021, 2, 7, nil, []Attack{{Hero: 10017, Target: -10021, Kind: "ultimate", Hits: []Hit{{Damage: 1}}}}, true},
		{"thread ignores own ultimate", 10021, 2, 7, nil, []Attack{{Hero: 10021, Target: -10021, Kind: "ultimate", Hits: []Hit{{Damage: 1}}}}, false},
		{"thread ignores different target", 10021, 2, 7, []Attack{{Hero: 10017, Target: -10004, Kind: "ultimate", Hits: []Hit{{Damage: 1}}}}, nil, false},
		{"thread ignores normal", 10021, 2, 7, []Attack{{Hero: 10017, Target: -10021, Kind: "normal", Hits: []Hit{{Damage: 1}}}}, nil, false},
		{"venom loses switched target", 10024, 2, 4, nil, []Attack{{Hero: 10024, Target: -10017}}, false},
		{"venom keeps shielded hit", 10024, 2, 4, nil, []Attack{{Hero: 10024, Target: -10024, Hits: []Hit{{Absorbed: 100}}}}, true},
		{"venom ignores enemy copy", 10024, 2, 4, nil, []Attack{{Hero: -10024, Target: 10024}}, false},
		{"flower resets each round", 10025, 0, 2, nil, []Attack{{Hero: 10024, Target: -10025}}, false},
		{"flower needs own ultimate", 10025, 0, 2, []Attack{{Hero: 10024, Target: -10025, Hits: []Hit{{Absorbed: 1}}}}, nil, false},
		{"shielded flower opens", 10025, 0, 2, []Attack{{Hero: -10025, Target: 10024, Kind: "ultimate", Hits: []Hit{{Absorbed: 1}}}}, nil, true},
		{"flower before own cast cannot spend it", 10025, 0, 2, []Attack{{Hero: 10024, Target: -10025}, {Hero: -10025, Target: 10024, Kind: "ultimate"}}, nil, true},
		{"flower lasts through next normal", 10025, 0, 2, []Attack{{Hero: -10025, Target: 10024, Kind: "normal"}}, []Attack{{Hero: -10025, Target: 10024, Kind: "ultimate"}}, true},
		{"flower cannot cross mirrored sides", 10025, 0, 2, nil, []Attack{{Hero: 10025, Target: -10024, Kind: "ultimate"}}, false},
		{"flower ignores avoided cast", 10025, 0, 2, nil, []Attack{{Hero: -10025, Target: 10024, Kind: "ultimate", Dodge: true}}, false},
		{"flower ignores immune target", 10025, 0, 2, nil, []Attack{{Hero: -10025, Target: 10024, Kind: "ultimate", Immune: true}}, false},
		{"spent flower stays closed across rounds", 10025, 0, 2, nil, []Attack{{Hero: -10025, Target: 10024, Kind: "ultimate"}, {Hero: 10024, Target: -10025, Immune: true}}, false},
		{"shielded response spends flower", 10025, 0, 2, []Attack{{Hero: 10024, Target: -10025, Hits: []Hit{{Absorbed: 90}}}}, []Attack{{Hero: -10025, Target: 10024, Kind: "ultimate"}}, false},
		{"shore aligned back row", 10029, 6, 8, nil, nil, true},
		{"shore front across lanes", 10029, 2, 8, nil, nil, true},
		{"shore rear across lanes", 10029, 0, 8, nil, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := r.Heroes[tc.id].Passive
			actor, target := Unit{ID: tc.id, Cell: tc.other}, Unit{ID: -tc.id, Cell: tc.self}
			if p.Effect == "crit" {
				actor.Cell, target.Cell = tc.self, tc.other
			}
			fx := roundEffects{current: tc.now, previous: tc.previous}
			if p.qualifies(&Attack{Kind: "ultimate"}, &actor, &target, &fx) != tc.want {
				t.Error("wrong condition")
			}
			if tc.id == 10011 && p.qualifies(&Attack{Kind: "normal"}, &actor, &target, &fx) {
				t.Error("normal attack activated cinnabar")
			}
		})
	}
}

func TestSevenPassivesOnResume(t *testing.T) {
	r := rules(t)
	b, err := r.Start([2]Formation{
		{Team: []int{10021, 10017, 10024, 10023, 10001}, Cells: []int{2, 3, 6, 8, 5}, Spirit: 4},
		{Team: []int{10019, 10004, 10011, 10025, 10029}, Cells: []int{2, 3, 6, 8, 5}, Spirit: 1},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	orders := map[int][2]Order{1: {{1, -10004}, {2, -10004}}, 3: {{}, {2, -10025}}, 4: {{3, -10019}, {}}}
	fired := map[int]bool{}
	for b.Reason == "pending" {
		var restored Battle
		if err := json.Unmarshal(encode(t, b), &restored); err != nil {
			t.Fatal(err)
		}
		o := orders[b.Round]
		log := play(t, r, &b, o[0], o[1])
		play(t, r, &restored, o[0], o[1])
		if !bytes.Equal(encode(t, b), encode(t, restored)) {
			t.Fatalf("reconnect changed round %d", log.Round)
		}
		checkPlayback(t, r, &b, log)
		for _, e := range log.Events {
			if e.Crit {
				fired[e.Hero] = true
			}
			if e.Immune || e.Block || e.Dodge {
				fired[e.Target] = true
			}
		}
	}
	for _, id := range []int{10021, 10017, 10024, -10004, -10011, -10025, -10029} {
		if !fired[id] {
			t.Errorf("no trigger for %d", id)
		}
	}
}

// A six-beat cast opens one opportunity. Repeating this loop also checks
// the residual charge after the first and second immune responses.
func TestBloomConsumption(t *testing.T) {
	r := rules(t)
	for _, tc := range []struct {
		spirit int
		meters []int
		immune []bool
	}{
		{1, []int{0, 60, 20}, []bool{true, false, true}},
		{3, []int{20, 0, 80}, []bool{true, true, false}},
	} {
		tang, foe := r.Heroes[10025].Unit, r.Heroes[10019].Unit
		foe.ID = -foe.ID
		foe.Passive = nil
		foe.HP, foe.MaxHP = 100000, 100000
		tang.HP, tang.MaxHP = 100000, 100000
		state := roundEffects{spirits: [2]Spirit{r.spirit(tc.spirit), r.spirit(1)}}
		for i, want := range tc.meters {
			state.current = nil
			tang.Rage = r.RageMax
			cast := r.strike(&tang, &foe, 2*i+1, 0, false, state)
			if cast.Kind != "ultimate" || len(cast.Hits) != 6 || cast.HeroMeter != nil {
				t.Fatalf("incorrect flower cast: %+v", cast)
			}
			state.previous = []Attack{cast}
			foe.Rage = r.RageMax
			tang.Shield = 90
			before := tang.HP
			hit := r.strike(&foe, &tang, 2*i+2, cast.End, false, state)
			if hit.TargetMeter == nil || *hit.TargetMeter != want || hit.Immune != tc.immune[i] || len(hit.Hits) < 2 {
				t.Fatalf("spirit %d cast %d: %+v", tc.spirit, i, hit)
			}
			if hit.Immune && (tang.HP != before || tang.Rage != 0 || tang.Shield != 90) {
				t.Fatal("immunity did not protect the whole attack")
			}
			state.current = []Attack{hit}
			extra := r.Heroes[10001].Unit
			extra.ID = -extra.ID
			second := r.strike(&extra, &tang, hit.Round, hit.End, false, state)
			if second.TargetMeter != nil || second.Immune || tang.Meter != want || tang.HP >= before {
				t.Fatal("second attack reused the same bloom")
			}
			state.previous = []Attack{hit, second}
		}
	}
	// Existing duels restore the old condition from their frozen config.
	old := Passive{Condition: "repeatHit", Effect: "immune", Initial: 30, Gain: 35}
	history := roundEffects{current: []Attack{{Hero: -10004, Target: 10025}}}
	if !old.validCondition(false, r.RageMax) || !old.qualifies(&Attack{}, &Unit{ID: -10001}, &Unit{ID: 10025}, &history) {
		t.Fatal("retired repeatHit condition was lost")
	}
}
