package jade

import (
	"bytes"
	"encoding/json"
	"hash/crc32"
	"math"
	"reflect"
	"slices"
	"testing"
)

func TestFiveFormationAndReplay(t *testing.T) {
	tb := ledgerTables(t)
	f := tb.Five.Default
	if !tb.ValidFiveTeam(f.Team, 0, 0) || !tb.ValidFiveCells(nil) || !tb.ValidFiveCells(f.Cells) ||
		tb.ValidFiveTeam(f.Team[:4], 0, 0) || tb.ValidFiveTeam(f.Team, 5, 0) || tb.ValidFiveTeam(f.Team, 0, -1) ||
		tb.ValidFiveTeam(f.Team, -1, 0) || tb.ValidFiveTeam(f.Team, 0, 3) ||
		tb.ValidFiveTeam([]int{10001, 10001, 10002, 10003, 10004}, 0, 0) ||
		tb.ValidFiveTeam([]int{10001, -1, 10002, 10003, 10004}, 0, 0) ||
		tb.ValidFiveCells([]int{0, 1, 2, 3, 3}) || tb.ValidFiveCells([]int{0, 1, 2, 3, 9}) || tb.ValidFiveCells(f.Cells[:4]) {
		t.Fatal("invalid party or board validation")
	}
	if b := tb.SimulateFive("bad", f.Team, nil, 0, 3, nil); len(b.Events) > 0 {
		t.Fatal("invalid tier produced a report")
	}
	b := tb.SimulateFive("save", f.Team, nil, 0, 0, nil)
	if !slices.Equal(f.Cells, b.Cells) || !reflect.DeepEqual(b, tb.SimulateFive("save", f.Team, f.Cells, 0, 0, nil)) {
		t.Fatal("default grid or deterministic replay diverged")
	}
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"strategy", "decision", "spirit", "spirits", "channel", "tactic", "heroBonus", "targetBonus"} {
		if bytes.Contains(raw, []byte(`"`+key+`":`)) {
			t.Fatalf("unexpected field %s", key)
		}
	}
	// No part of a new fight should depend on PvP guardian bonuses or
	// legacy tower/boss damage or tactic tables.
	for i := range tb.Five.Spirits {
		tb.Five.Spirits[i].Bonus = 0
	}
	tb.Battle.EnemyScale = nil
	tb.Battle.Spells = nil
	tb.Battle.Disciplines = nil
	tb.Battle.Wards = nil
	if !reflect.DeepEqual(b, tb.SimulateFive("save", f.Team, f.Cells, 0, 0, nil)) {
		t.Fatal("legacy combat state leaked into five-hero battles")
	}
	tb.Battle.Lords[0].Name = "changed"
	tb.Hunts[0].AttackPct[0]++
	if got, err := tb.Replay(raw); err != nil || !bytes.Equal(got, raw) {
		t.Fatal("replay rewrote frozen report", err)
	}
	b.Units = b.Units[:5]
	bad, _ := json.Marshal(b)
	if _, err = tb.Replay(bad); err == nil {
		t.Fatal("accepted a missing boss")
	}
}

