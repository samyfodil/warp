package process_test

import (
	"runtime"
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// process.title as node 23 keeps it: --title, assignments, the process's name, a worker's.
func TestTitle(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("recorded on Linux: the process's name is read from /proc")
	}
	nodetest.Check(t, "testdata/title.js", withTMP(t))
}
