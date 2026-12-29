package onboarding

import (
	"fmt"
	"time"
)

type WeekTask struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Goal    int    `json:"goal"`
	Tickets int    `json:"tickets"`
}
type WeekRule struct {
	Zone           string         `json:"zone"`
	Required       int            `json:"required"`
	Bonus          int            `json:"bonus"`
	TrainingShards int            `json:"trainingShards"`
	Location       *time.Location `json:"-"`
}

func (t *Tables) validateWeek() error {
	if len(t.Week) != 1 || t.Week[0].Required <= 0 || t.Week[0].Required > len(t.Tasks) || t.Week[0].Bonus < 0 || t.Week[0].TrainingShards <= 0 {
		return fmt.Errorf("invalid weekly reward")
	}
	w := &t.Week[0]
	loc, err := time.LoadLocation(w.Zone)
	if err != nil || w.Zone == "" || w.Zone == "Local" {
		return fmt.Errorf("invalid weekly zone %q", w.Zone)
	}
	w.Location = loc
	supported := map[string]bool{"story": true, "hunt": true, "arena": true, "channel": true, "puzzle": true}
	for _, row := range t.Tasks {
		if !supported[row.ID] || row.Name == "" || row.Goal <= 0 || row.Tickets <= 0 {
			return fmt.Errorf("invalid weekly task %q", row.ID)
		}
		delete(supported, row.ID)
	}
	return nil
}