func verifyFiveReport(t *testing.T, tb *Tables, b Battle) {
	t.Helper()
	r := tb.Five
	lord := tb.Battle.Lords[b.Region]
	if b.Mode != "turn" || b.SpiritMax != r.SpiritMax || len(b.Units) != 6 || b.Units[5].ID != -1 ||
		b.Units[5].Name != lord.Name || b.Units[5].Skin != lord.Skin || b.Units[5].HP != tb.Abyss.Tiers[b.Tier].HP ||
		b.RoundLimit != 20 || b.RageMax != r.RageMax || len(b.Events) == 0 {
		t.Fatal("invalid initial fight")
	}
	state := map[int]Unit{}
	for _, u := range b.Units {
		if u.ID > 0 {
			h := r.Heroes[u.ID]
			if u.Passive == nil || *u.Passive != *h.Passive || u.Meter != h.Meter || u.HP != h.MaxHP ||
				u.Speed != h.Speed || u.Guard != (h.Guard && r.Numbers[u.Cell] == r.GuardSeat) {
				t.Fatalf("roster mismatch for hero %d", u.ID)
			}
		}
		state[u.ID] = u
	}
	end := 0
	acted := map[int]int{}
	for _, a := range b.Events {
		u, v := state[a.Hero], state[a.Target]
		if a.At != end || a.End <= a.At || a.Round < 1 || a.Round > 20 || len(a.Hits) == 0 ||
			u.HP <= 0 || v.HP <= 0 || a.Hero*a.Target >= 0 || acted[a.Hero] >= a.Round || a.Tactic != nil || a.Channel != nil {
			t.Fatalf("invalid cast %+v", a)
		}
		end, acted[a.Hero] = a.End, a.Round
		if u.Rage >= b.RageMax && !(a.Hero < 0 && b.Tide != nil && a.Round < b.Tide.FirstRound) {
			if a.Kind != "ultimate" || a.Rage != u.Rage-b.RageMax || a.End-a.At != r.UltimateMs {
				t.Fatalf("bad ultimate %+v", a)
			}
		} else if a.Kind != "normal" || a.Rage != u.Rage+r.RageAttack || a.End-a.At != r.NormalMs {
			t.Fatalf("bad normal %+v", a)
		}
		u.Rage = a.Rage
		gain := func(w *Unit, meter *int, trigger bool) {
			if meter == nil {
				if trigger {
					t.Fatal("passive triggered without a meter")
				}
				return
			}
			if w.Passive == nil {
				t.Fatal("boss has a hero passive")
			}
			expected := w.Meter + w.Passive.Gain
			if (expected >= r.SpiritMax) != trigger || *meter != expected%r.SpiritMax {
				t.Fatalf("unexpected guardian, duplicate gain or missing meter %+v", a)
			}
			w.Meter = *meter
		}
		gain(&u, a.HeroMeter, a.Crit)
		gain(&v, a.TargetMeter, a.Block || a.Dodge || a.Immune)
		avoid := a.Immune || a.Dodge
		if !avoid {
			v.Rage += r.RageHit
		}
		last := a.At
		for _, hit := range a.Hits {
			if hit.At < last || hit.At >= a.End || hit.Target != a.Target || v.HP <= 0 || hit.HP != v.HP-hit.Damage ||
				hit.Rage != v.Rage || hit.Damage < 0 || hit.Absorbed != 0 || avoid && hit.Damage != 0 {
				t.Fatalf("damage or once-per-cast rage mismatch %+v", a)
			}
			v.HP, last = hit.HP, hit.At
		}
		state[a.Hero], state[a.Target] = u, v
	}
	alive := false
	for _, id := range b.Team {
		alive = alive || state[id].HP > 0
	}
	if b.Win != (state[-1].HP == 0) || b.Win != (b.Reason == "kill") || (!alive) != (b.Reason == "wipe") || end != b.DurationMs ||
		b.Reason == "limit" && b.Events[len(b.Events)-1].Round != 20 {
		t.Fatalf("invalid outcome %s", b.Reason)
	}
}

func TestFiveAllBosses(t *testing.T) {
	tb := ledgerTables(t)
	for region, h := range tb.Hunts {
		for tier := range tb.Abyss.Tiers {
			full := frostKit(tb, h.Team, 6, 2, 9)
			for _, id := range []string{"a", "d"} {
				bare := tb.SimulateFive(id, h.Team, h.Cells, region, tier, nil)
				equipped := tb.SimulateFive(id, h.Team, h.Cells, region, tier, full)
				verifyFiveReport(t, tb, bare)
				verifyFiveReport(t, tb, equipped)
				if !equipped.Win {
					t.Fatalf("region %d tier %d unreachable", region, tier)
				}
			}
		}
	}
}

