package runtime

import "testing"

// TestExecutorFrames checks the frames of a promise executor against node: "new Promise
// (<anonymous>)" between the executor and the function that made the promise, the executor's call
// no [[Construct]], on the constructor's machine-code path as on its first construct in Go.
//
// Ablation: without kernelExecutor the native tier's later rounds show "at new exec" and lose the
// "new Promise" frame.
func TestExecutorFrames(t *testing.T) {
	checkNodeFixture(t, "executor_frames")
}
