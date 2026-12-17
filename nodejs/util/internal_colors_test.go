package util_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// internal/util/colors' exports, shouldColorize over streams and FORCE_COLOR, refresh and the frames
// of what is thrown through them, against node with --expose-internals.
func TestInternalColors(t *testing.T) {
	nodetest.Check(t, "testdata/internal_util_colors.js", func(vm *js.Runtime) error {
		m, err := builtin.Require(vm, "internal/util/colors")
		if err != nil {
			return err
		}
		return vm.Set("internalColors", m)
	})
}
