package process_test

import (
	"runtime"
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// --trace-exit's warning and stack as a child's environment ends, as node 23 writes them.
func TestTraceExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the cases compare unix paths")
	}
	nodetest.Check(t, "testdata/trace_exit.js", withTMP(t))
}
