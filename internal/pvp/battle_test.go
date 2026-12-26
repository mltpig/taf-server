package pvp

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

func rules(t *testing.T) *Rules {
	t.Helper()
	r, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func mirror(t *testing.T, r *Rules, priority int) Battle {
	t.Helper()
	b, err := r.Start([2]Formation{r.Default, r.Default}, priority)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func play(t *testing.T, r *Rules, b *Battle, left, right Order) Round {
	t.Helper()
	return playSeed(t, r, b, [32]byte{}, left, right)
}

func playSeed(t *testing.T, r *Rules, b *Battle, seed [32]byte, left, right Order) Round {
	t.Helper()
	if err := r.Resolve(b, [2]Order{left, right}, [2]bool{}, seed); err != nil {
		t.Fatal(err)
	}
	return b.Rounds[len(b.Rounds)-1]
}

func encode(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestConfigAndFormation(t *testing.T) {
	r := rules(t)
	if len(r.Public()["heroes"].([]rosterUnit)) != 19 || !r.ValidFormation(r.Default) {
		t.Fatal("published roster or default missing")
	}
	if !r.Heroes[10002].Guard || !r.Heroes[10019].Guard || !r.Heroes[10023].Guard || r.Heroes[10001].Guard {
		t.Fatal("unexpected guard qualifications")
	}
	for _, f := range []Formation{
		{}, {Team: r.Default.Team[:4], Cells: r.Default.Cells[:4]},
		{Team: r.Default.Team},
		{Team: []int{10001, 10002, 10003, 10004, 10001}, Cells: r.Default.Cells},
		{Team: []int{10001, 10002, 10003, 10004, -10006}, Cells: r.Default.Cells},
		{Team: []int{10001, 10002, 10003, 10004, 10005}, Cells: r.Default.Cells},
		{Team: r.Default.Team, Cells: []int{1, 2, 3, 4, 4}},
		{Team: r.Default.Team, Cells: []int{-1, 0, 1, 2, 3}},
		{Team: r.Default.Team, Cells: []int{9, 0, 1, 2, 3}},
		{Team: r.Default.Team, Cells: r.Default.Cells, Spirit: -1},
		{Team: r.Default.Team, Cells: r.Default.Cells, Spirit: 42},
	} {
		if _, err := r.Start([2]Formation{r.Default, f}, 0); err == nil {
			t.Fatalf("accepted %+v", f)
		}
	}
	for _, change := range []func(*Rules){
		func(r *Rules) { r.RoundLimit = 21 },
		func(r *Rules) { r.Skills[0].Aim = "ally" },
		func(r *Rules) { r.Skills[0].ID = r.Skills[1].ID },
		func(r *Rules) { r.Skills[0].Cost = r.ManaMax + 1 },
		func(r *Rules) { r.NormalMs = r.NormalHitMs },
		func(r *Rules) { r.Numbers[1] = r.Numbers[0] },
		func(r *Rules) { r.CritDamagePct = 100 },
		func(r *Rules) { r.BlockReductionPct = 100 },
		func(r *Rules) { r.UltimateHoldMs = -1 },
		func(r *Rules) { r.SpiritMax = 0 },
		func(r *Rules) { r.Default.Spirit = 0 },
		func(r *Rules) { r.Spirits[0].Bonus = 0 },
		func(r *Rules) { r.Spirits[0].ID = r.Spirits[1].ID },
		func(r *Rules) { r.Spirits[0].Effect = r.Spirits[1].Effect },
		func(r *Rules) { r.Spirits = r.Spirits[:3] },
		func(r *Rules) { r.Heroes[10001].Passive.Condition = "incomingUltimate" },
		func(r *Rules) { r.Heroes[10001].Passive.Effect = "random" },
		func(r *Rules) { r.Heroes[10001].Passive.Gain = 81 },
		func(r *Rules) { r.Heroes[10001].Passive.Initial = -1 },
		func(r *Rules) { r.Heroes[10006].Passive.Threshold = 101 },
		func(r *Rules) { r.Heroes[10030].Passive.Threshold = 101 },
	} {
		bad := rules(t)
		change(bad)
		if bad.validate() == nil {
			t.Fatal("malformed config accepted")
		}
	}
}

func TestAtomicOrders(t *testing.T) {
	r := rules(t)
	b := mirror(t, r, 0)
	b.unit(10002).HP = 0
	b.Mana[1] = 0
	for _, o := range []Order{{1, 10001}, {2, -10001}, {0, -10001}, {4, 0}, {-1, 10001}, {5, 10001}, {2, 10002}, {1, -10003}} {
		if r.ValidOrder(&b, 0, o) {
			t.Fatalf("accepted %+v", o)
		}
	}
	if r.ValidOrder(&b, 1, Order{1, 10001}) || r.ValidOrder(&b, -1, Order{}) || r.ValidOrder(&b, 2, Order{}) {
		t.Fatalf("missing mana or invalid seat accepted")
	}
	before := encode(t, b)
	if r.Resolve(&b, [2]Order{{4, 10001}, {3, 10001}}, [2]bool{}, [32]byte{}) == nil ||
		r.Resolve(&b, [2]Order{{4, 10001}, {}}, [2]bool{true, false}, [32]byte{}) == nil ||
		!bytes.Equal(before, encode(t, b)) {
		t.Fatal("partial order commit")
	}
	if r.Resolve(&b, [2]Order{}, [2]bool{true, false}, [32]byte{}) != nil || b.Rounds[0].Auto != [2]bool{true, false} {
		t.Fatal("timeout pass missing")
	}
}

func TestRevealAndCounter(t *testing.T) {
	r := rules(t)
	b := mirror(t, r, 0)
	if len(b.Units) != 10 || !b.unit(10002).Guard || !b.unit(-10002).Guard || b.unit(10002) == b.unit(-10002) {
		t.Fatal("mirrored formation not independent")
	}
	first := play(t, r, &b, Order{1, -10010}, Order{})
	if b.Mana != [2]int{2, 4} || b.Priority != 1 || b.Round != 2 {
		t.Fatalf("next state %v", b)
	}
	for _, i := range []int{0, 2} {
		if first.Events[i].Target != -10010 || first.Events[i].Guard || !first.Events[i+1].Guard || first.Events[i+1].Target != 10002 {
			t.Fatalf("focus or guard %v", first.Events)
		}
	}
	if !first.Events[4].Guard || first.Events[5].Guard {
		t.Fatal("guard budget was consumed by focus or did not expire")
	}
	second := play(t, r, &b, Order{1, -10010}, Order{2, -10010})
	if second.Events[0].Hero != -first.Events[0].Hero || !second.Events[1].Guard || second.Events[1].Target != -10002 {
		t.Fatal("ward did not cancel focus or priority failed to rotate")
	}
	if b.Mana != [2]int{1, 3} {
		t.Fatal("both countered spells must spend mana")
	}
	b = mirror(t, r, 0)
	b.unit(-10007).Rage = 90
	start := play(t, r, &b, Order{3, -10007}, Order{4, -10007}).Start
	if start[teamSize+3].Rage != 75 {
		t.Fatal("opposing rage changes must sum before saturation")
	}
	b = mirror(t, r, 1)
	b.unit(10002).Rage = 100
	log := play(t, r, &b, Order{2, 10002}, Order{3, 10002})
	if log.Start[4].Rage != 100 || log.Start[4].Shield != 500 || log.Events[0].Hits[0].Absorbed == 0 ||
		log.Events[0].Hits[0].Damage != 0 || b.unit(10002).Shield != 0 {
		t.Fatal("ward must block drain, absorb hits and expire")
	}
}

func TestUltimateDamageAndTruncation(t *testing.T) {
	r := rules(t)
	actor, target := r.Heroes[10019].Unit, r.Heroes[10007].Unit
	actor.Rage = r.RageMax
	target.ID = -target.ID
	target.Shield = 100
	a := r.strike(&actor, &target, 1, 0, false, roundEffects{})
	if a.Kind != "ultimate" || len(a.Hits) != 15 || a.Rage != 0 || target.Rage != 25 ||
		target.MaxHP-target.HP+100 != r.Heroes[10019].UltimateDamage {
		t.Fatalf("unexpected 15-beat ultimate %+v", a)
	}
	actor.Rage = r.RageMax
	target.HP = 1
	a = r.strike(&actor, &target, 1, 0, false, roundEffects{})
	if len(a.Hits) != 1 || a.Hits[0].Damage != 1 || target.HP != 0 {
		t.Fatalf("overkill: %+v", a)
	}
}

func TestSnapshotRecovery(t *testing.T) {
	r := rules(t)
	b := mirror(t, r, 1)
	play(t, r, &b, Order{4, 10010}, Order{3, 10010})
	prefix := encode(t, b.Rounds)
	var frozen Rules
	var replay Battle
	if err := json.Unmarshal(encode(t, r), &frozen); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encode(t, b), &replay); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(*r, frozen) || !reflect.DeepEqual(b, replay) {
		t.Fatal("snapshot lost rules or public state")
	}
	for b.Reason == "pending" {
		play(t, r, &b, Order{}, Order{})
		play(t, &frozen, &replay, Order{}, Order{})
		if !reflect.DeepEqual(b, replay) || !bytes.Equal(prefix, encode(t, b.Rounds[:1])) {
			t.Fatal("divergent timeline after resume")
		}
	}
	if b.Reason != "wipe" || r.Resolve(&b, [2]Order{}, [2]bool{}, [32]byte{}) == nil {
		t.Fatal("unexpected result or accepted post-game action")
	}
	t.Logf("default mirrored pass: %d rounds, winner %d", b.Round, b.Winner)
}

func TestRoundLimitAndFairJudgement(t *testing.T) {
	r := rules(t)
	// Keep the mirrored HP ratio exact despite different ultimate timing.
	r.RageHit = 0
	b := mirror(t, r, 1)
	for i := range b.Units {
		b.Units[i].Passive, b.Units[i].Meter = nil, 0
		b.Units[i].MaxHP = 100000
		b.Units[i].HP = 100000
	}
	for i := 1; i <= 20; i++ {
		if b.Round != i || b.Reason != "pending" {
			t.Fatalf("round %d ended prematurely", i)
		}
		play(t, r, &b, Order{}, Order{})
	}
	if b.Reason != "limit" || b.Winner != -1 || len(b.Rounds) != 20 || b.Round != 20 {
		t.Fatalf("expected draw at limit, got %s winner %d", b.Reason, b.Winner)
	}
	b.Units = []Unit{{ID: 1, HP: 80, MaxHP: 100}, {ID: -1, HP: 100, MaxHP: 200}}
	if !b.decide() || b.Winner != 0 {
		t.Fatal("80% must beat 50%")
	}
	b.Units[1].HP = 160
	if !b.decide() || b.Winner != -1 {
		t.Fatal("equal ratio must draw")
	}
	b.Units = append(b.Units, Unit{ID: -2, HP: 1, MaxHP: 1000})
	if !b.decide() || b.Winner != 1 {
		t.Fatal("more survivors must beat higher HP ratio")
	}
}

// With formations, spirits and priority fixed, only the first order changes.
func TestOpeningCanSwingTheDuel(t *testing.T) {
	r := rules(t)
	const target = -10010
	for _, tc := range []struct {
		left, right Order
		winner      int
	}{
		{Order{}, Order{}, 1},
		{Order{1, target}, Order{}, 0},
		{Order{1, target}, Order{2, target}, 1},
	} {
		b := mirror(t, r, 1)
		play(t, r, &b, tc.left, tc.right)
		for b.Reason == "pending" {
			play(t, r, &b, Order{}, Order{})
		}
		if b.Winner != tc.winner {
			t.Fatalf("opening %+v vs %+v gave winner %d", tc.left, tc.right, b.Winner)
		}
		t.Logf("%+v vs %+v: winner %d in round %d", tc.left, tc.right, b.Winner, b.Round)
	}
}
