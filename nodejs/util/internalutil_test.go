package util_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// internal/util's every export, its warnings and the frames of what is thrown through it, against
// node with --expose-internals.
func TestInternalUtil(t *testing.T) {
	nodetest.Check(t, "testdata/internal_util.js", func(vm *js.Runtime) error {
		m, err := builtin.Require(vm, "internal/util")
		if err != nil {
			return err
		}
		if err := vm.Set("TMP", t.TempDir()); err != nil {
			return err
		}
		return vm.Set("internalUtil", m)
	})
}

func TestInternalInspect(t *testing.T) {
	nodetest.Check(t, "testdata/internal_inspect.js", func(vm *js.Runtime) error {
		m, err := builtin.Require(vm, "internal/util/inspect")
		if err != nil {
			return err
		}
		return vm.Set("internalInspect", m)
	})
}
