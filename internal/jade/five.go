package jade

import (
	"hash/crc32"
	"math"
	"slices"

	"taf-server/internal/pvp"
)

func (t *Tables) ValidFiveTeam(team []int, region, tier int) bool {
	return t.Five != nil && region >= 0 && region < len(t.Hunts) && tier >= 0 && tier < len(t.Abyss.Tiers) &&
		t.Five.ValidFormation(pvp.Formation{Team: team, Cells: t.Five.Default.Cells})
}

func (t *Tables) ValidFiveCells(cells []int) bool {
	return t.Five != nil && (cells == nil || t.Five.ValidFormation(pvp.Formation{Team: t.Five.Default.Team, Cells: cells}))
}

// SimulateFive is the automatic five-hero encounter. An explicit lineup,
// fixed equipment and the server-issued ID reproduce the same report.
func (t *Tables) SimulateFive(id string, team, cells []int, region, tier int, kits map[int]Bonus) Battle {
	if !t.ValidFiveTeam(team, region, tier) || !t.ValidFiveCells(cells) {
		return Battle{}
	}
	r := t.Five
	if cells == nil {
		cells = r.Default.Cells
	}
	b := Battle{
		Mode: "turn", ID: id, Team: slices.Clone(team), Cells: slices.Clone(cells), Region: region, Tier: tier,
		BossID: t.bosses[t.Abyss.Regions[region].Chapter], HP: t.Abyss.Tiers[tier].HP,
		RageMax: r.RageMax, RoundLimit: r.RoundLimit, SpiritMax: r.SpiritMax,
	}
	lord := t.Battle.Lords[region]
	boss := pvp.Unit{ID: -1, Name: lord.Name, Ultimate: lord.Ultimate, Ranged: lord.Role == "ranged",
		Cell: lord.Cell, HP: b.HP, MaxHP: b.HP, Speed: lord.Speed, Rage: lord.Rage}
	pct := float64(t.Hunts[region].AttackPct[tier])
	equipment := t.FreezeEquipment(team, kits)
	tide := startTide(t.Hunts[region].Tide, r, team, cells, tier)
	first := 0
	if tide != nil {
		b.Tide = &tide.report
		first = tide.report.FirstRound
	}
	// Only the opening cross-side speed tie depends on the random battle ID.
	priority := int(crc32.ChecksumIEEE([]byte(id)) & 1)
	start, events, actions, reason := r.EncounterReport(pvp.Formation{Team: team, Cells: cells}, boss, priority, first,
		func(heroes []pvp.Unit, a pvp.Attack, m pvp.Move) pvp.Move {
			if a.Hero == -1 {
				power, beats := lord.Normal, 1
				if a.Kind == "ultimate" {
					power, beats = lord.Damage*float64(lord.Beats), lord.Beats
				}
				m = pvp.Move{Power: int(math.Round(power * pct / 100)), Beats: beats, FX: lord.FX}
			} else {
				m = equipment.Move(heroes, a, m)
			}
			if tide != nil {
				tide.apply(a, &m)
			}
			return m
		})
	b.Actions = actions
	b.Reason, b.Win = reason, reason == "kill"
	for _, u := range start {
		skin := "hero"
		setName := ""
		for i, count := range kits[u.ID].Counts {
			if count >= t.Jade.Thresholds[1] {
				setName = t.Jade.Sets[i].Name
			}
		}
		if u.ID == -1 {
			skin = lord.Skin
		}
		b.Units = append(b.Units, Unit{
			ID: u.ID, Name: u.Name, Skin: skin, HP: u.HP, Rage: u.Rage, Speed: u.Speed, Cell: u.Cell, JadeSet: setName,
			Ranged: u.Ranged, Ultimate: u.Ultimate, Guard: u.Guard, Passive: u.Passive, Meter: u.Meter,
			Echo: u.ID > 0 && slices.ContainsFunc(kits[u.ID].Effects, func(m Technique) bool { return m.Mode == "echo" }),
		})
	}
	for _, e := range events {
		a := Attack{Round: e.Round, At: e.At, End: e.End, Hero: e.Hero, Target: e.Target, Kind: e.Kind, Rage: e.Rage,
			Guard: e.Guard, Immune: e.Immune, Dodge: e.Dodge, Block: e.Block, Crit: e.Crit, HeroMeter: e.HeroMeter, TargetMeter: e.TargetMeter}
		if tide != nil {
			a.Tide = tide.steps[e.At]
		}
		for _, h := range e.Hits {
			a.Hits = append(a.Hits, Hit{At: h.At, Target: h.Target, Damage: h.Damage, HP: h.HP, Rage: h.Rage, Kind: h.Kind, FX: h.FX, Absorbed: h.Absorbed, Pieces: h.Pieces})
		}
		b.Events = append(b.Events, a)
		b.DurationMs = a.End
	}
	return b
}
