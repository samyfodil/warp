package zlib

import (
	"encoding/binary"
	"math"
	"strings"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

func setLength(ctor js.Value, n int, r *js.Runtime) error {
	return ctor.DefineDataProperty("length", r.Number(float64(n)), false, false, true)
}

// constructor makes a function-style constructor named name of length length, whose prototype
// inherits parent's and which itself inherits parent.
func (m *zmod) constructor(name string, length int, parent js.Value, fn js.Func) (ctor, proto js.Value, err error) {
	if ctor, err = m.r.NewScopedConstructor(name, fn); err != nil {
		return
	}
	if err = setLength(ctor, length, m.r); err != nil {
		return
	}
	if proto, err = ctor.Get("prototype"); err != nil {
		return
	}
	if parent.IsUndefined() {
		return
	}
	parentProto, err := parent.Get("prototype")
	if err != nil {
		return
	}
	if err = proto.SetPrototype(parentProto); err != nil {
		return
	}
	err = ctor.SetPrototype(parent)
	return
}

// class is constructor for one of node's classes, whose prototype property is not writable.
func (m *zmod) class(name string, length int, parent js.Value, fn js.Func) (ctor js.Value, err error) {
	ctor, proto, err := m.constructor(name, length, parent, fn)
	if err != nil {
		return js.Value{}, err
	}
	return ctor, ctor.DefineDataProperty("prototype", proto, false, false, false)
}

// zlibBase is the ZlibBase constructor and its prototype.
func (m *zmod) zlibBase() (ctor js.Value, err error) {
	r := m.r
	var proto js.Value
	ctor, proto, err = m.constructor("ZlibBase", 4, m.transform, func(c js.FunctionCall) (js.Value, error) {
		mode, err := c.Argument(1).ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		var flags [3]float64
		for i, name := range []string{"flush", "finishFlush", "fullFlush"} {
			v, err := c.Argument(3).Get(name)
			if err != nil {
				return js.Value{}, err
			}
			if flags[i], err = v.ToNumber(); err != nil {
				return js.Value{}, err
			}
		}
		return js.Value{}, m.base(c.This, c.Argument(0), int(mode), c.Argument(2), flags[0], flags[1], flags[2])
	})
	if err != nil {
		return
	}
	closed, err := r.NewScopedMethod("get", 0, func(c js.FunctionCall) (js.Value, error) {
		h, err := m.get(c.This, "_handle")
		return m.bool(!h.ToBoolean()), err
	})
	if err != nil {
		return
	}
	if err = proto.DefineAccessorProperty("_closed", closed, js.Value{}, true, true); err != nil {
		return
	}
	for _, f := range []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"reset", 0, func(c js.FunctionCall) (js.Value, error) {
			h, err := m.get(c.This, "_handle")
			if err != nil {
				return js.Value{}, err
			}
			if err := m.internalAssert(h.ToBoolean(), "zlib binding closed"); err != nil {
				return js.Value{}, err
			}
			return m.invoke(h, "reset")
		}},
		{"_flush", 1, func(c js.FunctionCall) (js.Value, error) {
			empty, err := m.newBuffer("alloc", m.num(0))
			if err != nil {
				return js.Value{}, err
			}
			return m.invoke(c.This, "_transform", empty, m.str(""), c.Argument(0))
		}},
		{"_final", 1, func(c js.FunctionCall) (js.Value, error) {
			_, err := m.call(c.Argument(0), "callback", js.Value{})
			return js.Value{}, err
		}},
		{"flush", 2, m.flush},
		{"close", 1, func(c js.FunctionCall) (js.Value, error) {
			if c.Argument(0).ToBoolean() {
				if _, err := m.finished.Call(js.Value{}, c.This, c.Argument(0)); err != nil {
					return js.Value{}, err
				}
			}
			_, err := m.invoke(c.This, "destroy")
			return js.Value{}, err
		}},
		{"_destroy", 2, func(c js.FunctionCall) (js.Value, error) {
			if err := m.closeEngine(c.This); err != nil {
				return js.Value{}, err
			}
			_, err := m.call(c.Argument(1), "callback", js.Value{}, c.Argument(0))
			return js.Value{}, err
		}},
		{"_transform", 3, m.transformChunk},
		{"_processChunk", 3, func(c js.FunctionCall) (js.Value, error) {
			flush, err := c.Argument(1).ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			if c.Argument(2).IsFunction() {
				return js.Value{}, m.processChunk(c.This, c.Argument(0), flush, c.Argument(2))
			}
			return m.processChunkSync(c.This, c.Argument(0), flush)
		}},
	} {
		var fn js.Value
		if fn, err = r.NewScopedMethod("", f.length, f.fn); err != nil {
			return
		}
		if err = proto.DefineDataProperty(f.name, fn, true, true, true); err != nil {
			return
		}
	}
	return
}

