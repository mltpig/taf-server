package jade

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"slices"
)

type Ledger struct {
	Loadout *Loadout         `json:"loadout,omitempty"`
	Next    int              `json:"next"`
	Dust    int              `json:"dust"`
	Bag     []Jade           `json:"bag"`
	Plans   map[string][]int `json:"plans"`
	Best    map[int]int      `json:"best"`
}

// Loadout is saved separately from an active battle's immutable formation.
type Loadout struct {
	Rev   int   `json:"rev"`
	Team  []int `json:"team"`
	Cells []int `json:"cells"`
}

func (t *Tables) DefaultLoadout() *Loadout {
	f := t.Five.Default
	return &Loadout{Rev: 1, Team: slices.Clone(f.Team), Cells: slices.Clone(f.Cells)}
}

type Jade struct {
	UID   int   `json:"uid"`
	Set   int   `json:"set"`
	Slot  int   `json:"slot"`
	Grade int   `json:"grade"`
	Level int   `json:"level"`
	Owner int   `json:"owner"`
	Sub   []int `json:"sub"`
	Roll  []int `json:"roll"`
}

type Action struct {
	RequestID string `json:"requestId"`
	Op        string `json:"op"`
	ID        int    `json:"id"`
	UID       int    `json:"uid"`
	Index     int    `json:"index"`
	Set       *int   `json:"set"`
	Slot      *int   `json:"slot"`
	Grade     *int   `json:"grade"`
}

type Stats struct {
	Attack float64 `json:"attack"`
	Skill  float64 `json:"skill"`
	Proc   float64 `json:"proc"`
}

type Bonus struct {
	Stats   Stats       `json:"stats"`
	Counts  []int       `json:"counts"`
	Effects []Technique `json:"effects"`
}

func (j *JadeConfig) roll(set, slot, grade int) Jade {
	n := j.Grades[grade].Sub
	sub := rand.Perm(len(j.Stats))[:n]
	values := make([]int, n)
	for i := range values {
		values[i] = j.Boost
	}
	return Jade{Set: set, Slot: slot, Grade: grade, Sub: sub, Roll: values}
}

func (d *Ledger) add(item Jade) Jade {
	item.UID = d.Next
	d.Next++
	d.Bag = append(d.Bag, item)
	return item
}

func (t *Tables) Fresh() *Ledger {
	j := &t.Jade
	d := &Ledger{Next: 1, Bag: make([]Jade, 0, j.Starter), Plans: map[string][]int{}, Best: map[int]int{}}
	d.Loadout = t.DefaultLoadout()
	for slot := range j.Starter {
		d.add(j.roll(j.StarterSet, slot, 0))
	}
	return d
}

func validIndex(i *int, size int) bool {
	return i != nil && *i >= 0 && *i < size
}

// Apply validates before mutating, including all references in a saved plan.
func (t *Tables) Apply(d *Ledger, a Action) bool {
	j := &t.Jade
	if a.Op == "craft" {
		if !validIndex(a.Set, len(j.Sets)) || !validIndex(a.Slot, len(j.Slots)) || !validIndex(a.Grade, len(j.Grades)) {
			return false
		}
		price := j.Grades[*a.Grade].Price
		if price <= 0 || d.Dust < price {
			return false
		}
		d.Dust -= price
		d.add(j.roll(*a.Set, *a.Slot, *a.Grade))
		return true
	}
	if !t.Published(a.ID) {
		return false
	}
	switch a.Op {
	case "fit":
		return validIndex(a.Set, len(j.Sets)) && d.fitSet(a.ID, *a.Set, len(j.Slots))
	case "save", "load", "auto":
		if a.Index < 0 || a.Index >= j.Profiles {
			return false
		}
		return d.outfit(a, len(j.Slots))
	}
	i := slices.IndexFunc(d.Bag, func(x Jade) bool { return x.UID == a.UID })
	if i < 0 {
		return false
	}
	item := &d.Bag[i]
	switch a.Op {
	case "equip":
		for k, v := range d.Bag {
			if v.Owner == a.ID && v.Slot == item.Slot {
				d.Bag[k].Owner = 0
			}
		}
		item.Owner = a.ID
	case "remove":
		if item.Owner != a.ID {
			return false
		}
		item.Owner = 0
	case "upgrade":
		if item.Level >= len(j.Cost) {
			return false
		}
		fee := j.Cost[item.Level]
		if fee <= 0 || d.Dust < fee {
			return false
		}
		d.Dust -= fee
		item.Level++
		if item.Level%j.BoostEvery == 0 {
			item.Roll[rand.IntN(len(item.Roll))] += j.Boost
		}
	case "recycle":
		if item.Owner != 0 {
			return false
		}
		d.Dust += j.Grades[item.Grade].Dust
		d.Bag = slices.Delete(d.Bag, i, i+1)
	default:
		return false
	}
	return true
}

