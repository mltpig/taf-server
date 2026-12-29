package pvp

import (
	"slices"
	"strings"
	"testing"
)

// Compare the trigger with its counter on the same board. In particular,
// test a fully absorbed hit independently from a hit that reaches HP.
func TestStoryExpansionMechanics(t *testing.T) {
	r := rules(t)
	for id := legacyStoryCount; id < storyCount; id++ {
		t.Run(storyStages[id].Beasts[0].Name, func(t *testing.T) {
			b, err := r.StartStory(id, r.Default)
			if err != nil {
				t.Fatal(err)
			}
			s := r.storyTurn(id, &b)
			l, a, z := s.lord, &b.Units[0], &b.Units[1]
			x, y := &b.Units[teamSize+1], &b.Units[teamSize+2]
			b.Round = 2
			b.Rounds = []Round{{Round: 1}}
			last := &b.Rounds[0]
			hits := []Hit{{Absorbed: 50}, {Damage: 25}, {Damage: 25}}
			want := func(got, expected int) {
				t.Helper()
				if got != expected {
					t.Fatalf("%s: got %d, want %d", s.Mechanic, got, expected)
				}
			}
			switch s.Key {
			case "coil":
				last.Events = []Attack{{Hero: l.ID, Target: a.ID, Hits: hits}}
				want(s.prefer(z).ID, a.ID)
				want(s.damage(l, a, false), 100+s.Pct)
				last.Events[0].Hits = hits[:1]
				want(s.prefer(z).ID, z.ID)
				want(s.damage(l, a, false), 100)
			case "tether":
				for i, cell := range []int{4, 0, 2, 6, 8} {
					b.Units[i].Cell = cell
				}
				want(s.damage(a, l, true), 100)
				z.Cell, b.Units[2].Cell = 1, 5
				want(s.damage(a, l, true), 100-s.Pct)
				z.HP = 0
				want(s.damage(a, l, true), 100)
			case "scorch":
				a.Cell, z.Cell = 4, 0
				a.Rage, z.Rage = 50, 50
				s.open()
				want(a.Rage, 50+s.Rage)
				want(z.Rage, 50-s.Rage)
			case "twins":
				a.Ranged, z.Ranged = false, true
				want(s.damage(a, l, false), 100)
				want(s.damage(z, l, true), 100-s.Pct)
				b.Round++
				want(s.damage(a, l, true), 100-s.Pct)
				want(s.damage(z, l, false), 100)
			case "virtues":
				want(l.Shield, s.Ward)
				want(s.damage(a, x, false), 100)
				y.HP = 0
				want(s.damage(a, x, false), 100+s.Pct)
				l.HP = 0
				want(s.damage(a, x, false), 100)
			case "muster":
				before := x.Rage
				s.reveal(Order{2, a.ID})
				want(x.Rage, before)
				s.reveal(Order{4, a.ID})
				want(x.Rage, before+s.Rage)
				l.HP = 0
				s.reveal(Order{4, a.ID})
				want(x.Rage, before+s.Rage)
			case "quills", "thunderclap":
				l.Rage, a.Rage, z.Rage = 0, 50, 50
				last.Events = []Attack{
					{Hero: a.ID, Target: l.ID, Kind: "normal", Hits: hits},
					{Hero: z.ID, Target: l.ID, Kind: "ultimate", Hits: hits},
					{Hero: b.Units[2].ID, Target: l.ID, Kind: "normal", Hits: hits[:1]},
				}
				before := b.Units[2].Rage
				s.open()
				if s.Key == "quills" {
					want(a.Rage, 50-s.Rage)
					want(z.Rage, 50)
					want(b.Units[2].Rage, before)
				} else {
					want(l.Rage, 2*s.Rage)
				}
			case "harvest":
				want(s.damage(x, a, true), 100+s.Pct)
				x.HP--
				want(s.damage(x, a, true), 100)
				l.HP = 0
				want(s.damage(y, z, false), 100)
			case "talon":
				z.Speed = 1
				want(s.prefer(a).ID, z.ID)
				want(s.damage(l, z, false), 100+s.Pct)
				z.Shield = 1
				want(s.damage(l, z, false), 100)
			case "flanks":
				want(s.damage(a, l, true), 100-s.Pct)
				for _, u := range s.living(1) {
					if u.Cell/width == 0 {
						u.HP = 0
					}
				}
				want(s.damage(a, l, true), 100+s.AltPct)
			case "ambush":
				want(s.damage(l, a, true), 100+s.Pct)
				a.HP--
				want(s.damage(l, a, true), 100)
				a.Speed = l.Speed - 1
				want(s.damage(a, l, false), 100+s.AltPct)
				a.Speed++
				want(s.damage(a, l, false), 100)
			case "siphon":
				a.Rage, z.Rage, l.Rage = 80, 79, b.RageMax-3
				s.open()
				want(a.Rage, 77)
				want(z.Rage, 79)
				want(l.Rage, b.RageMax)
				s.open()
				want(z.Rage, 79)
			case "streams":
				last.Events = []Attack{{Target: x.ID, Hits: hits}, {Target: x.ID, Hits: hits}, {Target: y.ID, Hits: hits[:1]}, {Target: l.ID, Hits: hits}}
				want(s.damage(l, a, true), 100-s.Pct)
				last.Events[2].Hits = hits
				want(s.damage(l, a, true), 100-2*s.Pct)
				if hint := r.StoryForecast(id, &b); !strings.Contains(hint, "2名") {
					t.Fatal(hint)
				}
			case "blight":
				last.Events = []Attack{{Target: a.ID, Kind: "normal", Hits: hits}, {Target: z.ID, Kind: "ultimate", Hits: hits}}
				want(s.damage(a, l, true), 100-s.Pct)
				want(s.damage(z, x, true), 100)
				last.Events[0].Hits = hits[:1]
				want(s.damage(a, l, false), 100)
			case "chime":
				last.Events = []Attack{{Hero: a.ID, Kind: "ultimate"}, {Hero: l.ID, Kind: "ultimate"}}
				s.open()
				want(b.Mana[0], r.StartMana)
				last.Events = append(last.Events, Attack{Hero: z.ID, Kind: "ultimate"})
				s.open()
				want(b.Mana[0], r.StartMana-s.Mana)
			case "highland":
				a.Cell, z.Cell = 0, 4
				a.Shield, z.Shield = 0, 0
				s.open()
				want(a.Shield, s.Ward)
				want(z.Shield, 0)
				want(s.damage(l, a, false), 100)
				want(s.damage(l, z, false), 100+s.Pct)
			case "summons":
				for _, skill := range []int{2, 4} {
					last.Orders[0] = Order{skill, a.ID}
					want(s.prefer(z).ID, a.ID)
				}
				a.HP = 0
				want(s.prefer(z).ID, z.ID)
				last.Orders[0] = Order{1, l.ID}
				want(s.prefer(z).ID, z.ID)
			case "dragons":
				if x.Name != "应龙" || y.Name != "烛龙" {
					t.Fatal("wrong companions")
				}
				want(s.damage(l, a, false), 100+s.Pct)
				x.HP = 0
				want(s.damage(l, a, false), 100)
				want(s.damage(a, l, true), 100-s.AltPct)
				y.HP = 0
				want(s.damage(a, l, true), 100)
			case "calamities":
				a.Cell, z.Cell, z.Rage = 2, 4, 80
				s.open()
				want(z.Rage, 80-s.Rage)
				b.Round++
				want(s.damage(l, a, false), 100)
				a.Cell = 0
				want(s.damage(l, a, false), 100+s.Pct)
				b.Round++
				before := x.Rage
				s.open()
				want(x.Rage, before+s.Rage)
				b.Round++
				want(s.damage(a, x, true), 100+s.AltPct)
				b.Round++
				a.Cell = 2
				want(s.damage(l, a, true), 100+s.Pct)
			default:
				t.Fatal("missing counterplay assertion", s.Key)
			}
		})
	}
}

