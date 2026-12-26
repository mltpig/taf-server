package app

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"taf-server/internal/pvp"
)

// An actual pre-table match has ordinary duel rules, an already resolved
// first turn and a sealed second order. The next start must switch to V2.
func TestStoryLegacyWire(t *testing.T) {
	db, hub := snapshotFixture(t)
	post := testPostClient(t, db, hub)
	login := post("login", "", object{}, 200)
	uid, token := login["uid"].(string), login["token"].(string)
	post("story/profile", token, object{}, 200)
	current, err := pvp.Load()
	if err != nil {
		t.Fatal(err)
	}
	const stage = 9
	legacy, err := current.RestoreStory(stage)
	if err != nil {
		t.Fatal(err)
	}
	b, err := legacy.StartStory(stage, current.Default)
	if err != nil {
		t.Fatal(err)
	}
	if err = legacy.ResolveStory(stage, &b, [2]pvp.Order{{}, legacy.StoryOrder(stage, &b)}, [2]bool{}); err != nil {
		t.Fatal(err)
	}
	enemy := legacy.StoryOrder(stage, &b)
	id := randomHex(16)
	book := storyBook{Rev: 5, Formation: current.Default, Best: []int{7, 7, 7, 7, 8, 7, 7, 7, 7}, Stage: stage,
		Match: &storyMatch{ID: id, Stage: stage, Rules: current, Battle: b, Enemy: enemy, Deadline: time.Now().Add(time.Minute).UnixMilli()}}
	raw, err := json.Marshal(book)
	if err != nil || bytes.Contains(raw, []byte(`"Story":`)) {
		t.Fatal("expected pre-table rules", err)
	}
	if _, err = db.ExecContext(t.Context(), "UPDATE story_profiles SET snapshot=COMPRESS(?),snapshot_hash=? WHERE uid=?", raw, digest(string(raw)), uid); err != nil {
		t.Fatal(err)
	}
	post = testPostClient(t, db, hub)
	token = post("login", "", object{"guestKey": login["guestKey"]}, 200)["token"].(string)
	old := post("story/profile", token, object{}, 200)
	oldRoom := old["room"].(map[string]any)
	if old["stages"].([]any)[stage].(map[string]any)["hint"] != legacy.Story.Hint || oldRoom["forecast"] != nil || oldRoom["enemy"] != nil {
		t.Fatal("legacy player saw new mechanics or a sealed order")
	}
	next := post("story/order", token, storyCommand(5, object{"id": id, "round": 2, "skill": 0, "target": 0}), 200)
	if err = legacy.ResolveStory(stage, &b, [2]pvp.Order{{}, enemy}, [2]bool{}); err != nil {
		t.Fatal(err)
	}
	raw = checkSnapshot(t, db, hub, "taf:story:"+uid+":profile", storyQuery, uid)
	var resumed storyBook
	if err = json.Unmarshal(raw, &resumed); err != nil || resumed.Match.Rules.Story == nil || resumed.Match.Rules.Story.Version != 1 || !reflect.DeepEqual(resumed.Match.Battle, b) {
		t.Fatal("old match changed after restore", err)
	}
	left := post("story/leave", token, storyCommand(next["rev"], object{"id": id}), 200)
	fresh := post("story/start", token, storyCommand(left["rev"], object{"stage": stage}), 200)
	room := fresh["room"].(map[string]any)
	if room["forecast"] == nil || room["enemy"] != nil || fresh["stages"].([]any)[stage].(map[string]any)["hint"] != pvp.StoryStages()[stage].Hint {
		t.Fatal("new match did not use current table")
	}
	again := post("story/profile", token, object{}, 200)
	if !reflect.DeepEqual(room, again["room"]) {
		t.Fatal("poll changed active room")
	}
}
