package jade

import (
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"taf-server/internal/pvp"
	"taf-server/internal/roster"
)

func rosterTables(t *testing.T) *Tables {
	t.Helper()
	tb := ledgerTables(t)
	rules, err := pvp.RosterRules(tb.Five, os.Getenv("ROSTER_DIR"))
	if err != nil {
		t.Fatal(err)
	}
	tb.Five = rules
	return tb
}

func rosterCSV(t *testing.T, name string, header ...string) func(...any) {
	t.Helper()
	f, err := os.Create(filepath.Join(os.Getenv("ROSTER_DIR"), name+".csv"))
	if err != nil {
		t.Fatal(err)
	}
	w := csv.NewWriter(f)
	t.Cleanup(func() {
		w.Flush()
		if err := w.Error(); err != nil {
			t.Error(err)
		}
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := w.Write(header); err != nil {
		t.Fatal(err)
	}
	return func(row ...any) {
		t.Helper()
		if len(row) != len(header) {
			t.Fatal(name, "wrong column count", row)
		}
		fields := make([]string, len(row))
		for i, v := range row {
			fields[i] = fmt.Sprint(v)
		}
		if err := w.Write(fields); err != nil {
			t.Fatal(err)
		}
	}
}

type rosterTier struct {
	name string
	bp   int
	sets [][]Bonus
}

func rosterTiers(t *testing.T, tb *Tables) []rosterTier {
	cfg := roster.Config()
	var out []rosterTier
	for _, tier := range []balanceTier{
		{tag: "bare"},
		{tag: "mid", grade: 1, level: 4, pieces: 4, bp: 2 * cfg.StepBP * cfg.Steps},
		{tag: "high", grade: len(tb.Jade.Grades) - 1, level: len(tb.Jade.Cost), pieces: 6, bp: len(cfg.Costs) * cfg.StepBP * cfg.Steps},
	} {
		k := rosterTier{name: tier.tag, bp: tier.bp}
		for idx := range tb.Jade.Sets {
			k.sets = append(k.sets, balanceKit(t, tb, tier, idx))
		}
		out = append(out, k)
	}
	return out
}

// The same mix is reused for the replaced seat and follows that side across swaps.
func (tier rosterTier) kits(f pvp.Formation, offset int) map[int]Bonus {
	out := map[int]Bonus{}
	for i, id := range f.Team {
		out[id] = tier.sets[(offset+i)%len(tier.sets)][i]
	}
	return out
}

func rosterQuantile(v []int, p int) int {
	if len(v) == 0 {
		return 0
	}
	slices.Sort(v)
	return v[(len(v)*p-1)/100]
}

func rosterOwner(t *testing.T, f pvp.Formation, bp int) *roster.Profile {
	cfg := roster.Config()
	progress := bp / cfg.StepBP
	owner := &roster.Profile{Heroes: map[int]roster.Hero{}}
	for _, id := range f.Team {
		owner.Heroes[id] = roster.Hero{ID: id, Stars: 1 + progress/cfg.Steps, Step: progress % cfg.Steps}
		if !owner.Owns(id) || owner.BonusBP(id) != bp || owner.Heroes[id].Stars > len(cfg.Costs)+1 {
			t.Fatal("bad profile", id, bp)
		}
	}
	return owner
}
