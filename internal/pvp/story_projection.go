package pvp

// A projection is a summary of a private branch. It cannot be submitted for
// rewards, and is never built for pending games, retreats or stale snapshots.
type PracticeEnding struct {
	Winner  int    `json:"winner"`
	Rounds  int    `json:"rounds"`
	HP      [2]int `json:"hp"`
	Alive   [2]int `json:"alive"`
	Skipped int    `json:"skipped,omitempty"`
}

func finishedForPractice(b *Battle) bool { return b.Reason == "wipe" || b.Reason == "limit" }
func practiceEnding(b *Battle) *PracticeEnding {
	end := &PracticeEnding{Winner: b.Winner, Rounds: len(b.Rounds)}
	for _, u := range b.Units {
		if u.HP > 0 {
			i := side(u.ID)
			end.Alive[i]++
			end.HP[i] += u.HP
		}
	}
	return end
}

// Only the changed round uses the exact revealed enemy order. Subsequent
// opponent orders follow the frozen stage AI on the new public board. Honor
// later player orders if possible, otherwise hold without spending mana.
func (r *Rules) projectStory(stage int, original *Battle, trial Battle) *PracticeEnding {
	skipped := 0
	for trial.Reason == "pending" {
		if trial.Round < 1 || trial.Round > r.RoundLimit {
			return nil
		}
		own := Order{}
		if trial.Round <= len(original.Rounds) {
			next := original.Rounds[trial.Round-1].Orders[0]
			if r.ValidOrder(&trial, 0, next) {
				own = next
			} else {
				skipped++
			}
		}
		if r.ResolveStory(stage, &trial, [2]Order{own, r.StoryOrder(stage, &trial)}, [2]bool{}) != nil {
			return nil
		}
	}
	result := practiceEnding(&trial)
	result.Skipped = skipped
	return result
}

// Search once at settlement; the client only gets a playable turn, never
// the winning order. A later command becoming invalid would be a second edit.
func (r *Rules) canReverse(stage int, original *Battle, before Battle, turn Round) bool {
	try := func(o Order) bool {
		if o == turn.Orders[0] || !r.ValidOrder(&before, 0, o) {
			return false
		}
		trial := practiceCopy(before)
		if r.ResolveStory(stage, &trial, [2]Order{o, turn.Orders[1]}, [2]bool{false, turn.Auto[1]}) != nil {
			return false
		}
		end := r.projectStory(stage, original, trial)
		return end != nil && end.Winner == 0 && end.Skipped == 0
	}
	if try(Order{}) {
		return true
	}
	for _, s := range before.Skills {
		for _, u := range before.Units {
			if try(Order{s.ID, u.ID}) {
				return true
			}
		}
	}
	return false
}
