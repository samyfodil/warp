package encoding_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/node"
)

// TextEncoder, TextDecoder (streaming, fatal, BOM, labels, legacy encodings) and their streams.
func TestEncoding(t *testing.T) { nodetest.Check(t, "testdata/encoding.js", nil) }

// TextEncoder.prototype.encode and encodeInto, their hot calls answered by machine code (js.FastEncode,
// js.FastEncodeInto), and the calls their Go functions answer.
func TestEncodeInto(t *testing.T) { nodetest.Check(t, "testdata/encodeinto.js", nil) }
