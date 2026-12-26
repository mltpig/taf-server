package pvp

import "slices"

func (s storyTurn) previous() *Round {
	if n := len(s.b.Rounds); n > 0 {
		return &s.b.Rounds[n-1]
	}
	return &Round{}
}

func (s storyTurn) rage(u *Unit, delta int) {
	u.Rage = min(s.b.RageMax, max(0, u.Rage+delta))
}

// Some effects use the highest score with ties by board index, distinct from
// the tie break by displayed seat in initiative and order selection.
func highest(units []*Unit, score func(*Unit) int) *Unit {
	var best *Unit
	for _, u := range units {
		if best == nil || score(u) > score(best) || score(u) == score(best) && u.Cell < best.Cell {
			best = u
		}
	}
	return best
}

func (s storyTurn) living(seat int) []*Unit {
	units := make([]*Unit, 0, teamSize)
	for i := range s.b.Units {
		u := &s.b.Units[i]
		if u.HP > 0 && side(u.ID) == seat {
			units = append(units, u)
		}
	}
	return units
}

func injured(h Hit) bool { return h.Damage > 0 }
func fatal(h Hit) bool   { return h.HP == 0 }

// Only the configured mechanism selects effects, independent of map order.
func (s storyTurn) open() {
	b, l := s.b, s.lord
	switch s.Key {
	case "rain": // 谷雨
		if l.HP == 0 {
			return
		}
		friends := slices.DeleteFunc(s.living(1), func(u *Unit) bool { return u == l || u.HP == u.MaxHP })
		if ally := highest(friends, func(u *Unit) int { return u.MaxHP - u.HP }); ally != nil {
			ally.Shield += s.Ward
		}
	case "valor": // 孤勇
		if l.HP > 0 {
			s.rage(l, (teamSize-len(s.living(1)))*s.Rage)
		}
	case "drum": // 雷鼓
		if b.Round%s.Period == 0 {
			for _, u := range s.living(1) {
				s.rage(u, s.Rage)
			}
		}
	case "tide": // 逆流
		for _, u := range s.living(0) {
			s.rage(u, (1-u.Cell%width)*s.Rage)
		}
	case "cry": // 啼魂
		if fast := highest(s.living(0), func(u *Unit) int { return u.Speed }); l.HP > 0 && fast != nil {
			s.rage(fast, -s.Rage)
		}
	case "poison": // 余毒
		for _, u := range s.living(0) {
			for _, e := range s.previous().Events {
				if e.Target == u.ID && e.Kind == "ultimate" && slices.ContainsFunc(e.Hits, injured) {
					s.rage(u, -s.Rage)
					break
				}
			}
		}
	case "chorus": // 和鸣
		if l.HP == 0 {
			return
		}
		for _, u := range s.living(1) {
			if u != l && u.Cell/width == l.Cell/width {
				s.rage(u, s.Rage)
			}
		}
	case "drought": // 大旱
		if b.Round >= s.Period {
			b.Mana[0] = min(s.Mana, b.Mana[0])
		}
	case "wail": // 凶鸣
		for _, e := range s.previous().Events {
			if e.Target < 0 && slices.ContainsFunc(e.Hits, fatal) {
				for _, u := range s.living(0) {
					s.rage(u, -s.Rage)
				}
				break
			}
		}
	case "devour": // 贪食
		if e := actionOf(s.previous().Events, l.ID); l.HP > 0 && e != nil && slices.ContainsFunc(e.Hits, fatal) {
			l.Rage = b.RageMax
		}
	case "swap": // 乱步
		heroes := s.living(0)
		if len(heroes) < 2 {
			return
		}
		fast := highest(heroes, func(u *Unit) int { return u.Speed })
		slow := highest(heroes, func(u *Unit) int { return -u.Speed })
		fast.Speed, slow.Speed = slow.Speed, fast.Speed
	case "insight": // 洞察
		order := s.previous().Orders[0]
		if s.r.skill(order.Skill).Mode == "focus" {
			if t := b.unit(order.Target); t != nil && t.HP > 0 {
				t.Shield += s.Ward
			}
		}
	case "storm": // 风雷雨
		for _, u := range s.living(1) {
			switch b.Round % 3 {
			case 1:
				u.Shield += s.Ward
			case 2:
				s.rage(u, s.Rage)
			}
		}
	}
}

