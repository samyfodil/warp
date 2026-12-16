package util_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// internal/util/types' exports and their shapes, the typed-array predicates over every kind of value,
// isKeyObject and isCryptoKey and the frames of what is thrown through them, against node with
// --expose-internals.
func TestInternalTypes(t *testing.T) {
	nodetest.Check(t, "testdata/internal_util_types.js", func(vm *js.Runtime) error {
		m, err := builtin.Require(vm, "internal/util/types")
		if err != nil {
			return err
		}
		return vm.Set("internalTypes", m)
	})
}
