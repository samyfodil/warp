package process_test

import (
	"runtime"
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// --trace-promises's lines and stacks in a child, as node 23 writes them.
func TestTracePromises(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the cases compare unix paths")
	}
	nodetest.Check(t, "testdata/trace_promises.js", withTMP(t))
}
