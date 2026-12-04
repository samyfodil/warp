// Package stream is Node.js's "stream" core module and "stream/promises": Readable, Writable,
// Duplex, Transform, PassThrough, pipeline, finished, compose, addAbortSignal, Readable.from and
// the stream operators. The classes, the module objects, Readable.from and pipeline are Go;
// compose, duplexify and the operators are still Node v23.11.1's own lib/internal/streams/*.js
// (lib/), run by the builtin loader (nodejs/internal/builtin) with the internals they need.
//
// Not ported: the web-streams adapters (Readable.fromWeb / toWeb, Duplex.fromWeb / toWeb and
// web streams as pipeline or compose stages), since warp has no web streams; stream/web and
// stream/consumers, for the same reason.
package stream

import (
	"embed"

	"github.com/samyfodil/warp/nodejs/internal/builtin"
	_ "github.com/samyfodil/warp/nodejs/string_decoder" // Readable.setEncoding
)

//go:embed lib
var lib embed.FS

func init() {
	builtin.RegisterFS(lib, "lib")
	builtin.CoreModule("stream", "stream")
	builtin.CoreModule("stream/promises", "stream/promises")
}
