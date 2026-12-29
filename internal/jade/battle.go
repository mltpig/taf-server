package jade

import (
	"cmp"
	"math"
	"slices"

	"taf-server/internal/pvp"
)

type Battle struct {
	Actions    []pvp.RosterFrame `json:"actions,omitempty"`
	Tide       *TideReport       `json:"tide,omitempty"`
	SpiritMax  int               `json:"spiritMax,omitempty"`
	Strategy   *Strategy         `json:"strategy,omitempty"`
	Decision   *Decision         `json:"decision,omitempty"`
	Spirit     int               `json:"spirit,omitempty"`
	Mode       string            `json:"mode"`
	ID         string            `json:"id"`
	Team       []int             `json:"team"`
	Cells      []int             `json:"cells"`
	Region     int               `json:"region"`
	Tier       int               `json:"tier"`
	BossID     int               `json:"bossId"`
	HP         int               `json:"hp"`
	DurationMs int               `json:"durationMs"`
	RoundLimit int               `json:"roundLimit"`
	Win        bool              `json:"win"`
	RageMax    int               `json:"rageMax"`
	Reason     string            `json:"reason"`
	Units      []Unit            `json:"units"`
	Events     []Attack          `json:"events"`
}

// Unit describes the immutable initial state on one side of the board.
type Unit struct {
	JadeSet  string       `json:"jadeSet,omitempty"`
	Passive  *pvp.Passive `json:"passive,omitempty"`
	Meter    int          `json:"meter,omitempty"`
	Guard    bool         `json:"guard,omitempty"`
	ID       int          `json:"id"`
	Name     string       `json:"name"`
	Skin     string       `json:"skin"`
	HP       int          `json:"hp"`
	Rage     int          `json:"rage"`
	Speed    int          `json:"speed"`
	Cell     int          `json:"cell"`
	Ranged   bool         `json:"ranged"`
	Ultimate string       `json:"ultimate"`
	Echo     bool         `json:"echo,omitempty"`
}

type Attack struct {
	Tide        *TideStep `json:"tide,omitempty"`
	Guard       bool      `json:"guard,omitempty"`
	Immune      bool      `json:"immune,omitempty"`
	Dodge       bool      `json:"dodge,omitempty"`
	Block       bool      `json:"block,omitempty"`
	Crit        bool      `json:"crit,omitempty"`
	HeroMeter   *int      `json:"heroMeter,omitempty"`
	TargetMeter *int      `json:"targetMeter,omitempty"`
	Channel     *Channel  `json:"channel,omitempty"`
	Tactic      *Tactic   `json:"tactic,omitempty"`
	Round       int       `json:"round"`
	At          int       `json:"at"`
	End         int       `json:"end"`
	Hero        int       `json:"hero"`
	Target      int       `json:"target"`
	Kind        string    `json:"kind"`
	Rage        int       `json:"rage"`
	Hits        []Hit     `json:"hits"`
}