// flush is ZlibBase.prototype.flush(kind, callback).
func (m *zmod) flush(c js.FunctionCall) (js.Value, error) {
	this, kind, callback := c.This, c.Argument(0), c.Argument(1)
	if kind.IsFunction() || kind.IsUndefined() && !callback.ToBoolean() {
		callback = kind
		full, err := m.get(this, "_defaultFullFlushFlag")
		if err != nil {
			return js.Value{}, err
		}
		kind = full
	}
	finished, err := m.get(this, "writableFinished")
	if err != nil {
		return js.Value{}, err
	}
	if finished.ToBoolean() {
		if callback.ToBoolean() {
			return js.Value{}, m.nextTick(callback)
		}
		return js.Value{}, nil
	}
	ended, err := m.get(this, "writableEnded")
	if err != nil {
		return js.Value{}, err
	}
	if ended.ToBoolean() {
		if callback.ToBoolean() {
			_, err = m.invoke(this, "once", m.str("end"), callback)
		}
		return js.Value{}, err
	}
	chunk, err := m.flushBuffers.GetKey(kind)
	if err != nil {
		return js.Value{}, err
	}
	_, err = m.invoke(this, "write", chunk, m.str(""), callback)
	return js.Value{}, err
}

// transformChunk is ZlibBase.prototype._transform(chunk, encoding, cb).
func (m *zmod) transformChunk(c js.FunctionCall) (js.Value, error) {
	this, chunk := c.This, c.Argument(0)
	flag, err := m.numberOf(this, "_defaultFlushFlag")
	if err != nil {
		return js.Value{}, err
	}
	if carried, err := m.getKey(chunk, m.kFlushFlag); err != nil {
		return js.Value{}, err
	} else if carried.IsNumber() {
		flag, _ = carried.ToNumber()
	}
	ended, err := m.get(this, "writableEnded")
	if err != nil {
		return js.Value{}, err
	}
	if ended.ToBoolean() {
		length, err := m.numberOf(this, "writableLength")
		if err != nil {
			return js.Value{}, err
		}
		size, err := m.numberOf(chunk, "byteLength")
		if err != nil {
			return js.Value{}, err
		}
		if length == size {
			finish, err := m.numberOf(this, "_finishFlushFlag")
			if err != nil {
				return js.Value{}, err
			}
			flag = maxFlush(flag, finish)
		}
	}
	return js.Value{}, m.processChunk(this, chunk, flag, c.Argument(2))
}

var zlibDefaults = [3]string{"Z_NO_FLUSH", "Z_FINISH", "Z_FULL_FLUSH"}

