package process_test

import (
	"runtime"
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// --disallow-code-generation-from-strings in a child, as node 23 runs it.
func TestDisallowCodeGeneration(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the cases compare unix paths")
	}
	nodetest.Check(t, "testdata/disallow_codegen.js", withTMP(t))
}
