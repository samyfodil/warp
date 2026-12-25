package console_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// console.log, info, debug, error and warn over mixed arguments: format strings, objects, errors,
// collections and the rest util.inspect formats. console.node.txt is node's stdout and
// console.node.err its stderr.
func TestConsoleAgainstNode(t *testing.T) { nodetest.CheckProcess(t, "testdata/console.js", false) }

// groups, counts, timers, assert, dir, table, trace, the Console class over its own streams with its
// options and errors, the diagnostics channels and V8's console methods.
func TestConsoleMethodsAgainstNode(t *testing.T) {
	nodetest.CheckProcess(t, "testdata/methods.js", false)
}

// The frames of node's console functions in stacks taken under them.
func TestConsoleFrames(t *testing.T) { nodetest.Check(t, "testdata/frames.js", nil) }
