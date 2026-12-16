package util_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// internal/util/diff and internal/assert/myers_diff: util.diff, its validation errors, myers_diff's
// exports and the diffs assert prints, against node with --expose-internals.
func TestInternalDiff(t *testing.T) {
	nodetest.Check(t, "testdata/internal_util_diff.js", func(vm *js.Runtime) error {
		for name, mod := range map[string]string{"internalMyers": "internal/assert/myers_diff", "internalDiff": "internal/util/diff", "internalColors": "internal/util/colors"} {
			m, err := builtin.Require(vm, mod)
			if err != nil {
				return err
			}
			if err := vm.Set(name, m); err != nil {
				return err
			}
		}
		return nil
	})
}
