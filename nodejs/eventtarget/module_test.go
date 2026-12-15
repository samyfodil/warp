package eventtarget_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// Event, CustomEvent, EventTarget, NodeEventTarget and AbortSignal's prototype as scripts see them:
// own keys, descriptors, names and lengths, the instances' keys, util.inspect.
func TestShape(t *testing.T) { nodetest.Check(t, "testdata/event_shape.js", nil) }

// The listener rules: order, once, capture, duplicates, removal and addition during a dispatch,
// stopImmediatePropagation and resisting listeners, handleEvent, errors, the options' reads, the
// signal option, NodeEventTarget's methods and warnings, nested dispatch.
func TestDispatch(t *testing.T) { nodetest.Check(t, "testdata/event_dispatch.js", nil) }

// The errors both modules throw and the frames node's stack traces show for them and around the
// listeners they call.
func TestErrors(t *testing.T) { nodetest.Check(t, "testdata/event_errors.js", nil) }

// AbortController and AbortSignal: the classes, abort, AbortSignal.abort / timeout / any,
// onabort, util.aborted, events.once with a signal, transferable signals.
func TestAbortAPI(t *testing.T) { nodetest.Check(t, "testdata/abort_api.js", nil) }
