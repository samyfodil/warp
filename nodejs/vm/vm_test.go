package vm_test

import (
	"testing"
	"time"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/node"
)

// interruptSoon gives a case interruptSoon(ms): after ms, SIGINT offered to the process's runs as
// cmd/warp offers a real one, until a run breaking on it takes it.
func interruptSoon(r *js.Runtime) error {
	f, err := r.NewFunction("interruptSoon", func(c js.FunctionCall) (js.Value, error) {
		ms, err := c.Argument(0).ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		go func() {
			time.Sleep(time.Duration(ms) * time.Millisecond)
			for end := time.Now().Add(10 * time.Second); time.Now().Before(end) && !eventloop.InterruptSigint(); {
				time.Sleep(time.Millisecond)
			}
		}()
		return js.Value{}, nil
	})
	if err != nil {
		return err
	}
	return r.Set("interruptSoon", f)
}

// internal/vm/module's classes as scripts see them under --experimental-vm-modules: their shapes,
// the constructors' checks and the order they read options in, identifiers, the getters, link and
// evaluate with every way a linker can fail, SyntheticModule's exports, createCachedData, inspect,
// and importModuleDynamicallyWrap, with node's frames.
func TestModuleFrames(t *testing.T) {
	nodetest.Check(t, "testdata/module_frames.js", func(r *js.Runtime) error {
		m, err := builtin.Require(r, "internal/vm/module")
		if err != nil {
			return err
		}
		if err := r.Set("vmModule", m); err != nil {
			return err
		}
		return interruptSoon(r)
	})
}

// Scripts run under a timeout or breaking on SIGINT, nested in each other: the bound of a run made
// from JS ends that run alone.
func TestBoundedRuns(t *testing.T) {
	nodetest.Check(t, "testdata/bounded_runs.js", interruptSoon)
}

// V8's magic comments: the code `//# sourceURL=` names in stack frames and eval origins, and a
// Script's sourceMapURL from `//# sourceMappingURL=`, with the forms V8's scanner takes and clears.
func TestSourceURL(t *testing.T) {
	nodetest.Check(t, "testdata/source_url.js", nil)
}

// Code generation from strings per context, with source maps off and on: a context whose
// codeGeneration.strings is false refuses eval of any value and Function, every other allows them.
func TestCodegenStrings(t *testing.T) {
	nodetest.Check(t, "testdata/codegen_strings.js", nil)
}

// displayErrors: the source line and caret a run adds to the stack of the error it throws, and the
// throws it leaves alone.
func TestDisplayErrors(t *testing.T) {
	nodetest.Check(t, "testdata/display_errors.js", nil)
}
