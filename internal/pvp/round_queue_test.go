package pvp

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
)

func TestLiveRoundQueue(t *testing.T) {
	base, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	live, err := base.WithMediums()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []*Rules{base, live} {
		b, err := r.Start([2]Formation{r.Default, r.Default}, 0)
		if err != nil {
			t.Fatal(err)
		}
		// Four mirrored speed ties. The last enemy starts dead, and
		// fragile opponents can fall before getting their scheduled turns.
		var want []int
		for i := range teamSize {
			a, c := &b.Units[i], &b.Units[teamSize+i]
			a.Speed, c.Speed = 100-i, 100-i
			c.HP = 1
			switch {
			case i == teamSize-1:
				c.HP = 0
				want = append(want, a.ID)
			case i%2 == 0:
				want = append(want, a.ID, c.ID)
			default:
				want = append(want, c.ID, a.ID)
			}
		}
		if err = r.Resolve(&b, [2]Order{}, [2]bool{}, [32]byte{}); err != nil {
			t.Fatal(err)
		}
		log := b.Rounds[0]
		raw, err := json.Marshal(log)
		if err != nil {
			t.Fatal(err)
		}
		if r == base {
			if bytes.Contains(raw, []byte(`"queue"`)) {
				t.Fatal("manual round unexpectedly exports a queue")
			}
			continue
		}
		if !slices.Equal(log.Queue, want) || !bytes.Contains(raw, []byte(`"queue":`)) {
			t.Fatalf("got queue %v, want %v", log.Queue, want)
		}
		if len(log.Actions) >= len(want) {
			t.Fatal("fixture needs a casualty before its turn")
		}
		left := log.Queue
		for _, action := range log.Actions {
			i := slices.Index(left, action.Actor)
			if i < 0 {
				t.Fatalf("actor %d out of order in %v", action.Actor, log.Queue)
			}
			left = left[i+1:]
		}
	}
}
