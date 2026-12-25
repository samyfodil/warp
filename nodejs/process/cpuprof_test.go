package process_test

import (
	"runtime"
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// --cpu-prof in children, as node 23 writes the profile: where, by what name and mode, at which ends,
// and its shape.
func TestCPUProf(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("recorded on Linux: Windows has no file modes or SIGTERM end as these")
	}
	nodetest.Check(t, "testdata/cpu_prof.js", withTMP(t))
}

// --heap-prof in children, as node 23 writes the profile, alone and after a CPU profile.
func TestHeapProf(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("recorded on Linux: Windows has no file modes or SIGTERM end as these")
	}
	nodetest.Check(t, "testdata/heap_prof.js", withTMP(t))
}
