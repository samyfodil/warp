package node_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/node"
)

// V8's stack trace API under node: prepareStackTrace, CallSites, captureStackTrace.
func TestStackTrace(t *testing.T) { nodetest.Check(t, "testdata/stacktrace.js", nil) }

func TestReplacedErrorGlobals(t *testing.T) { nodetest.Check(t, "testdata/replaced_errors.js", nil) }

// The library functions warp writes in Go show node's frames for them, at node's positions and with
// their receivers: emit, processTicksAndRejections, runNextTicks, and the timers' JS called on process.
//
// Ablate: run emit's listener outside its InFrame (the emit lines lose their frame); RunCallbacks for
// the ticks (every tick shows 85:11); call processTimers on undefined (process. goes from its frames).
func TestInternalFrames(t *testing.T) { nodetest.Check(t, "testdata/internal_frames.js", nil) }

// With captureRejections, addCatch, its rejection handler and emitUnhandledRejectionOrErr run in
// node's frames too, at each property access and call that runs user code, and the rejection method
// is read twice, as node reads it.
//
// Ablate: skip MoveFrame(s.thenCall) in addCatch (then call and then each show 362:26); read
// kRejection once (the second rejection getter line goes).
func TestCaptureRejectionFrames(t *testing.T) { nodetest.Check(t, "testdata/capture_frames.js", nil) }

// An unnamed function's frame shows the name V8's FuncNameInferrer gave it: what it was assigned or
// passed to, as the parse that compiled it saw them, after the name of the function V8 compiled that
// code as when that starts with an uppercase letter; none for a function V8 compiles eagerly, which
// all of those in node's snapshot are.
//
// Ablate: return "" from Inferred.Of (every case but internal fails); compile every builtin eagerly
// in builtinOrigin (internal fails at the ES module loader's frame), or none (at webidl's); drop the
// Eager check of a function in module.inferredName (edges fails at paren-fn).
func TestInferredNames(t *testing.T) {
	for _, c := range []string{"inferred_names.js", "inferred_names_units.js", "inferred_names_units_esm.mjs", "inferred_names_edges.js",
		"inferred_names_frames.js", "inferred_names_arrows.js", "inferred_names_params.js", "inferred_names_leftover.js",
		"inferred_names_internal.js"} {
		t.Run(c, func(t *testing.T) { nodetest.Check(t, "testdata/"+c, nil) })
	}
}

func TestV17Errors(t *testing.T) { nodetest.Check(t, "testdata/v17_errors.js", nil) }

func TestV17JSONStrings(t *testing.T) { nodetest.Check(t, "testdata/v17_json_strings.js", nil) }

func TestV17EventLoop(t *testing.T) { nodetest.Check(t, "testdata/v17_eventloop.js", nil) }

// Constructors lib defines with class syntax are real classes, Go-made or not: how util.inspect
// prints them, calling them without new, their descriptors, instances and inheritance chain.
func TestClassShape(t *testing.T) { nodetest.Check(t, "testdata/classes.js", nil) }

// The classes' constructors call nothing a patch of Function.prototype.apply or call reaches but
// what node's do.
func TestClassesPatched(t *testing.T) { nodetest.Check(t, "testdata/classes_patched.js", nil) }
