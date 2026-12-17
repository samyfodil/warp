package util_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// internal/validators: every export's shape, what each accepts, returns and throws, and the frames
// of what is thrown through it and of the user code it runs, against node with --expose-internals.
func TestValidators(t *testing.T) {
	nodetest.Check(t, "testdata/validators.js", func(vm *js.Runtime) error {
		m, err := builtin.Require(vm, "internal/validators")
		if err != nil {
			return err
		}
		return vm.Set("internalValidators", m)
	})
}
