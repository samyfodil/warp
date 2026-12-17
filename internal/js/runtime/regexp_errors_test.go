package runtime

import "testing"

// TestRegExpErrors checks the SyntaxError a refused pattern or flags string gets, from the RegExp
// constructor and from a literal, against node.
func TestRegExpErrors(t *testing.T) {
	checkNodeFixture(t, "regexp_errors")
}
