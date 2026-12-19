package sourcemap_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/node"
)

// SourceMap as module.SourceMap: its shape, the constructor's checks and its reads of a payload,
// the decoding of mappings and sections, findEntry and findOrigin, with node's frames.
func TestSourceMapFrames(t *testing.T) {
	nodetest.Check(t, "testdata/source_map_frames.js", func(r *js.Runtime) error {
		m, err := builtin.Require(r, "internal/source_map/source_map")
		if err != nil {
			return err
		}
		return r.Set("sourceMapInternals", m)
	})
}

// The source map cache and the stack traces mapped through it, as module's functions show them.
func TestCacheFrames(t *testing.T) {
	nodetest.Check(t, "testdata/cache_frames.js", func(r *js.Runtime) error {
		m, err := builtin.Require(r, "internal/source_map/source_map_cache")
		if err != nil {
			return err
		}
		return r.Set("sourceMapCache", m)
	})
}

// SourceMapCacheMap: its entries, iterator and private member checks, with node's frames.
func TestCacheMapFrames(t *testing.T) {
	nodetest.Check(t, "testdata/cache_map.js", func(r *js.Runtime) error {
		m, err := builtin.Require(r, "internal/source_map/source_map_cache_map")
		if err != nil {
			return err
		}
		return r.Set("sourceMapCacheMap", m)
	})
}

// Stack traces while source maps are on: frames mapped to their original positions and names.
func TestPrepareFrames(t *testing.T) { nodetest.Check(t, "testdata/prepare_frames.js", nil) }
