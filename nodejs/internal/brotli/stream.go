// Package brotli is github.com/andybalholm/brotli v1.2.7 (LICENSE), a Go translation of Google's
// brotli C library, without its matchfinder-based encoders. This file adds the C library's stream
// API, which node's zlib binding drives: caller buffers stepped by an operation, the encoder's and
// the decoder's parameters, and the decoder's error codes and their names.
package brotli

import "math"

// BrotliEncoderOperation.
const (
	OperationProcess      = operationProcess
	OperationFlush        = operationFlush
	OperationFinish       = operationFinish
	OperationEmitMetadata = operationEmitMetadata
)

// BrotliDecoderResult.
const (
	DecoderResultError           = decoderResultError
	DecoderResultSuccess         = decoderResultSuccess
	DecoderResultNeedsMoreInput  = decoderResultNeedsMoreInput
	DecoderResultNeedsMoreOutput = decoderResultNeedsMoreOutput
)

// BrotliEncoderParameter.
const (
	ParamMode = iota
	ParamQuality
	ParamLGWin
	ParamLGBlock
	ParamDisableLiteralContextModeling
	ParamSizeHint
	ParamLargeWindow
	ParamNPostfix
	ParamNDirect
)

// BrotliDecoderParameter.
const (
	DecoderParamDisableRingBufferReallocation = iota
	DecoderParamLargeWindow
)

// Encoder is a BrotliEncoderState. What it compresses waits in out until a step has room for it.
type Encoder struct {
	w   Writer
	out pending
}

type pending struct {
	buf []byte
	off int
}

func (p *pending) Write(b []byte) (int, error) {
	if p.off == len(p.buf) {
		p.buf, p.off = p.buf[:0], 0
	}
	p.buf = append(p.buf, b...)
	return len(b), nil
}

func (p *pending) take(out []byte) int {
	n := copy(out, p.buf[p.off:])
	p.off += n
	return n
}

func (p *pending) empty() bool { return p.off == len(p.buf) }

// NewEncoder is BrotliEncoderCreateInstance.
func NewEncoder() *Encoder {
	e := &Encoder{}
	encoderInitState(&e.w)
	e.w.dst = &e.out
	return e
}

// SetParameter is BrotliEncoderSetParameter: false once the encoder has started, or for a value
// the parameter cannot take. The C encoder keeps the signed ones as ints, so a value past 2^31 is
// negative there and the encoder clamps it from below.
func (e *Encoder) SetParameter(p int, value uint32) bool {
	s := &e.w
	if s.is_initialized_ {
		return false
	}
	switch p {
	case ParamMode:
		s.params.mode = int(int32(value))
	case ParamQuality:
		s.params.quality = int(int32(value))
	case ParamLGWin:
		s.params.lgwin = uint(max(int32(value), 0))
	case ParamLGBlock:
		s.params.lgblock = int(int32(value))
	case ParamDisableLiteralContextModeling:
		if value > 1 {
			return false
		}
		s.params.disable_literal_context_modeling = value == 1
	case ParamSizeHint:
		s.params.size_hint = uint(value)
	case ParamLargeWindow:
		s.params.large_window = value != 0
	case ParamNPostfix:
		s.params.dist.distance_postfix_bits = value
	case ParamNDirect:
		s.params.dist.num_direct_distance_codes = value
	default:
		return false
	}
	return true
}

// CompressStream is BrotliEncoderCompressStream: it compresses in into out by op and returns how
// much of each it used; false when the encoder cannot do op in its state. As the C encoder, it
// takes no more input while what it made does not fit out.
func (e *Encoder) CompressStream(op int, in, out []byte) (nin, nout int, ok bool) {
	s := &e.w
	if !ensureInitialized(s) {
		return 0, 0, false
	}
	if s.remaining_metadata_bytes_ != math.MaxUint32 && (uint32(len(in)) != s.remaining_metadata_bytes_ || op != OperationEmitMetadata) {
		return 0, 0, false
	}
	if op != OperationEmitMetadata && s.stream_state_ != streamProcessing && len(in) != 0 {
		return 0, 0, false
	}
	nout = e.out.take(out)
	if !e.out.empty() {
		return 0, nout, true
	}
	if op == OperationEmitMetadata {
		avail, next := uint(len(in)), in
		ok = encoderCompressStream(s, op, &avail, &next)
		return len(in) - int(avail), nout + e.out.take(out[nout:]), ok
	}
	for {
		chunk, last := in[nin:], true
		if b := int(inputBlockSize(s)); len(chunk) > b {
			chunk, last = chunk[:b], false
		}
		step := op
		if !last {
			step = OperationProcess
		}
		avail, next := uint(len(chunk)), chunk
		ok = encoderCompressStream(s, step, &avail, &next)
		nin += len(chunk) - int(avail)
		nout += e.out.take(out[nout:])
		if !ok || last || !e.out.empty() {
			return nin, nout, ok
		}
	}
}

// Decoder is a BrotliDecoderState.
type Decoder struct {
	r Reader
}

// NewDecoder is BrotliDecoderCreateInstance.
func NewDecoder() *Decoder {
	d := &Decoder{}
	decoderStateInit(&d.r)
	return d
}

// SetParameter is BrotliDecoderSetParameter: false once the decoder has started, or for a parameter
// it does not have.
func (d *Decoder) SetParameter(p int, value uint32) bool {
	if d.r.state != stateUninited {
		return false
	}
	switch p {
	case DecoderParamDisableRingBufferReallocation:
		d.r.canny_ringbuffer_allocation = 1
		if value != 0 {
			d.r.canny_ringbuffer_allocation = 0
		}
	case DecoderParamLargeWindow:
		d.r.large_window = value != 0
	default:
		return false
	}
	return true
}

// DecompressStream is BrotliDecoderDecompressStream: it decompresses in into out and returns how
// much of each it used and the DecoderResult. Input past the end of the stream is left unused.
func (d *Decoder) DecompressStream(in, out []byte) (nin, nout, result int) {
	availIn, availOut := uint(len(in)), uint(len(out))
	nextIn, nextOut := in, out
	result = decoderDecompressStream(&d.r, &availIn, &nextIn, &availOut, &nextOut)
	return len(in) - int(availIn), len(out) - int(availOut), result
}

// ErrorCode is BrotliDecoderGetErrorCode: 0 or a negative BrotliDecoderErrorCode.
func (d *Decoder) ErrorCode() int { return decoderGetErrorCode(&d.r) }

// ErrorString is BrotliDecoderErrorString: the code's name after BROTLI_DECODER, "INVALID" for a
// number that is not a code.
func ErrorString(code int) string {
	switch code {
	case decoderNoError:
		return "_NO_ERROR"
	case decoderSuccess:
		return "_SUCCESS"
	case decoderNeedsMoreInput:
		return "_NEEDS_MORE_INPUT"
	case decoderNeedsMoreOutput:
		return "_NEEDS_MORE_OUTPUT"
	case decoderErrorDictionaryNotSet, decoderErrorInvalidArguments, decoderErrorUnreachable:
		return "_ERROR_" + decoderErrorString(code)
	case decoderErrorAllocContextModes, decoderErrorAllocTreeGroups, decoderErrorAllocContextMap,
		decoderErrorAllocRingBuffer1, decoderErrorAllocRingBuffer2, decoderErrorAllocBlockTypeTrees:
		return "_ERROR_ALLOC_" + decoderErrorString(code)
	}
	if code <= decoderErrorFormatExuberantNibble && code >= decoderErrorFormatDistance {
		return "_ERROR_FORMAT_" + decoderErrorString(code)
	}
	return "INVALID"
}
