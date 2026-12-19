package messaging_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/node"
)

// structuredClone, MessageChannel ports (async delivery, receiveMessageOnPort, close) and
// BroadcastChannel.
func TestMessaging(t *testing.T) { nodetest.Check(t, "testdata/messaging.js", nil) }

// The transfer list's checks and errors, SharedArrayBuffer sharing, process.env, receiveMessageOnPort,
// a transferred port and ArrayBuffer, BroadcastChannel, and MessagePort's prototype.
func TestTransfer(t *testing.T) { nodetest.Check(t, "testdata/transfer.js", nil) }

// A SharedArrayBuffer's clones: new buffers over the same bytes.
func TestSharedArrayBufferClone(t *testing.T) { nodetest.Check(t, "testdata/sab.js", nil) }

// internal/worker/io: MessagePort's prototype and its ref counting, close callbacks and events,
// receiveMessageOnPort, markAsUncloneable, BroadcastChannel and its errors' frames, and a worker's
// stdio streams.
func TestIO(t *testing.T) { nodetest.Check(t, "testdata/io.js", nil) }

// Messages through node's per-context emitMessage: listeners' frames by each way of listening, a
// port with no hybrid dispatch handing onmessage a MessageEvent, the reads it makes, and the errors
// it throws, kCurrentlyReceivingPorts cleared after a dispatch that throws.
func TestPerContext(t *testing.T) { nodetest.Check(t, "testdata/per_context.js", nil) }
