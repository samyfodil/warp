package stream_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// Flowing and paused modes, read(n), setEncoding across split characters, object mode,
// highWaterMark backpressure, unshift, Readable.from, async iteration, destroy and errors.
func TestReadable(t *testing.T) { nodetest.Check(t, "testdata/readable.js", nil) }

func TestReadableState(t *testing.T) { nodetest.Check(t, "testdata/readable_state.js", nil) }
func TestWritableState(t *testing.T) { nodetest.Check(t, "testdata/writable_state.js", nil) }
func TestDuplexState(t *testing.T)   { nodetest.Check(t, "testdata/duplex_state.js", nil) }

// write/end/finish, drain, cork/writev, decodeStrings, object mode, final/construct, write after
// end, _write errors, destroy, and the writable* properties.
func TestWritable(t *testing.T) { nodetest.Check(t, "testdata/writable.js", nil) }

// Transform with flush, object-mode splitting, Duplex sides and allowHalfOpen, duplexPair,
// compose, pipe() backpressure, unpipe and fan-out.
func TestTransform(t *testing.T) { nodetest.Check(t, "testdata/transform.js", nil) }

// pipeline and finished in callback and promise forms, error propagation, premature close,
// AbortSignal cancellation, util.promisify.
func TestPipeline(t *testing.T) { nodetest.Check(t, "testdata/pipeline.js", nil) }

// The Readable operators and their validation and abort.
func TestOperators(t *testing.T) { nodetest.Check(t, "testdata/operators.js", nil) }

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
