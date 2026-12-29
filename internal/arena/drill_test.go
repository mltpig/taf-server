package arena

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"taf-server/internal/pvp"
)

func tables(t *testing.T) *Tables {
	t.Helper()
	r, err := pvp.Load()
	if err != nil {
		t.Fatal(err)
	}
	r, err = r.WithMediums()
	if err != nil {
		t.Fatal(err)
	}
	r.Default.Team[2] = 10034
	tables, err := Load(r)
	if err != nil {
		t.Fatal(err)
	}
	return tables
}

func encode(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func restore(t *testing.T, d *Drill) *Drill {
	t.Helper()
	var resumed Drill
	if err := json.Unmarshal(encode(t, d), &resumed); err != nil {
		t.Fatal(err)
	}
	if resumed.Validate() != nil || !bytes.Equal(encode(t, d.View()), encode(t, resumed.View())) {
		t.Fatal("private snapshot did not round trip")
	}
	return &resumed
}

func checkHits(t *testing.T, v View, target int, guard, blocked bool) {
	t.Helper()
	if !v.Done || !v.CanRetry || len(v.Battle.Rounds) != 1 || v.Result == nil || v.Result.Blocked != blocked ||
		len(v.Result.Hits) != 2 || v.Result.Orders != v.Battle.Rounds[0].Orders ||
		!reflect.DeepEqual(v.Result.Tactic, v.Battle.Rounds[0].Tactic) || v.Result.First != v.Battle.Rounds[0].Queue[0] {
		t.Fatalf("invalid result: %+v", v.Result)
	}
	for i, h := range v.Result.Hits {
		if h.Hero != []int{10007, 10001}[i] || h.Target != target || h.Guard != guard || h.Damage <= 0 {
			t.Fatalf("unexpected hit %+v", h)
		}
	}
	t.Logf("stage %d blocked=%t events=%+v", v.Stage, blocked, v.Result.Hits)
}

func TestDrillThreeOpenings(t *testing.T) {
	tab := tables(t)
	d, err := tab.Start()
	if err != nil {
		t.Fatal(err)
	}
	v := d.View()
	if !reflect.DeepEqual(d.Mirror, tab.rules.Default) || len(v.Battle.Units) != 10 || v.Battle.RoundLimit != 20 ||
		v.Stage != 1 || v.Side != 0 || v.Battle.Priority != 1 || !v.HasNext || v.CanRetry || v.Enemy == nil || *v.Enemy != (pvp.Order{}) ||
		v.Hint == nil || *v.Hint != (pvp.Order{Skill: 1, Target: -10010}) {
		t.Fatal("unexpected first stage")
	}
	before := encode(t, d)
	if d.Next() != ErrPhase || d.Retry() != ErrPhase || d.Order(pvp.Order{Skill: 2, Target: -10010}) != ErrOrder ||
		d.Order(pvp.Order{Skill: 1, Target: 10010}) != ErrOrder || !bytes.Equal(before, encode(t, d)) {
		t.Fatal("invalid operation affected the opening")
	}
	if d.Order(*v.Hint) != nil || d.Order(pvp.Order{}) != ErrPhase {
		t.Fatal("expected exactly one order")
	}
	checkHits(t, d.View(), -10010, false, false)
	d = restore(t, d)
	if d.Next() != nil {
		t.Fatal("second stage unavailable")
	}
	v = d.View()
	if v.Stage != 2 || v.Side != 1 || v.Battle.Priority != 0 || len(v.History) != 1 || !v.HasNext || len(v.Battle.Rounds) != 0 ||
		v.Enemy == nil || *v.Enemy != v.History[0].Orders[0] || v.Hint == nil || *v.Hint != (pvp.Order{Skill: 2, Target: -10010}) {
		t.Fatal("mirror did not switch perspective")
	}
	if d.Order(pvp.Order{}) != nil {
		t.Fatal("voluntary pass was rejected")
	}
	checkHits(t, d.View(), -10010, false, false)
	if d.Retry() != nil || d.Order(*v.Hint) != nil {
		t.Fatal("could not protect target on retry")
	}
	d = restore(t, d)
	checkHits(t, d.View(), -10002, true, true)
	if d.View().Previous == nil || d.View().Previous.Blocked || d.Next() != nil {
		t.Fatal("missing comparison")
	}
	d = restore(t, d)
	v = d.View()
	if v.Stage != 3 || v.HasNext || len(v.History) != 2 || !v.History[1].Blocked || v.Result != nil || v.Previous != nil ||
		v.Enemy != nil || v.Hint != nil || len(v.Battle.Rounds) != 0 || !slices.Equal(v.Allowed, []int{0, 1, 2, 3, 4}) ||
		!slices.Equal(v.Candidates, []int{-10010, -10034}) {
		t.Fatal("unexpected blind projection")
	}
	for _, u := range v.Battle.Units {
		if (slices.Contains(v.Candidates, u.ID) || slices.Contains(v.Candidates, -u.ID)) != (u.Rage == 70) {
			t.Fatal("wrong mirrored candidate rage", u.ID, u.Rage)
		}
	}
	// Changing the private charge after selection in a copy must have no
	// observable effect on the unsubmitted opening, including after reconnect.
	other := restore(t, d)
	sealed := d.current().Enemy
	swap := -10034
	if sealed.Target == swap {
		swap = -10010
	}
	other.Scripts[2].Enemy.Target = swap
	opening := encode(t, v)
	if !bytes.Equal(encode(t, other.View()), opening) {
		t.Fatal("sealed choice affected the client payload")
	}
	if len(v.TieFirst) != len(v.Candidates) {
		t.Fatal("missing mirror order")
	}
	for i, id := range v.Candidates {
		both := restore(t, d)
		both.Scripts[2].Enemy.Target = id
		if err := both.Order(pvp.Order{Skill: 4, Target: -id}); err != nil {
			t.Fatal(err)
		}
		played := both.View()
		if first := v.TieFirst[i]; (first != id && first != -id) || played.Result.First != first ||
			played.Battle.Rounds[0].Actions[0].Actor != first || len(played.TieFirst) != 0 {
			t.Fatalf("preview %v disagrees with mirrored charge on %d", v.TieFirst, id)
		}
	}
	if d.Order(pvp.Order{Skill: 3, Target: sealed.Target}) != nil || d.Next() != ErrPhase {
		t.Fatal("third stage rejection or fourth stage created")
	}
	if result := d.View().Result; result.Attacker != 1 || !result.Blocked || result.First != -10007 ||
		result.Tactic.Rage != [2]int{-40, 0} || !result.Tactic.Blocked[1] {
		t.Fatalf("charge did not get interrupted: %+v", result)
	}
	if d.Retry() != nil {
		t.Fatal("retry unavailable")
	}
	d = restore(t, d)
	if !bytes.Equal(opening, encode(t, d.View())) {
		t.Fatal("previous result leaked on retry")
	}
	if d.Order(pvp.Order{Skill: 3, Target: swap}) != nil {
		t.Fatal("alternative target rejected")
	}
	d = restore(t, d)
	if result := d.View().Result; result.Blocked || result.First != sealed.Target || result.Tactic.Rage != [2]int{-40, 35} ||
		d.Battle.Rounds[0].Actions[0].Kind != "ultimate" || d.Battle.Rounds[0].Events[0].Rage != 5 {
		t.Fatalf("wrong guess interrupted the charge: %+v", result)
	}
	if d.View().Previous == nil || !d.View().Previous.Blocked || *d.View().Enemy != sealed ||
		d.View().Previous.Orders[1] != sealed || d.View().Result.Orders[1] != sealed {
		t.Fatal("retry redrew the charge or comparison lost")
	}
	if d.Retry() != nil || d.Order(pvp.Order{}) != nil || d.View().Battle.Mana[0] <= d.View().Battle.Mana[1] {
		t.Fatal("pass failed to conserve mana")
	}
	if d.View().Result.First != sealed.Target || d.View().Result.Blocked {
		t.Fatal("voluntary pass changed sealed choice")
	}
}

func TestDrillTablesAndSnapshot(t *testing.T) {
	for i, damage := range []func(*Tables){
		func(x *Tables) { x.Match.BuildGapPct = []int{5, 12, 8} },
		func(x *Tables) { x.Match.BuildGapPct = []int{5, 8} },
		func(x *Tables) { x.Match.ProbeCasts = []int{1, 2} },
		func(x *Tables) { x.Match.ProbeTargets = []int{100, 0} },
		func(x *Tables) { x.Match.InviteSeconds = 0 },
		func(x *Tables) { x.Match.AdjustSeconds = 0 },
		func(x *Tables) { x.Match.ExpandSeconds = 0 },
		func(x *Tables) { x.Match.SuggestSeconds = x.Match.TimeoutSeconds },
		func(x *Tables) { x.mirror.Team[0] = x.mirror.Team[1] },
		func(x *Tables) { x.rows[2].Weights[0] = 0 },
		func(x *Tables) { x.rows[2].Targets[0] = 10010 },
		func(x *Tables) { x.rows[2].Targets = x.rows[2].Targets[0:1] },
		func(x *Tables) { x.rows[2].Visible = true },
		func(x *Tables) { x.rows[2].EnemySkill = 2 },
		func(x *Tables) { x.rows[2].CandidateRage = 60 },
		func(x *Tables) { x.rows[2].Targets[0] = x.rows[2].Targets[1] },
		func(x *Tables) { x.rows[1].CandidateRage = 70 },
		func(x *Tables) { x.rows[0].Allowed = []int{0, 1} },
		func(x *Tables) { x.rows[1].EnemySkill = 3 },
		func(x *Tables) { x.rows[1].HintTarget = -10001 },
		func(x *Tables) { x.rows[0].Attacker = 1 },
		func(x *Tables) { x.rows[0].Allowed = []int{0, 7} },
		func(x *Tables) { x.rows[1].HintTarget = 10010 },
		func(x *Tables) { x.rows[1].Side = 2 },
		func(x *Tables) { x.rows[1].Priority = -1 },
	} {
		tab := tables(t)
		damage(tab)
		if tab.validate() == nil {
			t.Fatalf("invalid config %d accepted", i)
		}
	}
	tab := tables(t)
	tab.rows[0].Retry = false
	d, err := tab.Start()
	if err != nil {
		t.Fatal(err)
	}
	d = restore(t, d)
	tab.rows[0].Retry = true
	tab.rules.StartMana = 0
	if d.Order(*d.View().Hint) != nil || d.Retry() != ErrPhase || d.View().CanRetry || d.Next() != nil || d.View().Battle.Mana[0] == 0 {
		t.Fatal("restored rules changed")
	}
	bad := restore(t, d)
	bad.Version++
	if bad.Validate() == nil {
		t.Fatal("invalid snapshot version accepted")
	}
	bad = restore(t, d)
	bad.Scripts[2].Visible = true
	if bad.Validate() == nil {
		t.Fatal("unsealed blind stage accepted")
	}
}

func TestDrillFreeChoiceAndGroupSummary(t *testing.T) {
	tab := tables(t)
	d, err := tab.Start()
	if err != nil {
		t.Fatal(err)
	}
	d.Scripts[2].Enemy.Target = -10034
	for stage := 1; stage <= stages; stage++ {
		v := d.View()
		if v.Stage != stage || !slices.Equal(v.Allowed, []int{0, 1, 2, 3, 4}) || v.Battle.Tactics == nil ||
			(len(v.Candidates) > 0) != (stage == 3) || len(v.TieFirst) != len(v.Candidates) {
			t.Fatal("wrong public orders", stage)
		}
		before := encode(t, v)
		for _, s := range v.Battle.Skills {
			target := 10034
			if (s.Aim == "ally") != (v.Side == 0) {
				target = -target
			}
			if err := d.Order(pvp.Order{Skill: s.ID, Target: target}); err != nil {
				t.Fatal(stage, s, err)
			}
			if !d.View().CanRetry || d.Retry() != nil || !bytes.Equal(encode(t, d.View()), before) {
				t.Fatal("retry changed opening", stage, s)
			}
		}
		if err := d.Order(pvp.Order{}); err != nil {
			t.Fatal(err)
		}
		if stage < stages && d.Next() != nil {
			t.Fatal("next lesson unavailable")
		}
	}
	result := d.View().Result
	first := d.Battle.Rounds[0].Actions[0]
	if result.First != -10034 || first.Actor != result.First || len(first.Events) != 5 || len(result.Hits) != 2 ||
		result.Hits[0].Target != first.Target || result.Hits[1].Hero == result.First {
		t.Fatal("multi-target ultimate counted as multiple actions")
	}
	var total int
	for _, e := range first.Events {
		for _, h := range e.Hits {
			total += h.Damage
		}
	}
	if result.Hits[0].Damage != total {
		t.Fatal("partial cast damage", result.Hits[0], total)
	}
}

func TestUpgradeOldDrill(t *testing.T) {
	tab := tables(t)
	r, err := pvp.Load()
	if err != nil {
		t.Fatal(err)
	}
	old := &Drill{Version: 1, Rules: r, Mirror: r.Default, History: []Summary{}, Scripts: []script{
		{lesson: lesson{Stage: 1, Side: 0, Priority: 1, Attacker: 0, Actions: 2, Allowed: []int{0, 1}, HintSkill: 1, HintTarget: -10010, Visible: true, Retry: true}},
		{lesson: lesson{Stage: 2, Side: 1, Priority: 0, Attacker: 0, Actions: 2, Allowed: []int{0, 2}, HintSkill: 2, HintTarget: -10010, Visible: true, Retry: true}, Enemy: pvp.Order{Skill: 1, Target: -10010}},
		{lesson: lesson{Stage: 3, Side: 0, Priority: 1, Attacker: 0, Actions: 2, Allowed: []int{0, 1, 2, 3, 4}, Retry: true}, Enemy: pvp.Order{Skill: 2, Target: -10006}},
	}}
	check := func() *Drill {
		t.Helper()
		fresh, err := tab.Upgrade(old)
		if err != nil || fresh.Version != 2 || fresh.done() != old.done() ||
			len(fresh.History) != len(old.History) || (fresh.Previous == nil) != (old.Previous == nil) {
			t.Fatal("old progress lost", err)
		}
		for _, s := range fresh.History {
			if s.Tactic == nil || s.First == 0 || len(s.Hits) != 2 {
				t.Fatal("old summary carried over")
			}
		}
		return restore(t, fresh)
	}
	for i, s := range old.Scripts {
		old.Battle, err = s.start(r, r.Default)
		if err != nil {
			t.Fatal(err)
		}
		check()
		o := s.hint()
		if i == 2 {
			old.Previous = &Summary{Stage: 3, Orders: [2]pvp.Order{{Skill: 1, Target: -10006}, s.Enemy}}
			retry := check()
			if retry.Previous.Orders[0].Target != -10034 || retry.View().Previous != nil || retry.View().Enemy != nil {
				t.Fatal("retry leaked answer or lost replacement target")
			}
			o = pvp.Order{Skill: 4, Target: 10006}
		}
		if err := old.Order(o); err != nil {
			t.Fatal(err)
		}
		v := check().View()
		if i == 2 {
			if v.Result.Orders[0].Target != 10034 || v.Result.Attacker != 1 || v.Previous.Attacker != 1 ||
				v.Previous.Orders[1] != *v.Enemy || v.Enemy.Skill != 4 || v.Previous.Tactic == nil {
				t.Fatal("upgraded retry mixed old and new scripts")
			}
			break
		}
		old.History = append(old.History, Summary{Stage: i + 1, Side: s.Side, Attacker: s.Attacker, Orders: old.Battle.Rounds[0].Orders})
	}
	old.History[0].Orders[0] = pvp.Order{Skill: 4, Target: 10001}
	if _, err := tab.Upgrade(old); err == nil {
		t.Fatal("invalid v1 answer upgraded")
	}
}
