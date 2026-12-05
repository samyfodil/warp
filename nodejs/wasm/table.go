package wasm

import (
	"math"
	"strconv"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/wazy"
	wa "github.com/samyfodil/wazy/api"
	"github.com/samyfodil/wazy/binary"
)

// tableObj is a WebAssembly.Table's Go data: where the table is registered and its type. wazy has no
// host access to a table, so its operations go through a module importing it and exporting size,
// grow, get and set over it (made on first use).
type tableObj struct {
	src  source
	typ  binary.Table
	shim wa.Module
}

func (*tableObj) IsWasmModule() bool { return false }

const maxTableInitial = 10000000

func (s *realm) tableOf(v js.Value) (*tableObj, bool) {
	d, _ := s.r.HostData(v)
	t, ok := d.(*tableObj)
	return t, ok
}

// tableObject is the Table object of an exported table: one for one table.
func (s *realm) tableObject(src source, typ binary.Table) (js.Value, error) {
	if o, ok := s.stored("t:" + src.key()); ok {
		return o, nil
	}
	o, err := s.r.NewHostObject(s.table.proto, &tableObj{src: src, typ: typ})
	if err != nil {
		return js.Value{}, err
	}
	return o, s.keep("t:"+src.key(), o)
}

func elemName(t binary.ValueType) string {
	if t == tExternref {
		return "externref"
	}
	return "funcref"
}

func (s *realm) newTable(call js.FunctionCall) (js.Value, error) {
	const fname = "WebAssembly.Table()"
	desc := call.Argument(0)
	if !desc.IsObject() {
		return js.Value{}, s.typeError(fname, "Argument 0 must be a table descriptor")
	}
	elemV, err := desc.Get("element")
	if err != nil {
		return js.Value{}, err
	}
	elem, err := elemV.ToString()
	if err != nil {
		return js.Value{}, err
	}
	var et binary.ValueType
	switch elem {
	case "anyfunc", "funcref":
		et = tFuncref
	case "externref":
		et = tExternref
	default:
		return js.Value{}, s.typeError(fname, "Descriptor property 'element' must be a WebAssembly reference type")
	}
	initial, ok, err := s.descriptorInt(fname, desc, "initial", maxTableInitial)
	if err != nil {
		return js.Value{}, err
	}
	if !ok {
		return js.Value{}, s.typeError(fname, "Property 'initial' is required")
	}
	maximum, hasMax, err := s.descriptorInt(fname, desc, "maximum", math.MaxUint32)
	if err != nil {
		return js.Value{}, err
	}
	if hasMax && maximum < initial {
		return js.Value{}, s.rangeError(fname, "Property 'maximum': value "+strconv.FormatUint(maximum, 10)+" is below the lower bound "+strconv.FormatUint(initial, 10))
	}
	typ := binary.Table{Type: et, Min: initial}
	if hasMax {
		typ.Max = &maximum
	}
	init := s.val(nil)
	if et == tExternref {
		init = js.Value{}
	}
	if len(call.Arguments) > 1 && !call.Argument(1).IsUndefined() {
		init = call.Argument(1)
	}
	x, err := s.toWasm(init, et)
	if err != nil {
		return js.Value{}, err
	}
	spec := &moduleSpec{tables: []binary.Table{typ}, exports: []specExport{{"t", externTable, 0}}}
	name := s.name("table")
	bin, err := spec.encode()
	if err != nil {
		return js.Value{}, s.typeError(fname, err.Error())
	}
	if _, err := s.rt.InstantiateWithConfig(s.ctx, bin, wazy.NewModuleConfig().WithName(name).WithStartFunctions()); err != nil {
		return js.Value{}, s.rangeError(fname, "could not allocate table")
	}
	t := &tableObj{src: source{name, "t"}, typ: typ}
	if x != 0 {
		for i := uint64(0); i < initial; i++ {
			if err := s.tableSet(t, uint32(i), x); err != nil {
				return js.Value{}, err
			}
		}
	}
	if err := s.keep("t:"+t.src.key(), call.This); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, s.r.SetHostData(call.This, t)
}

// shimOf is the table's operations module.
func (s *realm) shimOf(t *tableObj) (wa.Module, error) {
	if t.shim != nil {
		return t.shim, nil
	}
	et := t.typ.Type
	spec := &moduleSpec{}
	size := spec.typeIndex(&binary.FunctionType{Results: []binary.ValueType{tI32}})
	grow := spec.typeIndex(&binary.FunctionType{Params: []binary.ValueType{tI32, et}, Results: []binary.ValueType{tI32}})
	get := spec.typeIndex(&binary.FunctionType{Params: []binary.ValueType{tI32}, Results: []binary.ValueType{et}})
	set := spec.typeIndex(&binary.FunctionType{Params: []binary.ValueType{tI32, et}})
	imp := binary.Import{Type: externTable, DescTable: binary.Table{Type: et, Min: t.typ.Min, Max: t.typ.Max}}
	spec.imports = []glueItem{{module: t.src.module, name: t.src.name, imp: imp}}
	var sizeB, growB, getB, setB wasmBuf
	sizeB = append(sizeB, 0xfc, 16, 0) // table.size 0
	growB = append(growB, 0x20, 1, 0x20, 0, 0xfc, 15, 0)
	getB = append(getB, 0x20, 0, 0x25, 0)
	setB = append(setB, 0x20, 0, 0x20, 1, 0x26, 0)
	spec.funcs = []fnDef{{size, sizeB}, {grow, growB}, {get, getB}, {set, setB}}
	spec.exports = []specExport{{"size", externFunc, 0}, {"grow", externFunc, 1}, {"get", externFunc, 2}, {"set", externFunc, 3}}
	mod, err := s.instantiateSpec(spec, "tableops")
	if err != nil {
		return nil, s.typeError("WebAssembly.Table", wazyMessage(err))
	}
	t.shim = mod
	return mod, nil
}

