// Package turn owns player-to-side binding and the ordered input log.
// Each ruleset chooses the next side and resolves an accepted command.
// Character ids are local to a side, so two players can field the same hero.
package turn

import "errors"

type Side uint8

const (
	Left Side = iota
	Right
)

type Seat struct {
	UID    string
	Heroes []int
}

type Input[C any] struct {
	Side   Side
	After  int
	Action C
}

type Match[C any] struct {
	Seats  [2]Seat
	Acting Side
	After  int
	Log    []Input[C]
}

var (
	ErrTurn  = errors.New("not this player's decision")
	ErrStale = errors.New("decision already advanced")
)

// An empty UID denotes a computer-controlled seat. A client never supplies
// the side that owns its action. Authentication and the saved seats do.
func (m *Match[C]) Accept(uid string, after int, action C) error {
	if uid == "" || m.Acting > Right || m.Seats[m.Acting].UID != uid || m.Seats[Left].UID == m.Seats[Right].UID {
		return ErrTurn
	}
	if after != m.After || after < 0 || len(m.Log) > 0 && m.Log[len(m.Log)-1].After >= after {
		return ErrStale
	}
	m.Log = append(m.Log, Input[C]{Side: m.Acting, After: after, Action: action})
	return nil
}
