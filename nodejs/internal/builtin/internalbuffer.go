package builtin

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// internal/buffer: FastBuffer and the prototype methods, which are the buffer module's,
// addBufferPrototypeMethods, and marking an object untransferable. Allocation always zero-fills here
// (no allocator toggle), so createUnsafeBuffer is new FastBuffer(size) and reconnectZeroFillToggle
// has nothing to reconnect.
func init() { RegisterInternal("internal/buffer", loadInternalBuffer) }

// prototypeMethodLines are the names addBufferPrototypeMethods assigns, in its order and blocks, a
// blank line after each block, from line 966.
var prototypeMethodLines = [][]string{
	{"readBigUInt64LE", "readBigUInt64BE", "readBigUint64LE", "readBigUint64BE", "readBigInt64LE", "readBigInt64BE",
		"writeBigUInt64LE", "writeBigUInt64BE", "writeBigUint64LE", "writeBigUint64BE", "writeBigInt64LE", "writeBigInt64BE"},
	{"readUIntLE", "readUInt32LE", "readUInt16LE", "readUInt8", "readUIntBE", "readUInt32BE", "readUInt16BE",
		"readUintLE", "readUint32LE", "readUint16LE", "readUint8", "readUintBE", "readUint32BE", "readUint16BE",
		"readIntLE", "readInt32LE", "readInt16LE", "readInt8", "readIntBE", "readInt32BE", "readInt16BE"},
	{"writeUIntLE", "writeUInt32LE", "writeUInt16LE", "writeUInt8", "writeUIntBE", "writeUInt32BE", "writeUInt16BE",
		"writeUintLE", "writeUint32LE", "writeUint16LE", "writeUint8", "writeUintBE", "writeUint32BE", "writeUint16BE",
		"writeIntLE", "writeInt32LE", "writeInt16LE", "writeInt8", "writeIntBE", "writeInt32BE", "writeInt16BE"},
	{"readFloatLE", "readFloatBE", "readDoubleLE", "readDoubleBE", "writeFloatLE", "writeFloatBE", "writeDoubleLE",
		"writeDoubleBE"},
	{"asciiSlice", "base64Slice", "base64urlSlice", "latin1Slice", "hexSlice", "ucs2Slice", "utf8Slice",
		"asciiWrite", "base64Write", "base64urlWrite", "latin1Write", "hexWrite", "ucs2Write", "utf8Write"},
}

// functionExpressionLines is how many lines each method made by a function expression takes.
var functionExpressionLines = map[string]int{"asciiWrite": 9, "latin1Write": 9, "utf8Write": 9}

func loadInternalBuffer(r *js.Runtime, module js.Value) error {
	l, f := goutil.NewLib(r), goutil.NewFrames(r, "node:internal/buffer")
	fastBuffer, err := buffer.FastBuffer(r)
	if err != nil {
		return err
	}
	methods, err := buffer.PrototypeMethods(r)
	if err != nil {
		return err
	}
	sym, err := PrivateSymbol(r, "untransferable_object_private_symbol")
	if err != nil {
		return err
	}
	var add, mark, marked, unsafe, reconnect js.Value
	if err := l.Functions(
		goutil.Declare(&add, "addBufferPrototypeMethods", 1, func(c js.FunctionCall) (js.Value, error) {
			proto := c.Argument(0)
			methods, err := buffer.PrototypeMethods(r)
			if err != nil {
				return js.Value{}, err
			}
			return l.In(f, "addBufferPrototypeMethods", 966, 25, c.This, js.Value{}, func(x *goutil.Run) js.Value {
				line := 966
				for _, block := range prototypeMethodLines {
					for _, name := range block {
						x.Set(line, 10+len(name), proto, name, methods[name])
						line += max(1, functionExpressionLines[name])
					}
					line++
				}
				return js.Value{}
			})
		}),
		goutil.Declare(&mark, "markAsUntransferable", 1, func(c js.FunctionCall) (js.Value, error) {
			obj := c.Argument(0)
			if !obj.IsObject() {
				return js.Value{}, nil
			}
			return l.In(f, "markAsUntransferable", 1077, 45, c.This, js.Value{}, func(x *goutil.Run) js.Value {
				x.Do(1077, 45, func() (js.Value, error) { return js.Value{}, obj.SetKey(sym, r.Bool(true)) })
				return js.Value{}
			})
		}),
		goutil.Declare(&marked, "isMarkedAsUntransferable", 1, func(c js.FunctionCall) (js.Value, error) {
			obj := c.Argument(0)
			if obj.IsNullish() {
				return r.Bool(false), nil
			}
			v, err := goutil.Get(r, obj, sym)
			return r.Bool(!v.IsUndefined()), err
		}),
		goutil.Declare(&unsafe, "createUnsafeBuffer", 1, func(c js.FunctionCall) (js.Value, error) {
			size := c.Argument(0)
			return l.In(f, "createUnsafeBuffer", 1097, 12, c.This, js.Value{}, func(x *goutil.Run) js.Value {
				return x.Do(1097, 12, func() (js.Value, error) { return r.New(fastBuffer, size) })
			})
		}),
		goutil.Declare(&reconnect, "reconnectZeroFillToggle", 0, func(js.FunctionCall) (js.Value, error) {
			return js.Value{}, nil
		}),
	); err != nil {
		return err
	}
	exports, err := l.Scope("FastBuffer", fastBuffer, "addBufferPrototypeMethods", add, "markAsUntransferable", mark,
		"isMarkedAsUntransferable", marked, "createUnsafeBuffer", unsafe, "readUInt16BE", methods["readUInt16BE"],
		"readUInt32BE", methods["readUInt32BE"], "reconnectZeroFillToggle", reconnect)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}
