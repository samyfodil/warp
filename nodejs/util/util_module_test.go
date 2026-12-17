package util_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// The util module: its exports and their shapes, each of its own functions over valid and invalid
// arguments, the order of what it reads, its deprecations and the frames of what is thrown through
// it, against node, which hands the fixture the internal modules with --expose-internals.
func TestUtilModule(t *testing.T) {
	nodetest.Check(t, "testdata/util_module.js", func(vm *js.Runtime) error {
		internals, err := vm.NewObject()
		if err != nil {
			return err
		}
		for _, m := range []struct{ name, id string }{
			{"inspect", "internal/util/inspect"},
			{"debuglog", "internal/util/debuglog"},
			{"internalUtil", "internal/util"},
			{"types", "internal/util/types"},
		} {
			mod, err := builtin.Require(vm, m.id)
			if err != nil {
				return err
			}
			if err := internals.Set(m.name, mod); err != nil {
				return err
			}
		}
		return vm.Set("internals", internals)
	})
}
