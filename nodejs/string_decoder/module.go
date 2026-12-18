// Package string_decoder is Node.js's "string_decoder" core module: StringDecoder, which decodes a
// byte stream into strings without splitting a multi-byte character across chunks. It is node's
// lib/string_decoder.js (v23.11.1) in Go, in its frames, over the decoder of node's
// src/string_decoder.cc (nodejs/internal/stringdecoder).
package string_decoder

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodeutil"
	sd "github.com/samyfodil/warp/nodejs/internal/stringdecoder"
)

const script = "node:string_decoder"

// mod is the module's state for one runtime.
type mod struct {
	r *js.Runtime
	f *goutil.Frames
	// native is kNativeDecoder, the symbol a decoder's state Buffer is kept under.
	native js.Value
	// subarray is %TypedArray%.prototype.subarray, as node's primordials hold it.
	subarray js.Value
	// normalizeEncoding is internal/util's, loaded on the first encoding that is no string.
	normalizeEncoding js.Value
	// The module's functions, for their frames.
	ctor, write, end, text, lastChar, lastNeed, lastTotal js.Value
	keys                                                  struct{ encoding, write, slice js.Value }
}

func (m *mod) val(x any) js.Value {
	v, err := m.r.ToValue(x)
	if err != nil {
		return js.Value{}
	}
	return v
}

// state is this[kNativeDecoder].
func (m *mod) state(this js.Value) (js.Value, error) { return goutil.Get(m.r, this, m.native) }

// field is this[kNativeDecoder][i], the state read at line:col1 and its field at line:col2 of
// function name.
func (m *mod) field(this js.Value, i int, name string, line, col1, col2 int) (js.Value, error) {
	m.f.At(name, line, col1)
	st, err := m.state(this)
	if err != nil {
		return js.Value{}, err
	}
	m.f.At(name, line, col2)
	return goutil.Get(m.r, st, m.val(i))
}

// normalize is normalizeEncoding(encoding): internal/util's, in its frames, for an encoding whose
// conversions may run code.
func (m *mod) normalize(encoding js.Value) (js.Value, error) {
	if encoding.IsNullish() || encoding.IsString() {
		name, ok, err := nodeutil.NormalizeEncoding(m.r, encoding)
		if err != nil || !ok {
			return js.Value{}, err
		}
		return m.val(name), nil
	}
	if m.normalizeEncoding.IsUndefined() {
		u, err := builtin.Require(m.r, "internal/util")
		if err != nil {
			return js.Value{}, err
		}
		fn, err := u.Get("normalizeEncoding")
		if err != nil {
			return js.Value{}, err
		}
		m.normalizeEncoding = fn.Keep()
	}
	return m.r.Call(m.normalizeEncoding, js.Value{}, encoding)
}

// construct is function StringDecoder(encoding), which new or a plain call may run.
func (m *mod) construct(c js.FunctionCall) (js.Value, error) {
	run := func(fn func() error) error { return m.f.Method("StringDecoder", 61, 19, c.This, m.ctor, fn) }
	at := m.f.At
	if !c.NewTarget.IsUndefined() {
		run = func(fn func() error) error { return m.f.Construct("StringDecoder", 61, 19, c.This, fn) }
		at = m.f.ConstructAt
	}
	return js.Value{}, run(func() error { return m.initDecoder(c.This, c.Argument(0), at) })
}

func (m *mod) initDecoder(this, encoding js.Value, at func(string, int, int)) error {
	r := m.r
	const name = "StringDecoder"
	enc, err := m.normalize(encoding)
	if err != nil {
		return err
	}
	at(name, 61, 17)
	if err := goutil.Set(r, this, m.keys.encoding, enc); err != nil {
		return err
	}
	at(name, 62, 12)
	got, err := goutil.Get(r, this, m.keys.encoding)
	if err != nil {
		return err
	}
	if got.IsUndefined() {
		at(name, 63, 11)
		return errors.UnknownEncoding(r, encoding)
	}
	at(name, 65, 33)
	st, err := buffer.Alloc(r, sd.Size)
	if err != nil {
		return err
	}
	at(name, 65, 24)
	if err := goutil.Set(r, this, m.native, st); err != nil {
		return err
	}
	at(name, 66, 7)
	if st, err = m.state(this); err != nil {
		return err
	}
	at(name, 66, 60)
	cur, err := goutil.Get(r, this, m.keys.encoding)
	if err != nil {
		return err
	}
	idx := js.Value{}
	if !cur.IsSymbol() {
		at(name, 66, 54)
		s, err := cur.ToString()
		if err != nil {
			return err
		}
		if i, ok := nodeutil.EncodingIndex(s); ok {
			idx = m.val(i)
		}
	}
	at(name, 66, 40)
	return goutil.Set(r, st, m.val(sd.EncodingField), idx)
}

