package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/py/compiler"
)

// newOpsRuntime is a runtime to step ops on.
func newOpsRuntime(t *testing.T) *Runtime {
	art, err := compiler.Compile("pass\n", "ops.py")
	if err != nil {
		t.Fatal(err)
	}
	r, err := New(art, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return r
}