func (d *Ledger) outfit(a Action, slots int) bool {
	key := fmt.Sprintf("%d-%d", a.ID, a.Index)
	switch a.Op {
	case "save":
		plan := []int{}
		for _, v := range d.Bag {
			if v.Owner == a.ID {
				plan = append(plan, v.UID)
			}
		}
		d.Plans[key] = plan
	case "load":
		plan, ok := d.Plans[key]
		if !ok {
			return false
		}
		for _, uid := range plan {
			if !slices.ContainsFunc(d.Bag, func(v Jade) bool { return v.UID == uid && (v.Owner == 0 || v.Owner == a.ID) }) {
				return false
			}
		}
		for i, v := range d.Bag {
			if slices.Contains(plan, v.UID) {
				d.Bag[i].Owner = a.ID
			} else if v.Owner == a.ID {
				d.Bag[i].Owner = 0
			}
		}
	case "auto":
		best := make([]*Jade, slots)
		for i := range d.Bag {
			x := &d.Bag[i]
			if x.Owner != 0 && x.Owner != a.ID {
				continue
			}
			y := best[x.Slot]
			// Prefer the current item on grade/level ties, then the earliest item.
			if y == nil || cmp.Or(x.Grade-y.Grade, x.Level-y.Level, x.Owner-y.Owner) > 0 {
				best[x.Slot] = x
			}
		}
		for i := range d.Bag {
			x := &d.Bag[i]
			if best[x.Slot] == x {
				x.Owner = a.ID
			} else if x.Owner == a.ID {
				x.Owner = 0
			}
		}
	}
	return true
}

func (t *Tables) Bonuses(d *Ledger) map[int]Bonus {
	j := &t.Jade
	out := map[int]Bonus{}
	for _, x := range d.Bag {
		if x.Owner == 0 {
			continue
		}
		b, ok := out[x.Owner]
		if !ok {
			b.Counts = make([]int, len(j.Sets))
			b.Effects = []Technique{}
		}
		b.Counts[x.Set]++
		b.Stats.Attack += float64(j.Grades[x.Grade].Main+x.Level*j.Boost) / 100
		for i, sub := range x.Sub {
			gain := float64(x.Roll[i]) / 100
			switch j.Stats[sub].ID {
			case "attack":
				b.Stats.Attack += gain
			case "skill":
				b.Stats.Skill += gain
			case "proc":
				b.Stats.Proc += gain
			}
		}
		out[x.Owner] = b
	}
	for id, b := range out {
		for i, count := range b.Counts {
			if count >= j.Thresholds[0] {
				b.Stats.Attack += j.Sets[i].Bonus
			}
			for k, effect := range j.Sets[i].Effects {
				if count >= j.Thresholds[k+1] {
					b.Effects = append(b.Effects, effect)
				}
			}
		}
		out[id] = b
	}
	return out
}

// Reward rolls the battle snapshot. Item IDs are assigned only on settlement.
func (t *Tables) Reward(region, tier int) ([]Jade, int) {
	sets := t.Abyss.Regions[region].Sets
	level := t.Abyss.Tiers[tier]
	total := 0
	for _, weight := range level.Weights {
		total += weight
	}
	loot := make([]Jade, level.Drops)
	for i := range loot {
		n := rand.IntN(total)
		for grade, weight := range level.Weights {
			n -= weight
			if n < 0 {
				loot[i] = t.Jade.roll(sets[rand.IntN(len(sets))], rand.IntN(len(t.Jade.Slots)), grade)
				break
			}
		}
	}
	return loot, level.Dust
}

func (d *Ledger) Deposit(loot []Jade, dust, region, tier int) {
	for i := range loot {
		loot[i] = d.add(loot[i])
	}
	d.Dust += dust
	d.Best[region] = max(d.Best[region], tier+1)
}

// Check compatibility before indexing the current tables with saved indices.
// Incompatible data requires a migration, never a fresh starter grant.
func (t *Tables) CheckItems(items []Jade) error {
	j := &t.Jade
	for _, x := range items {
		if x.Set < 0 || x.Set >= len(j.Sets) || x.Slot < 0 || x.Slot >= len(j.Slots) ||
			x.Grade < 0 || x.Grade >= len(j.Grades) || x.Level < 0 ||
			len(x.Sub) == 0 || len(x.Sub) != len(x.Roll) || slices.Min(x.Sub) < 0 || slices.Max(x.Sub) >= len(j.Stats) {
			return fmt.Errorf("incompatible jade item %d", x.UID)
		}
	}
	return nil
}
