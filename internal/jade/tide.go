package jade

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"

	"taf-server/internal/pvp"
)

//go:embed luban/tbtide.json
var tideTable []byte

type TideRule struct {
	ID          int   `json:"id"`
	FirstRound  int   `json:"firstRound"`
	Windows     []int `json:"windows"`
	Paths       []int `json:"paths"`
	BreakPct    int   `json:"breakPct"`
	WeakenPct   int   `json:"weakenPct"`
	GuardRounds int   `json:"guardRounds"`
	GuardPct    int   `json:"guardPct"`
}

func (t *Tables) loadTides(r *pvp.Rules) error {
	d := json.NewDecoder(bytes.NewReader(tideTable))
	d.DisallowUnknownFields()
	var rows []TideRule
	if err := d.Decode(&rows); err != nil {
		return err
	}
	for i := range rows {
		row := &rows[i]
		if row.ID < 1 || row.ID > len(t.Hunts) || t.Hunts[row.ID-1].Tide != nil ||
			row.FirstRound < 2 || row.FirstRound > r.RoundLimit || row.GuardRounds < 1 || row.GuardRounds >= row.FirstRound ||
			row.BreakPct < 1 || row.BreakPct > 100 || row.GuardPct < 1 || row.GuardPct > 100 || row.WeakenPct < 1 || row.WeakenPct > 100 ||
			len(row.Windows) != len(t.Abyss.Tiers) || !slices.IsSorted(row.Windows) || row.Windows[0] < 1 || slices.Max(row.Windows) > r.RoundLimit-row.FirstRound+1 ||
			len(row.Paths) == 0 || len(row.Paths)%3 != 0 {
			return fmt.Errorf("abyss: invalid tide rule %d", row.ID)
		}
		width := len(t.Battle.Columns)
		seen := map[[3]int]bool{}
		for path := range slices.Chunk(row.Paths, 3) {
			if path[0] != r.GuardSeat || path[0] == path[2] || seen[[3]int(path)] {
				return fmt.Errorf("abyss: invalid tide path %v", path)
			}
			seen[[3]int(path)] = true
			for i := 1; i < len(path); i++ {
				a, b := slices.Index(r.Numbers, path[i-1]), slices.Index(r.Numbers, path[i])
				if a < 0 || b < 0 || max(a/width, b/width)-min(a/width, b/width)+max(a%width, b%width)-min(a%width, b%width) != 1 {
					return fmt.Errorf("abyss: tide path not orthogonal %v", path)
				}
			}
		}
		t.Hunts[row.ID-1].Tide = row
	}
	return nil
}

// A saved report owns its charge gate and every transition. Never look up
// current tuning to decide whether an old full-rage normal cast was legal.
type TideReport struct {
	FirstRound int   `json:"firstRound"`
	Windows    int   `json:"windows"`
	Path       []int `json:"path,omitempty"`
}
type TideStep struct {
	Stage string `json:"stage"`
	Pct   int    `json:"pct,omitempty"`
}

type tideState struct {
	rule                                        *TideRule
	report                                      TideReport
	actors                                      [3]int
	steps                                       map[int]*TideStep // keyed by unique server action time
	waves, relay, streak, blockedAt, bonusRound int
}

func startTide(rule *TideRule, r *pvp.Rules, team, cells []int, tier int) *tideState {
	if rule == nil {
		return nil
	}
	t := &tideState{rule: rule, report: TideReport{FirstRound: rule.FirstRound, Windows: rule.Windows[tier]}, steps: map[int]*TideStep{}}
	seats := map[int]int{}
	for i, c := range cells {
		seats[r.Numbers[c]] = team[i]
	}
	// Board occupancy chooses the first complete route in configured order.
	// No allocation depends on the order in which heroes were saved.
	for path := range slices.Chunk(rule.Paths, 3) {
		a, b, c := seats[path[0]], seats[path[1]], seats[path[2]]
		if r.Heroes[a].Guard && b != 0 && c != 0 {
			t.report.Path = slices.Clone(path)
			t.actors = [3]int{a, b, c}
			break
		}
	}
	return t
}

func (t *tideState) apply(a pvp.Attack, m *pvp.Move) {
	mark := func(stage string, pct int) { t.steps[a.At] = &TideStep{Stage: stage, Pct: pct} }
	scaled := func(n, pct int) int { return (n*pct + 50) / 100 }
	if t.waves < t.report.Windows {
		switch {
		case a.Hero < 0 && a.Kind == "ultimate":
			// A block on the surge itself is too late. Only the strongest
			// earned defense applies. Ordinary guard/block still resolve later.
			cut := 0
			if t.relay == 3 {
				cut = t.rule.WeakenPct
			}
			if t.streak >= t.rule.GuardRounds && t.blockedAt > t.streak-t.rule.GuardRounds {
				cut = max(cut, t.rule.GuardPct)
			}
			m.Power = scaled(m.Power, 100-cut)
			mark("surge", cut)
			t.waves++
			t.relay, t.streak, t.blockedAt = 0, 0, 0
		case a.Hero < 0:
			if !a.Guard {
				t.streak, t.blockedAt = 0, 0
				break
			}
			t.streak++
			if a.Block {
				t.blockedAt = t.streak
			}
			if t.relay == 0 && a.Target == t.actors[0] {
				t.relay = 1
				mark("guard", 0)
			}
			if t.streak >= t.rule.GuardRounds && t.blockedAt > t.streak-t.rule.GuardRounds {
				mark("brace", t.rule.GuardPct)
			}
		case t.relay == 1 && a.Hero == t.actors[1]:
			t.relay = 2
			mark("pass", 0)
		case t.relay == 2 && a.Hero == t.actors[2] && a.Kind == "ultimate":
			t.relay = 3
			t.bonusRound = a.Round
			mark("break", t.rule.BreakPct)
		}
	}
	// Apply before the triggering strike. Echo derives from direct power.
	// Do not re-scale the later attacks after the round ends.
	if a.Hero > 0 && a.Round == t.bonusRound {
		m.Power = scaled(m.Power, 100+t.rule.BreakPct)
		for i := range m.Followups {
			m.Followups[i].Damage = scaled(m.Followups[i].Damage, 100+t.rule.BreakPct)
		}
	}
}
