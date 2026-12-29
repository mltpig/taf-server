package app

import (
	"encoding/json"
	"slices"
	"testing"

	"taf-server/internal/jade"
	"taf-server/internal/pvp"
	"taf-server/internal/roster"
	"taf-server/internal/turn"
)

func mediumFormation(r *pvp.Rules, id int) pvp.Formation {
	f := r.Default
	f.Team = slices.Clone(f.Team)
	if id == 0 {
		id = 10006 // Exercise a party with no medium by borrowing the story substitute.
	}
	f.Team[2] = id
	return f
}

func TestMediumGame(t *testing.T) {
	if _, err := NewServer(nil, Config{Addr: "127.0.0.1:0"}); err != nil {
		t.Fatal(err)
	}
	tables, err := jade.LoadGame()
	if err != nil {
		t.Fatal(err)
	}
	r := tables.Five
	if !r.Automatic() || len(r.Heroes) != len(roster.Config().Pool) {
		t.Fatal("incompatible pools")
	}
	if got := r.Public()["automatic"]; got != true {
		t.Fatal("automatic marker missing")
	}
	bad := mediumFormation(r, 10034)
	bad.Team[1] = 10035
	if r.ValidFormation(bad) || tables.ValidFiveTeam(bad.Team, 0, 0) {
		t.Fatal("two mediums accepted")
	}
	for _, id := range append(roster.Config().Mediums, 0) {
		f := mediumFormation(r, id)
		if !r.ValidFormation(f) {
			t.Fatal("invalid party", id)
		}
		if id != 0 {
			if !tables.Published(id) || r.Heroes[id].Profession != "medium" {
				t.Fatal("unpublished medium", id)
			}
			profile := tables.Fresh()
			if !tables.Apply(profile, jade.Action{Op: "equip", ID: id, UID: profile.Bag[0].UID}) {
				t.Fatal("equip", id)
			}
		}
		var s storyBook
		s.Formation = f
		stage := 0
		if err = s.apply("start", storyInput{Stage: &stage}, r, 10); err != nil {
			t.Fatal(err)
		}
		if s.Match.Guide != nil || s.Match.paused() {
			t.Fatal("legacy tutorial")
		}
		if err = s.advance(1 << 41); err != nil || s.Match.Battle.Round != 1 {
			t.Fatal("unexpected offline timeout")
		}
		val := 9999
		for s.Match.Battle.Reason == "pending" {
			m := s.Match
			if err = s.apply("order", storyInput{ID: m.ID, Round: m.Battle.Round, Skill: &val, Target: &val}, r, 11); err != nil {
				t.Fatal(err)
			}
			log := m.Battle.Rounds[len(m.Battle.Rounds)-1]
			if len(log.Actions) == 0 || log.Orders != [2]pvp.Order{} {
				t.Fatal("order accepted or no actions")
			}
			encoded, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			s = storyBook{}
			if err = json.Unmarshal(encoded, &s); err != nil {
				t.Fatal(err)
			}
			if !s.Match.Rules.Automatic() {
				t.Fatal("rules lost on restore")
			}
		}
		if s.Match.Battle.Winner != 0 {
			t.Fatal("first stage", id)
		}
		if id == 0 && s.fieldOpen() {
			t.Fatal("field without caster")
		}
		if id != 0 && !s.fieldOpen() {
			t.Fatal("starter formation should open the field", id)
		}
		b := tables.SimulateFive("medium", f.Team, f.Cells, 0, 0, nil)
		if len(b.Actions) == 0 || len(b.Actions) != len(b.Events) || len(b.Actions[0].After) != 6 {
			t.Fatal("invalid boss report", id)
		}
		if b.Actions[len(b.Actions)-1].End != b.DurationMs {
			t.Fatal("boss replay clock")
		}
	}
}

