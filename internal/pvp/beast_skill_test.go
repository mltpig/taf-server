package pvp

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
)

func TestBeastSkillRoster(t *testing.T) {
	base := rules(t)
	live, err := base.WithMediums()
	if err != nil {
		t.Fatal(err)
	}
	stages := live.StoryStages()
	groups := 0
	for id, stage := range stages {
		r, err := live.ForStory(id)
		if err != nil {
			t.Fatal(err)
		}
		for i, foe := range stage.Foes {
			info := stage.BeastSkills[i]
			if info.Name == "" || info.Hint == "" || info.Targets < 1 || info != stages[foe].BeastSkills[0] || info != r.Story.Beasts[i].info() {
				t.Fatalf("stage %d: missing or inconsistent skill for species %d", id, foe)
			}
		}
		if base.story(id).BeastSkills != [teamSize]BeastSkillInfo{} {
			t.Fatalf("stage %d: command puzzle received live skills", id)
		}
		if stage.BeastSkills[0].Targets > 1 {
			groups++
		}
		b, err := r.StartStory(id, r.Default)
		if err != nil {
			t.Fatal(err)
		}
		b.Units[teamSize].Rage, b.Units[teamSize].Speed = r.RageMax, 1000
		if err := r.ResolveStory(id, &b, [2]Order{}, [2]bool{}); err != nil {
			t.Fatal(err)
		}
		f := b.Rounds[0].Actions[0]
		if f.Actor != -1-id || f.Kind != "ultimate" || f.Beast == nil || *f.Beast != stage.BeastSkills[0] || len(f.Events) < 1 || len(f.Events) > f.Beast.Targets {
			t.Fatalf("stage %d: invalid first cast %+v", id, f)
		}
	}
	if groups != 12 || len(stages)-groups != 38 {
		t.Fatalf("unexpected group/single roster: %d/%d", groups, len(stages)-groups)
	}
}

func TestBeastSkillSnapshot(t *testing.T) {
	s := beastSpreadTurn(t, "all", teamSize)
	r := s.r
	for i := range r.Story.Beasts {
		r.Story.Beasts[i].Skill, r.Story.BeastSkills[i] = beastSkill{}, BeastSkillInfo{}
		if i == 0 {
			if _, err := r.RestoreStory(0); err == nil {
				t.Fatal("accepted a partial list of skills")
			}
		}
	}
	var saved Rules
	raw := encode(t, r)
	if bytes.Contains(raw, []byte(`"beastSkills"`)) || json.Unmarshal(raw, &saved) != nil {
		t.Fatal("legacy stage should omit its skill list")
	}
	old, err := saved.RestoreStory(0)
	if err != nil {
		t.Fatal(err)
	}
	for i := teamSize; i < len(s.b.Units); i++ {
		s.b.Units[i].Rage = old.RageMax
	}
	if err := old.ResolveStory(0, s.b, [2]Order{}, [2]bool{}); err != nil {
		t.Fatal(err)
	}
	for _, f := range s.b.Rounds[0].Actions {
		if f.Actor < 0 && (f.Beast != nil || len(f.Events) != 1) {
			t.Fatal("restored legacy battle loaded a live skill")
		}
	}
}

func TestBeastInjuryAndPosition(t *testing.T) {
	s := beastSpreadTurn(t, "all", teamSize)
	u, v := s.lord, &s.b.Units[0]
	a := Attack{Hero: u.ID, Target: v.ID, Kind: "ultimate"}
	s.Power, s.LordPower = 100, 0
	check := func(id int, boost bool) {
		t.Helper()
		k := storyStages[id].Beasts[0].Skill
		s.Beasts[0].Skill = k
		want := s.Power
		if boost {
			want += k.Value
		}
		if got := s.move(a, Move{}).Power; got != want {
			t.Fatalf("%s: power %d, want %d", k.Effect, got, want)
		}
	}
	v.HP, v.MaxHP = 350, 1000
	check(0, true)
	v.HP++
	check(0, false)
	check(5, false)
	v.Shield++
	check(5, true)
	v.Shield, v.Rage = 0, s.r.RageMax
	check(5, true)
	v.Rage++
	check(5, true)
	for i, c := range []int{4, 1, 5, 0, 8} {
		s.b.Units[i].Cell = c
	}
	check(14, true)
	s.b.Units[1].HP = 0
	check(14, false)
	check(31, false)
	s.b.Units[2].HP = 0
	check(31, true)
	s.b.Rounds = []Round{{Events: []Attack{
		{Hero: u.ID, Target: v.ID, Hits: []Hit{{Absorbed: 12}}},
		{Hero: v.ID, Target: u.ID, Hits: []Hit{{Absorbed: 12}}},
	}}}
	check(18, false)
	check(21, false)
	check(40, true)
	for _, e := range s.b.Rounds[0].Events {
		e.Hits[0].Damage++
	}
	check(18, true)
	check(21, true)
	check(40, false)
}

