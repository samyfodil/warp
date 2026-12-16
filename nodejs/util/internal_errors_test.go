package util_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// internal/errors: every export's shape, every code's classes and the errors each makes, the
// exception factories and the helpers, against node with --expose-internals.
func TestInternalErrors(t *testing.T) {
	nodetest.Check(t, "testdata/internal_errors.js", func(vm *js.Runtime) error {
		m, err := builtin.Require(vm, "internal/errors")
		if err != nil {
			return err
		}
		return vm.Set("internalErrors", m)
	})
}