func TestMediumDuelFrames(t *testing.T) {
	tables, err := jade.LoadGame()
	if err != nil {
		t.Fatal(err)
	}
	r := tables.Five
	for _, id := range roster.Config().Mediums {
		f := mediumFormation(r, id)
		build := &duelBuild{Growth: make(pvp.DuelGrowth), Equipment: make(jade.Equipment)}
		for _, guest := range []bool{false, true} {
			for key, kit := range tables.FreezeDuel(f.Team, nil, guest) {
				build.Equipment[key] = kit
				build.Growth[key] = 0
				if guest {
					build.Growth[key] = 200
				}
			}
		}
		room := pvpRoom{Rules: r, Seats: [2]turn.Seat{{UID: "one", Heroes: f.Team}}, HostCells: f.Cells, HostSpirit: f.Spirit, Build: build, Deadline: 100}
		if err = room.join("two", f, 10); err != nil {
			t.Fatal(err)
		}
		if room.Battle.Units[2].MaxHP >= room.Battle.Units[7].MaxHP {
			t.Fatal("mixed mirrored growth")
		}
		var castCount, opened, group int
		for room.phase() == "playing" {
			for _, uid := range []string{"one", "two"} {
				if err = room.order(uid, room.Battle.Round, pvp.Order{}, 100); err != nil {
					t.Fatal(err)
				}
			}
			log := room.Battle.Rounds[len(room.Battle.Rounds)-1]
			if log.Tactic == nil || log.Auto != [2]bool{} || log.Orders != [2]pvp.Order{} || room.Misses != [2]int{} {
				t.Fatal("manual passes missing from tactic replay")
			}
			var count, at int
			for _, a := range log.Actions {
				castCount++
				if a.Action != castCount || len(a.After) != 10 || a.At != at || len(a.Events) == 0 {
					t.Fatal("frame discontinuity", id, a.Action)
				}
				at = a.End + len(a.Opened)*r.Lab.Rule.OpenMs
				count += len(a.Events)
				opened += len(a.Opened)
				if len(a.Events) > 1 {
					group++
				}
			}
			if count != len(log.Events) || at != log.DurationMs {
				t.Fatal("cast timeline error")
			}
		}
		if opened == 0 || group == 0 {
			t.Fatal("no awakening or group cast", id)
		}
	}
}

func TestMediumStarterAndEquippedStages(t *testing.T) {
	tables, err := jade.LoadGame()
	if err != nil {
		t.Fatal(err)
	}
	rules := tables.Five
	var book storyBook
	book.Formation = rules.Default
	p := roster.New()
	cfg := roster.Config()
	hunt := tables.Fresh().Loadout
	if p.Count() != 5 || p.Tickets != 50 || !slices.Equal(book.Formation.Team, cfg.Starters) ||
		!slices.Equal(book.Formation.Cells, []int{2, 3, 6, 8, 5}) ||
		!slices.Equal(hunt.Team, cfg.Starters) || !slices.Equal(hunt.Cells, book.Formation.Cells) ||
		!slices.Equal(p.Team(rules.Default.Team), cfg.Starters) || requirePersonalTeam(p, cfg.Starters) != nil ||
		!storyOwned(p, book.Formation.Team) || p.GrantFirst(0) {
		t.Fatal("starters must be owned and ready in all modes")
	}
	for stage := 0; stage < roster.Config().FirstStage; stage++ {
		if err := book.apply("start", storyInput{Stage: &stage}, rules, 100); err != nil {
			t.Fatal(err)
		}
		for book.Match.Battle.Reason == "pending" {
			if err = book.resolve(pvp.Order{}, false, 100); err != nil {
				t.Fatal(err)
			}
		}
		if len(book.Best) != stage+1 || book.Match.Battle.Winner != 0 || !book.fieldOpen() {
			t.Fatal("starter stalled before guaranteed draw", stage)
		}
		if p.GrantFirst(len(book.Best)) != (len(book.Best) == roster.Config().FirstStage) {
			t.Fatal("wrong unlock stage")
		}
	}
	if p.Tickets != cfg.InitialTickets+cfg.FirstTickets || p.Tickets != 60 || p.GrantFirst(len(book.Best)) {
		t.Fatal("first reward repeated")
	}
	for _, id := range roster.Config().Mediums {
		f := mediumFormation(rules, id)
		grown := rules.WithGrowth([]int{id}, func(int) int { return 200 })
		for stage := range pvp.StoryStages() {
			r, b, e := grown.StartRematch(stage, f)
			if e != nil {
				t.Fatal(e)
			}
			equipment := tables.FreezeEquipment(f.Team, nil)
			if b.Units[2].MaxHP != pvp.GrowthValue(rules.Heroes[id].MaxHP, 200) {
				t.Fatal("missing training")
			}
			for b.Reason == "pending" {
				if e = r.ResolveEquippedStory(stage, &b, [2]pvp.Order{}, [2]bool{}, equipment.Move); e != nil {
					t.Fatal(id, stage, e)
				}
				if len(b.Rounds[len(b.Rounds)-1].Actions) == 0 {
					t.Fatal("missing equipped actions")
				}
			}
		}
	}
}

