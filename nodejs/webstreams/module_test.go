package webstreams_test

import (
	"os"
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/node"
)

// The streams as node has them: reading, async iteration, tee, pipeTo, pipeThrough, byte streams
// with BYOB readers, strategies, errors and stream/web.
func TestStreams(t *testing.T) { nodetest.Check(t, "testdata/streams.js", nil) }

// util.inspect of the interfaces: the stream states, the strategies' high-water marks and a
// transform stream's backpressure.
func TestInspect(t *testing.T) { nodetest.Check(t, "testdata/inspect.js", nil) }

// A reader's closed promise after releaseLock: rejected with node's ERR_INVALID_STATE however it was
// asked for (the attribute first, or a reaction attached before), for an open, a closed and an errored
// stream, with a read pending, for a BYOB reader and for the readers tee releases.
func TestReleasedReaderClosed(t *testing.T) { nodetest.Check(t, "testdata/release.js", nil) }

// A writer's ready and closed promises after releaseLock: rejected with node's ERR_INVALID_STATE
// however they were asked for, for an open, a closed, an errored and a backpressured stream, with the
// writers pipeTo uses.
func TestReleasedWriterPromises(t *testing.T) { nodetest.Check(t, "testdata/release_writer.js", nil) }

// A pipe's promise and what it leaves its source and destination: rejected with the error a
// canceled source or an abort signal shut it down with, though the source closes as the cancel runs.
func TestPipeOutcomes(t *testing.T) { nodetest.Check(t, "testdata/pipe_outcomes.js", nil) }

// Transferred streams: the transfer list's errors, the shapes of a transferred ReadableStream,
// WritableStream and TransformStream, chunks, pulls, errors, cancels and aborts across the port, the
// CloneableDOMException a value that does not clone fails with, and when the port is ref'd.
func TestTransfer(t *testing.T) { nodetest.Check(t, "testdata/transfer.js", nil) }

// The order of the events of reading, writing, piping and transforming, as node has it: reads
// pending and fulfilled, pulls, errors and cancels, a writer's queue, pipeTo under backpressure and
// erroring, transforms with flush and backpressure, a pipeThrough chain and a reader loop.
func TestOrder(t *testing.T) { nodetest.Check(t, "testdata/order.js", nil) }

// The microtask each of TestOrder's events runs in: the spec's steps, which take fewer than node's
// JavaScript in places (testdata/order.ticks.txt is warp's), so a step that gains or loses a
// microtask shows.
func TestOrderTicks(t *testing.T) {
	want, err := os.ReadFile("testdata/order.ticks.txt")
	if err != nil {
		t.Fatal(err)
	}
	ticks := func(r *js.Runtime) error { return r.Set("withTicks", true) }
	for _, tier := range nodetest.Tiers {
		t.Run(tier.Name, func(t *testing.T) {
			if got := nodetest.Run(t, "testdata/order.js", ticks, tier.Opts...); got != string(want) {
				nodetest.Diff(t, got, string(want))
			}
		})
	}
}

// A BYOB request's respond checks bytesWritten as node does, before any conversion.
func TestRespondArgument(t *testing.T) { nodetest.Check(t, "testdata/respond.js", nil) }
