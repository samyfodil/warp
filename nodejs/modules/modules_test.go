package modules_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

func TestPackageJSONReader(t *testing.T) {
	nodetest.Check(t, "testdata/package_json_reader.js", func(vm *js.Runtime) error {
		m, err := builtin.Require(vm, "internal/modules/package_json_reader")
		if err != nil {
			return err
		}
		return vm.Set("packageJsonReader", m)
	})
}
