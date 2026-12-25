package util_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// internal/util/comparisons: isDeepEqual, isDeepStrictEqual and isPartialStrictEqual over each kind
// of value, what they do on the values in order, and node's frames under user code they call,
// against node with --expose-internals.
func TestComparisons(t *testing.T) {
	nodetest.Check(t, "testdata/comparisons.js", func(vm *js.Runtime) error {
		m, err := builtin.Require(vm, "internal/util/comparisons")
		if err != nil {
			return err
		}
		return vm.Set("internalComparisons", m)
	})
}