// writeFn is write(buf).
func (m *mod) writeFn(c js.FunctionCall) (js.Value, error) {
	buf := c.Argument(0)
	if buf.IsString() {
		return buf, nil
	}
	r := m.r
	var out js.Value
	return out, m.f.Method("write", 80, 11, c.This, m.write, func() error {
		if !buf.IsArrayBufferView() {
			return errors.ArgType(r, "buf", []string{"Buffer", "TypedArray", "DataView"}, buf)
		}
		m.f.At("write", 83, 12)
		st, err := m.state(c.This)
		if err != nil {
			return err
		}
		if !st.ToBoolean() {
			m.f.At("write", 84, 11)
			return errors.InvalidThis(r, "StringDecoder")
		}
		m.f.At("write", 86, 21)
		if st, err = m.state(c.This); err != nil {
			return err
		}
		m.f.At("write", 86, 10)
		out, err = sd.DecodeBuffer(r, st, buf)
		return err
	})
}

// callWrite is this.write(...args), the method read at line:col and called there.
func (m *mod) callWrite(this js.Value, name string, line, col int, args func() ([]js.Value, error)) (js.Value, error) {
	m.f.At(name, line, col)
	w, err := goutil.Get(m.r, this, m.keys.write)
	if err != nil {
		return js.Value{}, err
	}
	a, err := args()
	if err != nil {
		return js.Value{}, err
	}
	m.f.At(name, line, col)
	if !w.IsFunction() {
		return js.Value{}, m.r.ThrowTypeError("this.write is not a function")
	}
	return m.r.Call(w, this, a...)
}

func (m *mod) endFn(c js.FunctionCall) (js.Value, error) {
	r, this, buf := m.r, c.This, c.Argument(0)
	const name = "end"
	ret := m.val("")
	return ret, m.f.Method(name, 98, 11, this, m.end, func() error {
		if !buf.IsUndefined() {
			var err error
			ret, err = m.callWrite(this, name, 97, 45, func() ([]js.Value, error) { return []js.Value{buf}, nil })
			if err != nil {
				return err
			}
		}
		buffered, err := m.field(this, sd.BufferedBytes, name, 98, 11, 27)
		if err != nil {
			return err
		}
		m.f.At(name, 98, 44)
		more, err := r.GreaterThan(buffered, m.val(0))
		if err != nil || !more {
			return err
		}
		m.f.At(name, 99, 28)
		st, err := m.state(this)
		if err != nil {
			return err
		}
		m.f.At(name, 99, 18)
		rest, err := sd.FlushBuffer(r, st)
		if err != nil {
			return err
		}
		m.f.At(name, 99, 16)
		ret, err = goutil.Add(r, ret, rest)
		return err
	})
}

func (m *mod) textFn(c js.FunctionCall) (js.Value, error) {
	r, this, buf := m.r, c.This, c.Argument(0)
	const name = "text"
	var out js.Value
	return out, m.f.Method(name, 111, 7, this, m.text, func() error {
		for _, f := range []struct{ field, line, col int }{{sd.MissingBytes, 111, 39}, {sd.BufferedBytes, 112, 40}} {
			m.f.At(name, f.line, 7)
			st, err := m.state(this)
			if err != nil {
				return err
			}
			m.f.At(name, f.line, f.col)
			if err := goutil.Set(r, st, m.val(f.field), m.val(0)); err != nil {
				return err
			}
		}
		var err error
		out, err = m.callWrite(this, name, 113, 15, func() ([]js.Value, error) {
			m.f.At(name, 113, 25)
			slice, err := goutil.Get(r, buf, m.keys.slice)
			if err != nil {
				return nil, err
			}
			if !slice.IsFunction() {
				return nil, r.ThrowTypeError("buf.slice is not a function")
			}
			rest, err := r.Call(slice, buf, c.Argument(1))
			return []js.Value{rest}, err
		})
		return err
	})
}

