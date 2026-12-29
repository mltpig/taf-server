package pvp

import "testing"

// The engine has already sorted by descending speed, side XOR priority,
// and displayed cell number. Single-side bands cannot consume a turn.
func TestBalanceDuelOrder(t *testing.T) {
	for _, sign := range []int{1, -1} {
		for _, test := range []struct {
			speeds, initial, expected []int
		}{
			{[]int{180, 170, 170, 160, 150, 150, 150, 150, 140, 140},
				[]int{-1, 2, -3, 4, 5, 6, -7, -8, 9, -10},
				[]int{-1, 2, -3, 4, -7, -8, 5, 6, 9, -10}},
			{[]int{170, 170, 170, 170, 170, 170, 170, 170, 170, 170},
				[]int{1, 2, 3, 4, 5, -6, -7, -8, -9, -10},
				[]int{1, 2, 3, 4, 5, -6, -7, -8, -9, -10}},
			{[]int{170, 160, 150}, []int{-3, 1, 2}, []int{-3, 1, 2}},
		} {
			q := make([]*Unit, len(test.speeds))
			for i, s := range test.speeds {
				q[i] = &Unit{ID: sign * test.initial[i], Speed: s}
			}
			alternateTies(q)
			for i, u := range q {
				if u.ID != sign*test.expected[i] || u.Speed != test.speeds[i] {
					t.Fatalf("queue sign %d, index %d: got %d at %d", sign, i, u.ID, u.Speed)
				}
			}
		}
	}
}