func TestFiveGuardAndInitiative(t *testing.T) {
	tb := ledgerTables(t)
	r := tb.Five
	lord := tb.Battle.Lords[0]
	f := r.Default
	for _, id := range f.Team {
		h := r.Heroes[id]
		h.Speed = lord.Speed
		r.Heroes[id] = h
	}
	seen := [2]bool{}
	for _, id := range []string{"a", "d"} {
		b := tb.SimulateFive(id, f.Team, f.Cells, 0, 0, nil)
		priority := int(crc32.ChecksumIEEE([]byte(id)) & 1)
		seen[priority] = true
		for round := 1; round <= 2; round++ {
			first := (round - 1) * 6
			if (b.Events[first].Hero == -1) != (priority == 1) {
				t.Fatal("cross-side speed priority did not rotate")
			}
			guard := b.Events[first+priority]
			if guard.Hero != 10002 {
				t.Fatal("tie within a party should use board number")
			}
			a := b.Events[first+5*(1-priority)]
			if a.Hero != -1 || !a.Guard || a.Target != 10002 || a.TargetMeter == nil || a.Block != (round == 2) {
				t.Fatalf("unexpected guard %+v", a)
			}
			power := lord.Normal
			if a.Kind == "ultimate" {
				power = lord.Damage * float64(lord.Beats)
			}
			base := math.Round(power * float64(tb.Hunts[0].AttackPct[0]) / 100)
			want := base * float64(100-r.GuardPct) / 100
			if a.Block {
				want *= float64(100-r.BlockReductionPct) / 100
			}
			got := 0
			for _, h := range a.Hits {
				got += h.Damage
			}
			if got != int(math.Round(want)) {
				t.Fatalf("boss damage %d want %.2f", got, want)
			}
			priority = 1 - priority
		}
	}
	if !seen[0] || !seen[1] {
		t.Fatal("fixture needs both priorities")
	}
}

func TestFiveJadeEchoCombo(t *testing.T) {
	tb := ledgerTables(t)
	f := tb.Five.Default
	h := tb.Five.Heroes[10001]
	h.Speed, h.Rage = 999, tb.Five.RageMax
	tb.Five.Heroes[10001] = h
	move := tb.Jade.Sets[0].Effects[0]
	move.CooldownRounds = 2
	kit := Bonus{Stats: Stats{Attack: .25, Skill: .5, Proc: .1}, Effects: []Technique{{Mode: "echo"}, move}}
	play := func() Battle { return tb.SimulateFive("pair", f.Team, f.Cells, 0, 0, map[int]Bonus{10001: kit}) }
	b := play()
	verifyFiveReport(t, tb, b)
	a := b.Events[0]
	if !b.Units[0].Echo || a.Hero != 10001 || a.Kind != "ultimate" || a.Crit {
		t.Fatal("invalid fixture")
	}
	total := 0
	for i := range h.Beats {
		owner, echo := a.Hits[i*2], a.Hits[i*2+1]
		if owner.Kind != "ultimate" || echo.Kind != "jade" || echo.FX != "echo" || owner.At != echo.At || owner.Damage != echo.Damage {
			t.Fatal("direct hit and echo are not paired")
		}
		total += owner.Damage
	}
	extras := a.Hits[2*h.Beats:]
	if total != int(math.Round(1.75*float64(h.UltimateDamage))) || len(extras) != max(1, tb.combos[tb.Battle.Skills[10001].Combo].Count)+move.Beats ||
		extras[0].Kind != "combo" || extras[len(extras)-1].Kind != "jade" {
		t.Fatalf("equipment or combo mismatch %+v", a)
	}
	for _, cast := range b.Events {
		if cast.Hero != 10001 || cast.Round > 3 {
			continue
		}
		proc := slices.ContainsFunc(cast.Hits, func(v Hit) bool { return v.Kind == "jade" && v.FX == move.FX })
		if proc != (cast.Round != 2) {
			t.Fatal("wrong round cooldown", cast.Round)
		}
	}
	tb.Abyss.Tiers[0].HP = 1
	b = play()
	if len(b.Events) != 1 || len(b.Events[0].Hits) != 1 || !b.Win {
		t.Fatal("lethal hit did not cancel extra effects")
	}
}

