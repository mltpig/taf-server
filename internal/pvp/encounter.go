package pvp

import "slices"

// Move contains one cast's direct power before guard/block/crit. A copied
// hit lands at its owner's beat. Additional hits never roll another passive,
// grant rage or consume a second turn.
type Move struct {
	DuelTarget   *Unit // pre-hit state for gear conditions; never serialized
	Power, Beats int
	FX           string
	Echo         *Followup
	Followups    []Followup
}

type Followup struct {
	RateBP        int `json:",omitempty"` // one proportional hit after direct mitigation
	Pieces        int
	Kind, FX      string
	Damage, Beats int
}

// Encounter runs a formation against one scripted opponent. Its adapter
// supplies the opponent's move and equipment effects, without commands,
// guardian bonuses or a separate implementation of turn resolution.
func (r *Rules) Encounter(f Formation, enemy Unit, priority, enemyUltimateFrom int, adapt func([]Unit, Attack, Move) Move) ([]Unit, []Attack, string) {
	units, events, _, reason := r.EncounterReport(f, enemy, priority, enemyUltimateFrom, adapt)
	return units, events, reason
}

// EncounterReport includes field activations and post-cast state on the same
// absolute millisecond timeline as the boss attacks.
func (r *Rules) EncounterReport(f Formation, enemy Unit, priority, enemyUltimateFrom int, adapt func([]Unit, Attack, Move) Move) ([]Unit, []Attack, []RosterFrame, string) {
	b := Battle{Round: 1, RoundLimit: r.RoundLimit, Priority: priority}
	r.deploy(&b, 0, f)
	b.Units = append(b.Units, enemy)
	start := slices.Clone(b.Units)
	effects := roundEffects{enemyUltimateFrom: enemyUltimateFrom, encounter: func(a Attack, m Move) Move {
		return adapt(b.Units[:len(f.Team)], a, m)
	}}
	var events []Attack
	var frames []RosterFrame
	at := 0
	for {
		log := Round{DurationMs: at}
		r.actions(&b, [2]plan{}, effects, &log)
		events = append(events, log.Events...)
		frames = append(frames, log.Actions...)
		if b.decide() {
			// At the round limit the opponent must actually be defeated.
			if b.Reason == "wipe" && b.Winner == 0 {
				return start, events, frames, "kill"
			}
			return start, events, frames, b.Reason
		}
		at, effects.previous = log.DurationMs, log.Events
		b.next()
	}
}
