package pvp

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
)

// Project only the fields a client receives, with no access to damage formulas.
func checkPlayback(t *testing.T, r *Rules, b *Battle, round Round) {
	t.Helper()
	state := Battle{Units: slices.Clone(round.Start)}
	end := 0
	extra := 0
	acted := map[int]bool{}
	for _, e := range round.Events {
		a, z := state.unit(e.Hero), state.unit(e.Target)
		if e.At != end || e.At >= e.End || e.Round != round.Round || len(e.Hits) == 0 ||
			a == nil || z == nil || a.HP <= 0 || z.HP <= 0 || side(e.Hero) == side(e.Target) || acted[e.Hero] {
			t.Fatalf("invalid attack in round %d: %+v", round.Round, e)
		}
		acted[e.Hero] = true
		avoid := e.Immune || e.Dodge
		if e.Immune && e.Dodge || avoid && (e.Block || e.Crit) {
			t.Fatalf("incompatible attack outcomes %+v", e)
		}
		if e.Kind == "ultimate" {
			extra += r.UltimateHoldMs
		}
		apply := func(u *Unit, meter *int, bonus int, triggered bool) {
			if meter == nil {
				if bonus != 0 || triggered {
					t.Fatalf("passive result without meter %+v", e)
				}
				return
			}
			p := u.Passive
			if p == nil || *meter < 0 || *meter >= r.SpiritMax {
				t.Fatal("unexpected meter")
			}
			s := r.spirit(b.Spirits[side(u.ID)])
			if s.Effect == p.Effect && bonus != s.Bonus || s.Effect != p.Effect && bonus != 0 {
				t.Fatalf("wrong spirit bonus %+v", e)
			}
			expected := u.Meter + p.Gain + bonus
			if (expected >= r.SpiritMax) != triggered || expected%r.SpiritMax != *meter {
				t.Fatalf("inconsistent meter %+v", e)
			}
			u.Meter = *meter
		}
		apply(z, e.TargetMeter, e.TargetBonus, avoid || e.Block)
		apply(a, e.HeroMeter, e.HeroBonus, e.Crit)
		if avoid && e.HeroMeter != nil {
			t.Fatal("defense did not prevent critical meter gain")
		}
		a.Rage = e.Rage
		last := e.At
		for _, h := range e.Hits {
			if avoid && (h.Damage != 0 || h.Absorbed != 0 || h.Rage != z.Rage) {
				t.Fatalf("avoided hit changed target: %+v", h)
			}
			if h.At < last || h.At >= e.End || h.Target != z.ID || h.Kind != e.Kind || z.HP <= 0 ||
				h.HP != z.HP-h.Damage || h.Damage < 0 || h.HP < 0 || h.Absorbed > z.Shield {
				t.Fatalf("invalid hit in round %d: %+v", round.Round, h)
			}
			z.HP, z.Rage, z.Shield = h.HP, h.Rage, z.Shield-h.Absorbed
			last = h.At
		}
		end = e.End
	}
	if end != round.DurationMs || end+extra != round.PlaybackMs {
		t.Fatal("timeline and playback duration diverged")
	}
	for i := range state.Units {
		state.Units[i].Shield = 0
	}
	if !slices.Equal(state.Units, b.Units) {
		t.Fatal("client-visible timeline does not recover the authoritative units")
	}
}

