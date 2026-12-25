package runtime

import "testing"

// TestFrameTypeNames checks the type name of method-call frames against node 26: a function receiver
// is named by its debug name, and an object or a generator by the debug name of the function that made
// it, each falling back to the constructor chain when that name is empty.
func TestFrameTypeNames(t *testing.T) {
	checkNodeFixture(t, "frame_type_names")
}

// TestFrameTypeNamesV12 checks the same frames without FeatureFunctionNames against node 23 (V8
// 12.9, frame_type_names_node23.txt): a function receiver is typed by its constructor ("Function",
// "AsyncFunction"), a class constructor by its debug name in the trace's text only, an object or a
// generator by the compiled name of the function that made it, and a function whose own name was
// deleted keeps its compiled one, as Function.prototype's name is no data property to V8 12.9.
func TestFrameTypeNamesV12(t *testing.T) {
	checkFixture(t, "frame_type_names", "frame_type_names_node23.txt", []bool{false, true}, WithoutFeatures(FeatureFunctionNames))
}
