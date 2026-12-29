package app

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"taf-server/internal/jade"
	"taf-server/internal/pvp"
	"taf-server/internal/roster"
)

// The fastest starter acts before any enemy can increase his rage. Equal
// stars on both sides isolate the effect of the last talent level.
const talentHero = 10007

func talentRoster(level int) *roster.Profile {
	p := roster.New()
	h := p.Heroes[talentHero]
	h.Stars, h.Talent = 6, level
	p.Heroes[talentHero] = h
	p.Pills = roster.Config().Talents[4].Cost
	return p
}

func maxTalent(t *testing.T, post func(string, string, object, int) object, token string) {
	t.Helper()
	p := rosterFromReply(t, post("roster/profile", token, object{}, 200))
	req := storyCommand(p.Rev, object{"op": "talent", "id": talentHero})
	p = rosterFromReply(t, post("roster/action", token, req, 200))
	if p.Heroes[talentHero].Talent != 5 || p.Pills != 0 {
		t.Fatal("failed to upgrade the active hero")
	}
}

func checkTalentRage(t *testing.T, units []pvp.Unit, id, want int) {
	t.Helper()
	i := slices.IndexFunc(units, func(u pvp.Unit) bool { return u.ID == id })
	if i < 0 || units[i].Rage != want {
		t.Fatalf("hero %d should enter with %d rage, got %+v", id, want, units)
	}
}

func checkTalentCast(t *testing.T, events []pvp.Attack, id int, kind string, left int) {
	t.Helper()
	i := slices.IndexFunc(events, func(a pvp.Attack) bool { return a.Hero == id })
	if i < 0 || events[i].Round != 1 || events[i].Kind != kind || events[i].Rage != left {
		t.Fatalf("hero %d should open with %s and retain %d rage", id, kind, left)
	}
}

func TestTalentBattleStoryAndHunts(t *testing.T) {
	db, hub := snapshotFixture(t)
	post := testPostClient(t, db, hub)
	account := object{"account": "Talent" + randomHex(8)}
	login := post("login", "", account, 200)
	uid, token := login["uid"].(string), login["token"].(string)
	seedDuelRoster(t, db, uid, talentRoster(4))
	room := func(data object) roomView {
		t.Helper()
		raw, err := json.Marshal(data["room"])
		var v roomView
		if err != nil || json.Unmarshal(raw, &v) != nil || v.Battle == nil {
			t.Fatal("missing story battle")
		}
		return v
	}
	order := func(path string, v roomView) roomView {
		t.Helper()
		req := storyCommand(v.Rev, object{"id": v.ID, "round": v.Battle.Round, "skill": 0, "target": 0})
		return room(post(path+"order", token, req, 200))
	}
	book := post("story/profile", token, object{}, 200)
	open := room(post("story/start", token, storyCommand(book["rev"], object{"stage": 0}), 200))
	checkTalentRage(t, open.Battle.Units, talentHero, 80)
	checkTalentRage(t, open.Battle.Units, 10001, 20)
	checkTalentRage(t, open.Battle.Units, -1, 50)

	// Upgrade during combat, reconnect to a new server and finish using
	// the original 80 rage. Only a fresh room gets the extra 20.
	maxTalent(t, post, token)
	post = testPostClient(t, db, hub)
	token = post("login", "", account, 200)["token"].(string)
	active := room(post("story/profile", token, object{}, 200))
	if !reflect.DeepEqual(active, open) {
		t.Fatal("relogin or training changed the frozen opening")
	}
	for stage := range 2 {
		if stage == 1 {
			active = room(post("story/start", token, storyCommand(active.Rev, object{"stage": stage}), 200))
			checkTalentRage(t, active.Battle.Units, talentHero, 100)
		}
		for n := 0; active.Phase == "playing" && n < active.Battle.RoundLimit; n++ {
			active = order("story/", active)
		}
		if active.Phase != "done" || active.Battle.Winner != 0 || len(active.Battle.Rounds) == 0 {
			t.Fatalf("starter formation did not clear stage %d", stage+1)
		}
		first := active.Battle.Rounds[0]
		if stage == 0 {
			checkTalentCast(t, first.Events, talentHero, "normal", 120)
		} else {
			checkTalentCast(t, first.Events, talentHero, "ultimate", 0)
		}
	}
	profile := post(rematchPath+"profile", token, object{}, 200)
	req := storyCommand(profile["rev"], object{"stage": 0, "loadoutRev": profile["loadoutRev"]})
	rematch := room(post(rematchPath+"start", token, req, 200))
	checkTalentRage(t, rematch.Battle.Units, talentHero, 100)
	rematch = order(rematchPath, rematch)
	checkTalentCast(t, rematch.Battle.Rounds[0].Events, talentHero, "ultimate", 0)

	g := journeyGuest{t: t, post: post, token: token, uid: uid}
	p := g.call("profile", object{})
	f := p.First.Rule
	hunt := g.call("start", object{"requestId": randomHex(16), "region": f.Region, "tier": f.Tier, "loadoutRev": p.Profile.Loadout.Rev}).Battle
	i := slices.IndexFunc(hunt.Units, func(u jade.Unit) bool { return u.ID == talentHero })
	if i < 0 || hunt.Units[i].Rage != 100 || len(hunt.Actions) == 0 {
		t.Fatal("abyss did not deploy the trained starter at 100 rage")
	}
	checkTalentCast(t, hunt.Actions[0].Events, talentHero, "ultimate", 0)
}

