package process_test

import (
	"runtime"
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// --trace-uncaught's "Thrown at:" in a child's report of its uncaught exception, as node 23 prints
// it: the stack trace of the exception's message.
func TestTraceUncaught(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the cases compare unix paths")
	}
	nodetest.Check(t, "testdata/trace_uncaught.js", withTMP(t))
}
