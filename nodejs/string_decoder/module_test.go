package string_decoder_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/string_decoder"
)

// Every encoding fed in splits that cut characters, surrogate pairs and base64 groups; invalid and
// truncated UTF-8; the decoder's state properties; validation.
func TestDecoder(t *testing.T) { nodetest.Check(t, "testdata/decoder.js", nil) }

// StringDecoder's shape as node defines it (a constructor function, function-expression methods,
// "get" accessors), what an instance owns, encodings by every spelling, and calls without new,
// detached, on other receivers, overridden and subclassed.
func TestShape(t *testing.T) { nodetest.Check(t, "testdata/shape.js", nil) }

// StringDecoder's throws in node's frames: the constructor's encodings and receivers, write's argument
// and receiver, end's and text's calls of this.write and buf.slice, the accessors on other receivers.
func TestFrames(t *testing.T) { nodetest.Check(t, "testdata/frames.js", nil) }
