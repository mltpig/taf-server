package app

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"taf-server/internal/pvp"
)

func lessonRules(t *testing.T) *pvp.Rules {
	t.Helper()
	r, err := pvp.Load()
	if err != nil || guidanceErr != nil {
		t.Fatal(err, guidanceErr)
	}
	return r
}

func lessonStart(t *testing.T, s *storyBook, r *pvp.Rules, stage int) *storyMatch {
	t.Helper()
	if err := s.apply("start", storyInput{Stage: &stage}, r, 100); err != nil {
		t.Fatal(err)
	}
	return s.Match
}

func TestLessonRoute(t *testing.T) {
	r := lessonRules(t)
	for _, route := range []struct{ move, hold bool }{{false, false}, {true, true}, {true, false}} {
		move := route.move
		s := storyBook{Rev: 1, Formation: r.Default, Best: []int{}}
		for stage := 0; stage < 6; stage++ {
			if stage == 1 && move {
				f := s.Formation
				cells := slices.Clone(f.Cells)
				cells[slices.Index(cells, slices.Index(r.Numbers, 9))] = slices.Index(r.Numbers, 4)
				if err := s.apply("save", storyInput{Team: f.Team, Cells: cells, Spirit: pvpSpirit(f.Spirit)}, r, 10); err != nil {
					t.Fatal(err)
				}
			}
			m := lessonStart(t, &s, r, stage)
			if m.paused() != (stage < 2) || !s.validClock() {
				t.Fatal("wrong initial clock", stage)
			}
			for m.Battle.Reason == "pending" {
				l := m.Guide.Step
				o := pvp.Order{}
				if l != nil {
					if l.Preview != nil && (stage != 0 || l.Round != 2 || *l.Preview != m.Enemy) {
						t.Fatal("leak")
					}
					if stage == 5 && (l.Level != "clock" || l.Skill != 0 || l.Target != 0 || l.Count != (3-l.Round%3)%3) {
						t.Fatal("answer shown", l)
					}
					if !route.hold && l.Skill != 0 && l.ID != "reserve" {
						o = pvp.Order{Skill: l.Skill, Target: l.Target}
					}
					if l.Paused {
						raw, _ := json.Marshal(s)
						var restored storyBook
						if err := json.Unmarshal(raw, &restored); err != nil {
							t.Fatal(err)
						}
						if err := restored.advance(100000000); err != nil || restored.Rev != s.Rev || !reflect.DeepEqual(l, restored.Match.Guide.Step) || restored.Match.Misses != 0 {
							t.Fatal("pause not restored", err)
						}
						if l.ID == "protect" && (l.Preview == nil || l.Target != 10002 || l.Remaining != r.DecisionMs) {
							t.Fatal(l)
						}
					}
					t.Logf("move=%t stage=%d round=%d step=%s target=%d choice=%v", move, stage+1, l.Round, l.ID, l.Target, o)
				} else if stage == 5 {
					t.Fatal("missing drum")
				}
				if err := s.resolve(o, false, 1000); err != nil {
					t.Fatal(err)
				}
				if n := m.Guide.Note; n != nil {
					if n.Event == "intercept" && n.From == 0 {
						t.Fatal("missing guard origin")
					}
					if n.Event == "exposure" && n.Count != map[bool]int{false: 2, true: 1}[move] {
						t.Fatal(n)
					}
					if n.Event == "absorb" {
						absorbed := 0
						for _, e := range m.Battle.Rounds[n.Round-1].Events {
							if e.Target == n.Target {
								for _, h := range e.Hits {
									absorbed += h.Absorbed
								}
							}
						}
						if absorbed <= 0 {
							t.Fatal("no absorption")
						}
						t.Logf("actual shield %d", absorbed)
					}
				}
			}
			if m.Battle.Winner != 0 || s.Stage != stage+1 || len(s.Best) != stage+1 || len(m.Battle.Rounds) > 20 {
				t.Fatal("route lost", stage, move)
			}
			v := s.view(r)
			if (v["arrangeNext"] == true) != (stage == 0) {
				t.Fatal("unexpected formation handoff", stage)
			}
			if (v["detour"] != nil) != (stage == 2 || stage == 5) {
				t.Fatal("wrong detour", stage)
			}
			if err := s.apply("leave", storyInput{ID: m.ID}, r, 100); err != nil || s.Stage != stage+1 {
				t.Fatal("return", err)
			}
		}
		m := lessonStart(t, &s, r, 0)
		if m.Guide != nil || m.Deadline <= 0 {
			t.Fatal("repeat teaching on cleared account")
		}
	}
}

func TestLessonPreviewScope(t *testing.T) {
	r := lessonRules(t)
	s := storyBook{Rev: 1, Formation: r.Default, Best: []int{}}
	m := lessonStart(t, &s, r, 0)
	if err := s.resolve(pvp.Order{}, false, 1000); err != nil {
		t.Fatal(err)
	}
	l := m.Guide.Track[1]
	for _, alternative := range []pvp.Order{{}, {Skill: 1, Target: r.Default.Team[0]}, {Skill: 4, Target: 0}} {
		m.Enemy = alternative
		if step := m.prompt(l); step != nil {
			t.Fatal("nonmatching or invalid order produced a preview")
		}
	}
	if err := s.apply("leave", storyInput{ID: m.ID}, r, 200); err != nil {
		t.Fatal(err)
	}
	if err := s.apply("skip", storyInput{}, r, 250); err != nil {
		t.Fatal(err)
	}
	if lessonStart(t, &s, r, 0).Guide != nil {
		t.Fatal("home skip not respected")
	}
}

