package pvp

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

func labOpening(t *testing.T) (*Rules, *Battle) {
	t.Helper()
	base, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	r, err := MediumRules(base, os.Getenv("MEDIUM_DIR"))
	if err != nil {
		t.Fatal(err)
	}
	f := r.Default
	f.Team = slices.Clone(f.Team)
	f.Team[2] = r.Lab.Hero.ID
	b, err := r.Start([2]Formation{f, f}, 1)
	if err != nil {
		t.Fatal(err)
	}
	return r, &b
}
func TestMediumLabWindows(t *testing.T) {
	r, b := labOpening(t)
	id := r.Lab.Hero.ID
	c := r.Lab.Rule
	before := b.unit(id)
	before.Rage = r.RageMax
	// Both sides cross 100 on one cast. The current priority owns the first opening.
	b.Channel[0].Value, b.Channel[1].Value = 96, 96
	var frame ChannelFrame
	r.Lab.Observe = func(x ChannelFrame) { frame = x }
	log := Round{}
	r.channelCast(b, &log, before, b.unit(-10002), true, r.effects(b, [32]byte{}))
	if len(log.Events) != 5 || !slices.Equal(frame.Opened, []int{-id, id}) || frame.Grant != 0 || log.DurationMs != r.UltimateMs+2*c.OpenMs ||
		log.PlaybackMs != r.UltimateHoldMs || before.Rage != 0 || b.unit(10002).Shield != 0 {
		t.Fatal("double open", log, frame)
	}
	if len(r.openFields(b, &log)) > 0 {
		t.Fatal("reopened")
	}
	// Kill the owner after opening. Cap counts grants, even after consumption.
	before.HP = 0
	for _, ally := range []int{10001, 10010, 10007} {
		u := b.unit(ally)
		u.Rage = r.RageMax
		r.channelCast(b, &log, u, b.unit(-10002), false, r.effects(b, [32]byte{}))
		b.unit(10002).Shield = 0
	}
	if b.Channel[0].Granted != 320 || frame.Grant != 0 {
		t.Fatal("cap", frame)
	}
	b.next()
	r.beginChannelRound(b)
	if b.Channel[0].Granted != 0 || b.Channel[0].OpenRound != 1 {
		t.Fatal("reset", b.Channel)
	}
	b.unit(10002).HP = 0
	b.unit(10001).Rage = r.RageMax
	r.channelCast(b, &log, b.unit(10001), b.unit(-10010), false, r.effects(b, [32]byte{}))
	if frame.Grant != 0 {
		t.Fatal("transferred shield")
	}
}

func TestMediumLabLethalAndRestore(t *testing.T) {
	r, b := labOpening(t)
	id := r.Lab.Hero.ID
	// One hit kills the opposing caster before a full meter can be consumed.
	b.Channel[1].Value = 96
	target := b.unit(-id)
	target.HP = 1
	actor := b.unit(10010)
	actor.Rage = r.RageMax
	log := Round{}
	r.channelCast(b, &log, actor, target, true, r.effects(b, [32]byte{}))
	if len(log.Events[0].Hits) != 1 || target.HP != 0 || b.Channel[1].Value != 100 || b.Channel[1].OpenRound != 0 {
		t.Fatal("lethal", b.Channel)
	}
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	restored := new(Battle)
	if err := json.Unmarshal(raw, restored); err != nil {
		t.Fatal(err)
	}
	if restored.Channel != b.Channel {
		t.Fatal("checkpoint")
	}
	// Inject a revive and seal at a safe boundary. No revive skill is added.
	restored.unit(-id).HP = 1
	r.Lab.Sealed[1] = true
	if len(r.openFields(restored, &log)) != 0 {
		t.Fatal("sealed field")
	}
	r.Lab.Sealed[1] = false
	if !slices.Equal(r.openFields(restored, &log), []int{-id}) {
		t.Fatal("revive")
	}
	restored.unit(-id).HP = 0
	restored.unit(-id).HP = 1
	if len(r.openFields(restored, &log)) != 0 {
		t.Fatal("revive reopened")
	}
	// Wiping the last enemy suppresses insertion, even if a side just filled.
	for i := range b.Units {
		if b.Units[i].ID < 0 {
			b.Units[i].HP = 0
		}
	}
	b.Channel[0].Value = 100
	if len(r.openFields(b, &log)) != 0 {
		t.Fatal("post-terminal field")
	}
}

func TestMediumLabContribution(t *testing.T) {
	r, b := labOpening(t)
	id := r.Lab.Hero.ID
	actor := b.unit(id)
	actor.Rage = r.RageMax
	log := Round{}
	fx := r.effects(b, [32]byte{})
	calls := 0
	fx.encounter = func(a Attack, m Move) Move {
		calls++
		m.Followups = []Followup{{Kind: "jade", Beats: 2, Damage: 5}, {Kind: "combo", Beats: 2, Damage: 7}}
		m.Echo = &Followup{Kind: "jade", FX: "echo"}
		return m
	}
	target := b.unit(-10002)
	target.Shield = 9999
	r.channelCast(b, &log, actor, target, true, fx)
	if calls != 1 || len(log.Events) != 5 || len(log.Events[0].Hits) != 12 || b.Channel[0].Value != 8 || b.Channel[1].Value != 8 || target.Rage != 25 || target.HP != target.MaxHP {
		t.Fatal("one cast", b.Channel, log)
	}
	r.channelCast(b, &log, b.unit(10001), target, true, fx)
	if b.Channel[1].Value != 8 || b.Channel[0].Value != 16 {
		t.Fatal("guard paid twice")
	}
}
