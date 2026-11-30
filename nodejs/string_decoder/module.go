// Package string_decoder is Node.js's "string_decoder" core module: StringDecoder, which decodes a
// byte stream into strings without splitting a multi-byte character across chunks. It is node's
// lib/string_decoder.js (v23.11.1) in Go, over the decoder of node's src/string_decoder.cc
// (decode.go).
package string_decoder

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/nodeutil"
	"github.com/samyfodil/warp/nodejs/require"
)

// mod is the module's state for one runtime.
type mod struct {
	r *js.Runtime
	// native is kNativeDecoder, the symbol a decoder's state Buffer is kept under.
	native js.Value
	// subarray is %TypedArray%.prototype.subarray, as node's primordials hold it.
	subarray js.Value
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

// field is this[kNativeDecoder][i].
func (m *mod) field(this js.Value, i int) (js.Value, error) {
	st, err := m.state(this)
	if err != nil {
		return js.Value{}, err
	}
	return goutil.Get(m.r, st, m.val(i))
}

func (m *mod) setField(this js.Value, i int, v js.Value) error {
	st, err := m.state(this)
	if err != nil {
		return err
	}
	return goutil.Set(m.r, st, m.val(i), v)
}

func (m *mod) construct(call js.FunctionCall) (js.Value, error) {
	r, this, encoding := m.r, call.This, call.Argument(0)
	name, ok, err := nodeutil.NormalizeEncoding(r, encoding)
	if err != nil {
		return js.Value{}, err
	}
	enc := js.Value{}
	if ok {
		enc = m.val(name)
	}
	if err := goutil.Set(r, this, m.val("encoding"), enc); err != nil {
		return js.Value{}, err
	}
	if got, err := this.Get("encoding"); err != nil || got.IsUndefined() {
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, errors.UnknownEncoding(r, encoding)
	}
	st, err := buffer.Alloc(r, Size)
	if err != nil {
		return js.Value{}, err
	}
	if err := goutil.Set(r, this, m.native, st); err != nil {
		return js.Value{}, err
	}
	cur, err := this.Get("encoding")
	if err != nil {
		return js.Value{}, err
	}
	idx := js.Value{}
	if i, ok := nodeutil.EncodingIndex(cur.String()); ok && cur.IsString() {
		idx = m.val(i)
	}
	return js.Value{}, m.setField(this, EncodingField, idx)
}

func (m *mod) write(call js.FunctionCall) (js.Value, error) {
	r, buf := m.r, call.Argument(0)
	if buf.IsString() {
		return buf, nil
	}
	if !buf.IsArrayBufferView() {
		return js.Value{}, errors.ArgType(r, "buf", []string{"Buffer", "TypedArray", "DataView"}, buf)
	}
	st, err := m.state(call.This)
	if err != nil {
		return js.Value{}, err
	}
	if !st.ToBoolean() {
		return js.Value{}, errors.InvalidThis(r, "StringDecoder")
	}
	return DecodeBuffer(r, st, buf)
}

func (m *mod) callWrite(this, buf js.Value) (js.Value, error) {
	w, err := goutil.Get(m.r, this, m.val("write"))
	if err != nil {
		return js.Value{}, err
	}
	if !w.IsFunction() {
		return js.Value{}, m.r.ThrowTypeError("this.write is not a function")
	}
	return w.Call(this, buf)
}

func (m *mod) end(call js.FunctionCall) (js.Value, error) {
	r, this, buf := m.r, call.This, call.Argument(0)
	ret := m.val("")
	if !buf.IsUndefined() {
		var err error
		if ret, err = m.callWrite(this, buf); err != nil {
			return js.Value{}, err
		}
	}
	buffered, err := m.field(this, BufferedBytes)
	if err != nil {
		return js.Value{}, err
	}
	if n, _ := buffered.ToNumber(); n > 0 {
		st, err := m.state(this)
		if err != nil {
			return js.Value{}, err
		}
		rest, err := FlushBuffer(r, st)
		if err != nil {
			return js.Value{}, err
		}
		s, err := ret.ToString()
		if err != nil {
			return js.Value{}, err
		}
		return r.ToValue(s + rest.String())
	}
	return ret, nil
}

func (m *mod) text(call js.FunctionCall) (js.Value, error) {
	this, buf := call.This, call.Argument(0)
	for _, f := range []int{MissingBytes, BufferedBytes} {
		if err := m.setField(this, f, m.val(0)); err != nil {
			return js.Value{}, err
		}
	}
	slice, err := goutil.Get(m.r, buf, m.val("slice"))
	if err != nil {
		return js.Value{}, err
	}
	if !slice.IsFunction() {
		return js.Value{}, m.r.ThrowTypeError("buf.slice is not a function")
	}
	rest, err := slice.Call(buf, call.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	return m.callWrite(this, rest)
}

func (m *mod) lastChar(call js.FunctionCall) (js.Value, error) {
	st, err := m.state(call.This)
	if err != nil {
		return js.Value{}, err
	}
	return m.subarray.Call(st, m.val(IncompleteStart), m.val(IncompleteEnd))
}

func (m *mod) lastNeed(call js.FunctionCall) (js.Value, error) {
	return m.field(call.This, MissingBytes)
}

func (m *mod) lastTotal(call js.FunctionCall) (js.Value, error) {
	buffered, err := m.field(call.This, BufferedBytes)
	if err != nil {
		return js.Value{}, err
	}
	missing, err := m.field(call.This, MissingBytes)
	if err != nil {
		return js.Value{}, err
	}
	a, _ := buffered.ToNumber()
	b, _ := missing.ToNumber()
	return m.r.ToValue(a + b)
}

func Require(r *js.Runtime, module js.Value) error {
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
	m := &mod{r: r, native: native, subarray: subarray}
	ctor, err := goutil.Function(r, "StringDecoder", 1, m.construct)
	if err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	for _, f := range []struct {
		name   string
		length int
		fn     js.Func
	}{{"write", 1, m.write}, {"end", 1, m.end}, {"text", 2, m.text}} {
		fn, err := goutil.Function(r, f.name, f.length, f.fn)
		if err != nil {
			return err
		}
		if err := proto.Set(f.name, fn); err != nil {
			return err
		}
	}
	for _, g := range []struct {
		name string
		fn   js.Func
	}{{"lastChar", m.lastChar}, {"lastNeed", m.lastNeed}, {"lastTotal", m.lastTotal}} {
		get, err := r.NewMethod("get", 0, g.fn)
		if err != nil {
			return err
		}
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
	require.RegisterCoreModule("string_decoder", Require)
}
