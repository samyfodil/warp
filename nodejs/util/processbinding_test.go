package util_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// process.binding('util') and process.binding('natives') through internal/legacy/processbinding,
// against node with --expose-internals.
func TestProcessBinding(t *testing.T) {
	nodetest.Check(t, "testdata/processbinding.js", func(vm *js.Runtime) error {
		m, err := builtin.Require(vm, "internal/legacy/processbinding")
		if err != nil {
			return err
		}
		return vm.Set("processBindingModule", m)
	})
}
