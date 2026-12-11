package runtime

import "testing"

// TestIterMessages checks the message and frames of an iterator that breaks the protocol (a next that
// is not callable, a [Symbol.iterator]() or a step that returns a primitive), in a spread, a for-of,
// a destructuring, a yield* and the builtins that iterate, sync and async, against node.
func TestIterMessages(t *testing.T) {
	checkNodeFixture(t, "iter_messages")
}

// TestYieldStarSites checks what a yield* whose operand fails to iterate prints, in every kind of
// statement and expression around it, sync and async, and the generator's frame, against node.
func TestYieldStarSites(t *testing.T) {
	checkNodeFixture(t, "yield_star_sites")
}
