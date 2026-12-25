package stream_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// Flowing and paused modes, read(n), setEncoding across split characters, object mode,
// highWaterMark backpressure, unshift, Readable.from, async iteration, destroy and errors.
func TestReadable(t *testing.T) { nodetest.Check(t, "testdata/readable.js", nil) }
func TestFrames(t *testing.T)   { nodetest.Check(t, "testdata/frames.js", nil) }

// stream/consumers over node streams, web streams and async iterables: results, errors, the
// iterator's close, and the ticks each takes.
func TestConsumers(t *testing.T) { nodetest.Check(t, "testdata/consumers.js", nil) }

// internal/streams/utils' stream-kind predicates over each kind of value, their reads in node's
// order, and the frames of a throw from each read, against node with --expose-internals.
//
// Ablate: in isNodeStreamOf, read on before write (the read order and the 74:54 frame change).
func TestUtilsFrames(t *testing.T) {
	nodetest.Check(t, "testdata/utils_frames.js", func(vm *js.Runtime) error {
		m, err := builtin.Require(vm, "internal/streams/utils")
		if err != nil {
			return err
		}
		return vm.Set("streamUtils", m)
	})
}

// With NODE_DEBUG=stream, readable's debug lines, at node's places and in node's order.
//
// Ablate: drop the "need readable" line from read (the read lines lose it).
func TestDebuglog(t *testing.T) {
	t.Setenv("NODE_DEBUG", "stream")
	nodetest.Check(t, "testdata/debuglog.js", nil)
}

func TestReadableState(t *testing.T) { nodetest.Check(t, "testdata/readable_state.js", nil) }
func TestWritableState(t *testing.T) { nodetest.Check(t, "testdata/writable_state.js", nil) }
func TestDuplexState(t *testing.T)   { nodetest.Check(t, "testdata/duplex_state.js", nil) }

// Every export, class static and prototype property, and each function's name, length, own keys and
// constructibility.
func TestShape(t *testing.T) { nodetest.Check(t, "testdata/shape.js", nil) }

// The _stream_ modules: stream's classes under their old names, and _stream_wrap's deprecation.
func TestOldNames(t *testing.T) { nodetest.CheckProcess(t, "testdata/oldnames.js", false) }

// _undestroy on readable, writable and one-sided duplex streams, before and after a destroy, and on
// plain-object states.
//
// Ablate: leave reading set when undestroy resets a readable state (the undestroyed readable reads).
func TestUndestroy(t *testing.T) { nodetest.Check(t, "testdata/undestroy.js", nil) }

// write/end/finish, drain, cork/writev, decodeStrings, object mode, final/construct, write after
// end, _write errors, destroy, and the writable* properties.
func TestWritable(t *testing.T) { nodetest.Check(t, "testdata/writable.js", nil) }

// Transform with flush, object-mode splitting, Duplex sides and allowHalfOpen, duplexPair,
// compose, pipe() backpressure, unpipe and fan-out.
func TestTransform(t *testing.T) { nodetest.Check(t, "testdata/transform.js", nil) }

// pipeline and finished in callback and promise forms, error propagation, premature close,
// AbortSignal cancellation, util.promisify.
func TestPipeline(t *testing.T) { nodetest.Check(t, "testdata/pipeline.js", nil) }

// pipeline's other paths: arrays, iterables and functions at each position, a destination
// function's promise, backpressure, { end: false }, a pre-aborted signal, the listeners left on a
// readable last stream, late errors, web streams, and the argument and return value errors.
func TestPipelinePaths(t *testing.T) { nodetest.Check(t, "testdata/pipeline_paths.js", nil) }

// The option spreads of Readable.from, Readable.wrap and Transform define options' keys on a
// fresh object: no setter runs and an own __proto__ key stays a key.
func TestOptionsSpread(t *testing.T) { nodetest.Check(t, "testdata/options_spread.js", nil) }

// The Readable operators and their validation and abort.
func TestOperators(t *testing.T) { nodetest.Check(t, "testdata/operators.js", nil) }

// The operators' ticks per chunk, map's concurrency, thenables, throws and rejections, the signal,
// an early end closing the source, plain async iterables, flatMap's kinds, the promise operators'
// early exits, reduce's and toArray's paths, and the argument errors.
func TestOperatorsPaths(t *testing.T) { nodetest.Check(t, "testdata/operators_paths.js", nil) }

// compose's checks, ticks, backpressure, one-sided and closed composes, destroys and errors,
// function and web-stream ends; Duplex.from of every kind of body, a pair's property reads, and
// the Duplexify class.
func TestComposePaths(t *testing.T) { nodetest.Check(t, "testdata/compose_paths.js", nil) }