// zlibInit is Zlib(opts, mode) on this.
func (m *zmod) zlibInit(this, opts js.Value, mode int) error {
	r := m.r
	windowBits := constant("Z_DEFAULT_WINDOWBITS")
	level := constant("Z_DEFAULT_COMPRESSION")
	memLevel := constant("Z_DEFAULT_MEMLEVEL")
	strategy := constant("Z_DEFAULT_STRATEGY")
	dictionary := js.Value{}
	if opts.ToBoolean() {
		// (opts.windowBits == null || opts.windowBits === 0) && inflating, reading as node does.
		wb, err := opts.Get("windowBits")
		if err != nil {
			return err
		}
		zero := wb.IsNullish()
		if !zero {
			if wb, err = opts.Get("windowBits"); err != nil {
				return err
			}
			zero = isNumber(wb, 0)
		}
		inflating := mode == int(constant("INFLATE")) || mode == int(constant("GUNZIP")) || mode == int(constant("UNZIP"))
		if zero && inflating {
			windowBits = 0
		} else {
			min := constant("Z_MIN_WINDOWBITS")
			if mode == int(constant("GZIP")) {
				min++
			}
			if wb, err = opts.Get("windowBits"); err != nil {
				return err
			}
			if windowBits, err = m.checkRangesOrGetDefault(wb, "options.windowBits", min,
				constant("Z_MAX_WINDOWBITS"), windowBits); err != nil {
				return err
			}
		}
		for _, o := range []struct {
			dst         *float64
			name        string
			lower, high string
		}{
			{&level, "level", "Z_MIN_LEVEL", "Z_MAX_LEVEL"},
			{&memLevel, "memLevel", "Z_MIN_MEMLEVEL", "Z_MAX_MEMLEVEL"},
			{&strategy, "strategy", "Z_DEFAULT_STRATEGY", "Z_FIXED"},
		} {
			v, err := opts.Get(o.name)
			if err != nil {
				return err
			}
			if *o.dst, err = m.checkRangesOrGetDefault(v, "options."+o.name, constant(o.lower), constant(o.high), *o.dst); err != nil {
				return err
			}
		}
		if dictionary, err = opts.Get("dictionary"); err != nil {
			return err
		}
		if !dictionary.IsUndefined() {
			if dictionary, err = m.bufferSource(dictionary, "options.dictionary", []string{"Buffer", "TypedArray", "DataView", "ArrayBuffer"}); err != nil {
				return err
			}
		}
	}
	binding, err := builtin.Binding(r, "zlib")
	if err != nil {
		return err
	}
	ctor, err := binding.Get("Zlib")
	if err != nil {
		return err
	}
	handle, err := r.New(ctor, m.num(float64(mode)))
	if err != nil {
		return err
	}
	state, err := goutil.NewTypedArray(r, "Uint32Array", 2)
	if err != nil {
		return err
	}
	if err := this.SetValue("_writeState", state); err != nil {
		return err
	}
	if _, err := m.invoke(handle, "init", m.num(windowBits), m.num(level), m.num(memLevel), m.num(strategy),
		state, m.processCB, dictionary); err != nil {
		return err
	}
	if err := m.base(this, opts, mode, handle, constant(zlibDefaults[0]), constant(zlibDefaults[1]), constant(zlibDefaults[2])); err != nil {
		return err
	}
	if err := this.SetValue("_level", m.num(level)); err != nil {
		return err
	}
	return this.SetValue("_strategy", m.num(strategy))
}

// bufferSource is an ArrayBufferView as is and an ArrayBuffer as a Buffer over it.
func (m *zmod) bufferSource(v js.Value, name string, expected []string) (js.Value, error) {
	isView, err := m.isType("isArrayBufferView", v)
	if err != nil || isView {
		return v, err
	}
	isAny, err := m.isType("isAnyArrayBuffer", v)
	if err != nil {
		return js.Value{}, err
	}
	if !isAny {
		return js.Value{}, nerrors.ArgType(m.r, name, expected, v)
	}
	return m.newBuffer("from", v)
}

// params is Zlib.prototype.params(level, strategy, callback).
func (m *zmod) params(c js.FunctionCall) (js.Value, error) {
	this, level, strategy, callback := c.This, c.Argument(0), c.Argument(1), c.Argument(2)
	if _, err := m.checkRangesOrGetDefault(level, "level", constant("Z_MIN_LEVEL"), constant("Z_MAX_LEVEL"), 0); err != nil {
		return js.Value{}, err
	}
	if _, err := m.checkRangesOrGetDefault(strategy, "strategy", constant("Z_DEFAULT_STRATEGY"), constant("Z_FIXED"), 0); err != nil {
		return js.Value{}, err
	}
	curLevel, err := m.get(this, "_level")
	if err != nil {
		return js.Value{}, err
	}
	curStrategy, err := m.get(this, "_strategy")
	if err != nil {
		return js.Value{}, err
	}
	if !curLevel.StrictEquals(level) || !curStrategy.StrictEquals(strategy) {
		data, err := m.r.NewArray(this, level, strategy, callback)
		if err != nil {
			return js.Value{}, err
		}
		after, err := m.paramsAfterFlush.New(data)
		if err != nil {
			return js.Value{}, err
		}
		_, err = m.invoke(this, "flush", m.num(constant("Z_SYNC_FLUSH")), after)
		return js.Value{}, err
	}
	return js.Value{}, m.nextTick(callback)
}

