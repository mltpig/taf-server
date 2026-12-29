package pvp

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestOneOrderProjection(t *testing.T) {
	total, hold := 0, 0
	for i := range StoryStages() {
		r, p, b := practiceFixture(t, i)
		a, _ := json.Marshal(b)
		h, _ := p.Summarize(r, i, b)
		if b.Winner == 0 {
			hold++
		}
		if h.RescueRound > 0 {
			total++
		}
		if i == 49 {
			if h.RescueRound != 4 {
				t.Fatal("fifth district wrong turning point", h)
			}
			for _, c := range []struct {
				order              Order
				winner, rounds, hp int
			}{{Order{2, 10001}, 0, 10, 1876}, {Order{2, 10002}, 1, 8, 3512}} {
				v, err := p.Compare(r, i, b, 4, &c.order)
				if err != nil || v.Result.HP[1] != 3382 || v.Projection.Winner != c.winner || v.Projection.Rounds != c.rounds || v.Projection.HP[c.winner] != c.hp {
					t.Fatal(c, err, v)
				}
			}
			live := *b
			live.Reason = "pending"
			live.Rounds = live.Rounds[:4]
			v, err := p.Compare(r, i, &live, 4, &Order{2, 10001})
			if err != nil || v.Projection != nil || v.Result != nil {
				t.Fatal("unrevealed future")
			}
		}
		after, _ := json.Marshal(b)
		if !bytes.Equal(a, after) {
			t.Fatal("official report mutated")
		}
	}
	if total != 27 || hold != 14 {
		t.Fatalf("hold=%d reversible=%d", hold, total)
	}
}