// Use the production strike code. A knockout cuts only the suffix of the
// report. Earlier contact times must not stretch to fill the animation.
func TestStoryExpansionContacts(t *testing.T) {
	r := rules(t)
	for id := legacyStoryCount; id < storyCount; id++ {
		b, err := r.StartStory(id, r.Default)
		if err != nil {
			t.Fatal(err)
		}
		s := r.storyTurn(id, &b)
		row := s.Beasts[0]
		strike := func(hp int, defense string) Attack {
			t.Helper()
			board := b
			board.Units = slices.Clone(b.Units)
			turn := r.storyTurn(id, &board)
			turn.lord.Rage = r.RageMax
			target := &board.Units[0]
			target.HP, target.MaxHP, target.Shield = hp, hp+1, 0
			if defense != "" {
				target.Meter = r.SpiritMax - 1
				target.Passive = &Passive{Condition: "incomingUltimate", Effect: defense, Gain: 1}
			}
			fx := r.effects(&board, [32]byte{})
			fx.story, fx.encounter = &turn, turn.move
			return r.strike(turn.lord, target, 1, r.NormalMs, false, fx)
		}
		full := strike(4999, "")
		if full.Hero != -1-id || full.Kind != "ultimate" || len(full.Hits) != row.Beats || row.Beats < 2 {
			t.Fatal("wrong cast", id+1, full)
		}
		dodge, block := strike(4999, "dodge"), strike(4999, "block")
		if !dodge.Dodge || !block.Block || len(dodge.Hits) != row.Beats || len(block.Hits) != row.Beats {
			t.Fatal("wrong defense", id+1)
		}
		damage := 0
		for i, h := range full.Hits {
			at := full.At + r.UltimateHitMs + i*(r.UltimateMs-r.UltimateHitMs-r.RecoverMs)/(row.Beats-1)
			if h.At != at || h.FX != row.FX || h.Damage <= 0 || dodge.Hits[i].At != at || dodge.Hits[i].Damage != 0 ||
				block.Hits[i].At != at || block.Hits[i].Damage >= h.Damage {
				t.Fatalf("stage %d contact %d: %+v", id+1, i+1, h)
			}
			short := strike(damage+1, "")
			if len(short.Hits) != i+1 || short.Hits[i].HP != 0 || short.Hits[i].At != h.At || short.Hits[i].Damage != 1 {
				t.Fatalf("stage %d KO at %d: %+v", id+1, i+1, short)
			}
			damage += h.Damage
		}
	}
}