// The web stream adapters: Readable, Writable and Duplex fromWeb and toWeb, both ways against a
// chain of reactions, backpressure, ends, errors, premature closes, zlib failures, cancels and
// aborts, destroyed and one-sided streams, string encodings, writev, signals and the checks.
func TestAdapters(t *testing.T) { nodetest.Check(t, "testdata/adapters.js", nil) }

// The StreamBase adapters, which only node's own code reaches: the case gets the module and the
// bindings it scripts a handle with.
func TestAdaptersStreamBase(t *testing.T) {
	setup := func(r *js.Runtime) error {
		for _, g := range []struct {
			name string
			get  func() (js.Value, error)
		}{
			{"adapters", func() (js.Value, error) { return builtin.Require(r, "internal/webstreams/adapters") }},
			{"streamWrap", func() (js.Value, error) { return builtin.Binding(r, "stream_wrap") }},
			{"uv", func() (js.Value, error) { return builtin.Binding(r, "uv") }},
		} {
			v, err := g.get()
			if err != nil {
				return err
			}
			if err := r.Set(g.name, v); err != nil {
				return err
			}
		}
		return nil
	}
	nodetest.Check(t, "testdata/adapters_streambase.js", setup)
}

// finished() on web streams: settled after and before the call, errors, an abort whose sink's abort
// is pending, a transform's sides, the order against reader.closed and writer.closed.
func TestEosWeb(t *testing.T) { nodetest.Check(t, "testdata/eos_web.js", nil) }

// The legacy Stream class: pipe() with backpressure, end and close, { end: false }, stdio dests,
// error re-emission and cleanup, and eventNames().
func TestLegacy(t *testing.T) { nodetest.Check(t, "testdata/legacy.js", nil) }

// The flag getters (destroyed, writable, writableEnded, closed, readableEnded) read from hot code.
func TestStateGetters(t *testing.T) { nodetest.Check(t, "testdata/state_getters.js", nil) }

// duplexPair: data, end, zero-length writes, object mode and backpressure between the two sides.
func TestDuplexPair(t *testing.T) { nodetest.Check(t, "testdata/duplexpair.js", nil) }

// Readable.from: strings, buffers, sync and async iterables, promises among values, null chunks,
// the iterator's throw and return on destroy, and the order of its ticks.
func TestFrom(t *testing.T) { nodetest.Check(t, "testdata/from.js", nil) }

// The module's own surface: key order, operator methods, promises and promisify.custom getters,
// legacy helpers, and stream/promises.
func TestModule(t *testing.T) { nodetest.Check(t, "testdata/module.js", nil) }

// stream/promises: errors thrown by getters while pipeline classifies its last argument, and
// a replaced global Promise.
func TestPromisesEdge(t *testing.T) { nodetest.Check(t, "testdata/promises_edge.js", nil) }

// Readable.from awaits a promise of a subclass with the thenable jobs the engine adds.
func TestFromSubclass(t *testing.T) { nodetest.Check(t, "testdata/from_subclass.js", nil) }

// stream/promises.pipeline makes no host function per call: the Runtime's host function table
// does not grow with the calls, with or without trailing options.
func TestPromisesPipelineNoHostFunctionPerCall(t *testing.T) {
	setup := func(r *js.Runtime) error {
		count, err := r.NewFunction("hostFunctionCount", func(js.FunctionCall) (js.Value, error) {
			return r.ToValue(r.HostFunctionCount())
		})
		if err != nil {
			return err
		}
		return r.Set("hostFunctionCount", count)
	}
	const want = "pipeline 100 49 x 0\n"
	for _, tier := range nodetest.Tiers {
		t.Run(tier.Name, func(t *testing.T) {
			if got := nodetest.Run(t, "testdata/promises_funcs.js", setup, tier.Opts...); got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
}

// internal/streams/utils' state predicates: the export order, what each answers for each kind of
// stream-like value, its reads in order (into the stream and its states), and the frames of a
// throw from each read, against node with --expose-internals.
//
// Ablate: in isErroredOf, read _writableState before _readableState for errorEmitted (the reads
// and the 311:26 and 312:26 frames change).
func TestUtilsPredicates(t *testing.T) {
	nodetest.Check(t, "testdata/utils_predicates.js", func(vm *js.Runtime) error {
		m, err := builtin.Require(vm, "internal/streams/utils")
		if err != nil {
			return err
		}
		return vm.Set("streamUtils", m)
	})
}
