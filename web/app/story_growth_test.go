package app

import (
	"encoding/json"
	"reflect"
	"testing"

	"taf-server/internal/pvp"
)

// Replay the first cast on the same board. No result, later stage or lucky
// recruitment roll is needed to distinguish training from worn jade.
func TestStoryGrowthFrozenHTTP(t *testing.T) {
	db, hub := snapshotFixture(t)
	post := testPostClient(t, db, hub)
	account := object{"account": "Growth" + randomHex(8)}
	login := post("login", "", account, 200)
	uid, token := login["uid"].(string), login["token"].(string)
	const hero = 10001
	start := func() (object, map[string]any) {
		t.Helper()
		book := post("story/profile", token, object{}, 200)
		cmd := storyCommand(book["rev"], object{"stage": 0})
		out := post("story/start", token, cmd, 200)
		room := out["room"].(map[string]any)
		if room["equipped"] != true || room["equipment"] != nil || room["Equipment"] != nil {
			t.Fatal("expected an equipped story without private gear")
		}
		return cmd, room
	}
	type opening struct{ hp, normal, jade int }
	play := func(room map[string]any) opening {
		t.Helper()
		cmd := storyCommand(room["rev"], object{"id": room["id"], "round": 1, "skill": 0, "target": 0})
		next := post("story/order", token, cmd, 200)
		if retry := post("story/order", token, cmd, 200); !reflect.DeepEqual(next["room"], retry["room"]) {
			t.Fatal("retried order changed the battle")
		}
		var b pvp.Battle
		raw, err := json.Marshal(next["room"].(map[string]any)["battle"])
		if err != nil || json.Unmarshal(raw, &b) != nil || len(b.Rounds) != 1 {
			t.Fatal("missing automatic opening round")
		}
		var got opening
		for _, u := range b.Rounds[0].Start {
			if u.ID == hero {
				got.hp = u.MaxHP
			}
		}
		for _, e := range b.Rounds[0].Events {
			if e.Hero == hero {
				for _, h := range e.Hits {
					switch h.Kind {
					case "normal":
						got.normal += h.Damage
					case "jade":
						got.jade += h.Damage
					}
				}
			}
		}
		post("story/leave", token, storyCommand(next["rev"], object{"id": room["id"]}), 200)
		return got
	}
	_, bare := start()
	base := play(bare)
	var count int
	if err := db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM jade_profiles WHERE uid=?", uid).Scan(&count); err != nil || count != 0 {
		t.Fatal("story created a jade ledger", count, err)
	}

	// Earn a fourth frost piece through the starter hunt. Only skip the
	// playback wait on this test account, preserving both actual loot rolls.
	g := journeyGuest{t: t, server: &api{db: db}, post: post, uid: uid, token: token}
	profile := g.call("profile", object{})
	f := profile.First.Rule
	hunt := g.call("start", object{"requestId": randomHex(16), "region": f.Region, "tier": f.Tier, "loadoutRev": profile.Profile.Loadout.Rev})
	g.ready(hunt.Battle.ID, -1)
	if done := g.call("finish", object{"battleId": hunt.Battle.ID}); done.First.Status != "claimed" {
		t.Fatal("starter hunt did not grant the first frost supplement")
	}
	worn := g.call("action", object{"requestId": randomHex(16), "op": "fit", "id": hero, "set": f.Set})

	// Read the roster after the hunt has updated weekly progress. One wish
	// guarantees enough shards for both individual training steps.
	p := rosterFromReply(t, post("roster/profile", token, object{}, 200))
	act := func(fields object) {
		t.Helper()
		p = rosterFromReply(t, post("roster/action", token, storyCommand(p.Rev, fields), 200))
	}
	act(object{"op": "draw", "count": 10})
	act(object{"op": "wish", "id": hero})
	act(object{"op": "train", "id": hero, "count": 1})
	firstBP := p.BonusBP(hero)

	cmd, frozen := start()
	for _, item := range worn.Profile.Bag {
		if item.Owner == hero {
			g.call("action", object{"requestId": randomHex(16), "op": "remove", "id": hero, "uid": item.UID})
		}
	}
	act(object{"op": "train", "id": hero, "count": 1})
	post = testPostClient(t, db, hub)
	token = post("login", "", account, 200)["token"].(string)
	if restored := post("story/profile", token, object{}, 200); !reflect.DeepEqual(frozen, restored["room"]) {
		t.Fatal("relogin changed the active opening")
	}
	if retry := post("story/start", token, cmd, 200); !reflect.DeepEqual(frozen, retry["room"]) {
		t.Fatal("retried start replaced the active build")
	}
	equipped := play(frozen)
	_, fresh := start()
	trained := play(fresh)
	t.Logf("base %+v, frozen %+v, next %+v", base, equipped, trained)
	if base.hp <= 0 || equipped.hp != pvp.GrowthValue(base.hp, firstBP) || trained.hp != pvp.GrowthValue(base.hp, p.BonusBP(hero)) ||
		!(base.hp < equipped.hp && equipped.hp < trained.hp) {
		t.Fatal("training did not apply exactly once per new opening")
	}
	if !(0 < base.normal && base.normal < trained.normal && trained.normal < equipped.normal) ||
		base.jade != 0 || equipped.jade <= 0 || trained.jade != 0 {
		t.Fatal("direct damage or frost follow-up ignored the opening build")
	}
}
