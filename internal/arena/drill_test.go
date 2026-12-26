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
		len(v.Result.Hits) != 2 || v.Result.Orders != v.Battle.Rounds[0].Orders {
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
	if d.Next() != ErrPhase || d.Retry() != ErrPhase || d.Order(pvp.Order{Skill: 2, Target: 10010}) != ErrOrder ||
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
		v.Enemy != nil || v.Hint != nil || len(v.Battle.Rounds) != 0 || !slices.Equal(v.Allowed, []int{0, 1, 2, 3, 4}) {
		t.Fatal("unexpected blind projection")
	}
	// Changing the private ward after selection in a copy must have no
	// observable effect on the unsubmitted opening, including after reconnect.
	other := restore(t, d)
	sealed := d.current().Enemy
	swap := -10006
	if sealed.Target == swap {
		swap = -10010
	}
	other.Scripts[2].Enemy.Target = swap
	opening := encode(t, v)
	if !bytes.Equal(encode(t, other.View()), opening) {
		t.Fatal("sealed choice affected the client payload")
	}
	if d.Order(pvp.Order{Skill: 1, Target: sealed.Target}) != nil || d.Next() != ErrPhase {
		t.Fatal("third stage rejection or fourth stage created")
	}
	checkHits(t, d.View(), -10002, true, true)
	if d.Retry() != nil {
		t.Fatal("retry unavailable")
	}
	d = restore(t, d)
	if !bytes.Equal(opening, encode(t, d.View())) {
		t.Fatal("previous result leaked on retry")
	}
	if d.Order(pvp.Order{Skill: 1, Target: swap}) != nil {
		t.Fatal("alternative target rejected")
	}
	d = restore(t, d)
	checkHits(t, d.View(), swap, false, false)
	if d.View().Previous == nil || !d.View().Previous.Blocked || *d.View().Enemy != sealed ||
		d.View().Previous.Orders[1] != sealed || d.View().Result.Orders[1] != sealed {
		t.Fatal("retry redrew the ward or comparison lost")
	}
	if d.Retry() != nil || d.Order(pvp.Order{}) != nil || d.View().Battle.Mana[0] <= d.View().Battle.Mana[1] {
		t.Fatal("pass failed to conserve mana")
	}
	checkHits(t, d.View(), -10002, true, false)
}

func TestDrillTablesAndSnapshot(t *testing.T) {
	for i, damage := range []func(*Tables){
		func(x *Tables) { x.Match.ExpandSeconds = 0 },
		func(x *Tables) { x.Match.SuggestSeconds = x.Match.TimeoutSeconds },
		func(x *Tables) { x.mirror.Team[0] = x.mirror.Team[1] },
		func(x *Tables) { x.rows[2].Weights[0] = 0 },
		func(x *Tables) { x.rows[2].Targets[0] = 10010 },
		func(x *Tables) { x.rows[2].Targets = x.rows[2].Targets[0:1] },
		func(x *Tables) { x.rows[2].Visible = true },
		func(x *Tables) { x.rows[2].EnemySkill = 4 },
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