// paramSet reads the Brotli or zstd params option into array, a Uint32Array of -1, as node's
// constructors do; invalid names the error of a key that is not a parameter.
func (m *zmod) paramSet(opts, array js.Value, maxParam int, invalid string) error {
	r := m.r
	b, ok := r.Bytes(array)
	if !ok {
		return nil
	}
	for i := 0; i+4 <= len(b); i += 4 {
		binary.LittleEndian.PutUint32(b[i:], math.MaxUint32)
	}
	if opts.IsNullish() {
		return nil
	}
	params, err := opts.Get("params")
	if err != nil || !params.ToBoolean() {
		return err
	}
	if params, err = opts.Get("params"); err != nil {
		return err
	}
	keys, err := params.Keys()
	if err != nil {
		return err
	}
	for _, origKey := range keys {
		key, err := m.str(origKey).ToNumber()
		if err != nil {
			return err
		}
		if !(key >= 0 && key <= float64(maxParam)) || key != math.Trunc(key) ||
			binary.LittleEndian.Uint32(b[int(key)*4:]) != math.MaxUint32 {
			return nerrors.Throw(nerrors.NewKind(r, "RangeError", invalid, "%s is not a valid %s parameter", origKey, invalidName(invalid)))
		}
		value, err := m.param(opts, origKey)
		if err != nil {
			return err
		}
		var n float64
		switch {
		case value.IsNumber():
			n, _ = value.ToNumber()
		case value.IsBool():
			if value.ToBoolean() {
				n = 1
			}
		default:
			if value, err = m.param(opts, origKey); err != nil {
				return err
			}
			return nerrors.ArgType(r, "options.params[key]", []string{"number"}, value)
		}
		binary.LittleEndian.PutUint32(b[int(key)*4:], toUint32(n))
	}
	return nil
}

// param is opts.params[key], read afresh each time as node's code reads it.
func (m *zmod) param(opts js.Value, key string) (js.Value, error) {
	params, err := opts.Get("params")
	if err != nil {
		return js.Value{}, err
	}
	return m.get(params, key)
}

func invalidName(code string) string {
	if code == "ERR_ZSTD_INVALID_PARAM" {
		return "zstd"
	}
	return "Brotli"
}

// isNumber is v === f.
func isNumber(v js.Value, f float64) bool {
	if !v.IsNumber() {
		return false
	}
	n, _ := v.ToNumber()
	return n == f
}

// toUint32 is ToUint32 of a number.
func toUint32(f float64) uint32 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return uint32(int64(math.Mod(math.Trunc(f), 1<<32)))
}

// brotliInit is Brotli(opts, mode) on this.
func (m *zmod) brotliInit(this, opts js.Value, mode int) error {
	r := m.r
	if err := m.paramSet(opts, m.brotliParams, m.maxBrotli, "ERR_BROTLI_INVALID_PARAM"); err != nil {
		return err
	}
	name := "BrotliEncoder"
	if mode == int(constant("BROTLI_DECODE")) {
		name = "BrotliDecoder"
	}
	handle, err := m.newHandle(name, m.num(float64(mode)))
	if err != nil {
		return err
	}
	state, err := goutil.NewTypedArray(r, "Uint32Array", 2)
	if err != nil {
		return err
	}
	if err := this.SetValue("_writeState", state); err != nil {
		return err
	}
	if _, err := m.invoke(handle, "init", m.brotliParams, state, m.processCB); err != nil {
		return err
	}
	return m.base(this, opts, mode, handle, constant("BROTLI_OPERATION_PROCESS"),
		constant("BROTLI_OPERATION_FINISH"), constant("BROTLI_OPERATION_FLUSH"))
}

func (m *zmod) newHandle(name string, args ...js.Value) (js.Value, error) {
	binding, err := builtin.Binding(m.r, "zlib")
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := binding.Get(name)
	if err != nil {
		return js.Value{}, err
	}
	return m.r.New(ctor, args...)
}

