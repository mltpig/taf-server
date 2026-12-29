package pvp

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

type puzzleRow struct {
	ID                  int
	Anchor, Zone, Title string
	Stage               int
	Formation
	Opening, Mana, Budget int
	Objective             string
	Survivors             int
	Goal                  string
}

// StoryPuzzle is a private snapshot. Only View may be returned to a player.
// Both modes use this state and the same pool, independent of story progress.
type StoryPuzzle struct {
	Key, Mode, Date string
	Puzzle          puzzleRow
	Rules           *Rules
	Battle          Battle
	Enemy           Order
	Done, Won       bool
}

type PuzzleView struct {
	Key      string `json:"key"`
	Mode     string `json:"mode"`
	Date     string `json:"date"`
	Title    string `json:"title"`
	Goal     string `json:"goal"`
	Hint     string `json:"hint"`
	Stage    int    `json:"stage"`
	Opening  int    `json:"opening"`
	Budget   int    `json:"budget"`
	Used     int    `json:"used"`
	Lord     int    `json:"lord"`
	Alive    int    `json:"alive"`
	Done     bool   `json:"done"`
	Won      bool   `json:"won"`
	Numbers  []int  `json:"numbers"`
	Battle   Battle `json:"battle"`
	Previous *Round `json:"previous,omitempty"`
}

func (q puzzleRow) valid(r *Rules) bool {
	return r != nil && r.RoundLimit <= 20 && q.ID > 0 && q.Title != "" && q.Goal != "" &&
		q.Stage >= 0 && q.Stage < len(storyStages) && q.Spirit > 0 && r.ValidFormation(q.Formation) &&
		q.Opening >= 1 && q.Opening <= r.RoundLimit && q.Budget >= 1 && q.Budget <= r.RoundLimit-q.Opening+1 &&
		q.Mana >= 0 && q.Mana <= r.ManaMax && q.Survivors >= 1 && q.Survivors <= teamSize &&
		(q.Objective == "survive" || q.Objective == "lord" && q.Survivors == 1)
}

// Map local civil dates to UTC midnights for calendar arithmetic. Elapsed
// hours in the configured zone would miscount days across a DST transition.
func puzzlePeriod(mode string, now time.Time, rows []puzzleRow) (string, int, error) {
	if len(rows) == 0 || rows[0].Zone == "" || rows[0].Zone == "Local" || mode != "daily" && mode != "weekly" {
		return "", 0, errors.New("invalid puzzle schedule")
	}
	loc, err := time.LoadLocation(rows[0].Zone)
	if err != nil {
		return "", 0, err
	}
	start, err := time.Parse(time.DateOnly, rows[0].Anchor)
	if err != nil || start.Weekday() != time.Monday {
		return "", 0, errors.New("puzzle anchor must be a Monday")
	}
	y, m, d := now.In(loc).Date()
	day := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	if mode == "weekly" {
		day = day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
	}
	index := int((day.Unix() - start.Unix()) / 86400)
	if mode == "weekly" {
		index /= 7
	}
	return day.Format(time.DateOnly), (index%len(rows) + len(rows)) % len(rows), nil
}

func (r *Rules) NewStoryPuzzle(mode string, now time.Time) (*StoryPuzzle, error) {
	var rows []puzzleRow
	if err := load("tbpuzzle", &rows); err != nil {
		return nil, err
	}
	for i, q := range rows {
		if q.ID != i+1 || !q.valid(r) || q.Anchor != rows[0].Anchor || q.Zone != rows[0].Zone {
			return nil, fmt.Errorf("invalid puzzle row %d", i+1)
		}
	}
	date, index, err := puzzlePeriod(mode, now, rows)
	if err != nil {
		return nil, err
	}
	q := rows[index]
	// Select command strength before freezing this daily or weekly position.
	training := *r
	training.Lab = nil
	frozen, err := training.ForStory(q.Stage)
	if err != nil {
		return nil, err
	}
	p := &StoryPuzzle{
		Key: fmt.Sprintf("%s:%s:%d", mode, date, q.ID), Mode: mode, Date: date, Puzzle: q, Rules: frozen,
	}
	if err := p.Restart(); err != nil {
		return nil, err
	}
	return p, nil
}