func TestFiveWipeLimitAndSingleEnemy(t *testing.T) {
	tb := ledgerTables(t)
	team := []int{10025, 10001, 10003, 10017, 10021}
	cells := []int{5, 3, 0, 6, 8}
	tb.Abyss.Tiers[0].HP = 1_000_000
	tb.Hunts[0].AttackPct[0] = 1
	b := tb.SimulateFive("solo", team, cells, 0, 0, nil)
	verifyFiveReport(t, tb, b)
	if b.Reason != "limit" || b.Win {
		t.Fatal("the boss survived the twentieth round")
	}
	multi, charged, immune, lastCast := false, 0, 0, 0
	for _, e := range b.Events {
		if e.Hero == 10025 && e.Kind == "ultimate" {
			lastCast = e.Round
		}
		if e.Target == 10025 {
			multi = multi || len(e.Hits) > 1
			// This boss acts before Tang on every round. Only its next
			// attack can qualify, even if the preceding cast hit six times.
			if (e.TargetMeter != nil) != (lastCast > 0 && e.Round == lastCast+1) {
				t.Fatalf("wrong bloom window in round %d", e.Round)
			}
			if e.TargetMeter != nil {
				charged++
			}
			if e.Immune {
				immune++
			}
		}
	}
	if !multi || charged < 2 || immune < 1 || immune >= charged {
		t.Fatalf("multihit %t charges %d immunity %d", multi, charged, immune)
	}
	tb.Hunts[0].AttackPct[0] = 1_000_000
	b = tb.SimulateFive("wipe", team, cells, 0, 0, nil)
	verifyFiveReport(t, tb, b)
	if b.Reason != "wipe" || b.Win {
		t.Fatal("wipe did not immediately end the hunt")
	}
}

// Exercise the real nineteen condition checks, including those that need
// prior-round history. The low-power fixture keeps the entire team alive;
// the second lets self-HP passives enter their low-health window.
func TestFivePassiveCoverage(t *testing.T) {
	tb := ledgerTables(t)
	tb.Abyss.Tiers[0].HP = 24_000
	for id, h := range tb.Five.Heroes {
		team := []int{id}
		for _, other := range []int{10001, 10003, 10017, 10006, 10021} {
			if other != id && len(team) < 5 {
				team = append(team, other)
			}
		}
		cells := []int{5, 2, 3, 6, 8}
		changed, triggered := false, false
		for _, region := range []int{0, 2} {
			for _, pct := range []int{1, 50, 70} {
				tb.Hunts[region].AttackPct[0] = pct
				b := tb.SimulateFive("d", team, cells, region, 0, nil)
				verifyFiveReport(t, tb, b)
				for _, e := range b.Events {
					if e.Hero == id && e.HeroMeter != nil {
						changed = true
						triggered = triggered || e.Crit
					}
					if e.Target == id && e.TargetMeter != nil {
						changed = true
						triggered = triggered || e.Dodge || e.Immune || e.Block
					}
				}
			}
		}
		if !changed || !triggered {
			t.Errorf("hero %d %s: meter %t, triggered %t", id, h.Passive.Name, changed, triggered)
		}
	}
}

func TestFiveBloomAgainstSoloBoss(t *testing.T) {
	tb := ledgerTables(t)
	for _, seed := range []string{"a", "d"} {
		b := tb.SimulateFive(seed, []int{10002, 10025, 10004, 10011, 10006}, []int{5, 4, 2, 6, 8}, 2, 0, nil)
		verifyFiveReport(t, tb, b)
		bloom, immune, spent := false, false, false
		for _, e := range b.Events {
			if e.Hero == 10025 && e.Round == 3 {
				bloom = e.Kind == "ultimate" && len(e.Hits) == 6 && !e.Dodge && !e.Immune
			}
			if e.Target != 10025 {
				continue
			}
			switch e.Round {
			case 4:
				immune = bloom && e.Immune && e.TargetMeter != nil && *e.TargetMeter == 0 && e.Hits[0].Damage == 0
			case 5:
				spent = !e.Immune && e.TargetMeter == nil && e.Hits[0].Damage > 0
			}
		}
		if !bloom || !immune || !spent {
			t.Fatalf("solo boss seed %s: bloom %t immune %t spent %t", seed, bloom, immune, spent)
		}
	}
}

func TestFiveStoredRage(t *testing.T) {
	tb, err := LoadGame()
	if err != nil {
		t.Fatal(err)
	}
	r := tb.Five
	f := r.Default
	id := f.Team[0]
	hero := r.Heroes[id]
	hero.Rage = 2 * r.RageMax
	r.Heroes[id] = hero
	// No tide gate in the second region. Keep both sides alive through
	// the second round so initiative and the guard cannot mask a spent cast.
	tb.Battle.Lords[1].Rage = 2*r.RageMax + 17
	tb.Abyss.Tiers[0].HP = 100000
	tb.Hunts[1].AttackPct[0] = 1
	b := tb.SimulateFive("carry", f.Team, f.Cells, 1, 0, nil)
	checkStoredUltimates(t, b, id)
}