// zstdInit is the body of the Zstd constructor on this.
func (m *zmod) zstdInit(this, opts js.Value, mode int, params js.Value, maxParam int) error {
	r := m.r
	if err := m.paramSet(opts, params, maxParam, "ERR_ZSTD_INVALID_PARAM"); err != nil {
		return err
	}
	name := "ZstdCompress"
	if mode == int(constant("ZSTD_DECOMPRESS")) {
		name = "ZstdDecompress"
	}
	handle, err := m.newHandle(name)
	if err != nil {
		return err
	}
	pledged := js.Value{}
	if !opts.IsNullish() {
		if pledged, err = opts.Get("pledgedSrcSize"); err != nil {
			return err
		}
		if pledged.IsNull() {
			pledged = js.Value{}
		}
	}
	state, err := goutil.NewTypedArray(r, "Uint32Array", 2)
	if err != nil {
		return err
	}
	if _, err := m.invoke(handle, "init", params, pledged, state, m.processCB); err != nil {
		return err
	}
	if err := m.base(this, opts, mode, handle, constant("ZSTD_e_continue"), constant("ZSTD_e_end"), constant("ZSTD_e_flush")); err != nil {
		return err
	}
	return this.SetValue("_writeState", state)
}

// exports makes every class and function of the module.
func (m *zmod) exports() (js.Value, error) {
	r := m.r
	exports, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	base, err := m.zlibBase()
	if err != nil {
		return js.Value{}, err
	}
	zlibCtor, zlibProto, err := m.constructor("Zlib", 2, base, func(c js.FunctionCall) (js.Value, error) {
		mode, err := c.Argument(1).ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.zlibInit(c.This, c.Argument(0), int(mode))
	})
	if err != nil {
		return js.Value{}, err
	}
	params, err := r.NewScopedMethod("params", 3, m.params)
	if err != nil {
		return js.Value{}, err
	}
	if err := zlibProto.DefineDataProperty("params", params, true, true, true); err != nil {
		return js.Value{}, err
	}
	brotliCtor, _, err := m.constructor("Brotli", 2, zlibCtor, func(c js.FunctionCall) (js.Value, error) {
		mode, err := c.Argument(1).ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.brotliInit(c.This, c.Argument(0), int(mode))
	})
	if err != nil {
		return js.Value{}, err
	}
	zstdCtor, err := m.zstdClass(base)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.defineJsref(); err != nil {
		return js.Value{}, err
	}

	crc, err := m.crc32Function()
	if err != nil {
		return js.Value{}, err
	}
	if err := exports.Set("crc32", crc); err != nil {
		return js.Value{}, err
	}

	type flavour struct {
		name   string
		mode   string
		parent js.Value
		init   func(this, opts js.Value, mode int) error
		tweak  func(opts js.Value) error
	}
	zlibInit := m.zlibInit
	flavours := []flavour{
		{"Deflate", "DEFLATE", zlibCtor, zlibInit, nil},
		{"Inflate", "INFLATE", zlibCtor, zlibInit, nil},
		{"Gzip", "GZIP", zlibCtor, zlibInit, nil},
		{"Gunzip", "GUNZIP", zlibCtor, zlibInit, nil},
		{"DeflateRaw", "DEFLATERAW", zlibCtor, zlibInit, func(opts js.Value) error {
			if opts.ToBoolean() {
				wb, err := opts.Get("windowBits")
				if err != nil {
					return err
				}
				if isNumber(wb, 8) {
					return goutil.Set(r, opts, m.str("windowBits"), m.num(9)) // strict mode: a failed write throws
				}
			}
			return nil
		}},
		{"InflateRaw", "INFLATERAW", zlibCtor, zlibInit, nil},
		{"Unzip", "UNZIP", zlibCtor, zlibInit, nil},
		{"BrotliCompress", "BROTLI_ENCODE", brotliCtor, m.brotliInit, nil},
		{"BrotliDecompress", "BROTLI_DECODE", brotliCtor, m.brotliInit, nil},
	}
	ctors := map[string]js.Value{}
	var self js.Value
	for _, f := range flavours {
		f := f
		self, _, err = m.constructor(f.name, 1, f.parent, func(c js.FunctionCall) (js.Value, error) {
			if f.tweak != nil {
				if err := f.tweak(c.Argument(0)); err != nil {
					return js.Value{}, err
				}
			}
			me := ctors[f.name]
			if ok, err := m.isInstance(c.This, mustGet(me, "prototype")); err != nil || !ok {
				if err != nil {
					return js.Value{}, err
				}
				return r.New(me, c.Argument(0))
			}
			return js.Value{}, f.init(c.This, c.Argument(0), int(constant(f.mode)))
		})
		if err != nil {
			return js.Value{}, err
		}
		ctors[f.name] = self.Keep()
		if err := exports.Set(f.name, self); err != nil {
			return js.Value{}, err
		}
	}
	zstdFlavours := []struct{ name, mode, params string }{
		{"ZstdCompress", "ZSTD_COMPRESS", "c"},
		{"ZstdDecompress", "ZSTD_DECOMPRESS", "d"},
	}
	for _, f := range zstdFlavours {
		f := f
		params, maxParam := m.zstdCParams, m.maxZstdC
		if f.params == "d" {
			params, maxParam = m.zstdDParams, m.maxZstdD
		}
		ctor, err := m.class(f.name, 1, zstdCtor, func(c js.FunctionCall) (js.Value, error) {
			if c.NewTarget.IsUndefined() {
				return js.Value{}, r.ThrowTypeError("Class constructor %s cannot be invoked without 'new'", f.name)
			}
			return js.Value{}, m.zstdInit(c.This, c.Argument(0), int(constant(f.mode)), params, maxParam)
		})
		if err != nil {
			return js.Value{}, err
		}
		ctors[f.name] = ctor.Keep()
		if err := exports.Set(f.name, ctor); err != nil {
			return js.Value{}, err
		}
	}

	for _, c := range []struct {
		name, class string
		sync        bool
	}{
		{"deflate", "Deflate", false}, {"deflateSync", "Deflate", true},
		{"gzip", "Gzip", false}, {"gzipSync", "Gzip", true},
		{"deflateRaw", "DeflateRaw", false}, {"deflateRawSync", "DeflateRaw", true},
		{"unzip", "Unzip", false}, {"unzipSync", "Unzip", true},
		{"inflate", "Inflate", false}, {"inflateSync", "Inflate", true},
		{"gunzip", "Gunzip", false}, {"gunzipSync", "Gunzip", true},
		{"inflateRaw", "InflateRaw", false}, {"inflateRawSync", "InflateRaw", true},
		{"brotliCompress", "BrotliCompress", false}, {"brotliCompressSync", "BrotliCompress", true},
		{"brotliDecompress", "BrotliDecompress", false}, {"brotliDecompressSync", "BrotliDecompress", true},
		{"zstdCompress", "ZstdCompress", false}, {"zstdCompressSync", "ZstdCompress", true},
		{"zstdDecompress", "ZstdDecompress", false}, {"zstdDecompressSync", "ZstdDecompress", true},
	} {
		fn, err := m.convenience(ctors[c.class], c.sync)
		if err != nil {
			return js.Value{}, err
		}
		if err := exports.Set(c.name, fn); err != nil {
			return js.Value{}, err
		}
	}
	for _, name := range []string{"Deflate", "Inflate", "DeflateRaw", "InflateRaw", "Gzip", "Gunzip", "Unzip",
		"BrotliCompress", "BrotliDecompress", "ZstdCompress", "ZstdDecompress"} {
		if err := m.defineFactory(exports, "create"+name, ctors[name]); err != nil {
			return js.Value{}, err
		}
	}
	return exports, m.defineConstants(exports)
}

