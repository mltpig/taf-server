package app

import (
	"database/sql"
	"fmt"
	"taf-server/internal/onboarding"
	"taf-server/internal/roster"
	"time"
)

func weeklyTasks() []onboarding.WeekTask { return guidance.Tasks }

// Only server-observed transitions advance a goal. A repeated request, replay,
// or reconnect can't create another payment. ISO weeks start on local Monday.
func (a *api) weeklyReset(p *roster.Profile, now time.Time) bool {
	y, n := now.In(guidance.Week[0].Location).ISOWeek()
	week := fmt.Sprintf("%04d-W%02d", y, n)
	if p.Week >= week {
		return false
	}
	p.Week = week
	p.Weekly = make([]int, len(guidance.Tasks))
	p.Paid = make([]bool, len(guidance.Tasks))
	p.WeekDone = false
	return true
}
func applyWeekly(p *roster.Profile, key string) bool {
	if p.WeekDone || len(p.Weekly) != len(guidance.Tasks) || len(p.Paid) != len(guidance.Tasks) {
		return false
	}
	for i, t := range guidance.Tasks {
		if key != t.ID || p.Paid[i] {
			continue
		}
		p.Weekly[i]++
		if p.Weekly[i] >= t.Goal {
			p.Paid[i] = true
			p.Tickets += t.Tickets
			p.TrainingShards += guidance.Week[0].TrainingShards
			count := 0
			for _, paid := range p.Paid {
				if paid {
					count++
				}
			}
			if count >= guidance.Week[0].Required {
				p.Tickets += guidance.Week[0].Bonus
				p.WeekDone = true
			}
		}
		return true
	}
	return false
}
func (a *api) countWeekly(r request, tx *sql.Tx, key string) error {
	p, err := a.rosterFor(r, tx)
	if err != nil {
		return err
	}
	if !applyWeekly(p, key) {
		return nil
	}
	return saveRoster(r, tx, p)
}