// Puzzles were introduced after story versioning. Missing or mismatched
// snapshots must never silently adopt today's stage.
func (p *StoryPuzzle) pinned() bool {
	return p.Puzzle.valid(p.Rules) && p.Rules.Story != nil && p.Rules.story(p.Puzzle.Stage) != nil
}

// Keep the simulated prelude for effects that look at the preceding round.
// Restart reads the original question and rules even across a period change.
func (p *StoryPuzzle) Restart() error {
	q, r := p.Puzzle, p.Rules
	if !p.pinned() {
		return errors.New("invalid puzzle snapshot")
	}
	b, err := r.StartStory(q.Stage, q.Formation)
	if err != nil {
		return err
	}
	for b.Round < q.Opening && b.Reason == "pending" {
		orders := [2]Order{{}, r.StoryOrder(q.Stage, &b)}
		if err := r.ResolveStory(q.Stage, &b, orders, [2]bool{}); err != nil {
			return err
		}
	}
	if b.Reason != "pending" || puzzleAlive(b) < q.Survivors || q.Objective == "lord" && b.Units[teamSize].HP == 0 {
		return errors.New("puzzle goal already decided before its opening")
	}
	b.Mana[0] = q.Mana
	p.Battle, p.Enemy = b, r.StoryOrder(q.Stage, &b)
	p.Done, p.Won = false, false
	return nil
}

func puzzleAlive(b Battle) int {
	n := 0
	for _, u := range b.Units {
		if u.ID > 0 && u.HP > 0 {
			n++
		}
	}
	return n
}

// Play accepts one intent only. Completing a puzzle never awards loot and
// never changes the underlying battle's reason to a fictional story win.
func (p *StoryPuzzle) Play(round int, order Order) error {
	q, r, b := p.Puzzle, p.Rules, &p.Battle
	if p.Done || round != b.Round || !p.pinned() || round < q.Opening || round >= q.Opening+q.Budget ||
		!r.ValidOrder(b, 0, order) {
		return errors.New("invalid puzzle order or round")
	}
	if err := r.ResolveStory(q.Stage, b, [2]Order{order, p.Enemy}, [2]bool{}); err != nil {
		return err
	}
	enough := puzzleAlive(*b) >= q.Survivors
	last := round == q.Opening+q.Budget-1 || b.Reason != "pending"
	p.Won = enough && (q.Objective == "survive" && last || q.Objective == "lord" && b.Units[teamSize].HP == 0)
	p.Done = p.Won || !enough || last
	p.Enemy = Order{}
	if !p.Done {
		p.Enemy = r.StoryOrder(q.Stage, b)
	}
	return nil
}

func (p *StoryPuzzle) View() PuzzleView {
	q, b := p.Puzzle, p.Battle
	if !p.pinned() || len(b.Units) != 2*teamSize || len(b.Rounds) < q.Opening-1 {
		return PuzzleView{Done: true}
	}
	lord := b.Units[teamSize]
	goal := strings.NewReplacer("{budget}", strconv.Itoa(q.Budget), "{survivors}", strconv.Itoa(q.Survivors), "{lord}", lord.Name).Replace(q.Goal)
	// Some passives read the preceding actions. Show that one resolved
	// round before the first choice without counting it against the budget.
	var previous *Round
	if q.Opening > 1 && len(b.Rounds) == q.Opening-1 {
		previous = &b.Rounds[q.Opening-2]
	}
	b.Units = slices.Clone(b.Units)
	b.Rounds = slices.Clip(b.Rounds[q.Opening-1:])
	return PuzzleView{
		Key: p.Key, Mode: p.Mode, Date: p.Date, Title: q.Title, Goal: goal, Stage: q.Stage, Opening: q.Opening,
		Budget: q.Budget, Used: len(b.Rounds), Lord: lord.ID, Alive: puzzleAlive(b), Done: p.Done, Won: p.Won,
		Numbers: p.Rules.Numbers, Battle: b, Previous: previous, Hint: p.Rules.Story.Hint,
	}
}
