package app

import (
	"encoding/json"
	"reflect"
	"testing"

	"taf-server/internal/roster"
)

// Earn both currencies through public endpoints on an isolated account.
// A purchase and its receipt must commit with the same jade and roster state.
func TestRosterShop(t *testing.T) {
	db, hub := snapshotFixture(t)
	post := testPostClient(t, db, hub)
	account := object{"account": "Shop" + randomHex(8)}
	login := post("login", "", account, 200)
	g := journeyGuest{t: t, post: post, token: login["token"].(string)}
	read := func() object { return g.post("roster/profile", g.token, object{}, 200) }
	act := func(in object, code int) object {
		t.Helper()
		return g.post("roster/action", g.token, in, code)
	}
	data := read()
	p := rosterFromReply(t, data)
	var rules roster.Rules
	raw, err := json.Marshal(data["rules"])
	if err != nil || json.Unmarshal(raw, &rules) != nil || len(rules.Shop) == 0 || len(rules.Talents) == 0 || len(rules.Starters) < 2 {
		t.Fatal("missing shop or talent rules", err)
	}
	offer, rank := rules.Shop[0], rules.Talents[0]
	if offer != (roster.Offer{ID: 1, Pills: 1, Dust: 3}) || rank.Stars != 2 || rank.Cost != offer.Pills || p.Pills != 0 {
		t.Fatal("unexpected starting offer or talent", offer, rank, p.Pills)
	}
	hero, other := rules.Starters[0], rules.Starters[1]
	cmd := func(op string, id int) object { return storyCommand(p.Rev, object{"op": op, "id": id}) }
	reject := func(in object, reason string) {
		t.Helper()
		if got := act(in, 409)["error"]; got != reason {
			t.Fatalf("rejected for %v, want %q", got, reason)
		}
		if !reflect.DeepEqual(rosterFromReply(t, read()), p) {
			t.Fatal("failed request changed the roster")
		}
	}
	reject(cmd("buy", offer.ID), "玉髓不足")
	for _, fields := range []object{
		{"op": "buy", "id": offer.ID, "dust": 0}, {"op": "buy", "id": offer.ID, "count": 2},
		{"op": "buy", "id": len(rules.Shop) + 1}, {"op": "talent", "id": hero, "rage": 200},
	} {
		act(storyCommand(p.Rev, fields), 400)
	}

	// A wish guarantees enough fragments. Train exactly one star even if
	// the random draw also awards duplicates of this fighter.
	p = rosterFromReply(t, act(storyCommand(p.Rev, object{"op": "draw", "count": rules.Batch}), 200))
	p = rosterFromReply(t, act(cmd("wish", hero), 200))
	for range rules.Steps {
		p = rosterFromReply(t, act(storyCommand(p.Rev, object{"op": "train", "id": hero, "count": 1}), 200))
	}
	if p.Heroes[hero].Stars != rank.Stars {
		t.Fatal("failed to unlock the first rank")
	}
	reject(cmd("talent", hero), "蓄势丹不足")
	ledger := g.call("profile", object{}).Profile
	if len(ledger.Bag) < 2 {
		t.Fatal("expected at least two starter jades")
	}
	for _, item := range ledger.Bag[:2] {
		ledger = g.call("action", object{"op": "recycle", "id": hero, "uid": item.UID, "requestId": randomHex(16)}).Profile
	}
	if ledger.Dust != 2*offer.Dust {
		t.Fatal("expected funding for two purchases", ledger.Dust)
	}

	commit := func(in object, result roster.Result) object {
		t.Helper()
		out := act(in, 200)
		next := rosterFromReply(t, out)
		var results []roster.Result
		raw, err := json.Marshal(out["results"])
		if err != nil || json.Unmarshal(raw, &results) != nil || len(results) != 1 || results[0] != result || next.Rev != p.Rev+1 {
			t.Fatal("unexpected result or revision", results, p.Rev, next.Rev)
		}
		p = next
		return out
	}
	purchase := cmd("buy", offer.ID)
	goods := roster.Result{Kind: "pills", ID: offer.ID, Amount: offer.Pills}
	bought := commit(purchase, goods)
	if bought["dust"] != float64(ledger.Dust-offer.Dust) || p.Pills != offer.Pills {
		t.Fatal("wrong price or delivery", bought["dust"], p.Pills)
	}
	act(storyCommand(p.Rev-1, object{"op": "buy", "id": offer.ID}), 409)
	act(object{"op": "talent", "id": hero, "rev": p.Rev, "requestId": purchase["requestId"]}, 409)
	reject(cmd("talent", other), "侠客星级不足")
	if retry := act(purchase, 200); !reflect.DeepEqual(rosterFromReply(t, retry), p) ||
		!reflect.DeepEqual(retry["results"], bought["results"]) || g.call("profile", object{}).Profile.Dust != ledger.Dust-offer.Dust {
		t.Fatal("purchase retry charged twice or changed its receipt")
	}

	// Open a real battle before the upgrade to pin the old rage value.
	book := g.post("story/profile", g.token, object{}, 200)
	start := storyCommand(book["rev"], object{"stage": 0})
	frozen := g.post("story/start", g.token, start, 200)["room"].(map[string]any)
	first := frozen["battle"].(map[string]any)["units"].([]any)[0].(map[string]any)
	if first["id"] != float64(hero) {
		t.Fatal("wrong starting formation")
	}

	upgrade := cmd("talent", hero)
	before := p.Heroes[hero]
	learned := commit(upgrade, roster.Result{Kind: "talent", ID: hero, Amount: rank.Level})
	before.Talent = rank.Level
	if p.Pills != offer.Pills-rank.Cost || p.Heroes[hero] != before || p.TalentRage(hero) != rank.Rage {
		t.Fatal("wrong talent, pill cost or unrelated hero mutation")
	}
	commit(cmd("buy", offer.ID), goods)
	if p.Pills != offer.Pills {
		t.Fatal("second purchase failed")
	}
	reject(cmd("buy", offer.ID), "玉髓不足")

	// Retry both old receipts after a new login. Keep the later purchase
	// and return each original result, even though the requests are stale.
	g.post = testPostClient(t, db, hub)
	g.token = g.post("login", "", account, 200)["token"].(string)
	for _, call := range []struct{ in, out object }{{purchase, bought}, {upgrade, learned}} {
		retry := act(call.in, 200)
		if !reflect.DeepEqual(retry["results"], call.out["results"]) || !reflect.DeepEqual(rosterFromReply(t, retry), p) {
			t.Fatal("relogin or retry changed the profile or receipt")
		}
	}
	if !reflect.DeepEqual(rosterFromReply(t, read()), p) || g.call("profile", object{}).Profile.Dust != 0 {
		t.Fatal("jade and roster balances diverged across login")
	}
	if !reflect.DeepEqual(frozen, g.post("story/profile", g.token, object{}, 200)["room"]) {
		t.Fatal("talent changed an existing battle")
	}
	hunt := g.call("start", object{"requestId": randomHex(16), "region": 0, "tier": 0, "loadoutRev": ledger.Loadout.Rev}).Battle
	if len(hunt.Units) == 0 || hunt.Units[0].ID != hero || hunt.Units[0].Rage != int(first["rage"].(float64))+rank.Rage {
		t.Fatal("new battle did not apply opening rage exactly once")
	}
}
