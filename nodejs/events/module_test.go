package events_test

import (
	"testing"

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
