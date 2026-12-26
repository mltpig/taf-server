package pvp

// ResolveEquippedStory decorates only the allied moves of this one round.
// The value receiver leaves the shared rules and the persisted rules untouched.
func (r Rules) ResolveEquippedStory(stage int, b *Battle, orders [2]Order, auto [2]bool, move func([]Unit, Attack, Move) Move) error {
	r.rematchMove = move
	return r.ResolveStory(stage, b, orders, auto)
}
