package jade

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestReplayKeepsCurrentSnapshot(t *testing.T) {
	tables := ledgerTables(t)
	b := tables.SimulateWithSpirit("battle", tables.Progression.Starters, nil, 0, 0, nil, 2)
	if b.Spirit != 2 || b.Events[0].Tactic == nil {
		t.Fatal("missing spirit or tactic in current snapshot")
	}
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	got, err := tables.Replay(raw)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatal("current battle was changed", err)
	}
}

func TestReplayFromSingleLord(t *testing.T) {
	tables := ledgerTables(t)
	for region, e := range tables.Battle.Lords {
		// Model the previous release, where every region used 刑天's three hits.
		b := tables.Simulate("in-flight", tables.Progression.Starters, nil, 3, 0, nil)
		b.Spirit = 0
		for i := range b.Events {
			b.Events[i].Tactic = nil
		}
		b.Region = region
		b.BossID = tables.bosses[tables.Abyss.Regions[region].Chapter]
		raw, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		got, err := tables.Replay(raw)
		if err != nil {
			t.Fatal(err)
		}
		u := &b.Units[len(b.Team)]
		u.Name, u.Skin, u.Ultimate, u.Ranged = e.Name, e.Skin, e.Ultimate, e.Role == "ranged"
		for _, a := range b.Events {
			if a.Hero == -1 {
				for i := range a.Hits {
					a.Hits[i].FX = e.FX
				}
			}
		}
		want, err := json.Marshal(b)
		if err != nil || !bytes.Equal(want, got) {
			t.Fatal("migration changed original attacks or settlement", region, err)
		}
		if replay, err := tables.Replay(got); err != nil || !bytes.Equal(replay, got) {
			t.Fatal("repeated replay changed the timeline", region, err)
		}
	}
}

func TestLegacyReplay(t *testing.T) {
	tables := ledgerTables(t)
	for _, win := range []bool{false, true} {
		raw := []byte(`{"id":"original","team":[10001,10010,10006,10007],"region":0,"tier":0,
            "bossId":50003,"hp":9000,"durationMs":18000,"win":true,"events":[
                {"at":0,"hero":10001,"kind":"normal","damage":1000,"hp":8000,"fx":"cross"},
                {"at":0,"hero":10010,"kind":"jade","damage":1000,"hp":7000,"fx":"shatter"},
                {"at":55,"hero":10001,"kind":"ultimate","damage":1000,"hp":6000,"fx":"cross"},
                {"at":18000,"hero":10007,"kind":"combo","damage":6000,"hp":0,"fx":"wildfire"}
            ]}`)
		if !win {
			raw = bytes.Replace(raw, []byte(`"win":true`), []byte(`"win":false`), 1)
			raw = bytes.Replace(raw, []byte(`"hp":9000`), []byte(`"hp":9999`), 1)
		}
		got, err := tables.Replay(raw)
		if err != nil {
			t.Fatal(err)
		}
		var b Battle
		if err = json.Unmarshal(got, &b); err != nil {
			t.Fatal(err)
		}
		if b.Mode != "turn" || b.ID != "original" || b.Win != win || b.DurationMs != 18000 || len(b.Units) != 5 || len(b.Events) != 3 || b.RageMax != tables.Battle.RageMax {
			t.Fatal("incorrect legacy header", b)
		}
		for _, u := range b.Units {
			if u.Cell < 0 || u.Cell > 8 || u.Name == "" || u.Skin == "" || u.Ultimate == "" || u.HP <= 0 || u.Speed <= 0 {
				t.Fatal(u)
			}
		}
		hp, last := b.HP, 0
		damage := map[int]int{}
		for _, e := range b.Events {
			if e.Round < 1 || e.Round > b.RoundLimit || e.Target != -1 || e.At < last || e.At >= e.End || e.End > b.DurationMs || len(e.Hits) == 0 {
				t.Fatal("overlapping legacy turns", e)
			}

			when := e.At
			for _, h := range e.Hits {
				hp -= h.Damage
				damage[e.Hero] += h.Damage
				if h.At < when || h.At > e.End || h.HP != hp || h.Target != -1 || h.Rage > b.RageMax {
					t.Fatal(h)
				}
				when = h.At
			}
			last = e.End
		}
		if damage[10001] != 2000 || damage[10010] != 1000 || damage[10007] != 6000 || last != b.DurationMs || (hp == 0) != win {
			t.Fatal("changed legacy damage or outcome", b)
		}
	}
}

