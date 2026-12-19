package zlib_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/node"
)

// deflate and inflate as node makes and reads them: the bytes, the stream forms, gzip members,
// dictionaries, params, errors and crc32.
func TestZlib(t *testing.T) { nodetest.Check(t, "testdata/zlib.js", nil) }

// Many streams' asynchronous writes in flight while the collector runs.
func TestZlibInFlight(t *testing.T) { nodetest.Check(t, "testdata/inflight.js", nil) }

// Asynchronous writes the loop steps itself and ones it hands to the thread pool: callbacks after
// write returns, node's bytes, flushed or not, and their inflation.
func TestSteppedWrites(t *testing.T) { nodetest.Check(t, "testdata/stepped_writes.js", nil) }

// The module's direct calls of a handle's write and of its write callback: a write the program put
// on the handle is called, and async_hooks' before and after hooks still bracket the callback.
func TestDirectCalls(t *testing.T) { nodetest.Check(t, "testdata/direct_calls.js", nil) }

// Brotli's encoder and decoder: round trips at every quality and parameter, node's bytes, node
// decoding the engine's, flushes, metadata, trailing, cut and corrupt input, and the handles.
func TestBrotli(t *testing.T) { nodetest.Check(t, "testdata/brotli.js", nil) }

// CompressionStream and DecompressionStream: zlib streams behind web stream pairs.
func TestCompressionStreams(t *testing.T) { nodetest.Check(t, "testdata/compression.js", nil) }

// zlib's classes and helpers on their less travelled paths: options, instance and export shape,
// flush, params, reset, close, maxOutputLength, input conversion, early ends and errors.
func TestZlibPaths(t *testing.T) { nodetest.Check(t, "testdata/zlib_paths.js", nil) }

// zlib reached past its API: missing callbacks and receivers that are no streams, what the methods
// return, Brotli and zstd params, frozen DeflateRaw options, the options' reads in node's order, the
// Zstd classes' prototypes, and a synchronous zlib error in an uncaught exception handler, an fs
// callback and an immediate.
func TestZlibHostile(t *testing.T) { nodetest.Check(t, "testdata/zlib_hostile.js", nil) }

// zlib's calls into JS in callback scopes: a throwing 'data' listener, completion callback or
// onerror reported inside the scope, a synchronous write's throwing onerror back to the caller, and
// a synchronous zlib error in a 'beforeExit' listener.
func TestCallbackScope(t *testing.T) { nodetest.Check(t, "testdata/callback_scope.js", nil) }
