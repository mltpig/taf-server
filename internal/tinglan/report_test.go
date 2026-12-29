package tinglan

import (
	"slices"
	"testing"

	"taf-server/internal/pvp"
)

func TestTrialReports(t *testing.T) {
	report, err := Preview()
	if err != nil {
		t.Fatal(err)
	}
	h := report.Hero
	rules, err := pvp.Load()
	if err != nil {
		t.Fatal(err)
	}
	live, err := rules.WithMediums()
	if err != nil {
		t.Fatal(err)
	}
	if _, base := rules.Heroes[h.ID]; base || h.ID != 10034 || len(report.Battles) != 2 || live.Heroes[h.ID].Name != h.Name {
		t.Fatal("archived trial must use its own stats and share the current hero ID")
	}
	for _, b := range report.Battles {
		t.Run(b.Route, func(t *testing.T) {
			if len(b.Units) != 10 || b.Reason != "wipe" || b.Events[len(b.Events)-1].Round > report.RoundLimit {
				t.Fatal("expected a completed five-on-five battle")
			}
			state := map[int]State{}
			for _, u := range b.Units {
				state[u.ID] = State{ID: u.ID, HP: u.HP, Rage: u.Rage}
			}
			round, at, opened := 0, 0, false
			for _, e := range b.Events {
				if e.Round != round {
					for id, s := range state {
						s.Shield = 0
						state[id] = s
					}
					round = e.Round
				}
				actor := state[e.Hero]
				if e.At != at || e.End <= at || actor.HP <= 0 || len(e.After) != len(state) {
					t.Fatalf("invalid timeline at %d, actor %d", at, e.Hero)
				}
				if e.Kind == "awaken" {
					if opened || e.Hero != h.ID || actor.Rage != e.Rage || len(e.Hits) != 0 || e.End-e.At != h.AwakenMs {
						t.Fatal("awakening must be a single independent event")
					}
					opened = true
				}
				if e.Open != [2]bool{opened, false} {
					t.Fatalf("unexpected field state %v", e.Open)
				}
				if e.Kind == "ultimate" && (actor.Rage < report.RageMax || e.Rage != actor.Rage-report.RageMax) {
					t.Fatal("ultimate must consume one cast of personal rage")
				}
				actor.Rage = e.Rage
				state[e.Hero] = actor
				last := e.At
				for _, hit := range e.Hits {
					s := state[hit.Target]
					if hit.At < last || hit.At >= e.End || s.HP <= 0 || hit.Damage != s.HP-hit.HP || hit.Absorbed > s.Shield {
						t.Fatalf("unreplayable hit on %d at %d", hit.Target, hit.At)
					}
					s.HP, s.Rage, s.Shield = hit.HP, hit.Rage, s.Shield-hit.Absorbed
					state[hit.Target] = s
					last = hit.At
				}
				if opened && e.Kind == "ultimate" && e.Hero > 0 && state[10002].HP > 0 {
					if e.Beneficiary != 10002 || e.Bonus != 160 {
						t.Fatalf("missing shield for the living guard at %d", at)
					}
					s := state[e.Beneficiary]
					s.Shield += e.Bonus
					state[e.Beneficiary] = s
				} else if e.Bonus != 0 || e.Beneficiary != 0 {
					t.Fatalf("unexpected shield for %d at %d", e.Beneficiary, at)
				}
				for _, s := range e.After {
					if s != state[s.ID] {
						t.Fatalf("snapshot for %d at %d differs from hits", s.ID, at)
					}
				}
				at = e.End
			}
			if !opened {
				t.Fatal("field never opened")
			}
			checkThirdRound(t, h, b)
		})
	}
}

