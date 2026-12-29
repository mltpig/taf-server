package app

import (
	"slices"

	"taf-server/internal/roster"
)

var mediumLimit = problem{400, "每队最多可上阵一名通灵师"}

// The starter party stays playable after a random sign-in or draw. Its
// support slots are tied to the configured starter party, never to a claim.
func storyOwned(p *roster.Profile, team []int) bool {
	missing := 0
	tutorial := true
	rule := roster.Config()
	for _, id := range team {
		if !p.Owns(id) {
			missing++
		}
		if !slices.Contains(rule.Starters, id) && !slices.Contains(rule.StorySupport, id) {
			tutorial = false
		}
	}
	return tutorial || missing <= rule.StoryBorrow
}

func requirePersonalTeam(p *roster.Profile, team []int) error {
	for _, id := range team {
		if !p.Owns(id) {
			return problem{409, "需要五名已招募侠客，请先签到或招募，再确认出战阵容"}
		}
	}
	return nil
}
