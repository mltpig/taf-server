package pvp

// A field can finish a beast after the last direct hit. Compare living
// units at the two boundaries, without turning field effects into attacks.
func (s storyTurn) rosterWail() {
	for _, u := range s.previous().Start {
		if u.ID < 0 && u.HP > 0 && s.b.unit(u.ID).HP == 0 {
			for _, ally := range s.living(0) {
				s.rage(ally, -s.Rage)
			}
			return
		}
	}
}