func mustGet(o js.Value, key string) js.Value {
	v, _ := o.Get(key)
	return v
}

// zstdClass is the Zstd base class, one a `new` makes.
func (m *zmod) zstdClass(base js.Value) (js.Value, error) {
	r := m.r
	return m.class("Zstd", 4, base, func(c js.FunctionCall) (js.Value, error) {
		if c.NewTarget.IsUndefined() {
			return js.Value{}, r.ThrowTypeError("Class constructor Zstd cannot be invoked without 'new'")
		}
		mode, err := c.Argument(1).ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		maxParam, err := c.Argument(3).ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.zstdInit(c.This, c.Argument(0), int(mode), c.Argument(2), int(maxParam))
	})
}

// defineJsref is the accessor node's JS puts on the Zlib handle prototype.
func (m *zmod) defineJsref() error {
	r := m.r
	binding, err := builtin.Binding(r, "zlib")
	if err != nil {
		return err
	}
	ctor, err := binding.Get("Zlib")
	if err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	get, err := r.NewScopedMethod("get", 0, func(c js.FunctionCall) (js.Value, error) { return m.getKey(c.This, m.ownerSym) })
	if err != nil {
		return err
	}
	set, err := r.NewScopedMethod("set", 1, func(c js.FunctionCall) (js.Value, error) {
		return c.Argument(0), c.This.SetKeyValue(m.ownerSym, c.Argument(0))
	})
	if err != nil {
		return err
	}
	return proto.DefineAccessorProperty("jsref", get, set, false, false)
}