type Hit struct {
	Pieces    int    `json:"pieces,omitempty"`
	Absorbed  int    `json:"absorbed,omitempty"`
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
		if !t.Published(id) || t.Battle.Skills[id].Name == "" || slices.Contains(team[:i], id) {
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

func (t *Tables) lineup(team, cells []int, hp, region int) []Unit {
	r := &t.Battle
	units := make([]Unit, 0, len(team)+1)
	for i, id := range team {
		s := r.Skills[id]
		units = append(units, Unit{ID: id, Name: s.Name, Skin: "hero", HP: s.HP, Rage: s.Rage, Speed: s.Speed,
			Ultimate: s.Ultimate, Cell: cells[i], Ranged: s.Role == "ranged"})
	}
	e := r.Lords[region]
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

// Saved sessions from before the tier switch counted every hit.
func (r *battleConfig) jadeTriggers(tier int) bool {
	return r.JadeTriggers == nil || r.JadeTriggers[tier]
}

func (r *battleConfig) gainRage(u *Unit, gain int) {
	u.Rage += gain
	if !r.CarryRage {
		u.Rage = min(u.Rage, r.RageMax)
	}
}

// portion is the difference between two rounded cumulative hit totals.
func portion(total, index, count int) int {
	return (total*(index+1)+count/2)/count - (total*index+count/2)/count
}

// Each cast locks one living target. A lethal hit cancels the remainder
// of this cast, including bonus hits. The next actor chooses a new target.
func (t *Tables) action(actor, target *Unit, heroes []Unit, round, at, region, tier int, kit Bonus, ready []int, tactic *Tactic, effect *impact) Attack {
	r := &t.Battle
	a := Attack{Tactic: tactic, Round: round, At: at, End: at + r.NormalMs, Hero: actor.ID, Target: target.ID, Kind: "normal"}
	first := at + r.NormalHitMs
	ultimate := actor.Rage >= r.RageMax
	if ultimate {
		a.Kind = "ultimate"
		a.End = at + r.UltimateMs
		first = at + r.UltimateHitMs
		actor.Rage -= r.RageMax
	} else {
		r.gainRage(actor, r.RageAttack)
	}
	a.Rage = actor.Rage
	// A shadow copies just the owner's direct strike at the same instant.
	// It never takes a turn, spends rage, or triggers a second set or combo.
	beats := 0
	strike := func(kind, fx string, perHit, rage int) {
		if kind == "jade" && !r.jadeTriggers(tier) {
			rage = 0
		}
		absorbed := 0
		if effect != nil {
			// Split the one-off rend between the first blow and its echo.
			// Mirrored blows must stay equal even in old replay clients.
			if beats == 0 && effect.bonus > 0 {
				if actor.Echo {
					perHit += effect.bonus / 2
				} else {
					perHit += effect.bonus
				}
			}
			absorbed = min(effect.shield, perHit)
			effect.shield -= absorbed
		}
		damage := min(target.HP, perHit-absorbed)
		target.HP -= damage
		r.gainRage(target, rage)
		a.Hits = append(a.Hits, Hit{At: beats, Target: target.ID, Absorbed: absorbed, Damage: damage, HP: target.HP, Rage: target.Rage, Kind: kind, FX: fx})
	}
	// Round once before splitting a multihit ultimate across its beats.
	scaled := func(kind string, power float64) int {
		power *= t.multiplier(actor, target, region, tier, round, tactic, kind)
		if effect != nil {
			power *= effect.factor
		}
		return int(math.Round(power))
	}
	emit := func(kind, fx string, power float64, count int) {
		perHit := max(1, scaled(kind, power))
		for i := 0; i < count && target.HP > 0; i++ {
			strike(kind, fx, perHit, r.RageHit)
			if actor.Echo && kind == a.Kind && target.HP > 0 {
				strike("jade", "echo", perHit, r.RageHit)
			}
			beats++
		}
	}
	if actor.ID < 0 {
		e := r.Lords[region]
		if ultimate {
			// Vary the rhythm without changing the old three-hit rage gain.
			// Split rounded totals so fractional hits never change a kill.
			total := max(e.Beats, scaled(a.Kind, e.Damage*float64(e.Beats)*r.EnemyScale[tier]))
			for ; beats < e.Beats && target.HP > 0; beats++ {
				strike(a.Kind, e.FX, portion(total, beats, e.Beats), portion(3*r.RageHit, beats, e.Beats))
			}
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
			if move.Mode == "echo" || target.HP == 0 {
				continue
			}
			now, interval := round, move.CooldownRounds
			if interval == 0 {
				// A pending session frozen before round-based jade effects
				// must reproduce its already-issued prefix, down to the hit.
				now, interval = first, int(math.Round(move.Cooldown*1000))
			}
			if now < ready[i] {
				continue
			}
			ready[i] = now + interval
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
	return t.SimulateWithSpirit(id, team, cells, region, tier, bonuses, t.Battle.Spirits[0].ID)
}

func (t *Tables) SimulateWithSpirit(id string, team, cells []int, region, tier int, bonuses map[int]Bonus, companion int) Battle {
	b, _ := t.simulate(id, team, cells, region, tier, bonuses, companion, nil, nil)
	return b
}

// SimulateStrategy replays one participant's accepted commands against the
// frozen inputs. No clock, random generator or client-provided state is read.
func (t *Tables) SimulateStrategy(id string, team, cells []int, region, tier int, bonuses map[int]Bonus, companion int, strategy Strategy, commands []Command) (Battle, error) {
	if !t.ValidTeam(team, region, tier) || !t.ValidCells(cells) || !t.Battle.ValidSpirit(companion) || !t.ValidStrategy(strategy) || strategy.Mode == "auto" && len(commands) != 0 {
		return Battle{}, errCommand
	}
	strategy.Skills = slices.Clone(strategy.Skills)
	strategy.Rules = slices.Clone(strategy.Rules)
	return t.simulate(id, team, cells, region, tier, bonuses, companion, &strategy, commands)
}

func (t *Tables) simulate(id string, team, cells []int, region, tier int, bonuses map[int]Bonus, companion int, strategy *Strategy, commands []Command) (Battle, error) {
	r := &t.Battle
	if cells == nil {
		cells = r.DefaultCells
	}
	chapter := t.Abyss.Regions[region].Chapter
	b := Battle{Strategy: strategy, Spirit: companion, Mode: "turn", ID: id, Team: slices.Clone(team), Cells: slices.Clone(cells), Region: region, Tier: tier,
		BossID: t.bosses[chapter], HP: t.Abyss.Tiers[tier].HP, RageMax: r.RageMax, RoundLimit: r.RoundLimit, Reason: "limit"}
	b.Units = t.lineup(team, cells, b.HP, region)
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
	acted := make([]int, 0, len(heroes))
	var c *channelState
	if strategy != nil {
		c = newChannel(t, heroes, foes, region, tier, bonuses, *strategy, commands)
	}
battle:
	for round := 1; round <= b.RoundLimit; round++ {
		queue := order
		if c != nil {
			queue = slices.Clone(order)
		}
		for len(queue) > 0 {
			if queue[0].HP == 0 {
				queue = queue[1:]
				continue
			}
			var cmd *Command
			if c != nil && len(b.Events) > 0 {
				choice, cast, err := c.decide(round, queue, c.status(acted, region, companion))
				if err != nil {
					return Battle{}, err
				}
				if choice != nil {
					b.Reason, b.Decision = "pending", choice
					return b, nil
				}
				cmd = cast
			}
			actor := queue[0]
			queue = queue[1:]
			if actor.ID > 0 && !slices.Contains(acted, actor.ID) {
				acted = append(acted, actor.ID)
			}
			var tactic *Tactic
			if c != nil {
				tactic = c.status(acted, region, companion)
			} else {
				tactic = r.status(heroes, acted, region, companion)
			}
			target := &foes[0]
			if actor.ID < 0 {
				source := *actor
				if c != nil && c.effects["silence"].Effect != "" {
					source.Rage = 0
				}
				target = r.bossTarget(&source, heroes, tactic)
			}
			var channel *Channel
			var effect *impact
			if c != nil {
				channel, effect = c.prepare(t, round, actor, target, tactic, cmd)
			}
			a := t.action(actor, target, heroes, round, b.DurationMs, region, tier, bonuses[actor.ID], ready[actor.ID], tactic, effect)
			if c != nil {
				a.Channel = channel
				c.finish(&a, actor, target, effect)
			}
			b.Events = append(b.Events, a)
			b.DurationMs = a.End
			if target.HP > 0 {
				continue
			}
			if target.ID == -1 {
				b.Reason, b.Win = "kill", true
				break battle
			}
			if !slices.ContainsFunc(heroes, func(u Unit) bool { return u.HP > 0 }) {
				b.Reason = "wipe"
				break battle
			}
		}
		if c != nil {
			c.tick("gamble")
		}
	}
	if c != nil && len(c.commands) > 0 {
		return Battle{}, errCommand
	}
	return b, nil
}
