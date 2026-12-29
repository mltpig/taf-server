package app

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"taf-server/internal/pvp"
)

// A fully cleared old save selected the last available stage (index 29).
// It must now be possible to clear the extension through ordinary HTTP
// commands, without clearing the old finale again or changing earlier scores.
func TestStoryExpansionWire(t *testing.T) {
	db, hub := snapshotFixture(t)
	post := testPostClient(t, db, hub)
	user := post("login", "", object{}, 200)
	uid, token := user["uid"].(string), user["token"].(string)
	post("story/profile", token, object{}, 200)
	rules, err := pvp.Load()
	if err != nil {
		t.Fatal(err)
	}
	before := storyBook{Rev: 400, Stage: 29, Formation: rules.Default, Skipped: true, Best: make([]int, 30)}
	for i := range before.Best {
		before.Best[i] = 6 + i%7
	}
	raw, err := json.Marshal(before)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(t.Context(), "UPDATE story_profiles SET snapshot=COMPRESS(?),snapshot_hash=? WHERE uid=?", raw, digest(string(raw)), uid); err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile("../../internal/pvp/testdata/story-routes.json")
	if err != nil {
		t.Fatal(err)
	}
	var routes [][]struct{ Orders [][3]int }
	if err = json.Unmarshal(file, &routes); err != nil || len(routes) != 50 {
		t.Fatal("missing extension routes", err)
	}
	state := post("story/profile", token, object{}, 200)
	old := state["best"].([]any)
	if len(old) != 30 || state["stage"] != 29.0 {
		t.Fatal("old progress lost")
	}
	write := func(op string, in object) {
		t.Helper()
		state = post("story/"+op, token, storyCommand(state["rev"], in), 200)
	}
	for id := 30; id < len(routes); id++ {
		expected := 409
		if id+1 == len(routes) {
			expected = 400
		}
		post("story/start", token, storyCommand(state["rev"], object{"stage": id + 1}), expected)
		write("select", object{"stage": id})
		write("start", object{"stage": id})
		room := func() map[string]any { return state["room"].(map[string]any) }
		match := room()["id"]
		for n := 1; room()["phase"] == "playing"; n++ {
			if n > rules.RoundLimit {
				t.Fatal("exceeded round cap")
			}
			var order pvp.Order
			for _, o := range routes[id][0].Orders {
				if o[0] == n {
					order = pvp.Order{Skill: o[1], Target: o[2]}
				}
			}
			write("order", object{"id": match, "round": n, "skill": order.Skill, "target": order.Target})
			if n == 1 && (id == 30 || id == 49) {
				post = testPostClient(t, db, hub)
				token = post("login", "", object{"guestKey": user["guestKey"]}, 200)["token"].(string)
				resumed := post("story/profile", token, object{}, 200)
				if !reflect.DeepEqual(resumed["room"], room()) {
					t.Fatal("resumed battle diverged", id+1)
				}
				state = resumed
			}
		}
		battle := room()["battle"].(map[string]any)
		best := state["best"].([]any)
		if battle["winner"] != 0.0 || len(best) != id+1 || best[id] != float64(len(battle["rounds"].([]any))) ||
			state["stage"] != float64(min(id+1, len(routes)-1)) || !reflect.DeepEqual(old, best[:30]) || room()["review"] == nil {
			t.Fatal("bad campaign settlement", id+1)
		}
		write("leave", object{"id": match})
	}
	if got := len(post("story/notebook", token, object{}, 200)["entries"].([]any)); got != 20 {
		t.Fatal("missing reports", got)
	}
	if got := len(post("jade/rematch/profile", token, object{}, 200)["stages"].([]any)); got != 50 {
		t.Fatal("missing rematches", got)
	}
	saved := checkSnapshot(t, db, hub, "taf:story:"+uid+":profile", storyQuery, uid)
	var after storyBook
	if err = json.Unmarshal(saved, &after); err != nil || len(after.Best) != 50 || after.Stage != 49 || !reflect.DeepEqual(after.Best[:30], before.Best) || after.Match != nil {
		t.Fatal("final state lost", err)
	}
}
