package util_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// internal/util/inspector: isUsingInspector, getInspectPort, isInspectorMessage and
// installConsoleExtensions, their RegExp statics and frames, against node with --expose-internals.
func TestInternalInspector(t *testing.T) {
	nodetest.Check(t, "testdata/internal_inspector.js", func(r *js.Runtime) error {
		m, err := builtin.Require(r, "internal/util/inspector")
		if err != nil {
			return err
		}
		return r.Set("inspectorUtil", m)
	})
}