func (s storyTurn) reveal(o Order) {
	b, l := s.b, s.lord
	switch s.Key {
	case "wrath": // 嗔战
		if l.HP > 0 && s.r.skill(o.Skill).Mode == "focus" {
			s.rage(l, s.Rage)
		}
	case "spring": // 潮生
		if o.Skill == 0 {
			b.Mana[0] = min(b.ManaMax, b.Mana[0]+s.Mana)
		}
	case "swallow": // 吞灵
		if l.HP > 0 && b.Round%s.Period == 0 && b.Mana[0] >= s.Mana {
			b.Mana[0] -= s.Mana
			s.rage(l, s.Rage)
		}
	case "repeat": // 识令
		if l.HP > 0 && o.Skill != 0 && s.previous().Orders[0].Skill == o.Skill {
			l.Rage = b.RageMax
		}
	}
}

// Focusing and guarding are resolved before a lord's personal preference.
func (s storyTurn) prefer(fallback *Unit) *Unit {
	switch s.Key {
	case "weakest": // 寻隙
		return highest(s.living(0), func(u *Unit) int { return -u.HP })
	case "hunt": // 猎影
		back := slices.DeleteFunc(s.living(0), func(u *Unit) bool { return u.Cell%width != 0 })
		if len(back) > 0 {
			return highest(back, func(u *Unit) int { return u.Speed })
		}
	case "echo": // 回声
		for _, e := range slices.Backward(s.previous().Events) {
			if e.Target == s.lord.ID && slices.ContainsFunc(e.Hits, injured) {
				if u := s.b.unit(e.Hero); u != nil && u.HP > 0 {
					return u
				}
			}
		}
	}
	return fallback
}

// Return a percentage, so modifiers, guard and passive effects round once.
func (s storyTurn) damage(actor, target *Unit, ultimate bool) int {
	b, l := s.b, s.lord
	switch s.Key {
	case "fire": // 火雨
		if b.Round%s.Period == 0 && target.ID > 0 && target.Cell%width == 0 {
			return 100 + s.Pct
		}
	case "armor": // 藏甲
		if target == l {
			if ultimate {
				return 100 + s.AltPct
			}
			return 100 - s.Pct
		}
	case "dayNight": // 昼夜
		if actor.ID > 0 && actor.Ranged == (b.Round%2 == 0) {
			return 100 + s.Pct
		}
	case "stone": // 聚石
		if target == l {
			return 100 - s.neighbors()*s.Pct
		}
	case "barrier": // 借盾
		if actor.ID > 0 && actor.Shield > 0 {
			return 100 + s.Pct
		}
	case "wounded": // 逐伤
		if target.ID > 0 && target.HP*100 <= target.MaxHP*s.HPPct {
			return 100 + s.Pct
		}
	case "refraction": // 折光
		if target == l {
			if actor.Cell/width == target.Cell/width {
				return 100 + s.Pct
			}
			return 100 - s.AltPct
		}
	case "eclipse": // 食月
		if actor.ID > 0 && ultimate && b.Mana[0] == 0 {
			return 100 - s.Pct
		}
	case "flood": // 涨水
		if target.ID > 0 && target.Cell/width == (b.Round-1)%width {
			return 100 + s.Pct
		}
	case "gate": // 守门
		if l.HP > 0 && ultimate && target.ID < 0 && target != l {
			return 100 - s.Pct
		}
	case "storm": // 风雷雨
		if b.Round%3 == 0 && target.ID < 0 {
			return 100 + s.Pct
		}
	}
	return 100
}
