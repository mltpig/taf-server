package pvp

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"testing"
)

type storyResult struct {
	winner, rounds, alive, hp int
}

func resultOf(b *Battle) storyResult {
	result := storyResult{winner: b.Winner, rounds: len(b.Rounds)}
	for _, u := range b.Units {
		if u.ID > 0 && u.HP > 0 {
			result.alive++
			result.hp += u.HP
		}
	}
	return result
}

// Same three policies as docs/journey/baseline.go. Each digest includes the
// entire board and all events so far, including individual hits and timing.
func storySample(t *testing.T, r *Rules, id int, stage StoryStage, mode int, trace *bytes.Buffer) storyResult {
	t.Helper()
	b, err := r.StartStory(id, r.Default)
	if err != nil {
		t.Fatal(err)
	}
	var focus int
	for _, s := range r.Skills {
		if s.Mode == "focus" {
			focus = s.ID
		}
	}
	if focus == 0 {
		t.Fatal("missing focus")
	}
	if trace != nil {
		fmt.Fprintf(trace, "%d\t%d\t%x", id+1, mode, sha256.Sum256(encode(t, []any{stage, r.Default, b})))
	}
	for b.Reason == "pending" {
		if b.Round > 20 || b.RoundLimit != 20 {
			t.Fatal("story round limit")
		}
		var o Order
		switch mode {
		case 1:
			o = Order{focus, -1 - stage.Foes[0]}
		case 2:
			low := 0
			for _, u := range b.Units {
				if u.ID < 0 && u.HP > 0 && (low == 0 || u.HP < low) {
					o = Order{focus, u.ID}
					low = u.HP
				}
			}
		}
		if !r.ValidOrder(&b, 0, o) {
			o = Order{}
		}
		enemy := r.StoryOrder(id, &b)
		if err = r.ResolveStory(id, &b, [2]Order{o, enemy}, [2]bool{}); err != nil {
			t.Fatal(err)
		}
		if trace != nil {
			fmt.Fprintf(trace, "\t%d,%d/%d,%d=%x", o.Skill, o.Target, enemy.Skill, enemy.Target, sha256.Sum256(encode(t, b)))
		}
	}
	if trace != nil {
		fmt.Fprintln(trace)
	}
	return resultOf(&b)
}

func TestStoryMigration(t *testing.T) {
	r := rules(t)
	var trace bytes.Buffer
	for i := range legacyStages {
		pinned, err := r.RestoreStory(i)
		if err != nil {
			t.Fatal(err)
		}
		for m := range 3 {
			storySample(t, pinned, i, pinned.Story.StoryStage, m, &trace)
		}
	}
	want, err := os.ReadFile("testdata/story-v1.tsv")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(trace.Bytes(), want) {
		lines := bytes.Split(want, []byte("\n"))
		for i, got := range bytes.Split(trace.Bytes(), []byte("\n")) {
			if i >= len(lines) {
				t.Fatal("missing V1 transcript")
			}
			fields := bytes.Split(lines[i], []byte("\t"))
			for j, v := range bytes.Split(got, []byte("\t")) {
				if j >= len(fields) || !bytes.Equal(v, fields[j]) {
					t.Fatalf("V1 story divergence at stage %d policy %d round %d", i/3+1, i%3, max(0, j-2))
				}
			}
			if !bytes.Equal(got, lines[i]) {
				t.Fatalf("incomplete V1 story at stage %d policy %d", i/3+1, i%3)
			}
		}
		t.Fatal("incomplete V1 replay")
	}
}

// Compare the teaching choices against the old rules as well as checking
// their controls. Copy changes may alter the map, never these timelines.
func TestStoryTeachingWindows(t *testing.T) {
	r := rules(t)
	for _, tc := range []struct {
		id, round int
		order     Order
	}{
		{0, 2, Order{2, 10002}}, {1, 0, Order{}}, {2, 1, Order{1, -3}},
		{3, 2, Order{4, 10010}}, {4, 5, Order{3, -5}}, {5, 3, Order{3, -6}},
		{11, 1, Order{4, 10010}},
	} {
		old, err := r.RestoreStory(tc.id)
		if err != nil {
			t.Fatal(err)
		}
		current, err := r.ForStory(tc.id)
		if err != nil {
			t.Fatal(err)
		}
		for _, act := range []bool{false, true} {
			f := r.Default
			if tc.id == 1 && act {
				f.Cells = append([]int(nil), f.Cells...)
				f.Cells[2] = 4
			}
			var reference []byte
			for _, v := range []*Rules{old, current} {
				b, err := v.StartStory(tc.id, f)
				if err != nil {
					t.Fatal(err)
				}
				for b.Reason == "pending" {
					var o Order
					if act && b.Round == tc.round {
						o = tc.order
					}
					if err := v.ResolveStory(tc.id, &b, [2]Order{o, v.StoryOrder(tc.id, &b)}, [2]bool{}); err != nil {
						t.Fatal(err)
					}
				}
				got := encode(t, b)
				if v == old {
					reference = got
					continue
				}
				if !bytes.Equal(got, reference) || (b.Winner == 0) != (tc.id != 11 || act) {
					t.Fatalf("teaching window changed at stage %d, action=%v", tc.id+1, act)
				}
			}
		}
	}
}
