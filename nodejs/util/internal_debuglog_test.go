package util_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// internal/util/debuglog's every export, its loggers and timers, their warnings and the frames of
// what is thrown through them, against node with --expose-internals.
func TestInternalDebuglog(t *testing.T) {
	nodetest.Check(t, "testdata/internal_debuglog.js", func(vm *js.Runtime) error {
		m, err := builtin.Require(vm, "internal/util/debuglog")
		if err != nil {
			return err
		}
		return vm.Set("internalDebuglog", m)
	})
}

// internal/constants: its keys, values and EOL, against node with --expose-internals.
func TestInternalConstants(t *testing.T) {
	nodetest.Check(t, "testdata/internal_constants.js", func(vm *js.Runtime) error {
		m, err := builtin.Require(vm, "internal/constants")
		if err != nil {
			return err
		}
		return vm.Set("internalConstants", m)
	})
}

// internal/options: its exports, values, info, schema and TLS warning, against node with
// --expose-internals.
func TestInternalOptions(t *testing.T) {
	nodetest.Check(t, "testdata/internal_options.js", func(vm *js.Runtime) error {
		m, err := builtin.Require(vm, "internal/options")
		if err != nil {
			return err
		}
		return vm.Set("internalOptions", m)
	})
}
