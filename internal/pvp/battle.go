package pvp

import (
	"cmp"
	"errors"
	"math"
	"slices"
)

// In public timelines the sign of a hero ID identifies its seat. Formation
// IDs are always positive. The same hero on both sides is two separate units.
type Unit struct {
	Profession string   `json:"profession,omitempty"`
	ID         int      `json:"id"`
	Name       string   `json:"name"`
	Ultimate   string   `json:"ultimate"`
	Cell       int      `json:"cell"`
	Ranged     bool     `json:"ranged"`
	Guard      bool     `json:"guard"`
	Speed      int      `json:"speed"`
	MaxHP      int      `json:"maxHp"`
	HP         int      `json:"hp"`
	Rage       int      `json:"rage"`
	Shield     int      `json:"shield"`
	Passive    *Passive `json:"passive,omitempty"`
	Meter      int      `json:"meter,omitempty"`
	Chances
}

type Order struct {
	Skill  int `json:"skill"`
	Target int `json:"target"`
}

type Battle struct {
	Tactics    *Tactics        `json:"tactics,omitempty"`
	Channel    [2]ChannelState `json:"channel,omitzero"`
	Actions    int             `json:"actionCount,omitempty"`
	Round      int             `json:"round"`
	RoundLimit int             `json:"roundLimit"`
	Priority   int             `json:"priority"`
	RageMax    int             `json:"rageMax"`
	ManaMax    int             `json:"manaMax"`
	Mana       [2]int          `json:"mana"`
	Units      []Unit          `json:"units"`
	Skills     []Skill         `json:"skills"`
	Spirits    []int           `json:"spirits,omitempty"`
	Rounds     []Round         `json:"rounds"`
	Winner     int             `json:"winner"`
	Reason     string          `json:"reason"`
}

type Round struct {
	Tactic     *TacticResult `json:"tactic,omitempty"`
	Forecast   string        `json:"forecast,omitempty"`
	Queue      []int         `json:"queue,omitempty"`
	PreOpened  []int         `json:"preOpened,omitempty"`
	Actions    []RosterFrame `json:"actions,omitempty"`
	Round      int           `json:"round"`
	Orders     [2]Order      `json:"orders"`
	Auto       [2]bool       `json:"auto"`
	Start      []Unit        `json:"start"`
	Events     []Attack      `json:"events"`
	DurationMs int           `json:"durationMs"`
	PlaybackMs int           `json:"playbackMs,omitempty"`
}

type Attack struct {
	Round       int    `json:"round"`
	At          int    `json:"at"`
	End         int    `json:"end"`
	Hero        int    `json:"hero"`
	Target      int    `json:"target"`
	Kind        string `json:"kind"`
	Rage        int    `json:"rage"`
	Guard       bool   `json:"guard,omitempty"`
	Immune      bool   `json:"immune,omitempty"`
	Dodge       bool   `json:"dodge,omitempty"`
	Block       bool   `json:"block,omitempty"`
	Crit        bool   `json:"crit,omitempty"`
	HeroMeter   *int   `json:"heroMeter,omitempty"`
	TargetMeter *int   `json:"targetMeter,omitempty"`
	HeroBonus   int    `json:"heroBonus,omitempty"`
	TargetBonus int    `json:"targetBonus,omitempty"`
	Hits        []Hit  `json:"hits"`
}

type Hit struct {
	Pieces   int    `json:"pieces,omitempty"`
	At       int    `json:"at"`
	Target   int    `json:"target"`
	Damage   int    `json:"damage"`
	HP       int    `json:"hp"`
	Rage     int    `json:"rage"`
	Absorbed int    `json:"absorbed,omitempty"`
	Kind     string `json:"kind"`
	FX       string `json:"fx"`
}

