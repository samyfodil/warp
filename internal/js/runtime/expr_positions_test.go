package runtime

import "testing"

// TestExprPositions checks where a frame points when an operator, a conversion or a store in it runs
// user code that throws, against node: V8's expression positions (compiler expressionPos).
func TestExprPositions(t *testing.T) {
	checkNodeFixture(t, "expr_positions")
}
