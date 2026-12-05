package zlib

import (
	"encoding/binary"
	"math"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// The zlib module of node's lib/zlib.js: the stream classes over the handles of stream.go, the
// convenience functions, crc32, the constants and the codes. The state of an instance stays in
// the properties node's JS keeps it in (_handle, _outBuffer, _chunkSize ...), which libraries and
// inspect read.

type zlibKey struct{}

// zmod is a Runtime's zlib module: node's functions and symbols it calls or compares with.
type zmod struct {
	r                                *js.Runtime
	buffer, transform, finished      js.Value
	types, assert, process           js.Value
	ownerSym, kError, kFlushFlag     js.Value
	onError, processCB, flushBuffers js.Value
	onData, onEnd, onBufError        js.Value
	brotliParams                     js.Value
	zstdCParams, zstdDParams         js.Value
	maxBrotli, maxZstdC, maxZstdD    int
	maxLength                        float64
	paramsAfterFlush, resumeRead     *js.FunctionTemplate
	collectError                     *js.FunctionTemplate
}

func zlibOf(r *js.Runtime) (*zmod, error) {
	if m, ok := r.Data(zlibKey{}).(*zmod); ok {
		return m, nil
	}
	var m *zmod
	err := r.Unscoped(func() (err error) {
		m, err = newZlib(r)
		return err
	})
	if err != nil {
		return nil, err
	}
	r.SetData(zlibKey{}, m)
	return m, nil
}

// flushBound is the range of a flush flag in each family: zlib's, Brotli's, zstd's.
var flushBound = [3][2]string{
	{"Z_NO_FLUSH", "Z_BLOCK"},
	{"BROTLI_OPERATION_PROCESS", "BROTLI_OPERATION_EMIT_METADATA"},
	{"ZSTD_e_continue", "ZSTD_e_end"},
}

// flushRank orders zlib's flush flags by strength, as node's flushiness table does; every other
// number ranks as an absent entry.
func flushRank(flag float64) (int, bool) {
	for i, name := range [...]string{"Z_NO_FLUSH", "Z_BLOCK", "Z_PARTIAL_FLUSH", "Z_SYNC_FLUSH", "Z_FULL_FLUSH", "Z_FINISH"} {
		if flag == constant(name) {
			return i, true
		}
	}
	return 0, false
}

func maxFlush(a, b float64) float64 {
	ra, okA := flushRank(a)
	rb, okB := flushRank(b)
	if okA && okB && ra > rb {
		return a
	}
	return b
}

func (m *zmod) num(f float64) js.Value { return m.r.Number(f) }

func (m *zmod) str(s string) js.Value {
	v, _ := m.r.ToValue(s)
	return v
}

func (m *zmod) null() js.Value {
	v, _ := m.r.ToValue(nil)
	return v
}

func (m *zmod) bool(b bool) js.Value { return m.r.Bool(b) }

// get is strict-mode o[name]: reading off undefined or null throws V8's TypeError.
func (m *zmod) get(o js.Value, name string) (js.Value, error) {
	if o.IsNullish() {
		return js.Value{}, m.r.ThrowTypeError("Cannot read properties of %s (reading '%s')", o.String(), name)
	}
	return o.Get(name)
}

// getKey is get for a symbol key.
func (m *zmod) getKey(o, key js.Value) (js.Value, error) { return goutil.Get(m.r, o, key) }

// call is f(...args) on this, with V8's TypeError naming expr when f is no function: what a program
// passed or put in place of a function throws, as node's code does.
func (m *zmod) call(f js.Value, expr string, this js.Value, args ...js.Value) (js.Value, error) {
	if !f.IsFunction() {
		return js.Value{}, m.r.ThrowTypeError("%s is not a function", expr)
	}
	return f.Call(this, args...)
}

// invoke is o[name](...args) as strict-mode JS runs it.
func (m *zmod) invoke(o js.Value, name string, args ...js.Value) (js.Value, error) {
	f, err := m.get(o, name)
	if err != nil {
		return js.Value{}, err
	}
	return m.call(f, name, o, args...)
}

func (m *zmod) numberOf(o js.Value, key string) (float64, error) {
	v, err := m.get(o, key)
	if err != nil {
		return 0, err
	}
	return v.ToNumber()
}

func (m *zmod) isType(name string, v js.Value) (bool, error) {
	r, err := m.invoke(m.types, name, v)
	return r.ToBoolean(), err
}

func (m *zmod) isInstance(o, proto js.Value) (bool, error) {
	if !o.IsObject() {
		return false, nil
	}
	for p, err := o.Prototype(); ; p, err = p.Prototype() {
		if err != nil || !p.IsObject() {
			return false, err
		}
		if p.StrictEquals(proto) {
			return true, nil
		}
	}
}

func (m *zmod) nextTick(args ...js.Value) error {
	_, err := m.invoke(m.process, "nextTick", args...)
	return err
}

// validateFiniteNumber is node's: whether v is a number to use, with undefined and NaN meaning no.
func (m *zmod) validateFiniteNumber(v js.Value, name string) (bool, error) {
	if v.IsUndefined() {
		return false, nil
	}
	if err := nerrors.ValidateNumber(m.r, v, name, nil, nil); err != nil {
		return false, err
	}
	f, _ := v.ToNumber()
	if math.IsNaN(f) {
		return false, nil
	}
	if math.IsInf(f, 0) {
		return false, nerrors.OutOfRange(m.r, name, "a finite number", v, false)
	}
	return true, nil
}

func formatNumber(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// checkRangesOrGetDefault returns v when it is a finite number in [lower, upper], def when there is
// none.
func (m *zmod) checkRangesOrGetDefault(v js.Value, name string, lower, upper, def float64) (float64, error) {
	ok, err := m.validateFiniteNumber(v, name)
	if err != nil || !ok {
		return def, err
	}
	f, _ := v.ToNumber()
	if f < lower || f > upper {
		return 0, nerrors.OutOfRange(m.r, name, ">= "+formatNumber(lower)+" and <= "+formatNumber(upper), v, false)
	}
	return f, nil
}

func (m *zmod) bufferTooLarge(max float64) error {
	return nerrors.Throw(nerrors.NewKind(m.r, "RangeError", "ERR_BUFFER_TOO_LARGE",
		"Cannot create a Buffer larger than %s bytes", formatNumber(max)))
}

func (m *zmod) internalAssert(ok bool, message string) error {
	if ok {
		return nil
	}
	_, err := m.assert.Call(js.Value{}, m.bool(false), m.str(message))
	return err
}

func (m *zmod) newBuffer(name string, args ...js.Value) (js.Value, error) {
	return m.invoke(m.buffer, name, args...)
}

func newZlib(r *js.Runtime) (*zmod, error) {
	m := &zmod{r: r}
	var err error
	keep := func(dst *js.Value, mod, member string) {
		if err != nil {
			return
		}
		var exports js.Value
		if exports, err = builtin.Require(r, mod); err != nil {
			return
		}
		if member == "" {
			*dst = exports.Keep()
			return
		}
		var v js.Value
		if v, err = exports.Get(member); err == nil {
			*dst = v.Keep()
		}
	}
	keep(&m.transform, "stream", "Transform")
	keep(&m.finished, "stream", "finished")
	keep(&m.types, "internal/util/types", "")
	keep(&m.assert, "internal/assert", "")
	keep(&m.buffer, "buffer", "Buffer")
	if err != nil {
		return nil, err
	}
	bufferMod, err := builtin.Require(r, "buffer")
	if err != nil {
		return nil, err
	}
	kMax, err := bufferMod.Get("kMaxLength")
	if err != nil {
		return nil, err
	}
	if m.maxLength, err = kMax.ToNumber(); err != nil {
		return nil, err
	}
	if m.process, err = goutil.Global(r, "process"); err != nil {
		return nil, err
	}
	m.process = m.process.Keep()
	symbols, err := builtin.Binding(r, "symbols")
	if err != nil {
		return nil, err
	}
	owner, err := symbols.Get("owner_symbol")
	if err != nil {
		return nil, err
	}
	m.ownerSym = owner.Keep()
	for _, s := range []struct {
		dst  *js.Value
		desc string
	}{{&m.kError, "kError"}, {&m.kFlushFlag, "kFlushFlag"}} {
		sym, err := r.NewSymbol(s.desc)
		if err != nil {
			return nil, err
		}
		*s.dst = sym.Keep()
	}
	if err := m.makeFunctions(); err != nil {
		return nil, err
	}
	if err := m.makeFlushBuffers(); err != nil {
		return nil, err
	}
	return m, m.makeParamArrays()
}

func (m *zmod) makeFlushBuffers() error {
	list, err := m.r.NewArray()
	if err != nil {
		return err
	}
	for _, name := range []string{"Z_NO_FLUSH", "Z_PARTIAL_FLUSH", "Z_SYNC_FLUSH", "Z_FULL_FLUSH", "Z_FINISH", "Z_BLOCK"} {
		ab, err := m.r.NewArrayBuffer(nil)
		if err != nil {
			return err
		}
		b, err := m.newBuffer("from", ab)
		if err != nil {
			return err
		}
		flag := m.num(constant(name))
		if err := b.SetKeyValue(m.kFlushFlag, flag); err != nil {
			return err
		}
		if err := list.SetKeyValue(flag, b); err != nil {
			return err
		}
	}
	m.flushBuffers = list.Keep()
	return nil
}

// makeParamArrays makes the Uint32Arrays the Brotli and zstd constructors fill and hand to init,
// each as long as the highest parameter its family has.
func (m *zmod) makeParamArrays() error {
	maxOf := func(prefix string) int {
		n := 0
		for _, c := range constantList() {
			if strings.HasPrefix(c.name, prefix) && c.value > float64(n) {
				n = int(c.value)
			}
		}
		return n
	}
	m.maxBrotli, m.maxZstdC, m.maxZstdD = maxOf("BROTLI_PARAM_"), maxOf("ZSTD_c_"), maxOf("ZSTD_d_")
	for _, a := range []struct {
		dst *js.Value
		n   int
	}{{&m.brotliParams, m.maxBrotli}, {&m.zstdCParams, m.maxZstdC}, {&m.zstdDParams, m.maxZstdD}} {
		arr, err := goutil.NewTypedArray(m.r, "Uint32Array", a.n+1)
		if err != nil {
			return err
		}
		*a.dst = arr.Keep()
	}
	return nil
}

// The functions Go makes once for every stream.
func (m *zmod) makeFunctions() error {
	r := m.r
	var err error
	method := func(name string, length int, fn js.Func) js.Value {
		if err != nil {
			return js.Value{}
		}
		var f js.Value
		if f, err = r.NewScopedMethod(name, length, fn); err != nil {
			return js.Value{}
		}
		return f.Keep()
	}
	m.onError = method("zlibOnError", 3, m.zlibOnError)
	m.processCB = method("processCallback", 0, m.processCallback)
	m.onData = method("zlibBufferOnData", 1, m.zlibBufferOnData)
	m.onEnd = method("zlibBufferOnEnd", 0, m.zlibBufferOnEnd)
	m.onBufError = method("zlibBufferOnError", 1, m.zlibBufferOnError)
	if err != nil {
		return err
	}
	for _, t := range []struct {
		dst    **js.FunctionTemplate
		name   string
		length int
		fn     js.Func
	}{
		{&m.paramsAfterFlush, "bound paramsAfterFlushCallback", 0, m.paramsAfterFlushCallback},
		{&m.resumeRead, "", 1, m.resumeRead_},
		{&m.collectError, "onError", 1, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, c.Data.SetIndex(0, c.Argument(0))
		}},
	} {
		if *t.dst, err = r.NewFunctionTemplate(t.name, t.length, t.fn); err != nil {
			return err
		}
	}
	return nil
}

// zlibOnError is the handle's onerror(message, errno, code): there is no way to recover, so the
// stream is destroyed with node's generic error and remembers it.
func (m *zmod) zlibOnError(c js.FunctionCall) (js.Value, error) {
	self, err := m.getKey(c.This, m.ownerSym)
	if err != nil {
		return js.Value{}, err
	}
	e, err := m.r.NewError("Error", c.Argument(0).String())
	if err != nil {
		return js.Value{}, err
	}
	if err := e.SetValue("errno", c.Argument(1)); err != nil {
		return js.Value{}, err
	}
	if err := e.SetValue("code", c.Argument(2)); err != nil {
		return js.Value{}, err
	}
	if _, err := m.invoke(self, "destroy", e); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, self.SetKeyValue(m.kError, e)
}

// base is ZlibBase(opts, mode, handle, {flush, finishFlush, fullFlush}) on this.
func (m *zmod) base(this, opts js.Value, mode int, handle js.Value, flush, finishFlush, fullFlush float64) error {
	r := m.r
	chunkSize := constant("Z_DEFAULT_CHUNK")
	maxOutputLength := m.maxLength
	family := 0
	switch float64(mode) {
	case constant("BROTLI_ENCODE"), constant("BROTLI_DECODE"):
		family = 1
	case constant("ZSTD_COMPRESS"), constant("ZSTD_DECOMPRESS"):
		family = 2
	}
	lower, upper := constant(flushBound[family][0]), constant(flushBound[family][1])
	if opts.ToBoolean() {
		get := func(name string) (js.Value, error) { return opts.Get(name) }
		cs, err := get("chunkSize")
		if err != nil {
			return err
		}
		ok, err := m.validateFiniteNumber(cs, "options.chunkSize")
		if err != nil {
			return err
		}
		if ok {
			chunkSize, _ = cs.ToNumber()
			if min := constant("Z_MIN_CHUNK"); chunkSize < min {
				return nerrors.OutOfRange(r, "options.chunkSize", ">= "+formatNumber(min), cs, false)
			}
		}
		for _, f := range []struct {
			dst  *float64
			name string
		}{{&flush, "flush"}, {&finishFlush, "finishFlush"}} {
			v, err := get(f.name)
			if err != nil {
				return err
			}
			if *f.dst, err = m.checkRangesOrGetDefault(v, "options."+f.name, lower, upper, *f.dst); err != nil {
				return err
			}
		}
		v, err := get("maxOutputLength")
		if err != nil {
			return err
		}
		if maxOutputLength, err = m.checkRangesOrGetDefault(v, "options.maxOutputLength", 1, m.maxLength, m.maxLength); err != nil {
			return err
		}
		strip := false
		for _, name := range []string{"encoding", "objectMode", "writableObjectMode"} {
			v, err := get(name)
			if err != nil {
				return err
			}
			if strip = v.ToBoolean(); strip {
				break
			}
		}
		if strip {
			copied, err := r.NewObject()
			if err != nil {
				return err
			}
			if err := goutil.CopyDataProperties(copied, opts); err != nil {
				return err
			}
			if err := copied.Set("encoding", nil); err != nil {
				return err
			}
			if err := copied.Set("objectMode", false); err != nil {
				return err
			}
			if err := copied.Set("writableObjectMode", false); err != nil {
				return err
			}
			opts = copied
		}
	}
	transformOpts, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := transformOpts.Set("autoDestroy", true); err != nil {
		return err
	}
	if err := goutil.CopyDataProperties(transformOpts, opts); err != nil {
		return err
	}
	if _, err := m.transform.Call(this, transformOpts); err != nil {
		return err
	}
	if err := this.SetKeyValue(m.kError, m.null()); err != nil {
		return err
	}
	if err := this.Set("bytesWritten", 0); err != nil {
		return err
	}
	if err := this.SetValue("_handle", handle); err != nil {
		return err
	}
	if err := handle.SetKeyValue(m.ownerSym, this); err != nil {
		return err
	}
	if err := handle.SetValue("onerror", m.onError); err != nil {
		return err
	}
	out, err := m.newBuffer("allocUnsafe", m.num(chunkSize))
	if err != nil {
		return err
	}
	info := js.Value{}
	if !opts.IsNullish() {
		if info, err = opts.Get("info"); err != nil {
			return err
		}
	}
	for _, p := range []struct {
		name string
		v    js.Value
	}{
		{"_outBuffer", out}, {"_outOffset", m.num(0)}, {"_chunkSize", m.num(chunkSize)},
		{"_defaultFlushFlag", m.num(flush)}, {"_finishFlushFlag", m.num(finishFlush)},
		{"_defaultFullFlushFlag", m.num(fullFlush)}, {"_info", info}, {"_maxOutputLength", m.num(maxOutputLength)},
	} {
		if err := this.SetValue(p.name, p.v); err != nil {
			return err
		}
	}
	return nil
}

// closeEngine is _close(engine).
func (m *zmod) closeEngine(engine js.Value) error {
	handle, err := m.get(engine, "_handle")
	if err != nil {
		return err
	}
	if !handle.IsNullish() {
		if _, err := m.invoke(handle, "close"); err != nil {
			return err
		}
	}
	return engine.SetValue("_handle", m.null())
}

func (m *zmod) processChunk(self, chunk js.Value, flushFlag float64, cb js.Value) error {
	handle, err := m.get(self, "_handle")
	if err != nil {
		return err
	}
	if !handle.ToBoolean() {
		return m.nextTick(cb)
	}
	chunkSize, err := m.numberOf(self, "_chunkSize")
	if err != nil {
		return err
	}
	outOffset, err := m.numberOf(self, "_outOffset")
	if err != nil {
		return err
	}
	availIn, err := m.numberOf(chunk, "byteLength")
	if err != nil {
		return err
	}
	availOut := chunkSize - outOffset
	flag := m.num(flushFlag)
	for _, p := range []struct {
		name string
		v    js.Value
	}{
		{"buffer", chunk}, {"cb", cb}, {"availOutBefore", m.num(availOut)}, {"availInBefore", m.num(availIn)},
		{"inOff", m.num(0)}, {"flushFlag", flag},
	} {
		if err := handle.SetValue(p.name, p.v); err != nil {
			return err
		}
	}
	outBuffer, err := m.get(self, "_outBuffer")
	if err != nil {
		return err
	}
	_, err = m.invoke(handle, "write", flag, chunk, m.num(0), m.num(availIn), outBuffer, m.num(outOffset), m.num(availOut))
	return err
}

func writeState(state js.Value, r *js.Runtime) (availOut, availIn float64) {
	if b, ok := r.Bytes(state); ok && len(b) >= 8 {
		return float64(binary.LittleEndian.Uint32(b)), float64(binary.LittleEndian.Uint32(b[4:]))
	}
	return 0, 0
}

func (m *zmod) processChunkSync(self, chunk js.Value, flushFlag float64) (js.Value, error) {
	r := m.r
	availInBefore, err := m.numberOf(chunk, "byteLength")
	if err != nil {
		return js.Value{}, err
	}
	chunkSize, err := m.numberOf(self, "_chunkSize")
	if err != nil {
		return js.Value{}, err
	}
	outOffset, err := m.numberOf(self, "_outOffset")
	if err != nil {
		return js.Value{}, err
	}
	maxOutput, err := m.numberOf(self, "_maxOutputLength")
	if err != nil {
		return js.Value{}, err
	}
	state, err := m.get(self, "_writeState")
	if err != nil {
		return js.Value{}, err
	}
	handle, err := m.get(self, "_handle")
	if err != nil {
		return js.Value{}, err
	}
	buffer, err := m.get(self, "_outBuffer")
	if err != nil {
		return js.Value{}, err
	}
	box, err := r.NewArray(js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	onError, err := m.collectError.New(box)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := m.invoke(self, "on", m.str("error"), onError); err != nil {
		return js.Value{}, err
	}
	var (
		buffers    []js.Value
		nread      float64
		inputRead  float64
		inOff      float64
		availOutBe = chunkSize - outOffset
		offset     = outOffset
		flag       = m.num(flushFlag)
	)
	for {
		if _, err := m.invoke(handle, "writeSync", flag, chunk, m.num(inOff), m.num(availInBefore), buffer, m.num(offset), m.num(availOutBe)); err != nil {
			return js.Value{}, err
		}
		if e, err := box.GetIndex(0); err != nil {
			return js.Value{}, err
		} else if e.ToBoolean() {
			return js.Value{}, r.Throw(e)
		}
		if e, err := m.getKey(self, m.kError); err != nil {
			return js.Value{}, err
		} else if e.ToBoolean() {
			return js.Value{}, r.Throw(e)
		}
		availOutAfter, availInAfter := writeState(state, r)
		inDelta := availInBefore - availInAfter
		inputRead += inDelta
		if have := availOutBe - availOutAfter; have > 0 {
			out, err := m.invoke(buffer, "slice", m.num(offset), m.num(offset+have))
			if err != nil {
				return js.Value{}, err
			}
			offset += have
			buffers = append(buffers, out)
			nread += have
			if nread > maxOutput {
				if err := m.closeEngine(self); err != nil {
					return js.Value{}, err
				}
				return js.Value{}, m.bufferTooLarge(maxOutput)
			}
		}
		if availOutAfter == 0 || offset >= chunkSize {
			availOutBe = chunkSize
			offset = 0
			if buffer, err = m.newBuffer("allocUnsafe", m.num(chunkSize)); err != nil {
				return js.Value{}, err
			}
		}
		if availOutAfter != 0 {
			break
		}
		inOff += inDelta
		availInBefore = availInAfter
	}
	if err := self.SetValue("bytesWritten", m.num(inputRead)); err != nil {
		return js.Value{}, err
	}
	if err := m.closeEngine(self); err != nil {
		return js.Value{}, err
	}
	return m.concat(buffers, nread)
}

func (m *zmod) concat(buffers []js.Value, nread float64) (js.Value, error) {
	switch {
	case nread == 0:
		return m.newBuffer("alloc", m.num(0))
	case len(buffers) == 1:
		return buffers[0], nil
	}
	list, err := m.r.NewArray(buffers...)
	if err != nil {
		return js.Value{}, err
	}
	return m.newBuffer("concat", list, m.num(nread))
}

// processCallback runs with the handle as this when an asynchronous write finishes.
func (m *zmod) processCallback(c js.FunctionCall) (js.Value, error) {
	r := m.r
	handle := c.This
	self, err := m.getKey(handle, m.ownerSym)
	if err != nil {
		return js.Value{}, err
	}
	finish := func() (js.Value, error) { return m.invoke(handle, "cb") }
	state, err := m.get(self, "_writeState")
	if err != nil {
		return js.Value{}, err
	}
	destroyed, err := m.get(self, "destroyed")
	if err != nil {
		return js.Value{}, err
	}
	if destroyed.ToBoolean() {
		if err := handle.SetValue("buffer", m.null()); err != nil {
			return js.Value{}, err
		}
		return finish()
	}
	availOutAfter, availInAfter := writeState(state, r)
	availInBefore, err := m.numberOf(handle, "availInBefore")
	if err != nil {
		return js.Value{}, err
	}
	inDelta := availInBefore - availInAfter
	written, err := m.numberOf(self, "bytesWritten")
	if err != nil {
		return js.Value{}, err
	}
	if err := self.SetValue("bytesWritten", m.num(written+inDelta)); err != nil {
		return js.Value{}, err
	}
	availOutBefore, err := m.numberOf(handle, "availOutBefore")
	if err != nil {
		return js.Value{}, err
	}
	outOffset, err := m.numberOf(self, "_outOffset")
	if err != nil {
		return js.Value{}, err
	}
	streamBufferIsFull := false
	if have := availOutBefore - availOutAfter; have > 0 {
		outBuffer, err := m.get(self, "_outBuffer")
		if err != nil {
			return js.Value{}, err
		}
		out, err := m.invoke(outBuffer, "slice", m.num(outOffset), m.num(outOffset+have))
		if err != nil {
			return js.Value{}, err
		}
		outOffset += have
		if err := self.SetValue("_outOffset", m.num(outOffset)); err != nil {
			return js.Value{}, err
		}
		pushed, err := m.invoke(self, "push", out)
		if err != nil {
			return js.Value{}, err
		}
		streamBufferIsFull = !pushed.ToBoolean()
	}
	if destroyed, err = m.get(self, "destroyed"); err != nil {
		return js.Value{}, err
	} else if destroyed.ToBoolean() {
		return finish()
	}
	chunkSize, err := m.numberOf(self, "_chunkSize")
	if err != nil {
		return js.Value{}, err
	}
	if availOutAfter == 0 || outOffset >= chunkSize {
		if err := handle.SetValue("availOutBefore", m.num(chunkSize)); err != nil {
			return js.Value{}, err
		}
		if err := self.SetValue("_outOffset", m.num(0)); err != nil {
			return js.Value{}, err
		}
		buf, err := m.newBuffer("allocUnsafe", m.num(chunkSize))
		if err != nil {
			return js.Value{}, err
		}
		if err := self.SetValue("_outBuffer", buf); err != nil {
			return js.Value{}, err
		}
	}
	if availOutAfter == 0 {
		inOff, err := m.numberOf(handle, "inOff")
		if err != nil {
			return js.Value{}, err
		}
		if err := handle.SetValue("inOff", m.num(inOff+inDelta)); err != nil {
			return js.Value{}, err
		}
		if err := handle.SetValue("availInBefore", m.num(availInAfter)); err != nil {
			return js.Value{}, err
		}
		if !streamBufferIsFull {
			return js.Value{}, m.writeAgain(self, handle)
		}
		oldRead, err := m.get(self, "_read")
		if err != nil {
			return js.Value{}, err
		}
		data, err := r.NewArray(self, handle, oldRead)
		if err != nil {
			return js.Value{}, err
		}
		resume, err := m.resumeRead.New(data)
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, self.SetValue("_read", resume)
	}
	if availInAfter > 0 {
		if _, err := m.invoke(self, "push", m.null()); err != nil {
			return js.Value{}, err
		}
	}
	if err := handle.SetValue("buffer", m.null()); err != nil {
		return js.Value{}, err
	}
	return finish()
}

// writeAgain steps the write again over what the last step left, with the whole output buffer.
func (m *zmod) writeAgain(self, handle js.Value) error {
	args := make([]js.Value, 0, 7)
	for _, p := range []struct {
		o    js.Value
		name string
	}{{handle, "flushFlag"}, {handle, "buffer"}, {handle, "inOff"}, {handle, "availInBefore"},
		{self, "_outBuffer"}, {self, "_outOffset"}, {self, "_chunkSize"}} {
		v, err := p.o.Get(p.name)
		if err != nil {
			return err
		}
		args = append(args, v)
	}
	_, err := m.invoke(handle, "write", args...)
	return err
}

// resumeRead_ is the _read a full output side leaves in place of the stream's: it restores the
// stream's own, goes on with the write, then reads.
func (m *zmod) resumeRead_(c js.FunctionCall) (js.Value, error) {
	self, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	handle, err := c.Data.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	oldRead, err := c.Data.GetIndex(2)
	if err != nil {
		return js.Value{}, err
	}
	if err := self.SetValue("_read", oldRead); err != nil {
		return js.Value{}, err
	}
	if err := m.writeAgain(self, handle); err != nil {
		return js.Value{}, err
	}
	return m.invoke(self, "_read", c.Argument(0))
}

func (m *zmod) paramsAfterFlushCallback(c js.FunctionCall) (js.Value, error) {
	self, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	handle, err := m.get(self, "_handle")
	if err != nil {
		return js.Value{}, err
	}
	if err := m.internalAssert(handle.ToBoolean(), "zlib binding closed"); err != nil {
		return js.Value{}, err
	}
	level, err := c.Data.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	strategy, err := c.Data.GetIndex(2)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := m.invoke(handle, "params", level, strategy); err != nil {
		return js.Value{}, err
	}
	destroyed, err := m.get(self, "destroyed")
	if err != nil || destroyed.ToBoolean() {
		return js.Value{}, err
	}
	if err := self.SetValue("_level", level); err != nil {
		return js.Value{}, err
	}
	if err := self.SetValue("_strategy", strategy); err != nil {
		return js.Value{}, err
	}
	callback, err := c.Data.GetIndex(3)
	if err != nil || !callback.ToBoolean() {
		return js.Value{}, err
	}
	return m.call(callback, "callback", js.Value{})
}

// zlibBuffer is the asynchronous convenience functions' body.
func (m *zmod) zlibBuffer(engine, buffer, callback js.Value) error {
	r := m.r
	if err := nerrors.ValidateFunction(r, callback, "callback"); err != nil {
		return err
	}
	isView, err := m.isType("isArrayBufferView", buffer)
	if err != nil {
		return err
	}
	isU8, err := m.isType("isUint8Array", buffer)
	if err != nil {
		return err
	}
	isAny, err := m.isType("isAnyArrayBuffer", buffer)
	if err != nil {
		return err
	}
	if isView && !isU8 {
		args := make([]js.Value, 3)
		for i, name := range []string{"buffer", "byteOffset", "byteLength"} {
			if args[i], err = buffer.Get(name); err != nil {
				return err
			}
		}
		buffer, err = m.newBuffer("from", args...)
	} else if isAny {
		buffer, err = m.newBuffer("from", buffer)
	}
	if err != nil {
		return err
	}
	for _, s := range []struct {
		name string
		v    js.Value
	}{{"buffers", m.null()}, {"nread", m.num(0)}, {"cb", callback}} {
		if err := engine.SetValue(s.name, s.v); err != nil {
			return err
		}
	}
	for _, l := range []struct {
		event string
		fn    js.Value
	}{{"data", m.onData}, {"error", m.onBufError}, {"end", m.onEnd}} {
		if _, err := m.invoke(engine, "on", m.str(l.event), l.fn); err != nil {
			return err
		}
	}
	_, err = m.invoke(engine, "end", buffer)
	return err
}

func (m *zmod) zlibBufferOnData(c js.FunctionCall) (js.Value, error) {
	this, chunk := c.This, c.Argument(0)
	buffers, err := m.get(this, "buffers")
	if err != nil {
		return js.Value{}, err
	}
	if !buffers.ToBoolean() {
		list, err := m.r.NewArray(chunk)
		if err != nil {
			return js.Value{}, err
		}
		err = this.SetValue("buffers", list)
		if err != nil {
			return js.Value{}, err
		}
	} else if err := buffers.Push(chunk); err != nil {
		return js.Value{}, err
	}
	nread, err := m.numberOf(this, "nread")
	if err != nil {
		return js.Value{}, err
	}
	length, err := m.numberOf(chunk, "length")
	if err != nil {
		return js.Value{}, err
	}
	nread += length
	if err := this.SetValue("nread", m.num(nread)); err != nil {
		return js.Value{}, err
	}
	maxOutput, err := m.numberOf(this, "_maxOutputLength")
	if err != nil {
		return js.Value{}, err
	}
	if nread <= maxOutput {
		return js.Value{}, nil
	}
	if _, err := m.invoke(this, "close"); err != nil {
		return js.Value{}, err
	}
	if _, err := m.invoke(this, "removeAllListeners", m.str("end")); err != nil {
		return js.Value{}, err
	}
	e, err := nerrors.NewKind(m.r, "RangeError", "ERR_BUFFER_TOO_LARGE",
		"Cannot create a Buffer larger than %s bytes", formatNumber(maxOutput))
	if err != nil {
		return js.Value{}, err
	}
	return m.invoke(this, "cb", e)
}

func (m *zmod) zlibBufferOnError(c js.FunctionCall) (js.Value, error) {
	if _, err := m.invoke(c.This, "removeAllListeners", m.str("end")); err != nil {
		return js.Value{}, err
	}
	return m.invoke(c.This, "cb", c.Argument(0))
}

func (m *zmod) zlibBufferOnEnd(c js.FunctionCall) (js.Value, error) {
	this := c.This
	nread, err := m.numberOf(this, "nread")
	if err != nil {
		return js.Value{}, err
	}
	var buf js.Value
	if nread == 0 {
		buf, err = m.newBuffer("alloc", m.num(0))
	} else {
		bufs, e := m.get(this, "buffers")
		if e != nil {
			return js.Value{}, e
		}
		var n int64
		if n, err = bufs.Length(); err == nil {
			if n == 1 {
				buf, err = bufs.GetIndex(0)
			} else {
				buf, err = m.newBuffer("concat", bufs, m.num(nread))
			}
		}
	}
	if err != nil {
		return js.Value{}, err
	}
	if _, err := m.invoke(this, "close"); err != nil {
		return js.Value{}, err
	}
	info, err := m.get(this, "_info")
	if err != nil {
		return js.Value{}, err
	}
	if !info.ToBoolean() {
		return m.invoke(this, "cb", m.null(), buf)
	}
	res, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := res.SetValue("buffer", buf); err != nil {
		return js.Value{}, err
	}
	if err := res.SetValue("engine", this); err != nil {
		return js.Value{}, err
	}
	return m.invoke(this, "cb", m.null(), res)
}

func (m *zmod) zlibBufferSync(engine, buffer js.Value) (js.Value, error) {
	var err error
	if buffer.IsString() {
		buffer, err = m.newBuffer("from", buffer)
	} else if isView, e := m.isType("isArrayBufferView", buffer); e != nil {
		err = e
	} else if !isView {
		isAny, e := m.isType("isAnyArrayBuffer", buffer)
		if e != nil {
			return js.Value{}, e
		}
		if !isAny {
			return js.Value{}, nerrors.ArgType(m.r, "buffer",
				[]string{"string", "Buffer", "TypedArray", "DataView", "ArrayBuffer"}, buffer)
		}
		buffer, err = m.newBuffer("from", buffer)
	}
	if err != nil {
		return js.Value{}, err
	}
	finish, err := m.get(engine, "_finishFlushFlag")
	if err != nil {
		return js.Value{}, err
	}
	f, err := finish.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	out, err := m.processChunkSync(engine, buffer, f)
	if err != nil {
		return js.Value{}, err
	}
	info, err := m.get(engine, "_info")
	if err != nil || !info.ToBoolean() {
		return out, err
	}
	res, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := res.SetValue("buffer", out); err != nil {
		return js.Value{}, err
	}
	return res, res.SetValue("engine", engine)
}
