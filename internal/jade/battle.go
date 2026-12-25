package jade

import (
	"cmp"
	"math"
	"slices"
)

type Battle struct {
	Mode       string   `json:"mode"`
	ID         string   `json:"id"`
	Team       []int    `json:"team"`
	Cells      []int    `json:"cells"`
	Region     int      `json:"region"`
	Tier       int      `json:"tier"`
	BossID     int      `json:"bossId"`
	HP         int      `json:"hp"`
	DurationMs int      `json:"durationMs"`
	RoundLimit int      `json:"roundLimit"`
	Win        bool     `json:"win"`
	RageMax    int      `json:"rageMax"`
	Reason     string   `json:"reason"`
	Units      []Unit   `json:"units"`
	Events     []Attack `json:"events"`
}

// Unit describes the immutable initial state on one side of the board.
type Unit struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Skin     string `json:"skin"`
	HP       int    `json:"hp"`
	Rage     int    `json:"rage"`
	Speed    int    `json:"speed"`
	Cell     int    `json:"cell"`
	Ranged   bool   `json:"ranged"`
	Ultimate string `json:"ultimate"`
	Echo     bool   `json:"echo,omitempty"`
}

type Attack struct {
	Round  int    `json:"round"`
	At     int    `json:"at"`
	End    int    `json:"end"`
	Hero   int    `json:"hero"`
	Target int    `json:"target"`
	Kind   string `json:"kind"`
	Rage   int    `json:"rage"`
	Hits   []Hit  `json:"hits"`
}

type Hit struct {
	At        int    `json:"at"`
	Target    int    `json:"target"`
	Damage    int    `json:"damage"`
	HP        int    `json:"hp"`
	Rage      int    `json:"rage"`
	Kind      string `json:"kind"`
	FX        string `json:"fx"`
	Truncated bool   `json:"truncated,omitempty"` // A removed opponent died during a historical echo pair.
}

func (t *Tables) ValidTeam(team []int, region, tier int) bool {
	if len(team) != len(t.Battle.DefaultCells) || region < 0 || region >= len(t.Abyss.Regions) || tier < 0 || tier >= len(t.Abyss.Tiers) {
		return false
	}
	for i, id := range team {
		if !t.Published(id) || slices.Contains(team[:i], id) {
			return false
		}
	}
	return true
}

func (t *Tables) ValidCells(cells []int) bool {
	if cells == nil {
		return true
	}
	r := &t.Battle
	if len(cells) != len(r.DefaultCells) {
		return false
	}
	for i, id := range cells {
		if id < 0 || id >= len(r.Columns)*len(r.Lanes) || slices.Contains(cells[:i], id) {
			return false
		}
	}
	return true
}

func (t *Tables) lineup(team, cells []int, hp int) []Unit {
	r := &t.Battle
	units := make([]Unit, 0, len(team)+1)
	for i, id := range team {
		s := r.Skills[id]
		units = append(units, Unit{ID: id, Name: s.Name, Skin: "hero", HP: s.HP, Rage: s.Rage, Speed: s.Speed,
			Ultimate: s.Ultimate, Cell: cells[i], Ranged: s.Role == "ranged"})
	}
	e := r.Lord
	return append(units, Unit{ID: -1, Name: e.Name, Skin: e.Skin, HP: hp,
		Rage: e.Rage, Speed: e.Speed, Ultimate: e.Ultimate, Cell: e.Cell, Ranged: e.Role == "ranged"})
}

// Both sides number their cells from back to front. Prefer the same row,
// then the nearest row, then the front column. Lineup order breaks ties.
func (r *battleConfig) target(actor *Unit, defenders []Unit) *Unit {
	width := len(r.Columns)
	var chosen *Unit
	nearest := len(r.Lanes)
	for i := range defenders {
		u := &defenders[i]
		if u.HP == 0 {
			continue
		}
		d := actor.Cell/width - u.Cell/width
		if d < 0 {
			d = -d
		}
		if chosen == nil || d < nearest || d == nearest && u.Cell%width > chosen.Cell%width {
			chosen, nearest = u, d
		}
	}
	return chosen
}