// Swap seats, reverse both roster orders, preserve grid placements and invert
// the priority coin. Every frame and final verdict should reflect the swap.
func TestMirroredTimelines(t *testing.T) {
	r := rules(t)
	rng := rand.New(rand.NewPCG(73, 25))
	roster := r.Public()["heroes"].([]rosterUnit)
	n, rounds, draws, limits := 256, 0, 0, 0
	var immunes, dodges, blocks, crits, both int
	for sample := 0; sample < n; sample++ {
		seed := [32]byte{31: byte(sample)}
		var teams, other [2]Formation
		for i := range teams {
			team := rng.Perm(len(roster))[:teamSize]
			for j, v := range team {
				team[j] = roster[v].ID
			}
			cells := rng.Perm(len(r.Numbers))[:teamSize]
			spirit := r.Spirits[rng.IntN(len(r.Spirits))].ID
			teams[i] = Formation{Team: team, Cells: cells, Spirit: spirit}
			inverted := Formation{Team: slices.Clone(team), Cells: slices.Clone(cells), Spirit: spirit}
			slices.Reverse(inverted.Team)
			slices.Reverse(inverted.Cells)
			other[1-i] = inverted
		}
		left, err := r.Start(teams, sample%2)
		if err != nil {
			t.Fatal(err)
		}
		right, err := r.Start(other, 1-left.Priority)
		if err != nil {
			t.Fatal(err)
		}
		for left.Reason == "pending" {
			rounds++
			var orders, opposite [2]Order
			for seat := range orders {
				legal := []Order{{}}
				for _, s := range left.Skills {
					for _, u := range left.Units {
						o := Order{s.ID, u.ID}
						if r.ValidOrder(&left, seat, o) {
							legal = append(legal, o)
						}
					}
				}
				o := legal[rng.IntN(len(legal))]
				orders[seat] = o
				opposite[1-seat] = Order{o.Skill, -o.Target}
			}
			a := playSeed(t, r, &left, seed, orders[0], orders[1])
			b := playSeed(t, r, &right, [32]byte{0: 255}, opposite[0], opposite[1])
			checkPlayback(t, r, &left, a)
			checkPlayback(t, r, &right, b)
			if left.Reason != right.Reason || left.Round != right.Round || left.Round > r.RoundLimit ||
				left.Priority == right.Priority || left.Mana != [2]int{right.Mana[1], right.Mana[0]} ||
				a.DurationMs != b.DurationMs || len(a.Events) != len(b.Events) {
				t.Fatalf("sample %d: asymmetric round %d", sample, a.Round)
			}
			for i, e := range a.Events {
				m := b.Events[i]
				if e.Immune {
					immunes++
				}
				if e.Dodge {
					dodges++
				}
				if e.Block {
					blocks++
				}
				if e.Crit {
					crits++
				}
				if e.Block && e.Crit {
					both++
				}
				if e.Hero != -m.Hero || e.Target != -m.Target || e.Kind != m.Kind || e.At != m.At || e.End != m.End ||
					e.Immune != m.Immune || e.Dodge != m.Dodge || e.Block != m.Block || e.Crit != m.Crit ||
					!reflect.DeepEqual(e.HeroMeter, m.HeroMeter) || !reflect.DeepEqual(e.TargetMeter, m.TargetMeter) ||
					e.HeroBonus != m.HeroBonus || e.TargetBonus != m.TargetBonus ||
					e.Guard != m.Guard || e.Rage != m.Rage || len(e.Hits) != len(m.Hits) {
					t.Fatalf("sample %d: asymmetric cast", sample)
				}
				for j, h := range e.Hits {
					h.Target = -h.Target
					if h != m.Hits[j] {
						t.Fatalf("sample %d: asymmetric hit", sample)
					}
				}
			}
		}
		if left.Reason == "limit" {
			limits++
		}
		expected := -1
		if left.Winner < 0 {
			draws++
		} else {
			expected = 1 - left.Winner
		}
		if right.Winner != expected {
			t.Fatalf("sample %d: asymmetric settlement", sample)
		}
	}
	if min(immunes, dodges, blocks, crits, both) == 0 {
		t.Fatal("expected all outcomes including simultaneous block and crit")
	}
	t.Logf("among original-side runs: immune %d, dodge %d, block %d, crit %d, both %d", immunes, dodges, blocks, crits, both)
	t.Logf("%d seat-swapped pairs, %d paired rounds, %.2f rounds per match, %d draws, %d at limit", n, rounds, float64(rounds)/float64(n), draws, limits)
}
