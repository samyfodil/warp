// Package stream is Node.js's "stream" core module, "stream/promises" and "stream/consumers":
// Readable, Writable, Duplex, Transform, PassThrough, pipeline, finished, compose, addAbortSignal,
// Readable.from, Duplex.from, the stream operators, the web stream adapters behind fromWeb and
// toWeb, and the consumers, all in Go; web streams (nodejs/webstreams) take part as pipeline and
// compose stages and in finished.
package stream

import (
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	_ "github.com/samyfodil/warp/nodejs/string_decoder" // Readable.setEncoding
)

func init() {
	builtin.CoreModule("stream", "stream")
	builtin.CoreModule("stream/promises", "stream/promises")
}