func checkThirdRound(t *testing.T, h Hero, b Battle) {
	t.Helper()
	i := slices.IndexFunc(b.Events, func(e Event) bool { return e.Round == 3 })
	if i < 1 || b.Events[i-1].Charge != [2]int{96, 96} || b.Events[i].Bonus != 0 ||
		b.Events[i].Open[0] || b.Events[i].Charge[0] != h.Threshold || b.Events[i+1].Kind != "awaken" {
		t.Fatal("the action from 96 to full must resolve before awakening")
	}
	first, absorbed, stacked := 10007, 160, 320
	if b.Route == "slow" {
		first, absorbed, stacked = 10001, 0, 480
	}
	if b.Events[i].Hero != first {
		t.Fatalf("wrong opening actor %d", b.Events[i].Hero)
	}
	found, checked := false, false
	for _, e := range b.Events[i:] {
		if e.Round != 3 {
			break
		}
		if e.Hero == -10017 {
			damage, shield := 0, 0
			for _, hit := range e.Hits {
				damage += hit.Damage
				shield += hit.Absorbed
			}
			checked = e.Target == 10002 && shield == absorbed && damage == 589-absorbed
		}
		if e.Hero == h.ID && e.Kind == "ultimate" {
			targets := map[int]int{}
			for _, hit := range e.Hits {
				if hit.Target >= 0 || hit.Damage <= 0 {
					t.Fatal("group attack failed to damage a living opponent")
				}
				targets[hit.Target]++
			}
			if len(targets) != 5 || e.Guard || e.After[0].Shield != stacked {
				t.Fatalf("expected five targets and %d stacked shield", stacked)
			}
			for _, count := range targets {
				if count != h.Beats {
					t.Fatal("expected full sequence on every opponent")
				}
			}
			found = true
		}
	}
	if !found || !checked {
		t.Fatal("missing area attack or unexpected shield absorption")
	}
}

func TestGroupKnockout(t *testing.T) {
	report, err := Preview()
	if err != nil {
		t.Fatal(err)
	}
	r, err := pvp.Load()
	if err != nil {
		t.Fatal(err)
	}
	h := report.Hero
	h.Threshold = h.Act
	if err := h.install(r); err != nil {
		t.Fatal(err)
	}
	if err := h.install(r); err == nil {
		t.Fatal("duplicate ID not rejected")
	}
	b := pvp.Battle{Units: report.Battles[0].Units, Round: 1, RoundLimit: r.RoundLimit}
	for i := range b.Units {
		u := &b.Units[i]
		if u.ID < 0 {
			u.HP = 1
		}
		if u.ID == h.ID {
			u.Speed, u.Rage = 1000, r.RageMax
		}
	}
	out := h.play(r, &b, "lethal")
	if out.Winner != 0 || len(out.Events) != 1 || len(out.Events[0].Hits) != 5 || out.Events[0].Open[0] {
		t.Fatal("early knockout must stop remaining hits and prevent awakening after victory")
	}
}

func TestMirrorAndShieldExpiry(t *testing.T) {
	report, err := Preview()
	if err != nil {
		t.Fatal(err)
	}
	r, err := pvp.Load()
	if err != nil {
		t.Fatal(err)
	}
	h := report.Hero
	h.Threshold = h.Act
	if err := h.install(r); err != nil {
		t.Fatal(err)
	}
	m, f := report.Battles[0].Units[3], report.Battles[0].Units[0]
	m.Speed, m.Rage, f.Rage = f.Speed+1, r.RageMax, r.RageMax
	other, guard := m, f
	other.ID, guard.ID = -m.ID, -f.ID
	b := pvp.Battle{Units: []pvp.Unit{m, f, other, guard}, Round: 1, RoundLimit: 2}
	events := h.play(r, &b, "mirror").Events
	if len(events) < 7 || events[1].Hero != m.ID || events[1].Open != [2]bool{true, false} ||
		events[3].Hero != other.ID || events[3].Open != [2]bool{true, true} {
		t.Fatal("each side must open independently, once after its own cast")
	}
	last := events[5]
	if last.Round != 1 || last.Beneficiary != guard.ID || last.After[3].Shield == 0 {
		t.Fatal("missing shield for opposing guard at end of first round")
	}
	if events[6].Round != 2 || events[6].After[3].Shield != 0 {
		t.Fatal("a round shield carried into round two")
	}
	for _, e := range events[6:] {
		for _, hit := range e.Hits {
			if hit.Absorbed != 0 {
				t.Fatal("expired shield mitigated a hit")
			}
		}
	}
}
