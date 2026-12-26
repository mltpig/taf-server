package turn

import (
	"encoding/json"
	"testing"
)

func TestTwoPlayersWithIdenticalHeroes(t *testing.T) {
	m := Match[int]{Seats: [2]Seat{{"alice", []int{10001}}, {"bo", []int{10001}}}, After: 4}
	if m.Accept("bo", 4, 10001) != ErrTurn || m.Accept("eve", 4, 10001) != ErrTurn || m.Accept("alice", 3, 10001) != ErrStale {
		t.Fatal("invalid command accepted")
	}
	if m.Accept("alice", 4, 10001) != nil || m.Accept("alice", 4, 10001) != ErrStale {
		t.Fatal("duplicate command")
	}
	m.Acting, m.After = Right, 5
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var saved Match[int]
	if err = json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Accept("alice", 5, 10001) != ErrTurn || saved.Accept("bo", 5, 10001) != nil || len(saved.Log) != 2 || saved.Log[0].Side == saved.Log[1].Side {
		t.Fatal("side ownership lost on resume")
	}
	saved.Acting, saved.After = Left, 6
	saved.Seats[Left].UID = ""
	if saved.Accept("", 6, 0) != ErrTurn || saved.Accept("bo", 6, 0) != ErrTurn {
		t.Fatal("computer seat claimed")
	}
}
