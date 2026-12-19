package zlib

import (
	"encoding/binary"
	"math"

	"github.com/samyfodil/warp/internal/zlib"
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/internal/brotli"
)

// brotliContext is node's BrotliEncoderContext or BrotliDecoderContext. As node's, a reset makes a
// new state without the parameters init set, and keeps the decoder's last error.
type brotliContext struct {
	mode    int
	enc     *brotli.Encoder
	dec     *brotli.Decoder
	in, out []byte
	flush   int
	encoded bool // the encoder's last step succeeded
	decoded int  // the decoder's last BrotliDecoderResult
	errCode int  // the decoder's error, once it has had one
}

func newBrotliContext(mode int) *brotliContext {
	return &brotliContext{mode: mode, decoded: brotli.DecoderResultSuccess}
}

func (c *brotliContext) setBuffers(in, out []byte) { c.in, c.out = in, out }
func (c *brotliContext) setFlush(flush int)        { c.flush = flush }
func (c *brotliContext) remaining() (int, int)     { return len(c.in), len(c.out) }

func (c *brotliContext) init() {
	if c.mode == modeBrotliEncode {
		c.enc = brotli.NewEncoder()
	} else {
		c.dec = brotli.NewDecoder()
	}
}

// setParams is SetParams: one of init's parameters.
func (c *brotliContext) setParams(key int, value uint32) *compressionError {
	var ok bool
	if c.mode == modeBrotliEncode {
		ok = c.enc.SetParameter(key, value)
	} else {
		ok = c.dec.SetParameter(key, value)
	}
	if !ok {
		return &compressionError{message: "Setting parameter failed", code: "ERR_BROTLI_PARAM_SET_FAILED", err: -1}
	}
	return nil
}

func (c *brotliContext) work() {
	if c.mode == modeBrotliEncode {
		nin, nout, ok := c.enc.CompressStream(c.flush, c.in, c.out)
		c.in, c.out, c.encoded = c.in[nin:], c.out[nout:], ok
		return
	}
	nin, nout, result := c.dec.DecompressStream(c.in, c.out)
	c.in, c.out, c.decoded = c.in[nin:], c.out[nout:], result
	if result == brotli.DecoderResultError {
		c.errCode = c.dec.ErrorCode()
	}
}

func (c *brotliContext) errorInfo() *compressionError {
	if c.mode == modeBrotliEncode {
		if !c.encoded {
			return &compressionError{message: "Compression failed", code: "ERR_BROTLI_COMPRESSION_FAILED", err: -1}
		}
		return nil
	}
	switch {
	case c.errCode != 0:
		return &compressionError{message: "Decompression failed", code: "ERR_" + brotli.ErrorString(c.errCode), err: c.errCode}
	case c.flush == brotli.OperationFinish && c.decoded == brotli.DecoderResultNeedsMoreInput:
		// Brotli has no end of input of its own: a stream that ends where more is needed is cut.
		return &compressionError{message: "unexpected end of file", code: "Z_BUF_ERROR", err: zlib.BufError}
	}
	return nil
}

func (c *brotliContext) reset() *compressionError {
	c.init()
	return nil
}

func (c *brotliContext) close() {
	c.enc, c.dec = nil, nil
	c.mode = modeNone
}

// brotliClass is BrotliEncoder or BrotliDecoder: new (mode), init(params, writeResult,
// writeCallback), and a params that does nothing, as node's.
func brotliClass(r *js.Runtime, name string) (js.Value, error) {
	return streamClass(r, name, func(call js.FunctionCall) (context, error) {
		mode, err := call.Argument(0).ToInteger()
		if err != nil {
			return nil, err
		}
		return newBrotliContext(int(mode)), nil
	}, initBrotli, func(call js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
}

// initBrotli is init(params, writeResult, writeCallback): false, with the error emitted, when a
// parameter of params (a Uint32Array, -1 for one not given) cannot be set.
func initBrotli(s *stream, call js.FunctionCall) (js.Value, error) {
	r := s.r
	params, ok := r.Bytes(call.Argument(0))
	if len(call.Arguments) != 3 || !ok {
		return js.Value{}, nerrors.Throw(r.NewError("TypeError", "init(params, writeResult, writeCallback)"))
	}
	if err := s.initStream(call.Argument(1), call.Argument(2)); err != nil {
		return js.Value{}, err
	}
	c := s.ctx.(*brotliContext)
	c.init()
	for i := 0; i+4 <= len(params); i += 4 {
		v := binary.LittleEndian.Uint32(params[i:])
		if v == math.MaxUint32 {
			continue
		}
		if e := c.setParams(i/4, v); e != nil {
			if err := s.emitError(e); err != nil {
				return js.Value{}, err
			}
			return r.ToValue(false)
		}
	}
	return r.ToValue(true)
}
