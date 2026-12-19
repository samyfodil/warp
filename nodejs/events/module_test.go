package events_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/util"
)

// Ordering (on / prepend / once / prependOnce), removal and addition during emit, the
// newListener / removeListener events, the error event with and without a listener, errorMonitor,
// argument validation, max listeners, inheritance and captureRejections.
func TestEmitter(t *testing.T) { nodetest.Check(t, "testdata/emitter.js", nil) }

// events.once (resolve, reject on 'error', the error event itself), events.on, the
// MaxListenersExceededWarning emitted on process, and process being an EventEmitter.
func TestAsync(t *testing.T) { nodetest.Check(t, "testdata/async.js", nil) }

// EventEmitter's shape, the static helpers on EventTargets, EventEmitterAsyncResource, events.on's
// watermarks, close events and signals, captureRejections, addAbortListener and the unhandled
// 'error' paths.
func TestShape(t *testing.T) { nodetest.Check(t, "testdata/shape.js", nil) }

// Through what a program can replace: EventEmitter.init and its call, _events and _eventsCount set by
// hand, listener arrays edited from outside, and 'error' as a String object.
func TestPatched(t *testing.T) { nodetest.Check(t, "testdata/patched.js", nil) }

// internal/events/symbols: kFirstEventParam, which events.on takes, against node with
// --expose-internals.
func TestInternalSymbols(t *testing.T) {
	nodetest.Check(t, "testdata/internal_symbols.js", func(r *js.Runtime) error {
		m, err := builtin.Require(r, "internal/events/symbols")
		if err != nil {
			return err
		}
		return r.Set("eventSymbols", m)
	})
}
