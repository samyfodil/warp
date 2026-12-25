package process_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// internal/process/pre_execution against node: its exports, and its steps run again in a running
// process.
func TestPreExecution(t *testing.T) {
	nodetest.Check(t, "testdata/pre_execution.js", func(vm *js.Runtime) error {
		m, err := builtin.Require(vm, "internal/process/pre_execution")
		if err != nil {
			return err
		}
		return vm.Set("preExecutionModule", m)
	})
}
