package runtime

import "testing"

// TestExprPositions checks where a frame points when an operator, a conversion or a store in it runs
// user code that throws, against node: V8's expression positions (compiler expressionPos).
func TestExprPositions(t *testing.T) {
	checkNodeFixture(t, "expr_positions")
}

// TestFoldPositions checks the positions in a call the compiler folds to one instruction (push,
// charCodeAt, the Math and predicate folds) against node: a construct in its argument keeps its own,
// an await in it parks at its own, and the call the fold makes on a guard miss is at the fold's.
//
// Ablate: drop OpArrayPush from isCallShaped (push and await take the push's column).
func TestFoldPositions(t *testing.T) {
	checkNodeFixture(t, "fold_positions")
}

// TestTDZPositions checks the message and frame of a binding read or written in its dead zone, of
// `this` before super() and of a derived constructor's return, against node.
func TestTDZPositions(t *testing.T) {
	checkNodeFixture(t, "tdz_positions")
}