func TestLegacyTurnReplay(t *testing.T) {
	tables := ledgerTables(t)
	b := tables.Simulate("turns", tables.Progression.Starters, nil, 0, 0, nil)
	b.Mode, b.Cells, b.RoundLimit = "", nil, 1
	for i := range b.Units {
		u := &b.Units[i]
		u.Cell, u.Ranged = 0, false
	}
	b.DurationMs = 750
	b.Win = false
	b.Reason = "limit"
	b.Events = []Attack{{Round: 1, At: 0, End: 750, Hero: -1, Kind: "normal", Rage: 60, Hits: []Hit{{At: 300, Target: b.Team[1], Damage: 40, HP: b.Units[1].HP - 40, Rage: 20, Kind: "normal", FX: tables.Battle.Lords[b.Region].FX}}}}
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	got, err := tables.Replay(raw)
	if err != nil {
		t.Fatal(err)
	}
	var replay Battle
	if err = json.Unmarshal(got, &replay); err != nil {
		t.Fatal(err)
	}
	if replay.Mode != "turn" || replay.ID != b.ID || replay.Win != b.Win || replay.DurationMs != b.DurationMs || replay.Reason != b.Reason || len(replay.Events) != 1 || len(replay.Units) != len(b.Units) || len(replay.Cells) != len(b.Team) || replay.Events[0].Target != b.Team[1] || replay.Events[0].Hits[0] != b.Events[0].Hits[0] {
		t.Fatal("changed V2 settlement or attack", replay)
	}
	for i, u := range replay.Units {
		if i < len(b.Team) && u.Cell != replay.Cells[i] || u.Name != b.Units[i].Name || u.HP != b.Units[i].HP {
			t.Fatal("invalid V2 unit", u)
		}
	}
}

// Old casts could overlap and a dying attacker could leave an empty cast.
// Preserve hit order at equal times, even when splitting a long combo.
func TestLegacySimultaneousReplay(t *testing.T) {
	tables := ledgerTables(t)
	cells := []int{5, 1, 0, 6}
	b := tables.Simulate("old-auto", tables.Progression.Starters, cells, 0, 0, nil)
	b.Mode, b.RoundLimit, b.DurationMs, b.Reason, b.Win = "auto", 0, 1900, "kill", true
	for i := range b.Units {
		b.Units[i].Cell = 0
	}
	b.Events = []Attack{
		{Hero: b.Team[0], Target: -1, At: 0, End: 1050, Kind: "ultimate", Hits: []Hit{
			{At: 510, Target: -1, Damage: 500, HP: 8500, Rage: 23, Kind: "ultimate", FX: "cross"},
			{At: 800, Target: -1, Damage: 1000, HP: 6000, Rage: 29, Kind: "ultimate", FX: "cross"},
		}},
		{Hero: b.Team[1], Target: -1, At: 170, End: 870, Kind: "normal", Hits: []Hit{{At: 510, Target: -1, Damage: 1500, HP: 7000, Rage: 26, Kind: "normal", FX: "shatter"}}},
		{Hero: b.Team[2], Target: -1, At: 1310, End: 1900, Kind: "normal", Hits: []Hit{{At: 1650, Target: -1, Damage: 6000, HP: 0, Rage: 32, Kind: "normal", FX: "wildfire"}}},
		{Hero: -1, Target: b.Team[0], At: 1600, End: 1900, Kind: "normal", Hits: []Hit{}},
	}
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	got, err := tables.Replay(raw)
	if err != nil {
		t.Fatal(err)
	}
	var converted Battle
	if err = json.Unmarshal(got, &converted); err != nil {
		t.Fatal(err)
	}
	if converted.Mode != "turn" || converted.ID != b.ID || !converted.Win || converted.Reason != "kill" || converted.DurationMs != b.DurationMs || len(converted.Events) != 4 {
		t.Fatal("changed old battle", converted)
	}
	for i, cell := range cells {
		if converted.Cells[i] != cell || converted.Units[i].Cell != cell {
			t.Fatal("changed old formation")
		}
	}
	at := 0
	for i, a := range converted.Events {
		if a.At != at || a.End <= at || a.End > b.DurationMs || len(a.Hits) != 1 || a.Round != []int{1, 1, 2, 2}[i] || a.Round > converted.RoundLimit || a.Target != -1 {
			t.Fatal("invalid display slot", a)
		}
		h := a.Hits[0]
		if h.At < a.At || h.At > a.End || h.HP != []int{8500, 7000, 6000, 0}[i] {
			t.Fatal("hit order or damage changed", a)
		}
		at = a.End
	}
	if at != b.DurationMs {
		t.Fatal("changed replay length")
	}
}

