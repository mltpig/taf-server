// Paired holdout only. No change to the MR8 full-suite configuration.
package jade

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"testing"
)

func TestRescueStudy(t *testing.T) {
	tb := rosterTables(t)
	tiers := rosterTiers(t, tb)
	var options []struct{ ID, HeroID, HealBP int }
	src, err := os.ReadFile(filepath.Join(os.Getenv("ROSTER_DIR"), "tbrescue.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(src, &options); err != nil || len(options) != 2 || options[0].HealBP != tb.Five.Lab.Fields[options[0].HeroID].HealBP {
		t.Fatal("study config", err)
	}
	write := rosterCSV(t, "rescue", "seed", "stream", "hero", "healBP", "tier", "pairs", "games", "wins", "priority", "opened", "effective", "limit")
	r := ledgerTables(t).Five
	for _, seed := range [][2]uint64{{775889, 118811}, {325111, 71143}} {
		sample := rosterDraws(t, r, len(tb.Jade.Sets), 2048, seed)
		for _, o := range options {
			local := *tb
			rule := *tb.Five
			lab := *tb.Five.Lab
			lab.Fields = maps.Clone(lab.Fields)
			f := lab.Fields[o.HeroID]
			if f.Effect != "spring" || o.HealBP <= 0 || o.HealBP > f.HealBP {
				t.Fatal(o)
			}
			f.HealBP = o.HealBP
			lab.Fields[f.ID] = f
			local.Five, rule.Lab = &rule, &lab
			for _, tier := range tiers {
				row := rosterDuelRow{seed: seed, mode: "rotate", ids: [2]int{f.ID, 0}, tiers: [2]rosterTier{tier, tier}}
				row.run(t, &local, sample)
				s := row.stats
				write(seed[0], seed[1], f.ID, f.HealBP, tier.name, len(sample), s.games, s.team[0].wins, s.priorityWins, len(s.team[0].opens), s.team[0].procGames, s.limit)
			}
		}
	}
}