// Each cast locks one living target. A lethal hit cancels the remainder
// of this cast, including bonus hits. The next actor chooses a new target.
func (t *Tables) action(actor, target *Unit, heroes []Unit, round, at, tier int, kit Bonus, ready []int) Attack {
	r := &t.Battle
	a := Attack{Round: round, At: at, End: at + r.NormalMs, Hero: actor.ID, Target: target.ID, Kind: "normal"}
	first := at + r.NormalHitMs
	ultimate := actor.Rage >= r.RageMax
	if ultimate {
		a.Kind = "ultimate"
		a.End = at + r.UltimateMs
		first = at + r.UltimateHitMs
		actor.Rage = 0
	} else {
		actor.Rage = min(r.RageMax, actor.Rage+r.RageAttack)
	}
	a.Rage = actor.Rage
	// A shadow copies just the owner's direct strike at the same instant.
	// It never takes a turn, spends rage, or triggers a second set or combo.
	beats := 0
	strike := func(kind, fx string, perHit int) {
		damage := min(target.HP, perHit)
		target.HP -= damage
		target.Rage = min(r.RageMax, target.Rage+r.RageHit)
		a.Hits = append(a.Hits, Hit{At: beats, Target: target.ID, Damage: damage, HP: target.HP, Rage: target.Rage, Kind: kind, FX: fx})
	}
	emit := func(kind, fx string, power float64, count int) {
		perHit := max(1, int(math.Round(power)))
		for i := 0; i < count && target.HP > 0; i++ {
			strike(kind, fx, perHit)
			if actor.Echo && kind == a.Kind && target.HP > 0 {
				strike("jade", "echo", perHit)
			}
			beats++
		}
	}
	if actor.ID < 0 {
		e := r.Lord
		if ultimate {
			emit(a.Kind, e.FX, e.Damage*r.EnemyScale[tier], e.Beats)
		} else {
			emit(a.Kind, e.FX, e.Normal*r.EnemyScale[tier], 1)
		}
	} else {
		s := r.Skills[actor.ID]
		p := &t.Progression
		base := math.Max(p.AttackBase, p.AttackFloor) * r.AttackScale
		if ultimate {
			emit(a.Kind, s.FX, base*s.Damage*p.Ultimate*(1+kit.Stats.Attack+kit.Stats.Skill), s.Beats)
			if target.HP > 0 && t.Jade.BaseKit >= t.comboRank {
				for _, pair := range p.Pairs {
					if pair[0] == actor.ID && slices.ContainsFunc(heroes, func(u Unit) bool { return u.ID == pair[1] && u.HP > 0 }) {
						combo := t.combos[s.Combo]
						emit("combo", s.Combo, base*combo.Damage, max(1, combo.Count))
					}
				}
			}
		} else {
			emit(a.Kind, s.FX, base*s.Normal*(1+kit.Stats.Attack), 1)
		}
		// Only the base cast can trigger jade effects. A cancelled effect
		// has not fired and must remain ready for the next living target.
		for i, move := range kit.Effects {
			if move.Mode == "echo" || target.HP == 0 || first < ready[i] {
				continue
			}
			ready[i] = first + int(math.Round(move.Cooldown*1000))
			emit("jade", move.FX, base*move.Damage*(1+kit.Stats.Proc), move.Beats)
		}
	}
	// Convert beat indices into timestamps without changing the owner's rhythm.
	for i := range a.Hits {
		a.Hits[i].At = first + a.Hits[i].At*(a.End-r.RecoverMs-first)/max(1, beats-1)
	}
	return a
}

// Simulate runs once for a new battle. Replays read the saved timeline.
func (t *Tables) Simulate(id string, team, cells []int, region, tier int, bonuses map[int]Bonus) Battle {
	r := &t.Battle
	if cells == nil {
		cells = r.DefaultCells
	}
	chapter := t.Abyss.Regions[region].Chapter
	b := Battle{Mode: "turn", ID: id, Team: slices.Clone(team), Cells: slices.Clone(cells), Region: region, Tier: tier,
		BossID: t.bosses[chapter], HP: t.Abyss.Tiers[tier].HP, RageMax: r.RageMax, RoundLimit: r.RoundLimit, Reason: "limit"}
	b.Units = t.lineup(team, cells, b.HP)
	// Record the equipped effect even if an opening blow ends the battle.
	// A saved replay must never look up the player's current equipment.
	for i, hero := range team {
		b.Units[i].Echo = slices.ContainsFunc(bonuses[hero].Effects, func(m Technique) bool { return m.Mode == "echo" })
	}
	state := slices.Clone(b.Units)
	heroes, foes := state[:len(team)], state[len(team):]
	order := make([]*Unit, len(state))
	ready := make(map[int][]int)
	for i, u := range state {
		order[i] = &state[i]
		ready[u.ID] = make([]int, len(bonuses[u.ID].Effects))
	}
	// Stable sort preserves team order, then the lord for ties.
	slices.SortStableFunc(order, func(a, b *Unit) int { return cmp.Compare(b.Speed, a.Speed) })
	for round := 1; round <= b.RoundLimit; round++ {
		for _, actor := range order {
			if actor.HP == 0 {
				continue
			}
			defenders := foes
			if actor.ID < 0 {
				defenders = heroes
			}
			target := r.target(actor, defenders)
			a := t.action(actor, target, heroes, round, b.DurationMs, tier, bonuses[actor.ID], ready[actor.ID])
			b.Events = append(b.Events, a)
			b.DurationMs = a.End
			if target.HP > 0 {
				continue
			}
			if target.ID == -1 {
				b.Reason, b.Win = "kill", true
				return b
			}
			if target.ID > 0 && !slices.ContainsFunc(heroes, func(u Unit) bool { return u.HP > 0 }) {
				b.Reason = "wipe"
				return b
			}
		}
	}
	return b
}
