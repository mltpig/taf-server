package jade

import (
	"encoding/json"
	"slices"
	"testing"

	"taf-server/internal/pvp"
)

func TestTideStarterRelay(t *testing.T) {
	tb := ledgerTables(t)
	h := tb.Hunts[0]
	for _, seed := range []string{"a", "d"} {
		bare := tb.SimulateFive(seed, h.Team, h.Cells, 0, 0, nil)
		if !bare.Win || bare.Tide == nil || !slices.Equal(bare.Tide.Path, []int{1, 4, 5}) {
			t.Fatal("starter route missing")
		}
		verifyFiveReport(t, tb, bare)
		seen := map[string]Attack{}
		for _, e := range bare.Events {
			if e.Tide != nil {
				seen[e.Tide.Stage] = e
			}
		}
		guard, pass, open, storm := seen["guard"], seen["pass"], seen["break"], seen["surge"]
		if guard.Target != 10002 || pass.Hero != 10010 || open.Hero != 10001 || open.Kind != "ultimate" || storm.Round != 3 ||
			guard.At >= pass.At || pass.At >= open.At || open.At >= storm.At || open.Tide.Pct != 20 || storm.Tide.Pct != 50 {
			t.Fatalf("%s: did not break before first wave: %+v", seed, seen)
		}
		// With no equipment the first ultimate neither crits nor gains any
		// partner effect. The bonus applies to the triggering strike itself.
		sum := 0
		for _, x := range open.Hits {
			if x.Kind == "ultimate" {
				sum += x.Damage
			}
		}
		if want := (tb.Five.Heroes[open.Hero].UltimateDamage*120 + 50) / 100; sum != want {
			t.Fatalf("break direct damage %d, want %d", sum, want)
		}
		t.Logf("seed=%s first intercept R%d pass R%d break R%d surge R%d cut=%d%% clear=%dms", seed, guard.Round, pass.Round, open.Round, storm.Round, storm.Tide.Pct, bare.DurationMs)
		// Stand a guard with no complete relay. Defense still works without
		// the three specified starters or an ultimate before the boss.
		f := tb.Five.Default
		def := tb.SimulateFive(seed, f.Team, f.Cells, 0, 0, nil)
		if !def.Win || def.Tide.Path != nil {
			t.Fatal("unexpected default route")
		}
		if !slices.ContainsFunc(def.Events, func(a Attack) bool { return a.Tide != nil && a.Tide.Stage == "surge" && a.Tide.Pct == h.Tide.GuardPct }) {
			t.Fatal("defensive route did not trigger")
		}
	}
}

func TestTideGateAndReplay(t *testing.T) {
	tb := ledgerTables(t)
	h := tb.Hunts[0]
	tb.Battle.Lords[0].Rage = tb.Five.RageMax
	tb.Abyss.Tiers[2].HP = 1000000
	tb.Hunts[0].AttackPct[2] = 1
	b := tb.SimulateFive("charged", h.Team, h.Cells, 0, 2, nil)
	verifyFiveReport(t, tb, b)
	var waves []int
	for _, e := range b.Events {
		if e.Hero < 0 && e.Round < 3 && (e.Kind != "normal" || e.Rage != tb.Five.RageMax) {
			t.Fatal("early ultimate consumed reserved rage")
		}
		if e.Tide != nil && e.Tide.Stage == "surge" {
			waves = append(waves, e.Round)
		}
	}
	if len(waves) != 2 || waves[0] != 3 || waves[1] <= 3 {
		t.Fatal("incorrect surge windows", waves)
	}
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	tb.Hunts[0].Tide = nil
	if next, err := tb.Replay(raw); err != nil || !slices.Equal(raw, []byte(next)) {
		t.Fatal("saved battle was reinterpreted", err)
	}
	for region := 1; region < len(tb.Hunts); region++ {
		x := tb.SimulateFive("charged", h.Team, h.Cells, region, 0, nil)
		if x.Tide != nil || slices.ContainsFunc(x.Events, func(a Attack) bool { return a.Tide != nil }) {
			t.Fatalf("region %d received tide effects", region)
		}
	}
}

func TestTideTimingAndPrecedence(t *testing.T) {
	tb := ledgerTables(t)
	h := tb.Hunts[0]
	fixture := func() *tideState { return startTide(h.Tide, tb.Five, h.Team, h.Cells, 0) }
	cast := func(s *tideState, i, round, actor int, kind string, block bool) pvp.Move {
		m := pvp.Move{Power: 100, Followups: []pvp.Followup{{Damage: 50, Beats: 3}}}
		s.apply(pvp.Attack{At: i, Round: round, Hero: actor, Kind: kind, Block: block, Guard: actor < 0, Target: 10002}, &m)
		return m
	}
	for _, arm := range []bool{false, true} {
		s := fixture()
		cast(s, 1, 1, 10010, "normal", false)
		cast(s, 2, 1, -1, "normal", false)
		if cast(s, 3, 2, 10001, "ultimate", false).Power != 100 {
			t.Fatal("accepted a pass before guard")
		}
		cast(s, 4, 2, -1, "normal", arm)
		cast(s, 5, 2, 10010, "normal", false)
		open := cast(s, 6, 3, 10001, "ultimate", false)
		if open.Power != 120 || open.Followups[0].Damage != 60 {
			t.Fatal("bonus not applied once")
		}
		storm := cast(s, 7, 3, -1, "ultimate", true)
		want := 60
		if arm {
			want = 50
		}
		if storm.Power != want {
			t.Fatalf("cut stacked or counted last-second block: %d", storm.Power)
		}
		if cast(s, 8, 3, 10002, "normal", false).Power != 120 || cast(s, 9, 4, 10002, "normal", false).Power != 100 {
			t.Fatal("wrong team buff duration")
		}
	}
	s := fixture()
	cast(s, 1, 1, -1, "normal", false)
	cast(s, 2, 1, 10010, "normal", false)
	if cast(s, 3, 3, -1, "ultimate", false).Power != 100 || cast(s, 4, 3, 10001, "ultimate", false).Power != 100 {
		t.Fatal("late ultimate reopened the expired wave")
	}
}
