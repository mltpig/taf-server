package pvp

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Only automatic story and rematch load species skills. A zero skill in a
// saved board is a pre-skill fight and must not be rebound on restore.
type beastSkill struct {
	Area, Effect, Hint                               string
	Targets, PrimaryPct, SplashPct, Value, Threshold int
}

type BeastSkillInfo struct {
	Name    string `json:"name"`
	Hint    string `json:"hint"`
	Targets int    `json:"targets"`
}

func (b storyBeast) info() BeastSkillInfo {
	if b.Skill.Targets == 0 {
		return BeastSkillInfo{}
	}
	return BeastSkillInfo{Name: b.Ultimate, Hint: b.Skill.Hint, Targets: b.Skill.Targets}
}

func readBeastSkills(read func(string, any) error, beasts []storyBeast) error {
	var rows []struct {
		ID int
		beastSkill
	}
	if err := read("tbbeastskill", &rows); err != nil {
		return err
	}
	if len(rows) != len(beasts) {
		return fmt.Errorf("expected %d beast skills, got %d", len(beasts), len(rows))
	}
	for _, row := range rows {
		id, k := row.ID, row.beastSkill
		if id < 0 || id >= len(beasts) || beasts[id].Skill.Targets != 0 {
			return fmt.Errorf("invalid or duplicate skill ID %d", id)
		}
		k.Hint = strings.NewReplacer("{value}", strconv.Itoa(k.Value), "{threshold}", strconv.Itoa(k.Threshold), "{targets}", strconv.Itoa(k.Targets)).Replace(k.Hint)
		if err := k.validate(); err != nil {
			return fmt.Errorf("skill %d: %w", id, err)
		}
		beasts[id].Skill = k
	}
	return nil
}

func (k beastSkill) validate() error {
	if strings.TrimSpace(k.Hint) == "" || strings.ContainsAny(k.Hint, "{}|") {
		return fmt.Errorf("invalid beast skill hint")
	}
	if k.Area != "single" {
		switch k.Area {
		case "lane", "rank":
			if k.Targets > width {
				return fmt.Errorf("too many aligned targets")
			}
		case "all":
			if k.Targets != teamSize {
				return fmt.Errorf("incomplete full-party attack")
			}
		case "weak", "swift", "cross":
		default:
			return fmt.Errorf("invalid spread %q", k.Area)
		}
		if k.Targets < 2 || k.Targets > teamSize || k.PrimaryPct < 1 || k.PrimaryPct > 100 || k.SplashPct < 1 || k.SplashPct > k.PrimaryPct ||
			k.PrimaryPct+k.SplashPct*(k.Targets-1) > 200 {
			return fmt.Errorf("invalid spread damage")
		}
		switch k.Effect {
		case "spread":
			if k.Value != 0 || k.Threshold != 0 {
				return fmt.Errorf("unexpected spread parameter")
			}
			return nil
		case "fall", "quill", "leech", "surge":
		default:
			return fmt.Errorf("invalid group effect %q", k.Effect)
		}
	} else if k.Targets != 1 || k.PrimaryPct != 100 || k.SplashPct != 0 || k.Effect == "quill" || k.Effect == "surge" || k.Effect == "fall" {
		return fmt.Errorf("invalid single target skill")
	}
	limit, threshold := 100, 0
	switch k.Effect {
	case "execute", "desperate", "charged", "torrent", "fall":
		threshold = 100
	case "swift":
		threshold = 1000
	case "cluster":
		threshold = teamSize - 1
	case "cover", "fortify", "mend":
		limit = 10000
	case "crush", "night", "opening", "front", "pierce", "repeat", "retort", "mirror", "lonely", "corner", "parity", "pristine", "slow", "flank", "ambush", "backwash",
		"shell", "leech", "renew", "feast", "steal", "gulp", "siphon", "surge", "quill", "chorus", "rally", "drain", "bind", "plague", "resound":
	default:
		return fmt.Errorf("unknown beast skill %q", k.Effect)
	}
	if k.Value <= 0 || k.Value > limit || k.Threshold < 0 || k.Threshold > threshold || (threshold > 0) != (k.Threshold > 0) {
		return fmt.Errorf("invalid %s parameters", k.Effect)
	}
	return nil
}

func (s storyTurn) beastIndex(actor int) int {
	return slices.Index(s.Foes[:], -1-actor)
}

func (s storyTurn) beastSkill(actor int) beastSkill {
	if i := s.beastIndex(actor); i >= 0 {
		return s.Beasts[i].Skill
	}
	return beastSkill{}
}

// Last round's resolved targets, including secondary hits. Pure shield
// absorption is not an injury. An actor of zero means any attacker.
func (s storyTurn) woundedBy(target, actor int) bool {
	for _, e := range s.previous().Events {
		if e.Target == target && (actor == 0 || e.Hero == actor) && slices.ContainsFunc(e.Hits, injured) {
			return true
		}
	}
	return false
}

