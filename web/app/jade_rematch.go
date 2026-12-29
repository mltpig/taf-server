package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"taf-server/internal/jade"
	"taf-server/internal/pvp"

	http "github.com/dobyte/due/component/http/v2"
)

func (a *api) registerJadeRematch(v1 http.Router) {
	for _, op := range []string{"profile", "start", "order", "leave"} {
		v1.Post("/jade/rematch/"+op, a.handle(true, a.rematchRoute(op)))
	}
}

var rematchStale = problem{409, "带玉再战进度已更新，请同步后重试"}

type rematchInput struct {
	RequestID  string `json:"requestId"`
	Rev        int    `json:"rev"`
	Stage      *int   `json:"stage"`
	LoadoutRev int    `json:"loadoutRev"`
	ID         string `json:"id"`
	Round      int    `json:"round"`
	Skill      *int   `json:"skill"`
	Target     *int   `json:"target"`
}

func (in rematchInput) valid(op string) bool {
	if op == "profile" {
		return in == (rematchInput{})
	}
	if in.Rev < 1 || !requestID.MatchString(in.RequestID) {
		return false
	}
	if op != "order" && (in.Round != 0 || in.Skill != nil || in.Target != nil) {
		return false
	}
	if op == "start" {
		return in.Stage != nil && *in.Stage >= 0 && *in.Stage < len(pvp.StoryStages()) && in.LoadoutRev > 0 && in.ID == ""
	}
	return in.Stage == nil && in.LoadoutRev == 0 && len(in.ID) == 32 &&
		(op == "leave" || op == "order" && in.Round > 0 && in.Skill != nil && in.Target != nil)
}

// The campaign is read only for the cleared prefix. A zero in Best is a
// cleared campaign stage that has not yet been won in equipped mode.
type rematchBook struct {
	Rev, Stage int
	Best       []int
	Match      *rematchMatch
}

type rematchMatch struct {
	ID         string
	Rules      *pvp.Rules
	Formation  pvp.Formation
	Equipment  jade.Equipment
	RewardDust int
	Dust       int
	Battle     pvp.Battle
	Enemy      pvp.Order
	Deadline   int64
	Misses     int
}

func (a *api) rematchFormation(d *jade.Ledger) pvp.Formation {
	return pvp.Formation{Team: slices.Clone(d.Loadout.Team), Cells: slices.Clone(d.Loadout.Cells), Spirit: a.pvp.Default.Spirit}
}

func (s *rematchBook) view(a *api, d *jade.Ledger) object {
	stages := a.pvp.StoryStages()[:len(s.Best)]
	next := a.rematchFormation(d)
	rules := a.pvp
	out := object{"rev": s.Rev, "formation": next, "nextFormation": next, "loadoutRev": d.Loadout.Rev,
		"difficulty": rules.RematchScales(len(stages)),
		"stage":      s.Stage, "stages": stages, "beasts": pvp.StoryBeasts(), "best": s.Best,
		"rewardDust": a.jade.FirstReward.RematchDust, "dust": 0}
	if m := s.Match; m != nil {
		rules = m.Rules
		stages[s.Stage] = rules.Story.StoryStage
		for _, beast := range rules.Story.Beasts {
			out["beasts"].([]string)[beast.ID] = beast.Name
		}
		out["formation"], out["rewardDust"], out["dust"] = m.Formation, m.RewardDust, m.Dust
		done := m.Battle.Reason != "pending"
		phase := "playing"
		if done {
			phase = "done"
		}
		out["room"] = object{"id": m.ID, "stage": s.Stage, "rev": s.Rev, "phase": phase, "side": 0,
			"names": []string{"我方", stages[s.Stage].Name}, "deadline": m.Deadline, "locked": [2]bool{done, true},
			"misses": [2]int{m.Misses, 0}, "battle": m.Battle}
		if hint := rules.StoryForecast(s.Stage, &m.Battle); hint != "" {
			out["room"].(object)["forecast"] = hint
		}
	}
	out["rules"] = rules.Public()
	return out
}