func TestLessonClock(t *testing.T) {
	r := lessonRules(t)
	s := storyBook{Rev: 1, Formation: r.Default, Best: []int{}}
	m := lessonStart(t, &s, r, 0)
	if s.dismissLesson("wrong", false, 1) == nil {
		t.Fatal("accepted wrong id")
	}
	if err := s.dismissLesson(m.ID, false, 200); err != nil || m.Deadline != 200+int64(r.FirstMs) {
		t.Fatal(err)
	}
	if s.dismissLesson(m.ID, false, 300) == nil {
		t.Fatal("renewed clock")
	}
	if err := s.advance(m.Deadline + 900000); err != nil || s.Rev != 2 || !m.paused() || m.Misses != 1 || !m.Battle.Rounds[0].Auto[0] {
		t.Fatal("late", err)
	}
	if err := s.dismissLesson(m.ID, true, 900100); err != nil || m.Deadline != 900100+int64(r.DecisionMs) || m.Guide != nil {
		t.Fatal("skip", err)
	}
	if err := s.advance(m.Deadline); err != nil || m.Battle.Reason != "timeout" {
		t.Fatal("timeout", err)
	}
	if lessonStart(t, &s, r, 0).Guide != nil {
		t.Fatal("skip lost")
	}
	s = storyBook{Rev: 1, Formation: r.Default, Best: []int{}}
	m = lessonStart(t, &s, r, 0)
	if err := s.apply("leave", storyInput{ID: m.ID}, r, 200); err != nil {
		t.Fatal(err)
	}
	if lessonStart(t, &s, r, 0).paused() {
		t.Fatal("repeated dismissed prompt")
	}
	// A running legacy snapshot with no lessons keeps its original deadline.
	s.Match.Guide = nil
	d := s.Match.Deadline
	if err := s.advance(d); err != nil || s.Match.Guide != nil || s.Match.Misses != 1 {
		t.Fatal("legacy clock changed")
	}
}

func TestLessonChangedFormation(t *testing.T) {
	r := lessonRules(t)
	s := storyBook{Rev: 1, Formation: r.Default, Best: []int{}}
	s.Formation.Cells = slices.Clone(r.Default.Cells)
	s.Formation.Cells[slices.Index(s.Formation.Cells, slices.Index(r.Numbers, r.GuardSeat))] = slices.Index(r.Numbers, 4)
	m := lessonStart(t, &s, r, 0)
	if m.Guide.Step.Target != 0 {
		t.Fatal("nonexistent guard")
	}
	if err := s.resolve(pvp.Order{}, false, 100); err != nil || m.Guide.Step != nil || m.Guide.Note != nil || m.paused() {
		t.Fatal("stale protection", err)
	}
}

func TestLessonWire(t *testing.T) {
	db, hub := snapshotFixture(t)
	post := testPostClient(t, db, hub)
	user := post("login", "", object{}, 200)
	token := user["token"].(string)
	post("story/profile", token, object{}, 200)
	first := post("story/start", token, storyCommand(1, object{"stage": 0}), 200)
	id := first["room"].(map[string]any)["id"]
	post("story/ack", token, storyCommand(2, object{"id": id, "remainingMs": 9999}), 400)
	ack := storyCommand(2, object{"id": id})
	a := post("story/ack", token, ack, 200)
	again := post("story/ack", token, ack, 200)
	if again["rev"] != 3.0 || !reflect.DeepEqual(a["room"], again["room"]) {
		t.Fatal("extended timer")
	}
	post("story/skip", token, ack, 409)
	post("story/ack", token, storyCommand(3, object{"id": id}), 409)
	hold := storyCommand(3, object{"id": id, "round": 1, "skill": 0, "target": 0})
	decision := post("story/order", token, hold, 200)
	room := decision["room"].(map[string]any)
	if room["deadline"] != 0.0 || room["lesson"].(map[string]any)["preview"] == nil {
		t.Fatal("not at preview")
	}
	if err := hub.cache.Del(t.Context(), "taf:story:"+user["uid"].(string)+":profile").Err(); err != nil {
		t.Fatal(err)
	}
	post = testPostClient(t, db, hub)
	token = post("login", "", object{"guestKey": user["guestKey"]}, 200)["token"].(string)
	for _, v := range []object{post("story/profile", token, object{}, 200), post("story/order", token, hold, 200)} {
		if v["rev"] != 4.0 || !reflect.DeepEqual(room, v["room"]) {
			t.Fatal("pause not restored")
		}
	}
	skip := storyCommand(4, object{"id": id})
	for i := 0; i < 2; i++ {
		state := post("story/skip", token, skip, 200)
		newRoom := state["room"].(map[string]any)
		if state["rev"] != 5.0 || state["skipped"] != true || newRoom["lesson"] != nil || newRoom["deadline"].(float64) <= state["time"].(float64) {
			t.Fatal("skip")
		}
	}
	post("story/leave", token, storyCommand(5, object{"id": id}), 200)
	if post("story/start", token, storyCommand(6, object{"stage": 0}), 200)["room"].(map[string]any)["lesson"] != nil {
		t.Fatal("repeated lesson")
	}
}
