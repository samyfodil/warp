package url_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// internal/data_url's dataURLProcessor: data: URLs, what it reads and calls and in what order, and
// the frames of its throws. data_url.node.txt is node's output with --expose-internals.
func TestDataURL(t *testing.T) {
	nodetest.Check(t, "testdata/data_url.js", func(r *js.Runtime) error {
		m, err := builtin.Require(r, "internal/data_url")
		if err != nil {
			return err
		}
		return r.Set("dataURLModule", m)
	})
}
