package app

import (
	"slices"

	"taf-server/internal/jade"
	"taf-server/internal/pvp"
)

var rosterChanged = problem{409, "请先选择五名已拥有的侠客"}

func (p *pvpTx) eligible(f pvp.Formation) bool {
	if !p.rules.ValidFormation(f) || p.roster.Count() < len(f.Team) {
		return false
	}
	for _, id := range f.Team {
		if !p.roster.Owns(id) {
			return false
		}
	}
	return true
}

// The public rules include every hero for enemy inspection and archived
// timelines. Only the authenticated player gets their selection permissions.
func (p *pvpTx) showRoster(data object) {
	ids := make([]int, 0, p.roster.Count())
	bonus := make(map[int]int)
	for id := range p.rules.Heroes {
		if p.roster.Owns(id) {
			ids = append(ids, id)
			bonus[id] = p.roster.BonusBP(id)
		}
	}
	slices.Sort(ids)
	data["owned"], data["bonusBP"], data["canDuel"] = ids, bonus, p.eligible(p.formation)
}

// This snapshot contains no account inventory, shards or mutable rule-row
// references. Growth, gear and cooldowns are keyed by signed combatant ID.
// A nil pointer in pre-upgrade rooms retains their original rules for both sides.
type duelBuild struct {
	Growth     pvp.DuelGrowth
	TalentRage map[int]int `json:",omitempty"`
	Equipment  jade.Equipment
}

// Earlier rooms have no talent bonuses. Only opening snapshots use this map.
func (d *duelBuild) applyOpening(r *pvp.Rules, b *pvp.Battle) error {
	if err := r.ApplyOpening(b, d.Growth); err != nil {
		return err
	}
	for i := range b.Units {
		u := &b.Units[i]
		u.Rage = r.Heroes[max(u.ID, -u.ID)].Rage + d.TalentRage[u.ID]
	}
	return nil
}

func (d *duelBuild) valid(seats [2][]int) bool {
	for id, rage := range d.TalentRage {
		if _, ok := d.Growth[id]; !ok || rage < 0 {
			return false
		}
	}
	count := 0
	for i, team := range seats {
		for _, id := range team {
			if i == 1 {
				id = -id
			}
			if bp, ok := d.Growth[id]; !ok || bp < 0 || d.Equipment[id] == nil {
				return false
			}
			count++
		}
	}
	return len(d.Growth) == count && len(d.Equipment) == count
}

// Called with this seat's player lock. An account with no jade profile
// has no equipped items. Entering a duel must not write into its jade ledger.
func (p *pvpTx) freeze(d *duelBuild, guest bool) error {
	if !p.eligible(p.formation) {
		return rosterChanged
	}
	if d.TalentRage == nil {
		d.TalentRage = make(map[int]int)
	}
	if p.queue != nil {
		if !p.queue.matches(p.formation) {
			return duelStale
		}
		for id, kit := range p.queue.Build.Equipment {
			key := id
			if guest {
				key = -id
			}
			d.Equipment[key] = kit
			d.Growth[key] = p.queue.Build.Growth[id]
			d.TalentRage[key] = p.queue.Build.TalentRage[id]
		}
		return nil
	}
	j := jadeTx{request: p.request, Tx: p.Tx, snapshotCache: p.snapshotCache}
	kits, err := j.equippedBonuses(p.api.jade)
	if err != nil {
		return err
	}
	for id, kit := range p.api.jade.FreezeDuel(p.formation.Team, kits, guest) {
		d.Equipment[id] = kit
		d.Growth[id] = p.roster.BonusBP(max(id, -id))
		d.TalentRage[id] = p.roster.TalentRage(max(id, -id))
	}
	return nil
}

func (p *pvpTx) enter(m *pvpRoom, now int64) error {
	if !p.eligible(p.formation) {
		return rosterChanged
	}
	if m.Build != nil {
		if err := p.freeze(m.Build, true); err != nil {
			return err
		}
	}
	return m.join(p.uid, p.formation, now)
}
