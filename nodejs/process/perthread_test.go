package process_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// internal/process/per_thread against node: its exports, wrapProcessMethods over a logging binding,
// hrtime, ref and unref, buildAllowedFlags, and the frames of process's methods made from it.
func TestPerThread(t *testing.T) {
	nodetest.Check(t, "testdata/per_thread.js", func(vm *js.Runtime) error {
		m, err := builtin.Require(vm, "internal/process/per_thread")
		if err != nil {
			return err
		}
		return vm.Set("perThreadModule", m)
	})
}
