package builtin

import (
	"math"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// internalBinding('serdes') (src/node_serdes.cc): V8's ValueSerializer and ValueDeserializer as the
// Serializer and Deserializer classes, whose delegate is the JS object's _writeHostObject,
// _getDataCloneError, _getSharedArrayBufferId and _readHostObject.

// The contexts keep their objects weakly, as node's SerializerContext and DeserializerContext do
// (MakeWeak): JS holds the object while it calls the methods that reach the delegate.
type serializerContext struct {
	js.SerializerDelegateDefaults
	obj js.Global
	s   *js.ValueSerializer
}

// method is the object's own or inherited function name, or false.
func method(obj js.Value, name string) (js.Value, bool, error) {
	f, err := obj.Get(name)
	if err != nil {
		return js.Value{}, false, err
	}
	return f, f.IsFunction(), nil
}

func (c *serializerContext) ThrowDataCloneError(s *js.ValueSerializer, message string) error {
	r := s.Runtime()
	f, _, err := method(contextObject(c.obj), "_getDataCloneError")
	if err != nil {
		return err
	}
	m, err := r.ToValue(message)
	if err != nil {
		return err
	}
	e, err := f.Call(contextObject(c.obj), m)
	if err != nil {
		return err
	}
	return r.Throw(e)
}

func (c *serializerContext) WriteHostObject(s *js.ValueSerializer, object js.Value) error {
	f, ok, err := method(contextObject(c.obj), "_writeHostObject")
	if err != nil {
		return err
	}
	if !ok {
		return c.SerializerDelegateDefaults.WriteHostObject(s, object)
	}
	_, err = f.Call(contextObject(c.obj), object)
	return err
}

func (c *serializerContext) GetSharedArrayBufferID(s *js.ValueSerializer, sab js.Value) (uint32, error) {
	f, ok, err := method(contextObject(c.obj), "_getSharedArrayBufferId")
	if err != nil {
		return 0, err
	}
	if !ok {
		return c.SerializerDelegateDefaults.GetSharedArrayBufferID(s, sab)
	}
	id, err := f.Call(contextObject(c.obj), sab)
	if err != nil {
		return 0, err
	}
	return toUint32(id)
}

func toUint32(v js.Value) (uint32, error) {
	n, err := v.ToNumber()
	if err != nil {
		return 0, err
	}
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, nil
	}
	return uint32(int64(math.Mod(math.Trunc(n), 1<<32))), nil
}

type deserializerContext struct {
	js.DeserializerDelegateDefaults
	obj js.Global
	d   *js.ValueDeserializer
}

// deserializerBuffer keeps a Deserializer's buffer, which its reader reads in place, with the object.
var deserializerBuffer = js.NewPrivate("deserializer buffer")

func contextObject(g js.Global) js.Value {
	v, _ := g.Value()
	return v
}

func (c *deserializerContext) ReadHostObject(d *js.ValueDeserializer) (js.Value, error) {
	f, ok, err := method(contextObject(c.obj), "_readHostObject")
	if err != nil {
		return js.Value{}, err
	}
	if !ok {
		return c.DeserializerDelegateDefaults.ReadHostObject(d)
	}
	o, err := f.Call(contextObject(c.obj))
	if err != nil {
		return js.Value{}, err
	}
	if !o.IsObject() {
		return js.Value{}, nerrors.Throw(d.Runtime().NewError("TypeError", "readHostObject must return an object"))
	}
	return o, nil
}

