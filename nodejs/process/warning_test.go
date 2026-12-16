package process_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// process.emitWarning and emitWarningSync against node: the frames of what they throw and of the
// warnings they make.
func TestWarningFrames(t *testing.T) {
	nodetest.Check(t, "testdata/warning_frames.js", func(vm *js.Runtime) error {
		m, err := builtin.Require(vm, "internal/process/warning")
		if err != nil {
			return err
		}
		return vm.Set("internalWarning", m)
	})
}
