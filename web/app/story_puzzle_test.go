package app

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"taf-server/internal/pvp"
)

type puzzleReply struct {
	Time      int64
	Rev       int
	NewPeriod bool
	Puzzle    pvp.PuzzleView
	Openers   []pvp.Order
}

func publicPuzzle(t *testing.T, data object) puzzleReply {
	t.Helper()
	body, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	// Check the full response, including nested battle data. Even a correctly
	// spelled private Enemy, Rules or Game field must fail the public schema.
	var out puzzleReply
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	if err := d.Decode(&out); err != nil {
		t.Fatal(err)
	}
	v := out.Puzzle
	if out.Rev < 1 || v.Key == "" || v.Used != len(v.Battle.Rounds) || v.Used > v.Budget ||
		v.Previous != nil && v.Previous.Round >= v.Opening {
		t.Fatal("invalid public puzzle or unrevealed round")
	}
	for i, turn := range v.Battle.Rounds {
		if turn.Round != v.Opening+i || len(turn.Events) == 0 {
			t.Fatal("unresolved puzzle turn")
		}
	}
	out.Time = 0 // only the envelope timestamp can differ on retry
	return out
}

func (v puzzleReply) command(action string, order pvp.Order) object {
	in := storyCommand(v.Rev, object{"action": action, "mode": v.Puzzle.Mode, "key": v.Puzzle.Key})
	if action == "order" {
		in["round"], in["skill"], in["target"] = v.Puzzle.Battle.Round, order.Skill, order.Target
	}
	return in
}

func TestStoryPuzzleHTTP(t *testing.T) {
	db, hub := snapshotFixture(t)
	post := testPostClient(t, db, hub)
	const route = "story/puzzle"
	daily := object{"mode": "daily", "action": "profile"}
	weekly := object{"mode": "weekly", "action": "profile"}
	post(route, "", daily, 401)
	player := post("login", "", object{}, 200)

	uid, token := player["uid"].(string), player["token"].(string)
	other := post("login", "", object{}, 200)["token"].(string)
	post(route, token, object{"mode": "daily", "action": "profile", "uid": uid}, 400)
	post(route, token, object{"mode": "daily", "action": "profile", "date": "2026-12-21"}, 400)
	post(route, token, object{"mode": "story", "action": "profile"}, 400)
	post(route, token, object{"mode": "daily", "action": "order"}, 400)
	first := publicPuzzle(t, post(route, token, daily, 200))
	week := publicPuzzle(t, post(route, token, weekly, 200))
	if first.Rev != 1 || week.Rev != 1 || first.Puzzle.Key == week.Puzzle.Key || first.Puzzle.Used != 0 || week.Puzzle.Used != 0 {
		t.Fatal("new accounts must start with independent daily and weekly games")
	}
	order := first.command("order", pvp.Order{})
	post(route, other, order, 409) // no board exists for this account yet
	peer := publicPuzzle(t, post(route, other, daily, 200))
	if first.Puzzle.Date == peer.Puzzle.Date && !reflect.DeepEqual(first.Puzzle, peer.Puzzle) {
		t.Fatal("same date produced different openings")
	}
	key := "taf:story:" + uid + ":puzzle:daily"
	snapshot := func() []byte {
		t.Helper()
		return checkSnapshot(t, db, hub, key, "SELECT UNCOMPRESS(snapshot) FROM story_puzzles WHERE uid=? AND mode=?", uid, "daily")
	}
	before := snapshot()
	bad := first.command("order", pvp.Order{})
	bad["enemy"] = pvp.Order{}
	post(route, token, bad, 400)
	post(route, token, first.command("order", pvp.Order{Skill: 1, Target: 10001}), 400)
	bad = first.command("order", pvp.Order{})
	bad["round"] = first.Puzzle.Battle.Round + 1
	post(route, token, bad, 409)
	bad = first.command("restart", pvp.Order{})
	bad["key"] = week.Puzzle.Key
	post(route, token, bad, 409)
	if !bytes.Equal(before, snapshot()) {
		t.Fatal("rejected request changed puzzle")
	}
	next := publicPuzzle(t, post(route, token, order, 200))
	if next.Rev != 2 || next.Puzzle.Used != 1 || len(next.Openers) != 0 || next.Puzzle.Won {
		t.Fatal("a single hold failed to advance exactly once")
	}
	var private puzzleState
	if json.Unmarshal(before, &private) != nil || private.Game == nil || next.Puzzle.Battle.Rounds[0].Orders[1] != private.Game.Enemy {
		t.Fatal("revealed order differs from the sealed one")
	}
	after := snapshot()
	if err := hub.cache.Set(t.Context(), key, before, time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	post = testPostClient(t, db, hub)
	retry := publicPuzzle(t, post(route, token, order, 200))
	if next.Rev != retry.Rev || !reflect.DeepEqual(next.Puzzle, retry.Puzzle) || !bytes.Equal(after, snapshot()) {
		t.Fatal("retry or stale cache replayed the command")
	}
	post(route, token, first.command("restart", pvp.Order{}), 409)
	order["skill"], order["target"] = 3, first.Puzzle.Lord
	post(route, token, order, 409)
	if got := publicPuzzle(t, post(route, token, weekly, 200)); got.Rev != 1 || !reflect.DeepEqual(got.Puzzle, week.Puzzle) {
		t.Fatal("daily request changed weekly save")
	}
	if got := publicPuzzle(t, post(route, other, daily, 200)); got.Rev != 1 || !reflect.DeepEqual(got.Puzzle, peer.Puzzle) {
		t.Fatal("daily request changed another account")
	}
	var n int
	if err := db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM story_requests WHERE uid=?", uid).Scan(&n); err != nil || n != 1 {
		t.Fatal("expected only one committed command", err, n)
	}
}