// Exercise the actual account ledger and the cached campaign together. The
// starter grant, weekly field goal and first-clear reward have separate lifetimes.
func TestMediumStarterAccountHTTP(t *testing.T) {
	db, hub := snapshotFixture(t)
	post := testPostClient(t, db, hub)
	account := object{"account": "Draw1" + randomHex(8)}
	login := post("login", "", account, 200)
	token, uid := login["token"].(string), login["uid"].(string)
	read := func() roster.Profile {
		return rosterFromReply(t, post("roster/profile", token, object{}, 200))
	}
	p := read()
	if p.Count() != 5 || !p.Owns(10034) || p.Tickets != 50 || p.Draws != 0 {
		t.Fatal("wrong starting grant")
	}
	for batch := 1; batch <= 5; batch++ {
		cmd := object{"op": "draw", "count": 10, "rev": p.Rev, "requestId": randomHex(16)}
		post("roster/action", token, cmd, 200)
		p = rosterFromReply(t, post("roster/action", token, cmd, 200))
		if p.Tickets != 50-10*batch || p.Draws != 10*batch || p.Wishes != batch {
			t.Fatal("replayed draw changed spending", batch)
		}
	}
	post("roster/action", token, object{"op": "draw", "count": 1, "rev": p.Rev, "requestId": randomHex(16)}, 409)
	token = post("login", "", account, 200)["token"].(string)
	if got := read(); got.Tickets != 0 || got.Draws != 50 || got.Choices != 2 || got.First || got.Signin != 0 {
		t.Fatal("relogin replenished or consumed rewards")
	}
	story := post("story/profile", token, object{}, 200)
	for stage, tickets := range []int{3, 13} {
		story = post("story/start", token, storyCommand(story["rev"], object{"stage": stage}), 200)
		room := story["room"].(map[string]any)
		for round := 1; room["phase"] == "playing" && round <= 20; round++ {
			cmd := storyCommand(story["rev"], object{"id": room["id"], "round": round, "skill": 0, "target": 0})
			story = post("story/order", token, cmd, 200)
			room = story["room"].(map[string]any)
		}
		raw := checkSnapshot(t, db, hub, "taf:story:"+uid+":profile", storyQuery, uid)
		var saved storyBook
		if err := json.Unmarshal(raw, &saved); err != nil || !saved.fieldOpen() ||
			saved.Match.Battle.Channel[0].Owner != 10034 || saved.Match.Battle.Winner != 0 ||
			!slices.Equal(saved.Formation.Team, roster.Config().Starters) {
			t.Fatal("missing starter victory or field snapshot", stage, err)
		}
		story = post("story/leave", token, storyCommand(story["rev"], object{"id": room["id"]}), 200)
		if got := read(); got.Tickets != tickets || got.Draws != 50 || got.TrainingShards != 2 || got.First != (stage == 1) {
			t.Fatal("incorrect weekly or first-clear reward", stage, got.Tickets)
		}
	}
}