// Evaluate once, before any hit in the cast spends rage or removes a shield.
func (k beastSkill) boost(s storyTurn, a Attack) bool {
	if k.Targets != 1 {
		return false
	}
	u, t := s.b.unit(a.Hero), s.b.unit(a.Target)
	switch k.Effect {
	case "execute":
		return t.HP*100 <= t.MaxHP*k.Threshold
	case "desperate":
		return u.HP*100 <= u.MaxHP*k.Threshold
	case "crush":
		return t.Shield > 0 || t.Rage == s.b.RageMax
	case "swift":
		return t.Speed >= k.Threshold
	case "slow":
		return t.Speed < u.Speed
	case "night":
		return s.b.Round%2 == 0
	case "opening":
		return t.HP == t.MaxHP
	case "pristine":
		return u.HP == u.MaxHP
	case "front":
		return t.Cell%width == width-1
	case "cluster":
		return s.neighbors(t) >= k.Threshold
	case "lonely":
		return s.neighbors(t) == 0
	case "pierce":
		return u.SameLane(*t)
	case "repeat":
		return s.woundedBy(t.ID, u.ID)
	case "retort":
		return s.woundedBy(u.ID, t.ID)
	case "charged":
		return t.Rage >= k.Threshold
	case "mirror":
		return u.Cell == t.Cell
	case "corner":
		return corner(t.Cell)
	case "parity":
		return t.Ranged == (s.b.Round%2 == 1)
	case "flank":
		return t.Cell/width != 1
	case "ambush":
		return !s.woundedBy(t.ID, 0)
	case "backwash":
		return t.Cell%width == 0
	}
	return false
}

// Secondary effects occur once per cast, before the defending field reacts.
// The frame carries the exact, clamped deltas and the final board, so clients
// neither recalculate effects nor award rage per animation hit.
func (s storyTurn) finishBeast(k beastSkill, actor, target *Unit, casts []Attack, record func(int, int, int, string, int, int)) {
	a := casts[0]
	gain := func(u *Unit, v int) int {
		if u.HP <= 0 {
			return 0
		}
		old := u.Rage
		s.rage(u, v)
		delta := u.Rage - old
		if delta != 0 {
			reason := "beastRage"
			if delta < 0 {
				reason = "beastDrain"
			}
			record(1, actor.ID, u.ID, reason, delta, 0)
		}
		return delta
	}
	heal := func(u *Unit, v int) {
		if u == nil || u.HP <= 0 {
			return
		}
		if n := min(v, u.MaxHP-u.HP); n > 0 {
			u.HP += n
			record(1, actor.ID, u.ID, "beastHeal", n, 0)
		}
	}
	ward := func(u *Unit) {
		u.Shield += k.Value
		record(1, actor.ID, u.ID, "beastWard", k.Value, 0)
	}
	switch k.Effect {
	case "mend", "cover", "rally":
		friends := slices.DeleteFunc(s.living(1), func(u *Unit) bool { return u == actor || k.Effect == "rally" && u.Rage >= s.b.RageMax })
		if k.Effect == "rally" {
			if u := highest(friends, func(u *Unit) int { return u.Rage }); u != nil {
				gain(u, k.Value)
			}
		} else if u := highest(friends, func(u *Unit) int { return u.MaxHP - u.HP }); u != nil {
			if k.Effect == "cover" {
				ward(u)
			} else {
				heal(u, k.Value)
			}
		}
	case "renew", "chorus", "fortify":
		for _, u := range s.living(1) {
			if u == actor && k.Effect != "fortify" {
				continue
			}
			if k.Effect == "renew" {
				heal(u, u.MaxHP*k.Value/100)
			} else if u.SameLane(*actor) {
				if k.Effect == "chorus" {
					gain(u, k.Value)
				} else {
					ward(u)
				}
			}
		}
	case "shell":
		heal(actor, (actor.MaxHP-actor.HP)*k.Value/100)
	case "feast":
		if target.HP == 0 {
			heal(actor, actor.MaxHP*k.Value/100)
		}
	case "leech", "surge", "quill", "fall":
		loss, injuredCount := 0, 0
		for i, hit := range casts {
			n := directLoss(hit)
			if n == 0 {
				continue
			}
			loss += n
			injuredCount++
			u := s.b.unit(hit.Target)
			if k.Effect == "quill" && i > 0 || k.Effect == "fall" && u.HP*100 <= u.MaxHP*k.Threshold {
				gain(u, -k.Value)
			}
		}
		if k.Effect == "leech" {
			heal(actor, loss*k.Value/100)
		}
		if k.Effect == "surge" {
			gain(actor, injuredCount*k.Value)
		}
	case "drain", "steal", "siphon", "gulp", "torrent", "bind", "plague", "resound":
		if directLoss(a) == 0 {
			return
		}
		switch k.Effect {
		case "gulp":
			heal(actor, actor.MaxHP*k.Value/100)
		case "steal", "siphon":
			victim := target
			if k.Effect == "siphon" {
				victim = highest(s.living(0), func(u *Unit) int { return u.Rage })
				if victim == nil {
					return
				}
			}
			drained := -gain(victim, -min(k.Value, s.b.RageMax-actor.Rage))
			gain(actor, drained)
		case "drain":
			gain(target, -k.Value)
		case "torrent":
			if target.HP*100 <= target.MaxHP*k.Threshold {
				gain(target, -k.Value)
			}
		case "bind":
			if s.woundedBy(target.ID, actor.ID) {
				gain(target, -k.Value)
			}
		case "plague":
			for _, u := range s.living(0) {
				if abs(u.Cell/width-target.Cell/width)+abs(u.Cell%width-target.Cell%width) <= 1 {
					gain(u, -k.Value)
				}
			}
		case "resound":
			if s.resonanceCount() > 0 {
				gain(actor, k.Value)
			}
		}
	}
}