func TestBeastSettlement(t *testing.T) {
	s := beastSpreadTurn(t, "all", teamSize)
	u, x, y, z := s.lord, &s.b.Units[0], &s.b.Units[1], &s.b.Units[2]
	casts := []Attack{
		{Target: x.ID, Kind: "ultimate", Hits: []Hit{{Kind: "ultimate", Absorbed: 100}}},
		{Target: y.ID, Kind: "ultimate", Hits: []Hit{{Kind: "ultimate", Damage: 30}, {Kind: "ultimate", Damage: 20}}},
		{Target: z.ID, Kind: "ultimate", Hits: []Hit{{Kind: "ultimate", Damage: 50}}},
	}
	settle := func(id int, want ...Change) {
		t.Helper()
		k := storyStages[id].Beasts[0].Skill
		var got []Change
		s.finishBeast(k, u, x, casts, func(team, source, target int, reason string, n, absorbed int) {
			got = append(got, Change{team, source, target, reason, n, absorbed})
		})
		if !slices.Equal(got, want) {
			t.Fatalf("%s: changes %v, want %v", k.Effect, got, want)
		}
	}
	x.Rage, y.Rage, z.Rage = 50, 5, 30
	u.HP, u.Rage = u.MaxHP-20, 0
	settle(20) // fully absorbed
	settle(42, Change{1, u.ID, u.ID, "beastHeal", 12, 0})
	settle(45, Change{1, u.ID, u.ID, "beastRage", 12, 0})
	if u.HP != u.MaxHP-8 || u.Rage != 12 {
		t.Fatal("secondary damage should heal by loss and count each victim once")
	}
	settle(36, Change{1, u.ID, y.ID, "beastDrain", -5, 0}, Change{1, u.ID, z.ID, "beastDrain", -10, 0})
	x.HP, y.HP, z.HP = 1, 1, z.MaxHP
	settle(49) // shielded, out of rage, above threshold
	casts[0].Hits[0].Damage = 1
	settle(49, Change{1, u.ID, x.ID, "beastDrain", -10, 0})
	u.Rage = 97
	settle(20, Change{1, u.ID, x.ID, "beastDrain", -18, 0}, Change{1, u.ID, u.ID, "beastRage", 18, 0})
	if x.Rage != 22 || y.Rage != 0 || z.Rage != 20 || u.Rage != 115 {
		t.Fatal("steal discarded rage crossing the ultimate cost")
	}
	x.Rage = 3
	settle(20, Change{1, u.ID, x.ID, "beastDrain", -3, 0}, Change{1, u.ID, u.ID, "beastRage", 3, 0})
	if x.Rage != 0 || u.Rage != 118 {
		t.Fatal("steal must transfer only the remaining rage, even above the ultimate cost")
	}
	friend := &s.b.Units[teamSize+1]
	friend.HP -= 30
	s.b.Units[teamSize+2].HP = 0
	settle(12, Change{1, u.ID, friend.ID, "beastWard", 165, 0})
	settle(2, Change{1, u.ID, friend.ID, "beastHeal", 30, 0})
	if friend.HP != friend.MaxHP || friend.Shield != 165 || s.b.Units[teamSize+2].HP != 0 {
		t.Fatal("support should select a wounded survivor and cap healing")
	}
}