func (r *Rules) Start(teams [2]Formation, priority int) (Battle, error) {
	if priority < 0 || priority > 1 || !r.ValidFormation(teams[0]) || !r.ValidFormation(teams[1]) {
		return Battle{}, errors.New("invalid pvp formation or priority")
	}
	b := r.newBattle(priority)
	// Human duels and arena lessons opt in. Story and encounters share the cast engine
	// but never deploy orders, and older room snapshots lack this config.
	if r.Lab != nil && r.Lab.Live && r.Lab.Tactics != nil {
		t := *r.Lab.Tactics
		b.Tactics, b.Skills = &t, slices.Clone(r.Lab.TacticSkills)
		b.ManaMax, b.Mana = r.ManaMax, [2]int{r.StartMana, r.StartMana}
	}
	for seat, f := range teams {
		if r.SpiritMax > 0 {
			b.Spirits = append(b.Spirits, r.spirit(f.Spirit).ID)
		}
		r.deploy(&b, seat, f)
	}
	return b, nil
}

func (r *Rules) newBattle(priority int) Battle {
	if r.Lab != nil {
		return Battle{Round: 1, RoundLimit: r.RoundLimit, Priority: priority, RageMax: r.RageMax, Skills: []Skill{}, Rounds: []Round{}, Winner: -1, Reason: "pending"}
	}
	return Battle{Round: 1, RoundLimit: r.RoundLimit, Priority: priority, RageMax: r.RageMax,
		ManaMax: r.ManaMax, Mana: [2]int{r.StartMana, r.StartMana}, Skills: slices.Clone(r.Skills),
		Rounds: []Round{}, Winner: -1, Reason: "pending"}
}

func (r *Rules) deploy(b *Battle, seat int, f Formation) {
	for i, id := range f.Team {
		u := r.Heroes[id].Unit
		u.Cell = f.Cells[i]
		u.Guard = u.Guard && r.Numbers[u.Cell] == r.GuardSeat
		if seat == 1 {
			u.ID = -u.ID
		}
		b.Units = append(b.Units, u)
	}
}

func side(id int) int {
	if id < 0 {
		return 1
	}
	return 0
}

func (b *Battle) unit(id int) *Unit {
	for i := range b.Units {
		if b.Units[i].ID == id {
			return &b.Units[i]
		}
	}
	return nil
}

func (r *Rules) skill(id int) Skill {
	return lookupSkill(r.Skills, id)
}

func lookupSkill(skills []Skill, id int) Skill {
	for _, s := range skills {
		if s.ID == id {
			return s
		}
	}
	return Skill{}
}

func (r *Rules) ValidOrder(b *Battle, seat int, o Order) bool {
	if seat < 0 || seat > 1 || b.Reason != "pending" {
		return false
	}
	if o.Skill == 0 {
		return o.Target == 0
	}
	skills := r.Skills
	if b.Tactics != nil {
		skills = b.Skills
		start := max(0, len(b.Rounds)-b.Tactics.Cooldown)
		for _, prior := range b.Rounds[start:] {
			if prior.Orders[seat].Skill == o.Skill {
				return false
			}
		}
	} else if r.Automatic() {
		return false
	}
	s := lookupSkill(skills, o.Skill)
	t := b.unit(o.Target)
	return s.ID != 0 && b.Mana[seat] >= s.Cost && t != nil && t.HP > 0 && (s.Aim == "ally") == (side(t.ID) == seat)
}

// A focus consumes the next few actions, bypassing guards, even on a mirrored
// roster. Unused interceptions stay available for later non-focused strikes.
type plan struct {
	focus, first    *Unit
	charges, blocks int
}

// A loss cannot spend more than the unit has. Report the actual change for
// orders and transfers, including the old snapshots with a storage limit.
func (r *Rules) rageDelta(u *Unit, delta int) int {
	if !r.CarryRage {
		delta = min(delta, max(0, r.RageMax-u.Rage))
	}
	return max(-u.Rage, delta)
}

