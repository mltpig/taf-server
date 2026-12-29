package mediumroster

import (
	"reflect"
	"slices"
	"testing"

	"taf-server/internal/pvp"
	"taf-server/internal/roster"
)

func TestFiveTrials(t *testing.T) {
	report, err := Preview()
	if err != nil {
		t.Fatal(err)
	}
	again, err := Preview()
	if err != nil || !reflect.DeepEqual(report, again) {
		t.Fatal("unstable replays", err)
	}
	if report.Version != "MR6" || len(report.Heroes) != 5 || len(report.Battles) != 5 || report.RoundLimit != 20 {
		t.Fatal("unexpected roster snapshot")
	}
	r, err := pvp.Load()
	if err != nil {
		t.Fatal(err)
	}
	live, err := r.WithMediums()
	if err != nil {
		t.Fatal(err)
	}
	heroes := map[int]Hero{}
	for i, h := range report.Heroes {
		if h.ID != 10035+i || report.Battles[i].Mediums[0] != h.ID || r.Heroes[h.ID].ID != 0 || !slices.Contains(roster.Config().Mediums, h.ID) || live.Heroes[h.ID].Name != h.Name {
			t.Fatalf("ID %d differs between archived route and live roster", h.ID)
		}
		heroes[h.ID], heroes[-h.ID] = h, h
	}
	for _, b := range report.Battles {
		t.Run(b.Route, func(t *testing.T) { checkReplay(t, r, b, [2]Hero{heroes[b.Mediums[0]], heroes[b.Mediums[1]]}) })
	}
}

