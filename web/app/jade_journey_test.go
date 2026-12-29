package app

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"taf-server/internal/jade"
)

// Exercise the public JSON contract. No private rolls or equipment hashes
// should appear in the review shown to a player.
type journeyReply struct {
	Profile jade.Ledger
	First   firstState
	Battle  jade.Battle
	Win     bool
	Loot    []jade.Jade
	Dust    int
	Review  *struct {
		Extra                                       *jade.Supplement
		Deferred                                    bool
		PreviousMs, DeltaMs                         int
		FormationChanged, GearChanged, RulesChanged bool
	}
}

type journeyGuest struct {
	t                    *testing.T
	server               *api
	post                 func(string, string, object, int) object
	token, uid, guestKey string
}

func (g journeyGuest) call(path string, body object) journeyReply {
	g.t.Helper()
	data := g.post("jade/"+path, g.token, body, 200)
	if review, ok := data["review"].(map[string]any); ok {
		for _, field := range []string{"Team", "Cells", "Gear", "Rules", "Rule", "Roll", "Defer"} {
			if _, ok := review[field]; ok {
				g.t.Fatalf("private %s leaked into review", field)
			}
		}
	}
	raw, err := json.Marshal(data)
	var reply journeyReply
	if err != nil || json.Unmarshal(raw, &reply) != nil {
		g.t.Fatal("invalid jade response", path)
	}
	return reply
}

func (g journeyGuest) edit(fn func(*jade.Ledger)) {
	g.t.Helper()
	_, err := g.server.withJade(request{Context: g.t.Context(), uid: g.uid}, func(j *jadeTx) (object, error) {
		fn(j.profile)
		return nil, j.save()
	})
	if err != nil {
		g.t.Fatal(err)
	}
}

// Override only the normal roll and clock in this disposable player's
// pending transaction. Victory, extra rewards and UID assignment remain real.
func (g journeyGuest) ready(id string, slot int) {
	g.t.Helper()
	query := "UPDATE jade_battles SET ready_ms=0"
	var args []any
	if slot >= 0 {
		x := g.server.jade.RollFirst()
		x.Slot = slot
		items, err := json.Marshal([]jade.Jade{x})
		if err != nil {
			g.t.Fatal(err)
		}
		query += ",loot=?"
		args = append(args, string(items))
	}
	args = append(args, g.uid, id)
	r, err := g.server.db.ExecContext(g.t.Context(), query+" WHERE uid=? AND battle_id=? AND settled=0", args...)
	if err != nil {
		g.t.Fatal(err)
	}
	if n, err := r.RowsAffected(); err != nil || n != 1 {
		g.t.Fatal("missing pending battle", err)
	}
}

