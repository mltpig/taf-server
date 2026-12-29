package jade

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"taf-server/internal/arena"
	"taf-server/internal/pvp"
)

// Mirrors just the inputs of web/app admission.measure. Its function body
// comes directly from web/app so the two packages need no circular imports.
type admission struct {
	Rules     arena.MatchRules
	Formation pvp.Formation
	Build     struct {
		Equipment Equipment
		Growth    pvp.DuelGrowth
	}
	Power, Health int
}

// INSERT_MEASUREMENT

func rawBand(t *testing.T, r *pvp.Rules) arena.MatchRules {
	a, err := arena.Load(r)
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(filepath.Join(os.Getenv("MEDIUM_DIR"), "tbsearch.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		ID          string
		BuildGapPct []int
	}
	if err = json.Unmarshal(src, &rows); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.ID == "front" && len(row.BuildGapPct) == 3 {
			m := a.Match
			m.BuildGapPct = row.BuildGapPct
			if m.Validate() != nil {
				t.Fatal("invalid queue candidate")
			}
			return m
		}
	}
	t.Fatal("missing front")
	return arena.MatchRules{}
}

type studyBand struct {
	rules   arena.MatchRules
	n, wins [3]int
}

func (b *studyBand) eligible(raw *Tables, pair [2]pvp.Formation, tiers [2]labTier, index, rev int) int {
	var q [2]admission
	for s, f := range pair {
		k := tiers[s]
		x := &q[s]
		x.Rules, x.Formation = b.rules, f
		x.Build.Equipment = raw.FreezeDuel(f.Team, k.kits(f, index+5*(s^rev)), false)
		x.Build.Growth = pvp.DuelGrowth{}
		for _, id := range f.Team {
			x.Build.Growth[id] = k.bp
		}
		x.measure(raw.Five)
	}
	allowed := func(x, y, pct int) bool { return 100*max(x, y) <= (100+pct)*min(x, y) }
	for j, pct := range b.rules.BuildGapPct {
		if allowed(q[0].Power, q[1].Power, pct) && allowed(q[0].Health, q[1].Health, pct) {
			return j
		}
	}
	return 3
}
