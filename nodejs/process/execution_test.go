package process_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// internal/process/execution against node: its exports and their identities with process's, tryGetCwd,
// the capture callback, readStdin, and evalScript and evalModuleEntryPoint with their frames.
func TestExecution(t *testing.T) {
	nodetest.Check(t, "testdata/execution.js", func(vm *js.Runtime) error {
		m, err := builtin.Require(vm, "internal/process/execution")
		if err != nil {
			return err
		}
		return vm.Set("executionModule", m)
	})
}
