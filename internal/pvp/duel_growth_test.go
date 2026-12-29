package pvp

import (
	"bytes"
	"testing"
)

func TestDuelGrowthBeforeGear(t *testing.T) {
	r := rules(t)
	original := encode(t, r)
	for _, priority := range []int{0, 1} {
		for _, ultimate := range []bool{false, true} {
			b := mirror(t, r, priority)
			g := DuelGrowth{}
			for _, u := range b.Units {
				g[u.ID] = 40
				if u.ID < 0 {
					g[u.ID] = 1000
				}
			}
			if err := r.ApplyOpening(&b, g); err != nil {
				t.Fatal(err)
			}
			for i, u := range b.Units {
				h := r.Heroes[abs(u.ID)]
				if want := (h.MaxHP*(10000+g[u.ID]) + 5000) / 10000; u.MaxHP != want || u.HP != want {
					t.Fatalf("id %d HP = %d/%d expected %d", u.ID, u.HP, u.MaxHP, want)
				}
				// Guarantee the entire cast sequence for both copies.
				b.Units[i].HP, b.Units[i].MaxHP = 100000, 100000
				if ultimate {
					b.Units[i].Rage = r.RageMax
				}
			}
			count := 0
			check := func(sideUnits []Unit, a Attack, m Move) Move {
				if len(sideUnits) != teamSize || side(sideUnits[0].ID) != side(a.Hero) {
					t.Fatal("cross-side equipment")
				}
				h := r.Heroes[abs(a.Hero)]
				base := h.NormalDamage
				if ultimate {
					base = h.UltimateDamage
				}
				want := (base*(10000+g[a.Hero]) + 5000) / 10000
				if m.Power != want || (a.Kind == "ultimate") != ultimate {
					t.Fatalf("wrong pre-gear power id=%d %s got %d want %d", a.Hero, a.Kind, m.Power, want)
				}
				count++
				m.Followups = []Followup{{Kind: "jade", FX: "cross", Damage: 37, Beats: 1, Pieces: 4}}
				return m
			}
			if err := r.ResolveDuel(&b, [2]Order{}, [2]bool{}, [32]byte{}, g, check); err != nil {
				t.Fatal(err)
			}
			if count != len(b.Units) {
				t.Fatal("missed casts")
			}
			extra := 0
			for _, e := range b.Rounds[0].Events {
				for _, h := range e.Hits {
					if h.Kind == "jade" {
						extra++
						if h.Damage != 37 || h.Pieces != 4 {
							t.Fatal("applied growth to a follow-up")
						}
					}
				}
			}
			if extra == 0 {
				t.Fatal("no follow-ups")
			}
			if err := r.ApplyOpening(&b, g); err == nil {
				t.Fatal("resumed battle accepted second growth application")
			}
			delete(g, b.Units[0].ID)
			if err := r.ResolveDuel(&b, [2]Order{}, [2]bool{}, [32]byte{}, g, check); err == nil {
				t.Fatal("incomplete side snapshot accepted")
			}
		}
	}
	if !bytes.Equal(original, encode(t, r)) {
		t.Fatal("growth mutated shared rules")
	}
}
