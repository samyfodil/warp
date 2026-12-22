package amaro_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/process"
)

func TestAmaroAgainstNode(t *testing.T) {
	nodetest.Check(t, "testdata/amaro.js", func(vm *js.Runtime) error {
		m, err := builtin.Require(vm, "internal/deps/amaro/dist/index")
		if err != nil {
			return err
		}
		return vm.Set("amaro", m)
	})
}
