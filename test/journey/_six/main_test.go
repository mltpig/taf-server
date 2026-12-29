package main

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/http/httptest"
	"os"
	"slices"
	"testing"

	"taf-server/internal/pvp"
)

func testServer(t *testing.T) *server {
	t.Helper()
	s, err := load(os.Getenv("ROSTER_DIR"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func team(s *server, id, slot int) pvp.Formation {
	f := s.rules.Default
	f.Team = slices.Clone(f.Team)
	if id != 0 {
		f.Team[slot] = id
	}
	return f
}
func TestGate(t *testing.T) {
	s := testServer(t)
	h := s.handler("")
	check := func(input any, code int) {
		t.Helper()
		data, _ := json.Marshal(input)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/fight", bytes.NewReader(data)))
		if rec.Code != code {
			t.Fatalf("unexpected %d for %s", rec.Code, data)
		}
	}
	q := match{s.rules.Lab.Rule.Version, []pvp.Formation{team(s, 10034, 1), team(s, 10034, 1)}, 0}
	check(q, 200)
	check(map[string]any{"teams": q.Teams, "version": q.Version, "damage": 9999}, 400)
	q.Teams[0].Team[0] = 10035
	check(q, 400)
	q.Teams[0] = team(s, 10035, 1)
	q.Teams[0].Team[0] = 10035
	check(q, 400)
	q.Teams = q.Teams[:1]
	check(q, 400)
	q.Version = "retired"
	check(q, 409)
}

func abs(id int) int { return max(id, -id) }
func TestMatrix(t *testing.T) {
	s := testServer(t)
	lab := s.rules.Lab
	ids := append([]int{0}, slices.Sorted(maps.Keys(lab.Fields))...)
	moves, duals, linger := 0, 0, 0
	groups, benefits, opened := map[int]int{}, map[int]int{}, map[int]int{}
	for slot := range s.rules.Default.Team {
		for _, left := range ids {
			for _, right := range ids {
				pair := []pvp.Formation{team(s, left, slot), team(s, right, slot)}
				a, err := s.fight(match{lab.Rule.Version, pair, 0})
				if err != nil {
					t.Fatal(err)
				}
				b, err := s.fight(match{lab.Rule.Version, []pvp.Formation{pair[1], pair[0]}, 1})
				if err != nil {
					t.Fatal(err)
				}
				if len(a.Actions) != len(b.Actions) || a.Winner+b.Winner != 1 && !(a.Winner == -1 && b.Winner == -1) {
					t.Fatal("swap", left, right, slot)
				}
				if a.Reason == "pending" || len(a.Actions) == 0 || s.rules.RoundLimit != 20 {
					t.Fatal("missing outcome")
				}
				alive := map[int]bool{}
				rage := map[int]int{}
				for _, u := range a.Units {
					alive[u.ID], rage[u.ID] = true, u.Rage
				}
				values, paid, procs := [2]int{}, [2]int{}, [2]int{}
				owners := [2]int{left, -right}
				active := [2]bool{}
				round, at := 0, 0
				for i, x := range a.Actions {
					y := b.Actions[i]
					if x.Round != round {
						round++
						at = 0
					}
					if x.Round != round || round > 20 || x.Action != i+1 || x.Version != a.Version || x.At != at || x.End <= x.At || x.Actor != -y.Actor || !alive[x.Actor] {
						t.Fatal("sequence", left, right, x.Action)
					}
					at = x.End
					moves++
					if _, ok := lab.Fields[abs(x.Actor)]; ok && x.Kind == "ultimate" {
						n := 0
						for id, live := range alive {
							if live && id*x.Actor < 0 {
								n++
							}
						}
						if len(x.Events) != n {
							t.Fatal("target count", n, x)
						}
						if n == 5 {
							groups[abs(x.Actor)]++
						}
					} else if len(x.Events) != 1 {
						t.Fatal("multiple actors", x)
					}
					// Personal rage carries across turns. Spend once per actor, even
					// if the cast produced one attack for every living opponent.
					if rage[x.Actor] >= s.rules.RageMax {
						if x.Kind != "ultimate" {
							t.Fatal("missing ultimate", x.Actor)
						}
						rage[x.Actor] -= s.rules.RageMax
					} else {
						if x.Kind != "normal" {
							t.Fatal("premature ultimate", x.Actor)
						}
						rage[x.Actor] += s.rules.RageAttack
					}
					seen := map[int]bool{}
					for _, cast := range x.Events {
						if cast.Hero != x.Actor || cast.Rage != rage[x.Actor] || !alive[cast.Target] || seen[cast.Target] || cast.Hero*cast.Target >= 0 || len(cast.Hits) == 0 {
							t.Fatal("invalid cast", cast)
						}
						seen[cast.Target] = true
						if !cast.Immune && !cast.Dodge {
							rage[cast.Target] += s.rules.RageHit
						}
						for _, hit := range cast.Hits {
							if hit.At < x.At || hit.At >= x.End || hit.Target != cast.Target || hit.Rage != rage[cast.Target] {
								t.Fatal("hit", hit)
							}
						}
					}
					for _, c := range x.Changes {
						if c.Reason == "drain" {
							rage[c.Target] += c.Amount
						}
					}
					for j, u := range x.After {
						flip := y.After[(j+len(x.After)/2)%len(x.After)]
						flip.ID = -flip.ID
						if u != flip || u.HP < 0 || u.Rage < 0 || u.Rage != rage[u.ID] || u.Shield < 0 || (!alive[u.ID] && u.HP > 0) {
							t.Fatal("swapped snapshot", left, right, i, u, flip)
						}
						alive[u.ID] = u.HP > 0
					}
					actorSide := 0
					if x.Actor < 0 {
						actorSide = 1
					}
					owesAct := values[actorSide] < lab.Rule.Threshold
					for _, c := range x.Changes {
						side := c.Side
						switch c.Reason {
						case "act", "guard", "crit", "rage", "heal", "focus", "danger":
							gain := lab.Rule.Act
							if c.Reason != "act" {
								if paid[side] == round || c.Reason != lab.Fields[abs(owners[side])].Trigger {
									t.Fatal("bonus", c)
								}
								paid[side] = round
								gain = lab.Rule.Bonus
							} else {
								if !owesAct || side != actorSide || c.Source != x.Actor {
									t.Fatal("wrong actor or recursive gain", c)
								}
								owesAct = false
							}
							if c.Amount != min(gain, lab.Rule.Threshold-values[side]) {
								t.Fatal("credit", c)
							}
							values[side] += c.Amount
						}
					}
					if owesAct {
						t.Fatal("missing action gain", x.Action, x.Actor)
					}
					if x.Value != values {
						t.Fatal("meter", x.Value, values)
					}
					for side, p := range x.Procs {
						if p > procs[side] {
							if !active[side] {
								t.Fatal("retroactive field", x)
							}
							benefits[abs(owners[side])]++
						}
						if active[side] && !alive[owners[side]] {
							linger++
						}
					}
					procs = x.Procs
					if len(x.Opened) == 2 {
						duals++
					}
					for _, id := range x.Opened {
						side := slices.Index(owners[:], id)
						if id == 0 || side < 0 || active[side] || !alive[id] || values[side] != lab.Rule.Threshold || i+1 == len(a.Actions) {
							t.Fatal("opening", x)
						}
						opened[abs(id)]++
						active[side] = true
						at += lab.Rule.OpenMs
					}
				}
			}
		}
	}
	t.Logf("%s %d swapped games, %d actions on first side, double %d, after death %d, opened %v, 5-target %v, benefits %v", lab.Rule.Version, len(ids)*len(ids)*len(s.rules.Default.Team)*2, moves, duals, linger, opened, groups, benefits)
	if len(opened) != 6 || len(groups) != 6 || len(benefits) != 6 || linger == 0 {
		t.Fatal("incomplete coverage")
	}
}

// Physical swaps alone do not detect accidentally reverting to whole-round
// priority. Verify the first two shared speed groups in a real mirror.
func TestAlternatingInitiative(t *testing.T) {
	s := testServer(t)
	for first := range 2 {
		f := team(s, 10034, 1)
		b, err := s.fight(match{s.rules.Lab.Rule.Version, []pvp.Formation{f, f}, first})
		if err != nil {
			t.Fatal(err)
		}
		speeds := map[int]int{}
		for _, u := range b.Units {
			speeds[u.ID] = u.Speed
		}
		for round := 1; round <= 2; round++ {
			count, last := 0, -1
			for _, a := range b.Actions {
				if a.Round != round || last == speeds[a.Actor] {
					continue
				}
				last = speeds[a.Actor]
				if (a.Actor < 0) != ((first+round-1+count)%2 == 1) {
					t.Fatal("wrong shared speed priority", round, last, a.Actor)
				}
				count++
				if count == 2 {
					break
				}
			}
			if count != 2 {
				t.Fatal("not enough shared speeds")
			}
		}
	}
}
