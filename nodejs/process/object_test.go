package process_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// The process object against node: its own properties in node's order and its members' checks, with
// TMP a fresh directory.
func TestObjectAgainstNode(t *testing.T) {
	nodetest.Check(t, "testdata/object.js", func(vm *js.Runtime) error { return vm.Set("TMP", t.TempDir()) })
}