func TestTalentBattleDuel(t *testing.T) {
	db := testDatabase(t)
	for _, mode := range []string{"create", "match"} {
		t.Run(mode, func(t *testing.T) {
			post := testPostClient(t, db, nil)
			player := func(level int) string {
				u := post("login", "", object{}, 200)
				seedDuelRoster(t, db, u["uid"].(string), talentRoster(level))
				return u["token"].(string)
			}
			a, b := player(4), player(5)
			first := post("pvp/"+mode, a, object{"requestId": randomHex(16)}, 200)
			maxTalent(t, post, a) // Only the next independent duel should see this upgrade.
			if mode == "match" {
				queueTicket(t, first)
				post("pvp/match", b, object{"requestId": randomHex(16)}, 200)
			} else {
				post("pvp/join", b, object{"requestId": randomHex(16), "code": roomFrom(t, first).Code}, 200)
			}
			m := roomFrom(t, post("pvp/profile", a, object{}, 200))
			id := talentHero
			if m.Side == 1 {
				id = -id
			}
			verify := func(m roomView) roomView {
				t.Helper()
				checkTalentRage(t, m.Battle.Units, id, 80)
				checkTalentRage(t, m.Battle.Units, -id, 100)
				post("pvp/order", a, pvpOrder(m.ID, 1, 0, 0), 200)
				m = roomFrom(t, post("pvp/order", b, pvpOrder(m.ID, 1, 0, 0), 200))
				events := m.Battle.Rounds[0].Events
				checkTalentCast(t, events, id, "normal", 120)
				checkTalentCast(t, events, -id, "ultimate", 0)
				return m
			}
			m = verify(m)
			if mode == "match" {
				return
			}
			for m.Phase == "playing" {
				post("pvp/order", a, pvpOrder(m.ID, m.Battle.Round, 0, 0), 200)
				m = roomFrom(t, post("pvp/order", b, pvpOrder(m.ID, m.Battle.Round, 0, 0), 200))
			}
			for _, token := range []string{a, b} {
				post("pvp/again", token, object{"requestId": randomHex(16), "id": m.ID}, 200)
			}
			for _, token := range []string{a, b} {
				formation := post("pvp/profile", token, object{}, 200)["formation"].(map[string]any)
				post("pvp/adjust", token, object{"requestId": randomHex(16), "id": m.ID, "cells": formation["cells"]}, 200)
			}
			next := roomFrom(t, post("pvp/profile", a, object{}, 200))
			if next.ID == m.ID {
				t.Fatal("missing runback room")
			}
			verify(next)
		})
	}
}