func TestStoryPuzzleRollover(t *testing.T) {
	db, hub := snapshotFixture(t)
	post := testPostClient(t, db, hub)
	rules, err := pvp.Load()
	if err != nil {
		t.Fatal(err)
	}
	a := api{db: db, chat: hub, pvp: rules}
	for _, mode := range []string{"daily", "weekly"} {
		t.Run(mode, func(t *testing.T) {
			player := post("login", "", object{}, 200)
			seedFullRoster(t, db, player["uid"].(string))
			uid, token := player["uid"].(string), player["token"].(string)
			post("story/profile", token, object{}, 200)
			post("story/start", token, storyCommand(1, object{"stage": 0}), 200)
			post("jade/profile", token, object{}, 200)
			post("pvp/profile", token, object{}, 200)
			saves := func() [3]string {
				t.Helper()
				return [3]string{
					string(checkSnapshot(t, db, hub, "taf:story:"+uid+":profile", storyQuery, uid)),
					string(checkSnapshot(t, db, hub, "taf:jade:"+uid+":profile", "SELECT snapshot FROM jade_profiles WHERE uid=?", uid)),
					string(checkSnapshot(t, db, hub, "taf:pvp:"+uid+":profile", pvpDocumentQuery, uid)),
				}
			}
			before := saves()
			// Advance only the handler's request clock across the Shanghai
			// boundary. Use the actual player lock, receipts, MySQL and Redis.
			now := time.Date(2026, time.December, 21, 15, 59, 59, 0, time.UTC)
			if mode == "weekly" {
				now = now.AddDate(0, 0, 6)
			}
			issue := func(in object) (object, error) {
				t.Helper()
				body, err := json.Marshal(in)
				if err != nil {
					t.Fatal(err)
				}
				return a.storyPuzzle(request{Context: t.Context(), uid: uid, body: body, now: now})
			}
			send := func(in object) puzzleReply {
				t.Helper()
				out, err := issue(in)
				if err != nil {
					t.Fatal(err)
				}
				return publicPuzzle(t, out)
			}
			profile := object{"mode": mode, "action": "profile"}
			first := send(profile)
			if first.Puzzle.Opening != 2 || first.Puzzle.Lord != -6 || first.NewPeriod {
				t.Fatal("wrong initial period")
			}
			if _, err := issue(first.command("current", pvp.Order{})); err != storyStale {
				t.Fatal("current reset an unchanged period")
			}
			charge := pvp.Order{Skill: 4, Target: 10001}
			drain := pvp.Order{Skill: 3, Target: -6}
			start := send(first.command("order", charge))
			now = now.Add(time.Second)
			resumed := send(profile)
			if !resumed.NewPeriod || resumed.Rev != start.Rev || !reflect.DeepEqual(start.Puzzle, resumed.Puzzle) {
				t.Fatal("rollover discarded a pending attempt")
			}
			finish := resumed.command("order", pvp.Order{})
			// A delayed second device and a retry may arrive together.
			body, err := json.Marshal(finish)
			if err != nil {
				t.Fatal(err)
			}
			r := request{Context: t.Context(), uid: uid, now: now, body: body}
			begin := make(chan struct{})
			results := make(chan error, 4)
			for range cap(results) {
				go func() {
					<-begin
					_, err := a.storyPuzzle(r)
					results <- err
				}()
			}
			close(begin)
			for range cap(results) {
				if err := <-results; err != nil {
					t.Error(err)
				}
			}
			won := send(finish)
			if won.Rev != resumed.Rev+1 || !won.Puzzle.Won || !won.Puzzle.Done || !reflect.DeepEqual(won.Openers, []pvp.Order{charge}) || !reflect.DeepEqual(won, send(finish)) {
				t.Fatal("missing or duplicate winning opener")
			}
			if _, err := issue(won.command("order", pvp.Order{})); err != storyStale {
				t.Fatal("finished game accepted another order")
			}
			for i, path := range [][2]pvp.Order{{charge, {}}, {drain, {Skill: 2, Target: 10007}}} {
				restart := won.command("restart", pvp.Order{})
				replay := send(restart)
				if !replay.NewPeriod || !reflect.DeepEqual(first.Puzzle, replay.Puzzle) || !reflect.DeepEqual(replay, send(restart)) {
					t.Fatal("restart did not retain the frozen puzzle")
				}
				for _, order := range path {
					replay = send(replay.command("order", order))
				}
				if !replay.Puzzle.Won || !reflect.DeepEqual(replay.Openers, []pvp.Order{charge, drain}[:i+1]) {
					t.Fatal("repeated solution counted twice or different opener lost")
				}
				won = replay
			}
			change := won.command("current", pvp.Order{})
			next := send(change)
			if next.NewPeriod || next.Rev != won.Rev+1 || next.Puzzle.Key == won.Puzzle.Key || next.Puzzle.Used != 0 || len(next.Openers) != 0 || !reflect.DeepEqual(next, send(change)) {
				t.Fatal("explicit switch did not start one clean board")
			}
			stale := next.command("restart", pvp.Order{})
			stale["key"] = won.Puzzle.Key
			if _, err := issue(stale); err != storyStale {
				t.Fatal("stale puzzle key accepted")
			}
			if before != saves() {
				t.Fatal("puzzle changed campaign, jade or duel progress")
			}
			var records int
			if err := db.QueryRowContext(t.Context(), "SELECT (SELECT COUNT(*) FROM story_marks WHERE uid=?)+(SELECT COUNT(*) FROM story_reports WHERE uid=?)", uid, uid).Scan(&records); err != nil || records != 0 {
				t.Fatal("puzzle added a mark or a formal report", err)
			}
		})
	}
}
