package webidl_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// internal/webidl: what each function returns, reads and calls, in what order, and the frames of
// its throws. webidl.node.txt is node's output with --expose-internals.
func TestWebIDLModule(t *testing.T) {
	nodetest.Check(t, "testdata/webidl.js", func(r *js.Runtime) error {
		m, err := builtin.Require(r, "internal/webidl")
		if err != nil {
			return err
		}
		return r.Set("webidlModule", m)
	})
}
