// Package stream is Node.js's "stream" core module and "stream/promises": Readable, Writable,
// Duplex, Transform, PassThrough, pipeline, finished, compose, addAbortSignal, Readable.from,
// Duplex.from and the stream operators, all in Go; web streams (nodejs/webstreams) take part as
// pipeline and compose stages and in finished.
//
// Not ported: node's internal/webstreams/adapters, behind Readable.fromWeb / toWeb, Writable's and
// Duplex's, and stream/consumers.
package stream

import (
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	_ "github.com/samyfodil/warp/nodejs/string_decoder" // Readable.setEncoding
)

func init() {
	builtin.CoreModule("stream", "stream")
	builtin.CoreModule("stream/promises", "stream/promises")
}
