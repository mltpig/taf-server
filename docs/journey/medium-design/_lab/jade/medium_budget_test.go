package jade

import (
	"taf-server/internal/pvp"
	"testing"
)

// Controlled neutral targets retain production damage, equipment and rage logic.
// Resolve one real duel round and inspect the first simultaneous cast only.
func TestMediumLabBudget(t *testing.T) {
	tb := mediumTables(t)
	r := tb.Five
	id := r.Lab.Hero.ID
	tiers := labTiers(t, tb)
	write := labCSV(t, "budget", "case", "targets", "primary", "sides", "direct", "extra", "total", "extraHits", "rageGains", "teamGain", "shield")
	for _, fixture := range []string{"bare", "duelFull6Frost", "pveFull6Echo", "pveFull6Frost", "guard", "immune", "fatal"} {
		for count := 1; count <= 5; count++ {
			f := labForm(r, 10007)
			b, err := r.Start([2]pvp.Formation{f, r.Default}, 0)
			if err != nil {
				t.Fatal(err)
			}
			var first pvp.ChannelFrame
			r.Lab.Observe = func(frame pvp.ChannelFrame) {
				if frame.At == 0 {
					first = frame
				}
			}
			b.Channel[0].OpenRound = 1
			b.Channel[0].Value = r.Lab.Rule.Threshold
			growth := pvp.DuelGrowth{}
			gear := Equipment{}
			pve := fixture == "pveFull6Frost" || fixture == "pveFull6Echo"
			for s, form := range []pvp.Formation{f, r.Default} {
				kits := map[int]Bonus{}
				if s == 0 && (pve || fixture == "duelFull6Frost" || fixture == "fatal" || fixture == "immune") {
					set := 0
					if fixture == "pveFull6Echo" {
						set = 4
					}
					kits[id] = tiers[2].sets[set][3]
				}
				for key, h := range tb.FreezeDuel(form.Team, kits, s == 1) {
					gear[key] = h
					growth[key] = 0
				}
				if s == 0 && pve {
					gear = tb.FreezeEquipment(f.Team, kits)
				}
			}
			if pve || fixture == "duelFull6Frost" {
				growth[id] = tiers[2].bp
			}
			if err := r.ApplyOpening(&b, growth); err != nil {
				t.Fatal(err)
			}
			// The first living opponent is on the hero's lane, in front of any others.
			for i := range b.Units {
				u := &b.Units[i]
				if u.ID == id {
					u.Rage = r.RageMax
					u.Speed = 500
				}
				if u.ID > 0 {
					continue
				}
				u.MaxHP, u.HP, u.Rage, u.Passive, u.Guard = 100000, 100000, 0, nil, false
				if i >= 5+count {
					u.HP = 0
				}
				if i == 5 {
					switch fixture {
					case "guard":
						u.Guard = true
						b.Units[9].Cell, u.Cell = u.Cell, 5
					case "immune":
						u.Passive = r.Heroes[10010].Passive
						u.Meter = 99
					case "fatal":
						u.HP = 1
					}
				}
			}
			move := func(allies []pvp.Unit, a pvp.Attack, m pvp.Move) pvp.Move {
				if pve && a.Hero < 0 {
					return m
				}
				return gear.Move(allies, a, m)
			}
			if err := r.ResolveDuel(&b, [2]pvp.Order{}, [2]bool{}, [32]byte{}, growth, move); err != nil {
				t.Fatal(err)
			}
			var parts []int
			direct, extra, nExtra, rage := 0, 0, 0, 0
			for _, a := range b.Rounds[0].Events {
				if a.At != 0 {
					break
				}
				if a.Hero != id || a.Rage != 0 || a.Kind != "ultimate" || len(a.Hits) == 0 {
					t.Fatal(a)
				}
				amount := 0
				for _, h := range a.Hits {
					if h.Kind == "ultimate" {
						direct += h.Damage
						amount += h.Damage
					} else {
						if len(parts) > 0 {
							t.Fatal("splash procced gear")
						}
						extra += h.Damage
						nExtra++
					}
					if h.Rage != 0 && h.Rage != r.RageHit {
						t.Fatal("rage multiplied")
					}
				}
				if a.Hits[0].Rage == r.RageHit {
					rage++
				}
				parts = append(parts, amount)
			}
			if len(parts) != count || first.Damage != direct+extra || first.Grant != 160 || first.Value[0] != r.Lab.Rule.Threshold {
				t.Fatal(first, parts)
			}
			if fixture == "bare" && direct != (r.Heroes[id].UltimateDamage*r.Lab.Spread[count-1].TotalBP+5000)/10000 {
				t.Fatal("budget drift")
			}
			if fixture == "immune" && (parts[0] != 0 || extra != 0 || rage != count-1) || fixture == "fatal" && (parts[0] != 1 || extra != 0) {
				t.Fatal("post-KO or avoided proc", fixture, parts, extra)
			}
			if (fixture == "duelFull6Frost" && nExtra != 1) || (fixture == "pveFull6Echo" && nExtra != r.Heroes[id].Beats+1) || (fixture == "pveFull6Frost" && nExtra != 2) {
				t.Fatal("extra hit count", fixture, nExtra)
			}
			write(fixture, count, parts[0], parts[1:], direct, extra, direct+extra, nExtra, rage, first.Value[0]-r.Lab.Rule.Threshold, first.Grant)
		}
	}
}
