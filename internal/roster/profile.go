package roster

import (
	"errors"
	"slices"
)

type Hero struct {
	ID      int `json:"id"`
	Stars   int `json:"stars"`
	Step    int `json:"step"`
	Shards  int `json:"shards"`
	BonusBP int `json:"bonusBP"`
	Talent  int `json:"talent"`
}

type Profile struct {
	Rev            int          `json:"rev"`
	Tickets        int          `json:"tickets"`
	Draws          int          `json:"draws"`
	Choices        int          `json:"choices"`
	FirstChoice    bool         `json:"firstChoice"`
	Wishes         int          `json:"wishes"`
	TrainingShards int          `json:"trainingShards"`
	Pills          int          `json:"pills"`
	Signin         int          `json:"signin"`
	Counted        int          `json:"counted"`
	First          bool         `json:"first"`
	Heroes         map[int]Hero `json:"heroes"`
	Week           string       `json:"week"`
	Weekly         []int        `json:"weekly"`
	Paid           []bool       `json:"paid"`
	WeekDone       bool         `json:"weekDone"`
}

func New() *Profile {
	p := &Profile{Tickets: config.InitialTickets, Heroes: make(map[int]Hero, len(config.Pool))}
	for _, id := range config.Pool {
		h := Hero{ID: id}
		if slices.Contains(config.Starters, id) {
			h.Stars = 1
		}
		p.Heroes[id] = h
	}
	p.refresh()
	return p
}

func (p *Profile) Owns(id int) bool { return p.Heroes[id].Stars > 0 }
func (p *Profile) Count() int {
	n := 0
	for _, id := range config.Pool {
		if p.Owns(id) {
			n++
		}
	}
	return n
}
func (p *Profile) BonusBP(id int) int {
	h := p.Heroes[id]
	if h.Stars == 0 {
		return 0
	}
	return ((h.Stars-1)*config.Steps + h.Step) * config.StepBP
}

func (p *Profile) TalentRage(id int) int {
	h := p.Heroes[id]
	if h.Stars == 0 || h.Talent == 0 {
		return 0
	}
	return config.Talents[h.Talent-1].Rage
}

func (p *Profile) StorySupport() []int { return slices.Clone(config.StorySupport) }
func (p *Profile) StoryBorrow() int    { return config.StoryBorrow }

// Team preserves owned preferred positions. Fill vacancies in table order,
// without treating temporary story support as permanent ownership.
func (p *Profile) Team(preferred []int) []int {
	if p.Count() < teamSize {
		return nil
	}
	team := make([]int, teamSize)
	// Two recruited mediums cannot fill two different seats. A partial squad
	// remains a template until there are enough distinct eligible recruits.
	medium := false
	place := func(i, id int) {
		if !p.Owns(id) || slices.Contains(team, id) {
			return
		}
		if slices.Contains(config.Mediums, id) {
			if medium {
				return
			}
			medium = true
		}
		team[i] = id
	}
	for i, id := range preferred {
		if i >= teamSize {
			break
		}
		place(i, id)
	}
	for _, id := range config.Pool {
		if empty := slices.Index(team, 0); empty < 0 {
			break
		} else {
			place(empty, id)
		}
	}
	if slices.Contains(team, 0) {
		return nil
	}
	return team
}

func (p *Profile) GrantFirst(cleared int) bool {
	if p.First || cleared < config.FirstStage {
		return false
	}
	p.First = true
	p.Tickets += config.FirstTickets
	return true
}

func (p *Profile) refresh() {
	p.Counted = p.Count()
	if p.Counted == len(config.Pool) && p.Signin == 0 {
		p.Signin = -1
	}
	if p.FirstChoice && len(p.missing(true)) == 0 {
		p.FirstChoice = false
	}
	for id, h := range p.Heroes {
		h.BonusBP = p.BonusBP(id)
		p.Heroes[id] = h
	}
}

// Restore re-derives displayed totals. A newly published hero starts unowned.
func (p *Profile) Restore() error {
	if p.Rev < 1 || p.Tickets < 0 || p.Draws < 0 || p.Choices < 0 || p.Wishes < 0 || p.TrainingShards < 0 || p.Pills < 0 || p.Heroes == nil || p.FirstChoice && p.Choices == 0 {
		return errors.New("roster: invalid saved account")
	}
	for id, h := range p.Heroes {
		if !slices.Contains(config.Pool, id) || h.ID != id || h.Shards < 0 || h.Stars < 0 || h.Stars > len(config.Costs)+1 || h.Step < 0 || h.Step >= config.Steps ||
			(h.Stars == 0 || h.Stars > len(config.Costs)) && h.Step != 0 ||
			h.Talent < 0 || h.Talent > len(config.Talents) || h.Talent > 0 && h.Stars < config.Talents[h.Talent-1].Stars {
			return errors.New("roster: invalid saved hero")
		}
	}
	for _, id := range config.Pool {
		if _, ok := p.Heroes[id]; !ok {
			p.Heroes[id] = Hero{ID: id}
		}
	}
	p.refresh()
	return nil
}

func (p *Profile) missing(excludeReady bool) []int {
	var ids []int
	for _, id := range config.Pool {
		h := p.Heroes[id]
		if h.Stars == 0 && (!excludeReady || h.Shards < config.Compose) {
			ids = append(ids, id)
		}
	}
	return ids
}
