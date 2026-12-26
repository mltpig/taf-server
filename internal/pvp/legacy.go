package pvp

import "math/rand/v2"

// Chances is only populated when restoring a room saved before passives.
// Omit empty fields so that snapshots from both previous formats retain
// their exact public timelines.
type Chances struct {
	ImmunePct int `json:"immunePct,omitempty"`
	DodgePct  int `json:"dodgePct,omitempty"`
	BlockPct  int `json:"blockPct,omitempty"`
	CritPct   int `json:"critPct,omitempty"`
}

func legacyStream(seed [32]byte, round int) *rand.Rand {
	seed[0] ^= byte(round)
	return rand.New(rand.NewChaCha8(seed))
}

// Old rooms consume exactly four rolls per attack, even on a miss.
func (a *Attack) legacyRolls(rng *rand.Rand, actor, target *Unit) {
	immune, dodge := rng.IntN(100), rng.IntN(100)
	block, crit := rng.IntN(100), rng.IntN(100)
	if immune < target.ImmunePct {
		a.Immune = true
	} else if dodge < target.DodgePct {
		a.Dodge = true
	} else {
		a.Block, a.Crit = block < target.BlockPct, crit < actor.CritPct
	}
}
