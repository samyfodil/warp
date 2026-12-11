package runtime

import "testing"

// TestFrameTypeNames checks the type name of method-call frames against node 26: a function receiver
// is named by its debug name, and an object or a generator by the debug name of the function that made
// it, each falling back to the constructor chain when that name is empty.
func TestFrameTypeNames(t *testing.T) {
	checkNodeFixture(t, "frame_type_names")
}
