package pvp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Full matches show which boards actually flip. These deliberately adverse
// inputs catch accidental spillover into otherwise playable situations.
func TestBalanceStoryBoundaries(t *testing.T) {
	r, _ := labOpening(t)
	raw, err := os.ReadFile(filepath.Join(os.Getenv("MEDIUM_DIR"), "tbreaction.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []Reaction
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		t.Run(row.Key, func(t *testing.T) {
			r.Auto = &AutoStory{Reaction: row}
			b, err := r.StartStory(row.Stage-1, r.Default)
			if err != nil {
				t.Fatal(err)
			}
			b.Round, b.Rounds = 2, []Round{{Round: 1}}
			s := r.storyTurn(row.Stage-1, &b)
			u, v, l := &b.Units[0], &b.Units[1], s.lord
			l.Rage, u.Rage = 0, 0
			hit := Attack{At: 5, Hero: u.ID, Target: l.ID, Kind: "ultimate", Hits: []Hit{{Damage: 10}, {Damage: 1}}}
			b.Rounds[0].Events = []Attack{hit}
			switch row.Key {
			case "wrath":
				u.Cell = (l.Cell + width) % (width * width)
				s.autoAfter(hit, nil) // different lane
				u.Cell = l.Cell
				s.autoAfter(hit, []Attack{hit}) // paid this round
			case "spring":
				s.open() // already cast an ultimate
			case "swallow":
				u.Rage, l.Rage = b.RageMax, b.RageMax
				s.open() // no headroom, no rage stolen
				l.Rage, b.Round = 0, row.Period+1
				s.open()
				if u.Rage != b.RageMax {
					t.Fatal("rage stolen outside window")
				}
			case "repeat":
				b.Rounds[0].Events[0].Hits = []Hit{{Absorbed: 12}}
				s.autoAfter(hit, nil) // prior was fully shielded
			case "eclipse":
				b.Round = row.Period
				u.Cell = 0
				if s.damage(u, l, true) != 100 {
					t.Fatal("eclipse on side lane")
				}
				u.Cell = (row.Lane - 1) * width
				if s.damage(u, l, false) != 100 {
					t.Fatal("eclipse on normal")
				}
			case "drought":
				if r.autoNormal(u, row.Period-1) != r.RageAttack || r.autoNormal(l, row.Period) != r.RageAttack {
					t.Fatal("drought outside window or on beast")
				}
			case "insight", "chime":
				// Single multi-hit ultimate, splash contacts are not new casts.
				for i := 1; i < teamSize; i++ {
					other := hit
					other.Target = b.Units[teamSize+i].ID
					b.Rounds[0].Events = append(b.Rounds[0].Events, other)
				}
				if row.Key == "insight" {
					// A second hero strikes the splash victim once as primary.
					other := hit
					other.Hero, other.At, other.Target = v.ID, 20, b.Units[teamSize+1].ID
					b.Rounds[0].Events = append(b.Rounds[0].Events, other)
				}
				s.open()
			case "muster":
				s.autoAfter(hit, []Attack{hit}) // second ultimate
				l.HP = 0
				s.autoAfter(hit, nil) // lord fell to first ultimate
			case "summons":
				if target, guarded := r.target(&b, l, &plan{}, &s); !guarded || target.ID == u.ID {
					t.Fatal("summons bypassed interception")
				}
				u.HP = 0
				if s.prefer(v) != v {
					t.Fatal("targeted fallen actor")
				}
			default:
				t.Fatal("unverified reaction", row.Key)
			}
			if len(r.Auto.Events) != 0 {
				t.Fatal("triggered outside window", r.Auto.Events)
			}
		})
	}
}