func (s *rematchBook) apply(op string, in rematchInput, a *api, d *jade.Ledger, now int64) error {
	m := s.Match
	if op == "start" {
		if m != nil && m.Battle.Reason == "pending" {
			return rematchStale
		}
		if *in.Stage >= len(s.Best) {
			return problem{409, "请先在山海破阵通关此阵"}
		}
		if in.LoadoutRev != d.Loadout.Rev {
			return huntChanged
		}
		f := a.rematchFormation(d)
		rules, b, err := a.pvp.StartRematch(*in.Stage, f)
		if err != nil {
			return err
		}
		s.Stage = *in.Stage
		s.Match = &rematchMatch{
			ID: randomHex(16), Rules: rules, Formation: f,
			Equipment: a.jade.FreezeEquipment(f.Team, a.jade.Bonuses(d)), RewardDust: a.jade.FirstReward.RematchDust,
			Battle: b, Enemy: rules.StoryOrder(s.Stage, &b), Deadline: now + int64(rules.FirstMs),
		}
		return nil
	}
	if m == nil || in.ID != m.ID {
		return rematchStale
	}
	if op == "leave" {
		s.Match = nil
		return nil
	}
	if m.Battle.Reason != "pending" || in.Round != m.Battle.Round {
		return rematchStale
	}
	order := pvp.Order{Skill: *in.Skill, Target: *in.Target}
	if m.Rules.Automatic() {
		order = pvp.Order{}
	}
	if !m.Rules.ValidOrder(&m.Battle, 0, order) {
		return problem{400, "灵令、目标或灵力无效"}
	}
	return s.resolve(order, false, now)
}

func (s *rematchBook) resolve(order pvp.Order, late bool, now int64) error {
	m := s.Match
	b := &m.Battle
	if late {
		m.Misses++
		if m.Misses >= m.Rules.TimeoutLimit {
			b.Reason, b.Winner, m.Deadline = "timeout", 1, 0
			return nil
		}
	} else {
		m.Misses = 0
	}
	if err := m.Rules.ResolveEquippedStory(s.Stage, b, [2]pvp.Order{order, m.Enemy}, [2]bool{late, false}, m.Equipment.Move); err != nil {
		return err
	}
	n := len(b.Rounds)
	m.Deadline = 0
	if b.Reason == "pending" {
		m.Enemy = m.Rules.StoryOrder(s.Stage, b)
		m.Deadline = now + int64(m.Rules.DecisionMs) + int64(b.Rounds[n-1].PlaybackMs)
	} else if b.Winner == 0 {
		if s.Best[s.Stage] == 0 {
			m.Dust = m.RewardDust
			s.Best[s.Stage] = n
		} else {
			s.Best[s.Stage] = min(s.Best[s.Stage], n)
		}
	}
	return nil
}

// Never reinterpret an expired order as the player's next decision.
func (s *rematchBook) advance(now int64) error {
	if s.Match != nil && s.Match.Rules.Automatic() {
		return nil
	}
	for m := s.Match; m != nil && m.Battle.Reason == "pending" && now >= m.Deadline; {
		if err := s.resolve(pvp.Order{}, true, m.Deadline); err != nil {
			return err
		}
		s.Rev++
	}
	return nil
}

func (a *api) rematchRoute(op string) func(request) (object, error) {
	return func(r request) (object, error) {
		var in rematchInput
		decoder := json.NewDecoder(bytes.NewReader(r.body))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&in) != nil || !in.valid(op) {
			return nil, invalid
		}
		return a.withJade(r, func(j *jadeTx) (object, error) {
			if err := a.ensureHuntLoadout(j); err != nil {
				return nil, err
			}
			story, err := storyLoad(r, j.Tx, j.snapshotCache, "taf:story:"+r.uid+":profile", a.pvp)
			if err != nil {
				return nil, err
			}
			for _, best := range story.Best {
				if best <= 0 {
					return nil, errors.New("invalid campaign progress")
				}
			}
			s, err := j.loadRematch(len(story.Best))
			if err != nil {
				return nil, err
			}
			rev := s.Rev
			now := time.Now().UnixMilli()
			if err := s.advance(now); err != nil {
				return nil, err
			}
			if op != "profile" {
				_, retry, err := j.receipt(in.RequestID, struct {
					Route string
					Input rematchInput
				}{"rematch/" + op, in})
				if err != nil {
					return nil, err
				}
				if !retry && in.Rev != rev {
					return nil, rematchStale
				}
				if !retry && s.Rev == rev {
					battleAPI := a
					if op == "start" {
						team := j.profile.Loadout.Team
						if err := requirePersonalTeam(j.owner, team); err != nil {
							return nil, err
						}
						personal := *a
						personal.pvp = a.pvp.WithProgress(team, j.owner.BonusBP, j.owner.TalentRage)
						battleAPI = &personal
					}
					if err := s.apply(op, in, battleAPI, j.profile, now); err != nil {
						return nil, err
					}
					s.Rev++
				}
			}
			if s.Rev != rev {
				if err := j.saveRematch(s); err != nil {
					return nil, err
				}
			}
			return s.view(a, j.profile), nil
		})
	}
}
