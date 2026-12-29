package account

import (
	"strings"
	"testing"
)

func TestAccountRules(t *testing.T) {
	r, err := Load()
	if err != nil || r.MinLength != 2 || r.MaxLength != 24 {
		t.Fatal("account length table", r, err)
	}
	for _, s := range []string{"a0", "9Z", "Hero123", "hERO123", strings.Repeat("A", 23) + "1"} {
		if got, ok := r.Normalize(s); !ok || got != strings.ToLower(s) {
			t.Fatalf("rejected valid account %q", s)
		}
	}
	for _, s := range []string{"", "a", "1", "AaZ", "123", " hero1", "hero1 ", "a2\n", "b7_", "a-7", "玩家1", "ü1", "Ａ1", "A３", "a1\x00", "K1", "a1🙂", strings.Repeat("z", 24) + "1"} {
		if got, ok := r.Normalize(s); ok || got != "" {
			t.Fatalf("accepted invalid account %q", s)
		}
	}
	r.MinLength, r.MaxLength = 3, 4
	for s, want := range map[string]bool{"a0": false, "a01": true, "0a12": true, "z1234": false} {
		if _, ok := r.Normalize(s); ok != want {
			t.Fatalf("lengths not driven by table: %q", s)
		}
	}
}
