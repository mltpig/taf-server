package roster

import (
	"crypto/rand"
	"errors"
	"math/big"
	"slices"
)

type Action struct {
	Op    string `json:"op"`
	ID    int    `json:"id"`
	From  int    `json:"from"`
	Count int    `json:"count"`
}

type Result struct {
	Kind   string `json:"kind"`
	ID     int    `json:"id"`
	Amount int    `json:"amount"`
}

func (a Action) Valid() bool {
	switch a.Op {
	case "signin":
		return a.ID == 0 && a.From == 0 && a.Count == 0
	case "draw":
		return a.ID == 0 && a.From == 0 && (a.Count == 1 || a.Count == config.Batch)
	case "wish", "choose", "compose":
		return slices.Contains(config.Pool, a.ID) && a.From == 0 && a.Count == 0
	case "assign":
		return slices.Contains(config.Pool, a.ID) && a.From == 0 && a.Count > 0
	case "train":
		return slices.Contains(config.Pool, a.ID) && a.From == 0 && (a.Count == 0 || a.Count == 1)
	case "exchange":
		return slices.Contains(config.Pool, a.ID) && slices.Contains(config.Pool, a.From) && a.ID != a.From && a.Count > 0
	}
	return false
}

func (p *Profile) card(id int) Result {
	h := p.Heroes[id]
	if h.Stars == 0 {
		h.Stars = 1
		p.Heroes[id] = h
		return Result{"card", id, 1}
	}
	h.Shards += config.Duplicate
	p.Heroes[id] = h
	return Result{"duplicate", id, config.Duplicate}
}

func (p *Profile) shards(id, n int) Result {
	h := p.Heroes[id]
	h.Shards += n
	p.Heroes[id] = h
	return Result{"shard", id, n}
}

// drawOne uses a lifetime counter. A randomly obtained card does not reset
// either milestone. Pending choices never spend another ticket.
func (p *Profile) drawOne(roll func(int) int, results []Result) []Result {
	p.Draws++
	p.Tickets--
	if p.Draws%config.Batch == 0 {
		if p.Draws == config.Batch || p.Draws%config.ChoiceEvery == 0 {
			p.Choices++
			if p.Draws == config.Batch {
				p.FirstChoice = true
			}
			results = append(results, Result{"choice", 0, 1})
		} else {
			results = append(results, p.card(config.Pool[roll(len(config.Pool))]))
		}
		p.Wishes++
		return append(results, Result{"wish", 0, 1})
	}
	id := config.Pool[roll(len(config.Pool))]
	v := roll(100)
	switch {
	case v < config.CardPct:
		return append(results, p.card(id))
	case v < config.CardPct+config.LargePct:
		return append(results, p.shards(id, config.LargeShards))
	default:
		return append(results, p.shards(id, config.SmallShards))
	}
}

func (p *Profile) Apply(a Action) ([]Result, error) {
	// crypto/rand.Int uses rejection sampling so all pool entries have the
	// same chance. Never use a client seed or disclose the next roll.
	var randomErr error
	results, err := p.apply(a, func(n int) int {
		x, e := rand.Int(rand.Reader, big.NewInt(int64(n)))
		if e != nil {
			randomErr = e
			return 0
		}
		return int(x.Int64())
	})
	if randomErr != nil {
		return nil, randomErr
	}
	return results, err
}

type Conflict string

func (e Conflict) Error() string { return string(e) }

func (p *Profile) apply(a Action, roll func(int) int) ([]Result, error) {
	if !a.Valid() {
		return nil, errors.New("roster: invalid operation")
	}
	h := p.Heroes[a.ID]
	var results []Result
	switch a.Op {
	case "signin":
		ids := p.missing(false)
		if p.Signin != 0 || len(ids) == 0 {
			return nil, Conflict("签到侠客已领取或已集齐")
		}
		p.Signin = ids[roll(len(ids))]
		results = append(results, p.card(p.Signin))
	case "draw":
		if p.Tickets < a.Count {
			return nil, Conflict("招募帖不足")
		}
		for range a.Count {
			results = p.drawOne(roll, results)
		}
	case "choose":
		if p.Choices < 1 {
			return nil, Conflict("没有待选侠客")
		}
		if p.FirstChoice && !slices.Contains(p.missing(true), a.ID) {
			return nil, Conflict("请先选一名未招募且碎片不足合成的侠客")
		}
		p.Choices--
		p.FirstChoice = false
		results = append(results, p.card(a.ID))
	case "wish":
		if p.Wishes < 1 {
			return nil, Conflict("没有待选心愿")
		}
		p.Wishes--
		results = append(results, p.shards(a.ID, config.WishShards))
	case "assign":
		if !p.Owns(a.ID) {
			return nil, Conflict("只能给已招募的侠客分配碎片")
		}
		if a.Count > p.TrainingShards {
			return nil, Conflict("历练自选碎片不足")
		}
		p.TrainingShards -= a.Count
		results = append(results, p.shards(a.ID, a.Count))
	case "compose":
		if h.Stars != 0 || h.Shards < config.Compose {
			return nil, Conflict("已拥有该侠客或同名碎片不足")
		}
		h.Shards -= config.Compose
		p.Heroes[a.ID] = h
		results = append(results, p.card(a.ID))
	case "train":
		if h.Stars == 0 {
			return nil, Conflict("请先招募这位侠客")
		}
		if h.Stars > len(config.Costs) {
			return nil, Conflict("侠客已满星")
		}
		n := 0
		for h.Stars <= len(config.Costs) && h.Shards >= config.Costs[h.Stars-1] {
			h.Shards -= config.Costs[h.Stars-1]
			h.Step++
			n++
			if h.Step == config.Steps {
				h.Stars++
				h.Step = 0
			}
			if a.Count == 1 {
				break
			}
		}
		if n == 0 {
			return nil, Conflict("同名碎片不足")
		}
		p.Heroes[a.ID] = h
		results = append(results, Result{"train", a.ID, n})
	case "exchange":
		src := p.Heroes[a.From]
		if src.Stars != len(config.Costs)+1 || h.Stars > len(config.Costs) || a.Count > src.Shards/config.Exchange {
			return nil, Conflict("请检查满星余片和兑换目标")
		}
		src.Shards -= config.Exchange * a.Count
		p.Heroes[a.From] = src
		h.Shards += a.Count
		p.Heroes[a.ID] = h
		results = append(results, Result{"exchange", a.ID, a.Count})
	}
	p.refresh()
	return results, nil
}
