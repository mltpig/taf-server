package jade

import (
	"regexp"
	"slices"
)

// Key is an account milestone, independent of the lifetime of any bag item.
type FirstReward struct {
	Key         string `json:"key"`
	Region      int    `json:"region"`
	Tier        int    `json:"tier"`
	Hero        int    `json:"hero"`
	Set         int    `json:"set"`
	Grade       int    `json:"grade"`
	Slots       []int  `json:"slots"`
	Dust        int    `json:"dust"`
	RematchDust int    `json:"rematchDust"`
}

var rewardKey = regexp.MustCompile("^[a-z0-9_]{1,48}$")

func (f FirstReward) valid(t *Tables) bool {
	j := t.Jade
	if !rewardKey.MatchString(f.Key) || !t.Published(f.Hero) ||
		!validIndex(&f.Region, len(t.Abyss.Regions)) || !validIndex(&f.Tier, len(t.Abyss.Tiers)) ||
		!validIndex(&f.Set, len(j.Sets)) || !slices.Contains(t.Abyss.Regions[f.Region].Sets, f.Set) ||
		!validIndex(&f.Grade, len(j.Grades)) || j.Grades[f.Grade].Price <= 0 ||
		f.Dust <= 0 || f.RematchDust <= 0 || len(f.Slots) != len(j.Slots) || len(j.Thresholds) < 3 {
		return false
	}
	for i, slot := range f.Slots {
		if !validIndex(&slot, len(j.Slots)) || slices.Contains(f.Slots[:i], slot) {
			return false
		}
	}
	return true
}

type Supplement struct {
	Item *Jade `json:"item,omitempty"`
	Dust int   `json:"dust"`
}

// Roll substats when the fight opens. Slot selection waits until the normal
// drop is in the bag, counting equipped items on every hero as owned.
func (t *Tables) RollFirst() Jade {
	f := t.FirstReward
	return t.Jade.roll(f.Set, f.Slots[0], f.Grade)
}

func (f FirstReward) Choose(d *Ledger, rolled Jade) Supplement {
	for _, slot := range f.Slots {
		if !slices.ContainsFunc(d.Bag, func(x Jade) bool { return x.Set == f.Set && x.Slot == slot }) {
			rolled.Slot = slot
			return Supplement{Item: &rolled}
		}
	}
	return Supplement{Dust: f.Dust}
}

func (t *Tables) Grant(d *Ledger, s *Supplement) error {
	if s.Item != nil {
		if err := t.CheckItems([]Jade{*s.Item}); err != nil {
			return err
		}
		*s.Item = d.add(*s.Item)
	}
	d.Dust += s.Dust
	return nil
}

// Fill only free sockets. Moving gear or replacing a worn item remains an
// explicit equip action, even if a second device changed the bag meanwhile.
func (d *Ledger) fitSet(id, set, slots int) bool {
	changed := false
	for slot := range slots {
		var best *Jade
		for i := range d.Bag {
			x := &d.Bag[i]
			if x.Slot != slot {
				continue
			}
			if x.Owner == id {
				best = nil
				break
			}
			if x.Owner == 0 && x.Set == set && (best == nil || x.Grade > best.Grade || x.Grade == best.Grade && x.Level > best.Level) {
				best = x
			}
		}
		if best != nil {
			best.Owner = id
			changed = true
		}
	}
	return changed
}