func (s *realm) tableCall(t *tableObj, fn string, args ...uint64) ([]uint64, error) {
	shim, err := s.shimOf(t)
	if err != nil {
		return nil, err
	}
	return shim.ExportedFunction(fn).Call(s.ctx, args...)
}

func (s *realm) tableLen(t *tableObj) (uint32, error) {
	res, err := s.tableCall(t, "size")
	if err != nil {
		return 0, err
	}
	return uint32(res[0]), nil
}

func (s *realm) tableSet(t *tableObj, i uint32, x uint64) error {
	_, err := s.tableCall(t, "set", uint64(i), x)
	return err
}

// tableIndex reads a Table method's index argument.
func (s *realm) tableIndex(fname string, v js.Value) (uint32, error) {
	f, err := v.ToNumber()
	if err != nil {
		return 0, err
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, s.typeError(fname, "Argument 0 must be convertible to a valid number")
	}
	f = math.Trunc(f)
	if f < 0 || f > math.MaxUint32 {
		return 0, s.typeError(fname, "Argument 0 must be in the unsigned long range")
	}
	return uint32(f), nil
}

func (s *realm) defineTableProto() error {
	r := s.r
	this := func(call js.FunctionCall, fname string) (*tableObj, error) {
		t, ok := s.tableOf(call.This)
		if !ok {
			return nil, s.typeError(fname, "Receiver is not a WebAssembly.Table")
		}
		return t, nil
	}
	length, err := r.NewFunction("get length", func(call js.FunctionCall) (js.Value, error) {
		t, err := this(call, "WebAssembly.Table.length")
		if err != nil {
			return js.Value{}, err
		}
		n, err := s.tableLen(t)
		if err != nil {
			return js.Value{}, err
		}
		return s.val(n), nil
	})
	if err != nil {
		return err
	}
	if err := s.table.proto.DefineAccessorProperty("length", length, js.Value{}, true, true); err != nil {
		return err
	}
	value := func(fname string, t *tableObj, v js.Value, present bool) (uint64, error) {
		et := t.typ.Type
		if !present || v.IsUndefined() {
			if et == tFuncref {
				return 0, nil
			}
			v = js.Value{}
		}
		if et == tFuncref && !v.IsNull() {
			if _, ok := s.exportedFunctionSource(v); !ok {
				return 0, s.typeError(fname, "Argument 1 is invalid for table: function-typed object must be null (if nullable) or a Wasm function object")
			}
		}
		return s.toWasm(v, et)
	}
	if err := s.method(s.table.proto, "grow", 1, func(call js.FunctionCall) (js.Value, error) {
		const fname = "WebAssembly.Table.grow()"
		t, err := this(call, fname)
		if err != nil {
			return js.Value{}, err
		}
		delta, err := s.tableIndex(fname, call.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		x, err := value(fname, t, call.Argument(1), len(call.Arguments) > 1)
		if err != nil {
			return js.Value{}, err
		}
		res, err := s.tableCall(t, "grow", uint64(delta), x)
		if err != nil {
			return js.Value{}, err
		}
		if int32(uint32(res[0])) == -1 {
			return js.Value{}, s.rangeError(fname, "failed to grow table by "+strconv.FormatUint(uint64(delta), 10))
		}
		return s.val(uint32(res[0])), nil
	}); err != nil {
		return err
	}
	bounds := func(fname string, t *tableObj, i uint32) error {
		n, err := s.tableLen(t)
		if err != nil {
			return err
		}
		if i >= n {
			return s.rangeError(fname, "invalid index "+strconv.FormatUint(uint64(i), 10)+" into "+elemName(t.typ.Type)+" table of size "+strconv.FormatUint(uint64(n), 10))
		}
		return nil
	}
	if err := s.method(s.table.proto, "set", 1, func(call js.FunctionCall) (js.Value, error) {
		const fname = "WebAssembly.Table.set()"
		t, err := this(call, fname)
		if err != nil {
			return js.Value{}, err
		}
		i, err := s.tableIndex(fname, call.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		if err := bounds(fname, t, i); err != nil {
			return js.Value{}, err
		}
		x, err := value(fname, t, call.Argument(1), len(call.Arguments) > 1)
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, s.tableSet(t, i, x)
	}); err != nil {
		return err
	}
	return s.method(s.table.proto, "get", 1, func(call js.FunctionCall) (js.Value, error) {
		const fname = "WebAssembly.Table.get()"
		t, err := this(call, fname)
		if err != nil {
			return js.Value{}, err
		}
		i, err := s.tableIndex(fname, call.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		if err := bounds(fname, t, i); err != nil {
			return js.Value{}, err
		}
		res, err := s.tableCall(t, "get", uint64(i))
		if err != nil {
			return js.Value{}, err
		}
		return s.toJS(res[0], t.typ.Type)
	})
}
