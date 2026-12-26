package onboarding

import "testing"

func TestGoalSelection(t *testing.T) {
	tab, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		stage int
		event string
		skip  bool
		want  string
	}{
		{0, "selected", false, "defend"}, {0, "selected", true, "advance"}, {3, "selected", false, "charge"},
		{0, "cleared", false, "again"}, {6, "selected", false, "advance"}, {29, "playing", true, "resume"},
		{2, "firstWin", false, "jade"}, {5, "firstWin", false, "arena"},
	} {
		if g := tab.Goal(tc.stage, tc.event, tc.skip); g == nil || g.ID != tc.want {
			t.Errorf("%+v got %+v", tc, g)
		}
	}
	if tab.Goal(2, "firstWin", true) != nil || tab.Goal(6, "firstWin", false) != nil {
		t.Fatal("unexpected detour")
	}
	for _, change := range []func(*Tables){
		func(t *Tables) { t.Lessons[0].Reveal = "charge" },
		func(t *Tables) { t.Lessons[2].Cells = []int{9} },
		func(t *Tables) { t.Lessons[len(t.Lessons)-1].Pause = true },
		func(t *Tables) { t.Goals[0].Entry = "arena" },
		func(t *Tables) { t.Goals[0].ID = t.Goals[1].ID },
	} {
		bad, _ := Load()
		change(bad)
		if bad.validate() == nil {
			t.Fatal("bad table accepted")
		}
	}
}