// Retired opponents appear in saved turn, simultaneous and mixed-target
// reports. Preserve the damage, including a lethal echo and an interrupted
// direct hit. Unused enemy health must not change a saved win.
func TestReplayRetiredOpponents(t *testing.T) {
	tables := ledgerTables(t)
	team := tables.Progression.Starters
	for _, mode := range []string{"turn", "auto", ""} {
		for _, win := range []bool{true, false} {
			b := tables.Simulate("legacy", team, nil, 0, 0, nil)
			b.Mode, b.Win, b.Reason = mode, win, "limit"
			b.DurationMs = 3000
			b.Units[0].Echo = true
			b.Units[4].Name, b.Units[4].Ultimate = "old", "old"
			b.Units = append(b.Units, Unit{ID: -2, HP: 150}, Unit{ID: -3, HP: 700})
			n := b.HP - 50
			if win {
				b.Reason, n = "kill", b.HP
			}
			b.Events = []Attack{
				{Round: 1, Hero: -3, Target: team[0], Kind: "normal", End: 750, Hits: []Hit{
					{At: 340, Target: team[0], Damage: 80, HP: b.Units[0].HP - 80, Kind: "normal", FX: "echo"},
				}},
				{Round: 1, Hero: team[0], Target: -2, Kind: "normal", At: 750, End: 1500, Hits: []Hit{
					{At: 1090, Target: -2, Damage: 100, HP: 50, Kind: "normal", FX: "cross"},
					{At: 1090, Target: -2, Damage: 50, HP: 0, Kind: "jade", FX: "echo"},
				}},
				{Round: 1, Hero: team[2], Target: -3, Kind: "normal", At: 1500, End: 2250, Hits: []Hit{
					{At: 1840, Target: -3, Damage: 10, HP: 690, Kind: "normal", FX: "fire"},
				}},
				{Round: 1, Hero: team[1], Target: -1, Kind: "normal", At: 2250, End: 3000, Hits: []Hit{
					{At: 2590, Target: -1, Damage: n, HP: b.HP - n, Kind: "normal", FX: "shatter"},
				}},
			}
			if !win {
				// A lethal direct hit leaves no mirrored strike in the snapshot.
				b.Events[1].Hits = b.Events[1].Hits[:1]
				b.Events[1].Hits[0].Damage = 150
				b.Events[1].Hits[0].HP = 0
			}
			raw, err := json.Marshal(b)
			if err != nil {
				t.Fatal(err)
			}
			out, err := tables.Replay(raw)
			if err != nil {
				t.Fatal(err)
			}
			var got Battle
			if err = json.Unmarshal(out, &got); err != nil {
				t.Fatal(err)
			}
			if got.ID != b.ID || got.Mode != "turn" || got.Win != win || got.Reason != b.Reason || got.DurationMs != b.DurationMs ||
				len(got.Units) != 5 || got.HP != b.HP+160 || got.Units[4].HP != got.HP || got.Units[4].Name != tables.Battle.Lords[b.Region].Name || got.Units[4].Ultimate != tables.Battle.Lords[b.Region].Ultimate || len(got.Events) != 4 {
				t.Fatal("incorrect merged report", got)
			}
			pair := got.Events[1].Hits
			if got.Events[0].Hero != -1 || got.Events[0].Hits[0].FX != tables.Battle.Lords[b.Region].FX ||
				len(pair) != len(b.Events[1].Hits) || !pair[len(pair)-1].Truncated || pair[0].Truncated == win {
				t.Fatal("bad actor or echo", got.Events)
			}
			hp := got.HP
			for i, a := range got.Events {
				if a.Hero < -1 || a.Target < -1 {
					t.Fatal(a)
				}
				for j, h := range a.Hits {
					before := b.Events[i].Hits[j]
					if h.Target < -1 || h.Damage != before.Damage || mode != "auto" && h.At != before.At {
						t.Fatal(h)
					}
					if h.Target == -1 {
						hp -= h.Damage
						if h.HP != hp {
							t.Fatal(h)
						}
					}
				}
			}
			if hp != b.HP-n {
				t.Fatal("changed final hp", hp)
			}
			twice, err := tables.Replay(out)
			if err != nil || !bytes.Equal(twice, out) {
				t.Fatal("replay is not idempotent", err)
			}
		}
	}
}
