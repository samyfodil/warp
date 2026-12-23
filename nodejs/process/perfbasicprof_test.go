package process_test

import (
	"runtime"
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// --perf-basic-prof in a child, as node 23 runs it on Linux: V8's perf map and the names in it.
func TestPerfBasicProf(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("V8 writes the perf map on Linux only")
	}
	nodetest.Check(t, "testdata/perf_basic_prof.js", withTMP(t))
}
