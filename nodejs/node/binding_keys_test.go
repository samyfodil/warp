package node_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// The bindings' keys in node's order: their functions, constants and classes, and each class's
// methods with its constructor last.
func TestBindingKeys(t *testing.T) {
	nodetest.Check(t, "testdata/binding_keys.js", func(r *js.Runtime) error {
		f, err := r.NewFunction("internalBindingForTest", func(call js.FunctionCall) (js.Value, error) {
			return builtin.Binding(r, call.Argument(0).String())
		})
		if err != nil {
			return err
		}
		return r.Set("internalBindingForTest", f)
	})
}
