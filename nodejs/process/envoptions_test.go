package process_test

import (
	"runtime"
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// The Environment's options (--no-global-search-paths, --no-force-async-hooks-checks) and node's
// fatal ends: a corrupted async id stack, a failed CHECK and process.abort(), with their stacks
// and SIGABRT, as node 23 writes and ends them.
func TestEnvOptionsAndAborts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the cases compare unix paths and signals")
	}
	nodetest.Check(t, "testdata/env_options.js", withTMP(t))
}