func TestJadeJourney(t *testing.T) {
	db := testDatabase(t)
	tables, err := jade.Load()
	if err != nil {
		t.Fatal(err)
	}
	f := tables.FirstReward
	baseDust := tables.Abyss.Tiers[f.Tier].Dust
	starter := tables.Jade.Starter
	guest := func(t *testing.T) journeyGuest {
		post := testPostClient(t, db, nil)
		u := post("login", "", object{}, 200)
		seedFullRoster(t, db, u["uid"].(string))
		return journeyGuest{t: t, server: &api{db: db, jade: tables}, post: post, token: u["token"].(string), uid: u["uid"].(string), guestKey: u["guestKey"].(string)}
	}
	start := func() object {
		return object{"requestId": randomHex(16), "loadoutRev": 1, "region": f.Region, "tier": f.Tier}
	}
	claim := func() object { return object{"requestId": randomHex(16), "key": f.Key} }
	fit := func() object { return object{"requestId": randomHex(16), "op": "fit", "id": f.Hero, "set": f.Set} }
	for _, tc := range []struct {
		name       string
		owned      int
		drop, want int
	}{
		{"duplicate_normal_drop", 0, 0, f.Slots[0]},
		{"normal_drop_fills_heart", 0, f.Slots[0], f.Slots[1]},
		{"heart_in_bag", 1, 0, f.Slots[1]},
		{"normal_drop_completes_set", 2, f.Slots[2], -1},
		{"already_complete", 3, 0, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := guest(t)
			g.edit(func(d *jade.Ledger) {
				for i := range tc.owned {
					x := tables.RollFirst()
					x.Slot, x.UID = f.Slots[i], d.Next
					d.Next++
					d.Bag = append(d.Bag, x)
				}
			})
			first := g.call("profile", object{}).First
			if first.Status != "locked" || first.Award != nil || !reflect.DeepEqual(first.Rule, f) {
				t.Fatal("incorrect initial eligibility")
			}
			g.post("jade/claim", g.token, claim(), 409)
			b := g.call("start", start()).Battle
			if !b.Win {
				t.Fatal("expected a starter win")
			}
			g.ready(b.ID, tc.drop)
			in := object{"battleId": b.ID}
			r := g.call("finish", in)
			if !r.Win || len(r.Loot) != 1 || r.Loot[0].Slot != tc.drop || r.Dust != baseDust || r.First.Status != "claimed" ||
				r.Review == nil || r.Review.Deferred || r.Review.Extra == nil || !reflect.DeepEqual(r.Review.Extra, r.First.Award) {
				t.Fatal("normal and first rewards must be separate")
			}
			n := starter + tc.owned + 1
			a := r.Review.Extra
			if len(r.Profile.Bag) < n || !reflect.DeepEqual(r.Profile.Bag[n-1], r.Loot[0]) || r.Profile.Dust != baseDust+a.Dust {
				t.Fatal("wrong normal loot or dust balance")
			}
			if tc.want < 0 {
				if a.Item != nil || a.Dust != f.Dust || len(r.Profile.Bag) != n {
					t.Fatal("complete set should pay configured dust only")
				}
			} else if a.Item == nil || a.Item.Set != f.Set || a.Item.Slot != tc.want || a.Item.Grade != f.Grade || a.Dust != 0 ||
				a.Item.Owner != 0 || a.Item.UID != r.Loot[0].UID+1 || len(r.Profile.Bag) != n+1 || !reflect.DeepEqual(*a.Item, r.Profile.Bag[n]) {
				t.Fatal("wrong supplement or missing UID")
			}
			if !reflect.DeepEqual(r, g.call("finish", in)) || !reflect.DeepEqual(r.Profile, g.call("claim", claim()).Profile) {
				t.Fatal("claim or finish repeated a grant")
			}
		})
	}

	t.Run("rollback_on_incompatible_snapshot", func(t *testing.T) {
		g := guest(t)
		before := g.call("profile", object{})
		b := g.call("start", start()).Battle
		g.ready(b.ID, 0)
		// A missing private roll must roll back even the ordinary deposit.
		const row = " WHERE uid=? AND battle_id=?"
		var original []byte
		if err := db.QueryRowContext(t.Context(), "SELECT snapshot FROM jade_hunt_reviews"+row, g.uid, b.ID).Scan(&original); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(t.Context(), "UPDATE jade_hunt_reviews SET snapshot=JSON_REMOVE(snapshot,'$.Roll')"+row, g.uid, b.ID); err != nil {
			t.Fatal(err)
		}
		in := object{"battleId": b.ID}
		g.post("jade/finish", g.token, in, 409)
		after := g.call("profile", object{})
		if !reflect.DeepEqual(before.Profile, after.Profile) || after.Battle.ID != b.ID || after.First.Status != "locked" {
			t.Fatal("partial settlement escaped rollback")
		}
		if _, err := db.ExecContext(t.Context(), "UPDATE jade_hunt_reviews SET snapshot=?"+row, string(original), g.uid, b.ID); err != nil {
			t.Fatal(err)
		}
		r := g.call("finish", in)
		if r.First.Status != "claimed" || len(r.Profile.Bag) != starter+2 || r.Profile.Dust != baseDust {
			t.Fatal("recovery did not deliver both rewards once")
		}
	})

	t.Run("deferred_cross_device", func(t *testing.T) {
		g := guest(t)
		g.post("jade/claim", "", claim(), 401)
		g.post("jade/claim", g.token, object{"requestId": randomHex(16), "key": f.Key, "dust": 999}, 400)
		startBody := start()
		startBody["deferFirst"] = true
		b := g.call("start", startBody).Battle
		startBody["deferFirst"] = false
		g.post("jade/start", g.token, startBody, 409)
		token := g.post("login", "", object{"guestKey": g.guestKey}, 200)["token"].(string)
		peer := g
		peer.token = token
		resumed := peer.call("profile", object{})
		if !reflect.DeepEqual(b, resumed.Battle) || resumed.First.Status != "locked" {
			t.Fatal("premature eligibility or changed replay")
		}
		in := object{"battleId": b.ID}
		g.ready(b.ID, 0)
		won := peer.call("finish", in)
		if won.Review == nil || !won.Review.Deferred || won.First.Status != "available" || won.First.Award == nil || won.First.Award.Item == nil ||
			won.First.Award.Item.UID != 0 || len(won.Profile.Bag) != starter+1 || !reflect.DeepEqual(won.Review.Extra, won.First.Award) ||
			!reflect.DeepEqual(won.First, g.call("profile", object{}).First) {
			t.Fatal("deferred award not reserved across devices")
		}
		// Another win and a different drop must not replace the reserved item.
		b2 := g.call("start", start()).Battle
		g.ready(b2.ID, f.Slots[0])
		later := g.call("finish", object{"battleId": b2.ID})
		if later.Review.Extra != nil || !reflect.DeepEqual(won.First, later.First) {
			t.Fatal("reservation was rerolled")
		}
		same := claim()
		var results [4]journeyReply
		if !t.Run("concurrent_claim", func(t *testing.T) {
			for i := range results {
				t.Run(fmt.Sprint(i), func(t *testing.T) {
					client := g
					client.t = t
					client.post = testPostClient(t, db, nil)
					if i%2 == 1 {
						client.token = token
					}
					body := same
					if i >= 2 {
						body = claim()
					}
					t.Parallel()
					results[i] = client.call("claim", body)
				})
			}
		}) {
			t.FailNow()
		}
		for _, reply := range results[1:] {
			if !reflect.DeepEqual(results[0], reply) {
				t.Fatal("concurrent claim receipts diverged")
			}
		}
		r := results[0]
		want := *won.First.Award.Item
		want.UID = later.Profile.Next
		if r.First.Status != "claimed" || !reflect.DeepEqual(r.First.Award.Item, &want) || len(r.Profile.Bag) != starter+3 || r.Profile.Next != want.UID+1 ||
			!reflect.DeepEqual(r.Profile.Bag[len(r.Profile.Bag)-1], want) {
			t.Fatal("reservation did not become exactly one item")
		}
		g.post("jade/claim", g.token, object{"requestId": same["requestId"], "key": "other"}, 409)
		g.post("jade/action", g.token, object{"requestId": same["requestId"], "id": f.Hero, "op": "equip", "uid": want.UID}, 409)
		recycled := g.call("action", object{"requestId": randomHex(16), "op": "recycle", "id": f.Hero, "uid": want.UID})
		if len(recycled.Profile.Bag) != starter+2 {
			t.Fatal("recycling failed")
		}
		for _, body := range []object{same, claim()} {
			if got := peer.call("claim", body); !reflect.DeepEqual(got.Profile, recycled.Profile) || !reflect.DeepEqual(got.First, r.First) {
				t.Fatal("recycling recreated eligibility")
			}
		}
		retry := g.call("finish", in)
		if !reflect.DeepEqual(retry.Profile, recycled.Profile) || !reflect.DeepEqual(retry.Review, won.Review) || !reflect.DeepEqual(retry.Loot, won.Loot) {
			t.Fatal("old finish changed after claim")
		}
	})

	t.Run("old_ledger", func(t *testing.T) {
		g := guest(t)
		g.edit(func(d *jade.Ledger) {
			d.Best[f.Region] = f.Tier + 1
			d.Dust = 7
			d.Bag[0].Owner = f.Hero
			d.Loadout = nil
		})
		before := g.call("profile", object{})
		if before.First.Status != "available" || before.First.Award != nil || before.Profile.Loadout == nil {
			t.Fatal("old win not recognized or a read granted rewards")
		}
		got := g.call("claim", claim())
		if got.First.Status != "claimed" || got.Profile.Dust != 7 || len(got.Profile.Bag) != starter+1 ||
			!reflect.DeepEqual(got.Profile.Bag[:starter], before.Profile.Bag) || !reflect.DeepEqual(got.Profile.Best, before.Profile.Best) ||
			!reflect.DeepEqual(got.Profile, g.call("claim", claim()).Profile) {
			t.Fatal("legacy grant changed prior gear, progress or repeated")
		}
	})

	t.Run("old_battle", func(t *testing.T) {
		g := guest(t)
		// Having won a harder tier does not itself establish a shallow win.
		g.edit(func(d *jade.Ledger) { d.Best[f.Region] = f.Tier + 2 })
		g.post("jade/claim", g.token, claim(), 409)
		ward := tables.Battle.Wards[f.Region]
		id := seedLegacyHunt(t, g.server, g.uid, object{"requestId": randomHex(16), "region": f.Region, "tier": f.Tier,
			"team": ward.Team, "cells": ward.Cells, "spirit": ward.Spirit})
		before := g.call("profile", object{})
		if before.First.Status != "locked" || before.Battle.ID != id || !before.Battle.Win {
			t.Fatal("legacy victory opened before settlement")
		}
		g.ready(id, -1)
		in := object{"battleId": id}
		won := g.call("finish", in)
		if won.Review != nil || len(won.Loot) != 1 || won.Dust != baseDust || won.First.Status != "available" ||
			len(won.Profile.Bag) != starter+1 || won.Profile.Best[f.Region] != f.Tier+2 {
			t.Fatal("modified historical settlement")
		}
		claimed := g.call("claim", claim())
		if len(claimed.Profile.Bag) != starter+2 || !reflect.DeepEqual(claimed.Profile, g.call("finish", in).Profile) {
			t.Fatal("historical claim not idempotent")
		}
	})

	t.Run("review", func(t *testing.T) {
		g := guest(t)
		play := func(body object) (jade.Battle, journeyReply) {
			t.Helper()
			b := g.call("start", body).Battle
			g.ready(b.ID, -1)
			return b, g.call("finish", object{"battleId": b.ID})
		}
		first := g.call("start", start()).Battle
		// Gear changes between start and finish must not affect this fight.
		g.call("action", fit())
		if !reflect.DeepEqual(g.call("profile", object{}).Battle, first) {
			t.Fatal("mid-fight equipment changed the pending battle")
		}
		g.ready(first.ID, 0)
		won := g.call("finish", object{"battleId": first.ID})
		if won.Review == nil || won.Review.PreviousMs != 0 || won.Review.DeltaMs != 0 || won.Review.Extra == nil || won.Review.Extra.Item == nil || won.Review.Extra.Item.Owner != 0 {
			t.Fatal("new gear counted as worn or made a fake record")
		}
		worn := g.call("action", fit())
		if tables.Bonuses(&worn.Profile)[f.Hero].Counts[f.Set] != tables.Jade.Thresholds[1] {
			t.Fatal("supplement not equipped")
		}
		second, r := play(start())
		if !r.Win || r.Review.Extra != nil || r.Review.PreviousMs != first.DurationMs || r.Review.DeltaMs != second.DurationMs-first.DurationMs ||
			r.Review.FormationChanged || !r.Review.GearChanged || r.Review.RulesChanged {
			t.Fatal("wrong same-tier comparison")
		}
		chase := 0
		for _, e := range second.Events {
			for _, h := range e.Hits {
				if e.Hero == f.Hero && h.Kind == "jade" && h.Pieces == tables.Jade.Thresholds[1] {
					chase += h.Damage
				}
			}
		}
		if chase <= 0 {
			t.Fatal("missing actual four-piece hits")
		}
		for _, key := range []string{"tier", "region"} {
			body := start()
			body[key] = 1
			_, other := play(body)
			if other.Review.PreviousMs != 0 || other.Review.DeltaMs != 0 || other.Review.Extra != nil {
				t.Fatal("record crossed region or tier")
			}
		}
		hunt := tables.Hunts[f.Region]
		g.call("loadout", object{"requestId": randomHex(16), "rev": 1, "team": hunt.Team, "cells": hunt.Cells})
		body := start()
		body["loadoutRev"] = 2
		third, changed := play(body)
		best := min(first.DurationMs, second.DurationMs)
		if !changed.Win || !changed.Review.FormationChanged || changed.Review.PreviousMs != best || changed.Review.DeltaMs != third.DurationMs-best {
			t.Fatal("failed to identify changed formation or prior best")
		}
		if !reflect.DeepEqual(g.call("finish", object{"battleId": second.ID}).Review, r.Review) {
			t.Fatal("a later fight changed the comparison")
		}
	})

	t.Run("loss", func(t *testing.T) {
		g := guest(t)
		before := g.call("loadout", object{"requestId": randomHex(16), "rev": 1, "team": tables.Five.Default.Team, "cells": []int{8, 5, 7, 6, 0}})
		body := start()
		body["tier"], body["loadoutRev"] = 2, 2
		b := g.call("start", body).Battle
		g.ready(b.ID, -1)
		lost := g.call("finish", object{"battleId": b.ID, "win": true, "dust": 999})
		if lost.Win || lost.First.Status != "locked" || lost.Review.Extra != nil || lost.Dust != 0 || len(lost.Loot) != 0 || !reflect.DeepEqual(lost.Profile, before.Profile) {
			t.Fatal("failed encounter granted rewards")
		}
		g.post("jade/claim", g.token, claim(), 409)
	})
}