// Replay from only signed IDs, hits, gains and effects. The authoritative
// after-state is an assertion, never an input for the following event.
func checkReplay(t *testing.T, r *pvp.Rules, b Battle, heroes [2]Hero) {
	if len(b.Units) != 10 || b.Reason != "wipe" || b.Mediums[0] == -b.Mediums[1] {
		t.Fatal("expected completed 5v5 with distinct fields")
	}
	state := map[int]State{}
	for _, u := range b.Units {
		state[u.ID] = snapshot(&u)
	}
	var charge, bonusRound, opened, ult, fell, beforeFall, afterFall, uses, total [2]int
	round, at, action := 0, 0, 0
	for i, e := range b.Events {
		s := side(e.Hero)
		actor := state[e.Hero]
		h := heroes[s]
		if e.Seq != i+1 || e.At != at || e.End <= at || actor.HP <= 0 || len(e.After) != 10 || e.Round < round || e.Round > round+1 || e.Round > r.RoundLimit {
			t.Fatalf("invalid timeline at seq %d", e.Seq)
		}
		if e.Round != round {
			round = e.Round
			uses = [2]int{}
		}
		if e.Kind == "awaken" {
			if opened[s] != 0 || e.Hero != b.Mediums[s] || e.Target != e.Hero || e.Rage != actor.Rage || e.End-e.At != h.AwakenMs ||
				len(e.Hits)+len(e.Gains)+len(e.Effects) != 0 || charge[s] != h.Threshold || e.Name != h.Spirit {
				t.Fatalf("awakening spent a turn, claimed an effect, or reset rage at %d", e.Seq)
			}
			opened[s] = e.Seq
		} else {
			action++
			for team, med := range b.Mediums {
				if !e.Open[team] && charge[team] == heroes[team].Threshold && state[med].HP > 0 {
					t.Fatalf("missed opening boundary for %d", med)
				}
			}
			if e.Kind == "ultimate" {
				if actor.Rage != r.RageMax || e.Rage != 0 {
					t.Fatal("illegal rage consumption")
				}
				if e.Hero == b.Mediums[s] && ult[s] == 0 {
					if opened[s] == 0 || e.Name != h.Ultimate {
						t.Fatal("first area attack should showcase awakened form")
					}
					counts := map[int]int{}
					for _, hit := range e.Hits {
						if hit.Damage <= 0 || side(hit.Target) == s {
							t.Fatal("missing real damage to a live enemy")
						}
						counts[hit.Target]++
					}
					if len(counts) != 5 {
						t.Fatal("missing targets")
					}
					for _, n := range counts {
						if n != h.Beats {
							t.Fatal("incomplete first area attack")
						}
					}
					ult[s] = e.Seq
				}
			} else if e.Kind != "normal" || actor.Rage >= r.RageMax || e.Rage != min(r.RageMax, actor.Rage+r.RageAttack) {
				t.Fatal("wrong normal rage")
			}
			if charge[s] < h.Threshold && (len(e.Gains) == 0 || e.Gains[0].Reason != "行动") {
				t.Fatal("missing action gain")
			}
		}
		if e.Action != action {
			t.Fatal("action sequence includes inserted events")
		}
		for j, g := range e.Gains {
			rule := heroes[g.Side]
			amount := rule.Act
			if g.Reason == "行动" {
				if j != 0 || g.Side != s || g.Source != e.Hero || g.Target != e.Target {
					t.Fatal("recursive or misattributed action")
				}
			} else {
				if bonusRound[g.Side] == e.Round || g.Reason != rule.Trigger || side(g.Source) != g.Side {
					t.Fatal("invalid acceleration")
				}
				bonusRound[g.Side] = e.Round
				amount = rule.Bonus
			}
			if g.Amount <= 0 || g.Amount != min(amount, rule.Threshold-charge[g.Side]) {
				t.Fatal("wrong capped gain")
			}
			charge[g.Side] += g.Amount
		}
		if charge != e.Charge || e.Open != [2]bool{opened[0] > 0, opened[1] > 0} {
			t.Fatalf("meter/field mismatch at %d", e.Seq)
		}
		actor.Rage = e.Rage
		state[e.Hero] = actor
		last := e.At
		contacts := map[int]bool{}
		for _, hit := range e.Hits {
			u := state[hit.Target]
			if hit.At < last || hit.At >= e.End || u.HP <= 0 || hit.Damage != u.HP-hit.HP || hit.HP < 0 || hit.Absorbed > u.Shield {
				t.Fatalf("bad hit at %d", e.Seq)
			}
			if !contacts[hit.Target] && hit.Damage > 0 {
				u.Rage = min(r.RageMax, u.Rage+r.RageHit)
			}
			if hit.Rage != u.Rage {
				t.Fatal("rage increased more than once per target")
			}
			contacts[hit.Target] = true
			u.HP, u.Shield = hit.HP, u.Shield-hit.Absorbed
			state[hit.Target] = u
			last = hit.At
		}
		for _, fx := range e.Effects {
			u := state[fx.Target]
			team := fx.Side
			rule := heroes[team]
			if fx.At < last || fx.At >= e.End || u.HP <= 0 || fx.Amount <= 0 || side(fx.Source) != team {
				t.Fatal("bad effect")
			}
			last = fx.At
			switch fx.Kind {
			case "damage":
				u.HP -= fx.Amount
			case "drain":
				if u.Rage >= r.RageMax {
					t.Fatal("full rage drained")
				}
				u.Rage -= fx.Amount
			case "heal":
				u.HP += fx.Amount
			default:
				t.Fatal("unknown effect")
			}
			if fx.HP != u.HP || fx.Rage != u.Rage || u.HP < 0 || u.Rage < 0 {
				t.Fatal("wrong effect delta")
			}
			state[fx.Target] = u
			if fx.Field {
				uses[team]++
				total[team]++
				if !e.Open[team] || fx.Name != rule.ProcName || uses[team] > rule.Limit || rule.BattleMax > 0 && total[team] > rule.BattleMax {
					t.Fatal("field inactive or exhausted")
				}
				if fell[team] == 0 {
					beforeFall[team]++
				} else {
					afterFall[team]++
				}
			} else if rule.Trait != "heal" || e.Hero != b.Mediums[team] || e.Kind != "normal" {
				t.Fatal("unexpected innate effect")
			}
		}
		for _, u := range e.After {
			if state[u.ID] != u {
				t.Fatalf("snapshot mismatch at %d for %d", e.Seq, u.ID)
			}
		}
		for team, med := range b.Mediums {
			if state[med].HP == 0 && fell[team] == 0 {
				fell[team] = e.Seq
			}
		}
		at = e.End
	}
	for team, med := range b.Mediums {
		if bonusRound[team] == 0 || opened[team] == 0 || ult[team] == 0 || fell[team] == 0 || beforeFall[team] == 0 || afterFall[team] == 0 {
			t.Fatalf("%d missing acceleration/open/area attack/death/field before and after death", med)
		}
		t.Logf("%d open=%d first area attack=%d fell=%d procs=%d+%d", med, opened[team], ult[team], fell[team], beforeFall[team], afterFall[team])
	}
}

func TestIsolationAndAllocation(t *testing.T) {
	cfg, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.heroes[0].install(cfg.rules); err == nil {
		t.Fatal("duplicate ID accepted")
	}
	a := cfg.trials[0]
	a.Team = slices.Clone(a.Team)
	a.Team[1] = cfg.heroes[1].ID
	if _, err := cfg.play(a); err == nil {
		t.Fatal("two mediums allowed on one side")
	}
	a.Team = slices.Clone(cfg.rules.Default.Team)
	b, err := cfg.play(a)
	if err != nil {
		t.Fatal(err)
	}
	if b.Mediums[0] != 0 || b.Events[len(b.Events)-1].Charge[0] != cfg.heroes[0].Threshold {
		t.Fatal("ordinary team failed to bank progress")
	}
	for _, e := range b.Events {
		if e.Open[0] {
			t.Fatal("a team without a medium opened a field")
		}
	}
	for _, h := range cfg.heroes {
		for _, row := range cfg.rows {
			base := cfg.rules.Heroes[h.ID].UltimateDamage
			sum := 0
			for _, n := range cfg.rows.split(base, row.ID) {
				sum += n
			}
			if sum != (base*row.TotalBP+5000)/10000 {
				t.Fatal("split lost damage")
			}
		}
	}
}