func serdesBinding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	illegal := func() error { return nerrors.Throw(r.NewError("TypeError", "Illegal invocation")) }
	native := func(code, msg string) error {
		return nerrors.Throw(nerrors.NewNativeError(r, "TypeError", code, msg))
	}
	undef := js.Value{}

	ser, err := r.NewAPIConstructor("Serializer", func(call js.FunctionCall) (js.Value, error) {
		if call.NewTarget.IsUndefined() {
			return undef, native("ERR_CONSTRUCT_CALL_REQUIRED", "Class constructor Serializer cannot be invoked without 'new'")
		}
		g, err := r.NewGlobal(call.This)
		if err != nil {
			return undef, err
		}
		g.SetWeak()
		c := &serializerContext{obj: g}
		c.s = r.NewValueSerializer(c)
		return undef, r.SetHostData(call.This, c)
	})
	if err != nil {
		return js.Value{}, err
	}
	serOf := func(this js.Value) (*serializerContext, error) {
		if d, ok := r.HostData(this); ok {
			if c, ok := d.(*serializerContext); ok {
				return c, nil
			}
		}
		return nil, illegal()
	}
	serMethods := []struct {
		name string
		fn   func(c *serializerContext, call js.FunctionCall) (js.Value, error)
	}{
		{"writeHeader", func(c *serializerContext, _ js.FunctionCall) (js.Value, error) {
			c.s.WriteHeader()
			return undef, nil
		}},
		{"writeValue", func(c *serializerContext, call js.FunctionCall) (js.Value, error) {
			if err := c.s.WriteValue(call.Argument(0)); err != nil {
				return undef, err
			}
			return r.ToValue(true)
		}},
		{"releaseBuffer", func(c *serializerContext, _ js.FunctionCall) (js.Value, error) {
			return buffer.New(r, c.s.Release())
		}},
		{"transferArrayBuffer", func(c *serializerContext, call js.FunctionCall) (js.Value, error) {
			id, err := toUint32(call.Argument(0))
			if err != nil {
				return undef, err
			}
			ab := call.Argument(1)
			if r.InternalClass(ab) != "ArrayBuffer" {
				return undef, native("ERR_INVALID_ARG_TYPE", "arrayBuffer must be an ArrayBuffer")
			}
			c.s.TransferArrayBuffer(id, ab)
			return undef, nil
		}},
		{"writeUint32", func(c *serializerContext, call js.FunctionCall) (js.Value, error) {
			n, err := toUint32(call.Argument(0))
			if err != nil {
				return undef, err
			}
			c.s.WriteUint32(n)
			return undef, nil
		}},
		{"writeUint64", func(c *serializerContext, call js.FunctionCall) (js.Value, error) {
			hi, err := toUint32(call.Argument(0))
			if err != nil {
				return undef, err
			}
			lo, err := toUint32(call.Argument(1))
			if err != nil {
				return undef, err
			}
			c.s.WriteUint64(uint64(hi)<<32 | uint64(lo))
			return undef, nil
		}},
		{"writeDouble", func(c *serializerContext, call js.FunctionCall) (js.Value, error) {
			f, err := call.Argument(0).ToNumber()
			if err != nil {
				return undef, err
			}
			c.s.WriteDouble(f)
			return undef, nil
		}},
		{"writeRawBytes", func(c *serializerContext, call js.FunctionCall) (js.Value, error) {
			src := call.Argument(0)
			if !src.IsArrayBufferView() {
				return undef, native("ERR_INVALID_ARG_TYPE", "source must be a TypedArray or a DataView")
			}
			b, _ := r.Bytes(src)
			c.s.WriteRawBytes(b)
			return undef, nil
		}},
		{"_setTreatArrayBufferViewsAsHostObjects", func(c *serializerContext, call js.FunctionCall) (js.Value, error) {
			c.s.SetTreatArrayBufferViewsAsHostObjects(call.Argument(0).ToBoolean())
			return undef, nil
		}},
	}
	serProto, err := ser.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	if err := goutil.DropConstructor(serProto); err != nil {
		return js.Value{}, err
	}
	for _, m := range serMethods {
		fn := m.fn
		f, err := r.NewMethod(m.name, 0, func(call js.FunctionCall) (js.Value, error) {
			c, err := serOf(call.This)
			if err != nil {
				return undef, err
			}
			return fn(c, call)
		})
		if err != nil {
			return js.Value{}, err
		}
		if err := serProto.DefineDataProperty(m.name, f, true, true, true); err != nil {
			return js.Value{}, err
		}
	}

	des, err := r.NewAPIConstructor("Deserializer", func(call js.FunctionCall) (js.Value, error) {
		if call.NewTarget.IsUndefined() {
			return undef, native("ERR_CONSTRUCT_CALL_REQUIRED", "Class constructor Deserializer cannot be invoked without 'new'")
		}
		buf := call.Argument(0)
		if !buf.IsArrayBufferView() {
			return undef, native("ERR_INVALID_ARG_TYPE", "buffer must be a TypedArray or a DataView")
		}
		b, _ := r.Bytes(buf)
		g, err := r.NewGlobal(call.This)
		if err != nil {
			return undef, err
		}
		g.SetWeak()
		if err := call.This.SetPrivate(deserializerBuffer, buf); err != nil {
			return undef, err
		}
		c := &deserializerContext{obj: g}
		c.d = r.NewValueDeserializer(b, c)
		if err := r.SetHostData(call.This, c); err != nil {
			return undef, err
		}
		return undef, call.This.Set("buffer", buf)
	})
	if err != nil {
		return js.Value{}, err
	}
	desOf := func(this js.Value) (*deserializerContext, error) {
		if d, ok := r.HostData(this); ok {
			if c, ok := d.(*deserializerContext); ok {
				return c, nil
			}
		}
		return nil, illegal()
	}
	failed := func(what string) error { return nerrors.Throw(r.NewError("Error", what+"() failed")) }
	desMethods := []struct {
		name string
		fn   func(c *deserializerContext, call js.FunctionCall) (js.Value, error)
	}{
		{"readHeader", func(c *deserializerContext, _ js.FunctionCall) (js.Value, error) {
			if err := c.d.ReadHeader(); err != nil {
				return undef, err
			}
			return r.ToValue(true)
		}},
		{"readValue", func(c *deserializerContext, _ js.FunctionCall) (js.Value, error) {
			return c.d.ReadValue()
		}},
		{"getWireFormatVersion", func(c *deserializerContext, _ js.FunctionCall) (js.Value, error) {
			return r.ToValue(c.d.WireFormatVersion())
		}},
		{"transferArrayBuffer", func(c *deserializerContext, call js.FunctionCall) (js.Value, error) {
			id, err := toUint32(call.Argument(0))
			if err != nil {
				return undef, err
			}
			ab := call.Argument(1)
			if r.InternalClass(ab) != "ArrayBuffer" && !r.IsSharedArrayBuffer(ab) {
				return undef, native("ERR_INVALID_ARG_TYPE", "arrayBuffer must be an ArrayBuffer or SharedArrayBuffer")
			}
			c.d.TransferArrayBuffer(id, ab)
			return undef, nil
		}},
		{"readUint32", func(c *deserializerContext, _ js.FunctionCall) (js.Value, error) {
			n, ok := c.d.ReadUint32()
			if !ok {
				return undef, failed("ReadUint32")
			}
			return r.ToValue(n)
		}},
		{"readUint64", func(c *deserializerContext, _ js.FunctionCall) (js.Value, error) {
			n, ok := c.d.ReadUint64()
			if !ok {
				return undef, failed("ReadUint64")
			}
			hi, err := r.ToValue(uint32(n >> 32))
			if err != nil {
				return undef, err
			}
			lo, err := r.ToValue(uint32(n))
			if err != nil {
				return undef, err
			}
			return r.NewArray(hi, lo)
		}},
		{"readDouble", func(c *deserializerContext, _ js.FunctionCall) (js.Value, error) {
			f, ok := c.d.ReadDouble()
			if !ok {
				return undef, failed("ReadDouble")
			}
			return r.ToValue(f)
		}},
		{"_readRawBytes", func(c *deserializerContext, call js.FunctionCall) (js.Value, error) {
			n, err := call.Argument(0).ToInteger()
			if err != nil {
				return undef, err
			}
			offset := c.d.Position()
			if n < 0 || n > int64(^uint(0)>>1) {
				return undef, failed("ReadRawBytes")
			}
			if _, ok := c.d.ReadRawBytes(int(n)); !ok {
				return undef, failed("ReadRawBytes")
			}
			return r.ToValue(offset)
		}},
	}
	desProto, err := des.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	if err := goutil.DropConstructor(desProto); err != nil {
		return js.Value{}, err
	}
	for _, m := range desMethods {
		fn := m.fn
		f, err := r.NewMethod(m.name, 0, func(call js.FunctionCall) (js.Value, error) {
			c, err := desOf(call.This)
			if err != nil {
				return undef, err
			}
			return fn(c, call)
		})
		if err != nil {
			return js.Value{}, err
		}
		if err := desProto.DefineDataProperty(m.name, f, true, true, true); err != nil {
			return js.Value{}, err
		}
	}
	one, err := r.ToValue(1)
	if err != nil {
		return js.Value{}, err
	}
	if err := des.DefineDataProperty("length", one, false, false, true); err != nil {
		return js.Value{}, err
	}
	for _, c := range []struct {
		name  string
		ctor  js.Value
		proto js.Value
	}{{"Serializer", ser, serProto}, {"Deserializer", des, desProto}} {
		if err := goutil.ConstructorLast(c.proto, c.ctor); err != nil {
			return js.Value{}, err
		}
		if err := c.ctor.DefineDataProperty("prototype", c.proto, false, false, false); err != nil {
			return js.Value{}, err
		}
		if err := o.Set(c.name, c.ctor); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}
