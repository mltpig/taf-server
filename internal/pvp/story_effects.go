package pvp

import "slices"

func (s storyTurn) previous() *Round {
	if n := len(s.b.Rounds); n > 0 {
		return &s.b.Rounds[n-1]
	}
	return &Round{}
}

func (s storyTurn) rage(u *Unit, delta int) {
	u.Rage += s.r.rageDelta(u, delta)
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

// Hit counts can differ between casts, especially in equipped rematches.
// Count wounded companions once, even if several attacks hit the same one.
func (s storyTurn) woundedCompanions() int {
	wounded := map[int]bool{}
	for _, e := range s.previous().Events {
		if e.Target < 0 && e.Target != s.lord.ID && slices.ContainsFunc(e.Hits, injured) {
			wounded[e.Target] = true
		}
	}
	return len(wounded)
}

func corner(cell int) bool { return cell/width != 1 && cell%width != 1 }

func (s storyTurn) neighbors(unit *Unit) int {
	n, c := 0, unit.Cell
	for _, u := range s.living(side(unit.ID)) {
		if abs(c/width-u.Cell/width)+abs(c%width-u.Cell%width) == 1 {
			n++
		}
	}
	return n
}

// Only the configured mechanism selects effects, independent of map order.
func (s storyTurn) open() {
	if s.r.Lab != nil && (s.Key == "chime" || s.Key == "drought" || s.Key == "insight") {
		return
	}
	b, l := s.b, s.lord
	switch s.Key {
	case "rain", "grainWard": // 谷雨
		if l.HP == 0 {
			return
		}
		friends := slices.DeleteFunc(s.living(1), func(u *Unit) bool { return u == l || u.HP == u.MaxHP })
		if ally := highest(friends, func(u *Unit) int { return u.MaxHP - u.HP }); ally != nil {
			ally.Shield += s.Ward
		}
	case "valor", "reckless": // 孤勇
		if l.HP > 0 {
			s.rage(l, (teamSize-len(s.living(1)))*s.Rage)
		}
	case "breakDrum": // 破鼓
		if l.HP == 0 || b.Round%s.Period != 0 || s.drumBroken() {
			return
		}
		fallthrough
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
	case "wail":
		if s.r.Lab != nil {
			s.rosterWail()
			return
		} // 凶鸣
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
			l.Rage = max(l.Rage, b.RageMax)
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
	case "scorch": // 四目
		for _, u := range s.living(0) {
			if corner(u.Cell) {
				s.rage(u, -s.Rage)
			} else if u.Cell == width*width/2 {
				s.rage(u, s.Rage)
			}
		}
	case "virtues": // 五德
		if allies := s.living(1); len(allies) == teamSize {
			for _, u := range allies {
				u.Shield += s.Ward
			}
		}
	case "quills", "thunderclap": // 逆刺与腹鼓按出手计算，不按段数
		if l.HP == 0 {
			return
		}
		for _, e := range s.previous().Events {
			if e.Target != l.ID || !slices.ContainsFunc(e.Hits, injured) {
				continue
			}
			if s.Key == "thunderclap" {
				s.rage(l, s.Rage)
			} else if u := b.unit(e.Hero); e.Kind == "normal" && u != nil && u.HP > 0 {
				s.rage(u, -s.Rage)
			}
		}
	case "siphon": // 卷怒
		if u := highest(s.living(0), func(u *Unit) int { return u.Rage }); l.HP > 0 && u != nil {
			amount := s.r.rageDelta(l, min(s.Rage, u.Rage))
			s.rage(u, -amount)
			s.rage(l, amount)
		}
	case "chime": // 磬震
		count := 0
		for _, e := range s.previous().Events {
			if e.Hero > 0 && e.Kind == "ultimate" {
				count++
			}
		}
		if count >= 2 {
			b.Mana[0] = max(0, b.Mana[0]-s.Mana)
		}
	case "highland": // 高岸
		for _, u := range s.living(0) {
			if corner(u.Cell) {
				u.Shield += s.Ward
			}
		}
	case "calamities": // 五残的第二、四轮先结算怒气，其他轮在伤害阶段生效
		switch b.Round % 5 {
		case 2:
			for _, u := range s.living(0) {
				if u.Cell%width == 1 {
					s.rage(u, -s.Rage)
				}
			}
		case 4:
			for _, u := range s.living(1) {
				s.rage(u, s.Rage)
			}
		}
	default:
		s.patternOpen()
	}
}

// A multi-hit cast or an extra jade hit still counts as one attacker.
// Hits fully absorbed by a shield do not silence the drum.
func (s storyTurn) drumBroken() bool {
	attackers := map[int]bool{}
	for _, e := range s.previous().Events {
		if e.Hero > 0 && e.Target == s.lord.ID && slices.ContainsFunc(e.Hits, injured) {
			attackers[e.Hero] = true
		}
	}
	return len(attackers) >= s.Quorum
}

func (s storyTurn) winded() bool {
	e := actionOf(s.previous().Events, s.lord.ID)
	return e != nil && e.Kind == "ultimate"
}

func (s storyTurn) reveal(o Order) {
	b, l := s.b, s.lord
	switch s.Key {
	case "wrath": // 嗔战
		if l.HP > 0 && s.r.skill(o.Skill).Mode == "focus" {
			s.rage(l, s.Rage)
		}
	case "muster": // 征鼓
		if l.HP > 0 && s.r.skill(o.Skill).Mode == "charge" {
			for _, u := range s.living(1) {
				s.rage(u, s.Rage)
			}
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
			l.Rage = max(l.Rage, b.RageMax)
		}
	}
}

// Focusing and guarding are resolved before a lord's personal preference.
func (s storyTurn) prefer(fallback *Unit) *Unit {
	switch s.Key {
	case "weakest": // 寻隙
		return highest(s.living(0), func(u *Unit) int { return -u.HP })
	case "hunt", "stalk": // 猎影
		back := slices.DeleteFunc(s.living(0), func(u *Unit) bool { return u.Cell%width != 0 })
		if len(back) > 0 {
			return highest(back, func(u *Unit) int { return u.Speed })
		}
	case "coil": // 绞缠
		if e := actionOf(s.previous().Events, s.lord.ID); e != nil && slices.ContainsFunc(e.Hits, injured) {
			if u := s.b.unit(e.Target); u != nil && u.HP > 0 {
				return u
			}
		}
	case "talon": // 折骨
		return highest(s.living(0), func(u *Unit) int { return -u.Speed })
	case "summons":
		if s.r.Lab != nil {
			return fallback
		} // 闻叱
		o := s.previous().Orders[0]
		if mode := s.r.skill(o.Skill).Mode; mode == "ward" || mode == "charge" {
			if u := s.b.unit(o.Target); u != nil && u.HP > 0 {
				return u
			}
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
	return s.patternPrefer(fallback)
}

// Return a percentage, so modifiers, guard and passive effects round once.
func (s storyTurn) damage(actor, target *Unit, ultimate bool) int {
	b, l := s.b, s.lord
	switch s.Key {
	case "grainWard":
		if target.ID < 0 && target.Shield > 0 && actor.SameLane(*target) {
			return 100 + s.Pct
		}
	case "reckless":
		if (actor == l || target == l) && l.HP*100 <= l.MaxHP*s.HPPct {
			return 100 + s.Pct
		}
	case "stalk":
		if target == l && s.prefer(nil) == nil {
			return 100 + s.Pct
		}
	case "winded":
		if target == l && s.winded() {
			return 100 + s.Pct
		}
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
			return 100 - s.neighbors(l)*s.Pct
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
	case "eclipse":
		if s.r.Lab != nil {
			return 100
		} // 食月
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
	case "coil":
		if actor == l && target == s.prefer(nil) {
			return 100 + s.Pct
		}
	case "tether": // 缚心
		if actor.ID > 0 && s.neighbors(actor) >= 2 {
			return 100 - s.Pct
		}
	case "twins": // 两仪
		if target == l && actor.Ranged == (b.Round%2 == 0) {
			return 100 - s.Pct
		}
	case "virtues":
		if target.ID < 0 && l.HP > 0 && len(s.living(1)) < teamSize {
			return 100 + s.Pct
		}
	case "harvest": // 大穰
		if l.HP > 0 && actor.ID < 0 && actor.HP == actor.MaxHP {
			return 100 + s.Pct
		}
	case "talon":
		if actor == l && target.Shield == 0 {
			return 100 + s.Pct
		}
	case "flanks": // 巡圃
		if target == l {
			var lanes [width]bool
			for _, u := range s.living(1) {
				lanes[u.Cell/width] = true
			}
			if lanes[0] && lanes[width-1] {
				return 100 - s.Pct
			}
			return 100 + s.AltPct
		}
	case "ambush": // 雪伏
		if actor == l && target.HP == target.MaxHP {
			return 100 + s.Pct
		}
		if target == l && actor.Speed < l.Speed {
			return 100 + s.AltPct
		}
	case "streams": // 分流
		if actor == l {
			return 100 - s.woundedCompanions()*s.Pct
		}
	case "blight": // 疫痕
		if actor.ID > 0 {
			for _, e := range s.previous().Events {
				if e.Target == actor.ID && e.Kind == "normal" && slices.ContainsFunc(e.Hits, injured) {
					return 100 - s.Pct
				}
			}
		}
	case "highland":
		if target.ID > 0 && !corner(target.Cell) {
			return 100 + s.Pct
		}
	case "dragons": // 驭龙，阵主后的两席依次掌攻、守
		if actor == l && b.unit(-1-s.Foes[1]).HP > 0 {
			return 100 + s.Pct
		}
		if target == l && b.unit(-1-s.Foes[2]).HP > 0 {
			return 100 - s.AltPct
		}
	case "calamities":
		switch b.Round % 5 {
		case 1, 3:
			if target.ID > 0 && target.Cell%width == 3-b.Round%5 {
				return 100 + s.Pct
			}
		case 0:
			if target.ID < 0 {
				return 100 + s.AltPct
			}
		}
	}
	return s.patternDamage(actor, target)
}
