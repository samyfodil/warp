package builtin_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// internal/process/permission: isEnabled, and has's validation, frames and answers, against node
// with --expose-internals.
func TestPermission(t *testing.T) {
	nodetest.Check(t, "testdata/permission.js", func(r *js.Runtime) error {
		m, err := builtin.Require(r, "internal/process/permission")
		if err != nil {
			return err
		}
		return r.Set("permission", m)
	})
}
