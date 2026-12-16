package modules_test

import (
	"path/filepath"
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// check runs a fixture that is handed the internal module id as global, and TMP a fresh directory.
func check(t *testing.T, file, id, global string) {
	nodetest.Check(t, file, func(vm *js.Runtime) error {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			return err
		}
		if err := vm.Set("TMP", dir); err != nil {
			return err
		}
		m, err := builtin.Require(vm, id)
		if err != nil {
			return err
		}
		return vm.Set(global, m)
	})
}

func TestPackageJSONReader(t *testing.T) {
	check(t, "testdata/package_json_reader.js", "internal/modules/package_json_reader", "packageJsonReader")
}

func TestHelpers(t *testing.T) {
	check(t, "testdata/helpers.js", "internal/modules/helpers", "modulesHelpers")
}