func (m *zmod) crc32Function() (js.Value, error) {
	r := m.r
	return r.NewScopedMethod("crc32", 1, func(c js.FunctionCall) (js.Value, error) {
		data, value := c.Argument(0), c.Argument(1)
		if !data.IsString() {
			isView, err := m.isType("isArrayBufferView", data)
			if err != nil {
				return js.Value{}, err
			}
			if !isView {
				return js.Value{}, nerrors.ArgType(r, "data", []string{"Buffer", "TypedArray", "DataView", "string"}, data)
			}
		}
		if value.IsUndefined() {
			value = m.num(0)
		}
		if err := nerrors.ValidateUint32(r, value, "value", false); err != nil {
			return js.Value{}, err
		}
		binding, err := builtin.Binding(r, "zlib")
		if err != nil {
			return js.Value{}, err
		}
		return m.invoke(binding, "crc32", data, value)
	})
}

// convenience is createConvenienceMethod(ctor, sync).
func (m *zmod) convenience(ctor js.Value, sync bool) (js.Value, error) {
	r := m.r
	if sync {
		return r.NewScopedMethod("syncBufferWrapper", 2, func(c js.FunctionCall) (js.Value, error) {
			engine, err := r.New(ctor, c.Argument(1))
			if err != nil {
				return js.Value{}, err
			}
			return m.zlibBufferSync(engine, c.Argument(0))
		})
	}
	return r.NewScopedMethod("asyncBufferWrapper", 3, func(c js.FunctionCall) (js.Value, error) {
		opts, callback := c.Argument(1), c.Argument(2)
		if opts.IsFunction() {
			callback = opts
			var err error
			if opts, err = r.NewObject(); err != nil {
				return js.Value{}, err
			}
		}
		engine, err := r.New(ctor, opts)
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.zlibBuffer(engine, c.Argument(0), callback)
	})
}

// defineFactory is createProperty(ctor) as exports[name].
func (m *zmod) defineFactory(exports js.Value, name string, ctor js.Value) error {
	fn, err := m.r.NewScopedMethod("value", 1, func(c js.FunctionCall) (js.Value, error) { return m.r.New(ctor, c.Argument(0)) })
	if err != nil {
		return err
	}
	return exports.DefineDataProperty(name, fn, false, true, true)
}

// defineConstants adds constants, codes and the legacy constant properties to exports.
func (m *zmod) defineConstants(exports js.Value) error {
	r := m.r
	cs, err := builtin.Binding(r, "constants")
	if err != nil {
		return err
	}
	constants, err := cs.Get("zlib")
	if err != nil {
		return err
	}
	if err := exports.DefineDataProperty("constants", constants, false, true, false); err != nil {
		return err
	}
	codes, err := r.NewObject()
	if err != nil {
		return err
	}
	names := []string{"Z_OK", "Z_STREAM_END", "Z_NEED_DICT", "Z_ERRNO", "Z_STREAM_ERROR", "Z_DATA_ERROR",
		"Z_MEM_ERROR", "Z_BUF_ERROR", "Z_VERSION_ERROR"}
	for _, name := range names {
		if err := codes.Set(name, constant(name)); err != nil {
			return err
		}
	}
	for _, name := range names {
		if err := codes.Set(formatNumber(constant(name)), name); err != nil {
			return err
		}
	}
	if err := codes.SetIntegrityLevel(true); err != nil {
		return err
	}
	if err := exports.DefineDataProperty("codes", codes, false, true, false); err != nil {
		return err
	}
	for _, c := range constantList() {
		if strings.HasPrefix(c.name, "BROTLI") {
			continue
		}
		if err := exports.DefineDataProperty(c.name, m.num(c.value), false, false, false); err != nil {
			return err
		}
	}
	return nil
}

func load(r *js.Runtime, module js.Value) error {
	m, err := zlibOf(r)
	if err != nil {
		return err
	}
	exports, err := m.exports()
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}