// Wards take precedence over enemy spells. Add all rage deltas before
// clamping once, so opposing spells cannot benefit from side order.
func (r *Rules) reveal(b *Battle, orders [2]Order) [2]plan {
	var plans [2]plan
	delta := map[int]int{}
	for seat, o := range orders {
		s := r.skill(o.Skill)
		b.Mana[seat] -= s.Cost
		if s.Mode == "ward" {
			b.unit(o.Target).Shield = s.Value
		}
	}
	for seat, o := range orders {
		s := r.skill(o.Skill)
		t := b.unit(o.Target)
		if t == nil || s.Aim == "enemy" && t.Shield > 0 {
			continue
		}
		switch s.Mode {
		case "focus":
			plans[seat].focus, plans[seat].charges = t, s.Value
		case "drain":
			delta[t.ID] -= s.Value
		case "charge":
			delta[t.ID] += s.Value
		}
	}
	for id, v := range delta {
		t := b.unit(id)
		t.Rage += r.rageDelta(t, v)
	}
	return plans
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// Normal targeting compares distance between lanes, then depth and finally
// displayed cell number. Reordering an equivalent formation confers no edge.
func (r *Rules) target(b *Battle, actor *Unit, p *plan, story *storyTurn) (*Unit, bool) {
	if p.charges > 0 && p.focus.HP > 0 {
		p.charges--
		return p.focus, false
	}
	var target *Unit
	nearest := width
	for i := range b.Units {
		t := &b.Units[i]
		if t.HP == 0 || side(t.ID) == side(actor.ID) {
			continue
		}
		if t.Guard && p.blocks < r.GuardHits {
			p.blocks++
			return t, true
		}
		d := abs(actor.Cell/width - t.Cell/width)
		if target == nil || d < nearest || d == nearest && (t.Cell%width > target.Cell%width ||
			t.Cell%width == target.Cell%width && r.Numbers[t.Cell] < r.Numbers[target.Cell]) {
			target, nearest = t, d
		}
	}
	if story != nil && actor == story.lord && target != nil {
		target = story.prefer(target)
	}
	return target, false
}

func (r *Rules) damage(a *Attack, total, beats, stagePct int) int {
	if a.Immune || a.Dodge {
		return 0
	}
	guardPct, blockPct, powerPct := 100, 100, 100
	if a.Guard {
		guardPct -= r.GuardPct
	}
	if a.Block {
		blockPct -= r.BlockReductionPct
	}
	if a.Crit {
		powerPct = r.CritDamagePct
	}
	// Combine before rounding, then distribute the total across the hits.
	if stagePct != 100 {
		// Keep the original story multiplier order, including half-point
		// boundaries. Pre-rounding this value changes multi-hit replays.
		power := float64(total) * (float64(stagePct) / 100) * float64(guardPct) * float64(blockPct) * float64(powerPct)
		return max(beats, int(math.Round(power/1000000)))
	}
	scaled := int64(total) * int64(guardPct) * int64(blockPct) * int64(powerPct)
	return max(beats, int((scaled+500000)/1000000))
}

func (r *Rules) canUltimate(actor *Unit, round int, effects roundEffects) bool {
	return actor.Rage >= r.RageMax && (actor.ID > 0 || round >= effects.enemyUltimateFrom)
}

func (r *Rules) strike(actor, target *Unit, round, at int, guard bool, effects roundEffects) Attack {
	h := r.Heroes[abs(actor.ID)]
	a := Attack{Round: round, At: at, End: at + r.NormalMs, Hero: actor.ID, Target: target.ID, Guard: guard, Kind: "normal"}
	first, total, beats := at+r.NormalHitMs, h.NormalDamage, 1
	if r.canUltimate(actor, round, effects) {
		a.Kind, a.End = "ultimate", at+r.UltimateMs
		first, total, beats = at+r.UltimateHitMs, h.UltimateDamage, h.Beats
	}
	r.applyEffects(&a, actor, target, effects)
	move := Move{Power: total, Beats: beats, FX: h.FX}
	if effects.encounter != nil {
		move = effects.encounter(a, move)
	}
	stagePct := 100
	if effects.story != nil {
		stagePct = effects.story.damage(actor, target, a.Kind == "ultimate")
	}
	if a.Kind == "ultimate" {
		actor.Rage -= r.RageMax
	} else {
		actor.Rage += r.rageDelta(actor, r.RageAttack)
	}
	a.Rage = actor.Rage
	total = r.damage(&a, move.Power, move.Beats, stagePct)
	for i := range move.Followups {
		f := &move.Followups[i]
		if f.RateBP > 0 {
			f.Damage = f.AfterMitigation(total)
		}
	}
	beats = move.Beats
	durationBeats := beats
	for _, extra := range move.Followups {
		durationBeats += extra.Beats
	}
	// One rage gain per cast, not per animation frame. Rounded cumulative
	// differences preserve the exact damage even for fifteen-beat ultimates.
	hit := func(i, power int, kind, fx string) {
		absorbed := min(power, target.Shield)
		target.Shield -= absorbed
		damage := min(power-absorbed, target.HP)
		target.HP -= damage
		if len(a.Hits) == 0 && total > 0 {
			target.Rage += r.rageDelta(target, r.RageHit)
		}
		a.Hits = append(a.Hits, Hit{
			At:   first + i*(a.End-r.RecoverMs-first)/max(1, durationBeats-1),
			Kind: kind, FX: fx, Target: target.ID, HP: target.HP, Rage: target.Rage, Damage: damage, Absorbed: absorbed,
		})
	}
	sofar := 0
	for i := 0; i < beats && target.HP > 0; i++ {
		cumulative := (total*(i+1) + beats/2) / beats
		power := cumulative - sofar
		sofar = cumulative
		hit(i, power, a.Kind, move.FX)
		if move.Echo != nil && target.HP > 0 && total > 0 {
			hit(i, power, move.Echo.Kind, move.Echo.FX)
		}
	}
	if total > 0 {
		for _, extra := range move.Followups {
			for i := 0; i < extra.Beats && target.HP > 0; i++ {
				hit(beats, extra.Damage, extra.Kind, extra.FX)
				a.Hits[len(a.Hits)-1].Pieces = extra.Pieces
				beats++
			}
		}
	}
	return a
}

// Resolve validates both orders against the same pre-round state. Neither
// player can observe an uncommitted opposing order through the public battle.
func (r *Rules) Resolve(b *Battle, orders [2]Order, auto [2]bool, seed [32]byte) error {
	return r.resolve(b, orders, auto, seed, nil)
}

func (r *Rules) resolve(b *Battle, orders [2]Order, auto [2]bool, seed [32]byte, story *storyTurn) error {
	return r.resolveMoves(b, orders, auto, seed, story, nil)
}

func (r *Rules) resolveMoves(b *Battle, orders [2]Order, auto [2]bool, seed [32]byte, story *storyTurn, adapt func(Attack, Move) Move) error {
	for seat, o := range orders {
		if !r.ValidOrder(b, seat, o) || auto[seat] && o != (Order{}) {
			return errors.New("invalid pvp order")
		}
	}
	var plans [2]plan
	log := Round{Round: b.Round, Orders: orders, Auto: auto}
	if b.Tactics != nil {
		plans = r.revealTactics(b, &log)
	} else if r.Lab == nil {
		plans = r.reveal(b, orders)
	}
	effects := r.effects(b, seed)
	effects.encounter = adapt
	if story != nil {
		if r.Lab == nil {
			story.reveal(orders[0])
		}
		effects.story, effects.encounter = story, story.move
		if r.rematchMove != nil {
			effects.encounter = func(a Attack, m Move) Move {
				m = story.move(a, m)
				if a.Hero > 0 {
					return r.rematchMove(b.Units[:teamSize], a, m)
				}
				return m
			}
		}
	}
	log.Start = slices.Clone(b.Units)
	// Playback can lag behind the next opening. Record exactly what was
	// visible before this round's first action, including the final round.
	if story != nil && r.Automatic() {
		log.Forecast = r.StoryForecast(story.ID, b)
	}
	r.actions(b, plans, effects, &log)
	log.PlaybackMs += log.DurationMs
	b.Rounds = append(b.Rounds, log)
	for i := range b.Units {
		b.Units[i].Shield = 0
	}
	if !b.decide() {
		b.next()
		if !r.Automatic() {
			for i := range b.Mana {
				b.Mana[i] = min(r.ManaMax, b.Mana[i]+r.ManaGain)
			}
		}
	}
	return nil
}

func (b *Battle) next() {
	b.Round++
	b.Priority = 1 - b.Priority
}

func (r *Rules) actionQueue(b *Battle, duel bool) []*Unit {
	queue := make([]*Unit, 0, len(b.Units))
	for i := range b.Units {
		if b.Units[i].HP > 0 {
			queue = append(queue, &b.Units[i])
		}
	}
	slices.SortFunc(queue, func(a, c *Unit) int {
		return cmp.Or(cmp.Compare(c.Speed, a.Speed),
			cmp.Compare(side(a.ID)^b.Priority, side(c.ID)^b.Priority),
			cmp.Compare(r.Numbers[a.Cell], r.Numbers[c.Cell]))
	})
	if duel && r.Lab != nil && r.Lab.SplitTies {
		alternateTies(queue)
	}
	return queue
}

// MirrorFirst reports the earlier signed actor in each mirrored pair.
// Both charge orders preserve this relative order when promoted together.
func (r *Rules) MirrorFirst(b *Battle, candidates []int) []int {
	queue := r.actionQueue(b, true)
	first := make([]int, len(candidates))
	for i, id := range candidates {
		for _, u := range queue {
			if u.ID == id || u.ID == -id {
				first[i] = u.ID
				break
			}
		}
	}
	return first
}

func (r *Rules) actions(b *Battle, plans [2]plan, effects roundEffects, log *Round) {
	if r.Automatic() {
		// Duel-specific caps and tie breaking belong to this fight only.
		if r.Lab.Live {
			copy, mode := *r, *r.Lab
			mode.Duel = effects.story == nil && len(b.Units) == 2*teamSize
			copy.Lab = &mode
			r = &copy
		}
		r.beginRoster(b, log)
	}
	queue := r.actionQueue(b, r.Lab != nil && r.Lab.Duel)
	if plans[0].first != nil || plans[1].first != nil {
		promoteCharged(queue, plans)
	}
	// Snapshot the scheduled turns before attacks can remove later actors.
	// The abyss emits a flat timeline instead of publishing rounds.
	if r.Automatic() && r.Lab.Live && log.Start != nil {
		log.Queue = make([]int, len(queue))
		for i, actor := range queue {
			log.Queue[i] = actor.ID
		}
	}
	for _, actor := range queue {
		if actor.HP == 0 {
			continue
		}
		target, guard := r.target(b, actor, &plans[side(actor.ID)], effects.story)
		if target == nil {
			break
		}
		effects.current = log.Events
		if r.Lab != nil {
			r.rosterCast(b, log, actor, target, guard, effects)
			continue
		}
		action := r.strike(actor, target, b.Round, log.DurationMs, guard, effects)
		log.Events = append(log.Events, action)
		log.DurationMs = action.End
		if action.Kind == "ultimate" {
			log.PlaybackMs += r.UltimateHoldMs
		}
	}
}

// Compare surviving units first, then each side's fraction of initial HP.
// Cross multiplication avoids floating point tie breaks and tank bias.
func (b *Battle) decide() bool {
	var alive, hp, full [2]int64
	for _, u := range b.Units {
		s := side(u.ID)
		full[s] += int64(u.MaxHP)
		hp[s] += int64(u.HP)
		if u.HP > 0 {
			alive[s]++
		}
	}
	switch {
	case alive[0] == 0 || alive[1] == 0:
		b.Reason = "wipe"
	case b.Round >= b.RoundLimit:
		b.Reason = "limit"
	default:
		return false
	}
	switch cmp.Or(cmp.Compare(alive[0], alive[1]), cmp.Compare(hp[0]*full[1], hp[1]*full[0])) {
	case 1:
		b.Winner = 0
	case -1:
		b.Winner = 1
	default:
		b.Winner = -1
	}
	return true
}
