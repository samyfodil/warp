package process_test

import (
	"runtime"
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// --jitless in a child, as node 23 runs it: V8's warning, WebAssembly unexposed, the implications.
func TestJitless(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the cases compare unix paths")
	}
	nodetest.Check(t, "testdata/jitless.js", withTMP(t))
}