func (m *mod) lastCharFn(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	return out, m.f.Method("get", 122, 46, c.This, m.lastChar, func() error {
		st, err := m.state(c.This)
		if err != nil {
			return err
		}
		m.f.At("get", 122, 14)
		out, err = m.r.Call(m.subarray, st, m.val(sd.IncompleteStart), m.val(sd.IncompleteEnd))
		return err
	})
}

func (m *mod) lastNeedFn(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	return out, m.f.Method("get", 132, 18, c.This, m.lastNeed, func() (err error) {
		out, err = m.field(c.This, sd.MissingBytes, "get", 132, 18, 34)
		return err
	})
}

func (m *mod) lastTotalFn(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	return out, m.f.Method("get", 140, 18, c.This, m.lastTotal, func() error {
		buffered, err := m.field(c.This, sd.BufferedBytes, "get", 140, 18, 34)
		if err != nil {
			return err
		}
		missing, err := m.field(c.This, sd.MissingBytes, "get", 141, 18, 34)
		if err != nil {
			return err
		}
		m.f.At("get", 140, 51)
		out, err = goutil.Add(m.r, buffered, missing)
		return err
	})
}

func load(r *js.Runtime, module js.Value) error {
	native, err := r.NewSymbol("kNativeDecoder")
	if err != nil {
		return err
	}
	u8proto, err := goutil.Global(r, "Uint8Array", "prototype")
	if err != nil {
		return err
	}
	taProto, err := u8proto.Prototype()
	if err != nil {
		return err
	}
	subarray, err := taProto.Get("subarray")
	if err != nil {
		return err
	}
	m := &mod{r: r, f: goutil.NewFrames(r, script), native: native.Keep(), subarray: subarray.Keep()}
	for _, k := range []struct {
		dst *js.Value
		s   string
	}{{&m.keys.encoding, "encoding"}, {&m.keys.write, "write"}, {&m.keys.slice, "slice"}} {
		v, err := r.ToValue(k.s)
		if err != nil {
			return err
		}
		*k.dst = v.Keep()
	}
	t, err := r.NewConstructorTemplate("StringDecoder", 1, m.construct)
	if err != nil {
		return err
	}
	data, err := r.NewObject()
	if err != nil {
		return err
	}
	ctor, err := t.New(data)
	if err != nil {
		return err
	}
	m.ctor = ctor.Keep()
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	for _, f := range []struct {
		dst    *js.Value
		name   string
		length int
		fn     js.Func
	}{{&m.write, "write", 1, m.writeFn}, {&m.end, "end", 1, m.endFn}, {&m.text, "text", 2, m.textFn}} {
		fn, err := goutil.Function(r, f.name, f.length, f.fn)
		if err != nil {
			return err
		}
		*f.dst = fn.Keep()
		if err := proto.Set(f.name, fn); err != nil {
			return err
		}
	}
	for _, g := range []struct {
		dst  *js.Value
		name string
		fn   js.Func
	}{{&m.lastChar, "lastChar", m.lastCharFn}, {&m.lastNeed, "lastNeed", m.lastNeedFn}, {&m.lastTotal, "lastTotal", m.lastTotalFn}} {
		get, err := r.NewMethod("get", 0, g.fn)
		if err != nil {
			return err
		}
		*g.dst = get.Keep()
		if err := proto.DefineAccessorProperty(g.name, get, js.Value{}, true, true); err != nil {
			return err
		}
	}
	exports, err := module.Get("exports")
	if err != nil {
		return err
	}
	return exports.Set("StringDecoder", ctor)
}

func init() {
	builtin.RegisterInternal("string_decoder", load)
	builtin.CoreModule("string_decoder", "string_decoder")
}
