package require_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"

	// The core modules the cases import.
	_ "github.com/samyfodil/warp/nodejs/events"
	_ "github.com/samyfodil/warp/nodejs/fs"
	_ "github.com/samyfodil/warp/nodejs/path"
	_ "github.com/samyfodil/warp/nodejs/util"
)

// The ES module cases run as node runs them (an .mjs case is the main entry point, a .js case is
// required from a main script), from testdata/esm, whose node_modules hold the fixture packages.
// Each compares its output with what node v23.11.1 printed (nodetest/gen.js).

func TestESMResolve(t *testing.T)  { nodetest.Check(t, "testdata/esm/resolve.mjs", nil) }
func TestESMInterop(t *testing.T)  { nodetest.Check(t, "testdata/esm/interop.mjs", nil) }
func TestRequireESM(t *testing.T)  { nodetest.Check(t, "testdata/esm/require-esm.js", nil) }
func TestESMCycle(t *testing.T)    { nodetest.Check(t, "testdata/esm/cycle.mjs", nil) }
func TestESMTopLevel(t *testing.T) { nodetest.Check(t, "testdata/esm/tla.mjs", nil) }

// The async frames of a trace taken under top-level await end at the module's frame, never in the
// loader awaiting the module's evaluation or in an importer.
func TestESMTopLevelFrames(t *testing.T) { nodetest.Check(t, "testdata/esm/tla-frames.mjs", nil) }

// Module syntax detection: .js files no package.json types are ES modules by their syntax, imported
// or required, with node's warning (once per package.json) on stderr.
func TestESMDetect(t *testing.T) { nodetest.CheckProcess(t, "testdata/esm/typeless.mjs", false) }

// An ES module main entry point that throws, synchronously or after top-level await: the process
// ends as node's does (the report on stderr, exit code 1). The throw's source-line header is compared
// too.
func TestESMUncaught(t *testing.T) {
	t.Run("throws", func(t *testing.T) { nodetest.CheckProcess(t, "testdata/esm/throws.mjs", true) })
	t.Run("async", func(t *testing.T) { nodetest.CheckProcess(t, "testdata/esm/throws-async.mjs", false) })
}

// process.setSourceMapsEnabled against node: off by default, and a module maps its frames only when
// it loaded while they were on.
func TestSourceMapsAgainstNode(t *testing.T) {
	nodetest.Check(t, "testdata/sourcemaps.js", func(vm *js.Runtime) error { return vm.Set("TMP", t.TempDir()) })
}
