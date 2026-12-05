package wasm

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/wazy"
	wa "github.com/samyfodil/wazy/api"
	"github.com/samyfodil/wazy/binary"
)

// globalObj is a WebAssembly.Global's Go data: wazy's global, its type, and where it is registered.
type globalObj struct {
	g   wa.Global
	typ binary.GlobalType
	src source
}

func (*globalObj) IsWasmModule() bool { return false }

var globalTypes = map[string]binary.ValueType{
	"i32": tI32, "i64": tI64, "f32": tF32, "f64": tF64, "externref": tExternref, "anyfunc": tFuncref, "funcref": tFuncref,
}

func (s *realm) globalOf(v js.Value) (*globalObj, bool) {
	d, _ := s.r.HostData(v)
	g, ok := d.(*globalObj)
	return g, ok
}

// globalObject is the Global object of an exported global: one for one global.
func (s *realm) globalObject(g wa.Global, src source, typ binary.GlobalType) (js.Value, error) {
	if first, ok := s.globals[g]; ok {
		if o, ok := s.stored("g:" + first.key()); ok {
			return o, nil
		}
	}
	o, err := s.r.NewHostObject(s.global.proto, &globalObj{g: g, typ: typ, src: src})
	if err != nil {
		return js.Value{}, err
	}
	return o, s.keepGlobal(g, src, o)
}

func (s *realm) newGlobal(call js.FunctionCall) (js.Value, error) {
	const api = "WebAssembly.Global()"
	desc := call.Argument(0)
	if !desc.IsObject() {
		return js.Value{}, s.typeError(api, "Argument 0 must be a global descriptor")
	}
	mutV, err := desc.Get("mutable")
	if err != nil {
		return js.Value{}, err
	}
	typV, err := desc.Get("value")
	if err != nil {
		return js.Value{}, err
	}
	typName, err := typV.ToString()
	if err != nil {
		return js.Value{}, err
	}
	t, ok := globalTypes[typName]
	if !ok {
		return js.Value{}, s.typeError(api, "Descriptor property 'value' must be a WebAssembly type")
	}
	typ := binary.GlobalType{ValType: t, Mutable: mutV.ToBoolean()}
	init := call.Argument(1)
	src, g, err := s.makeGlobal(api, typ, init, len(call.Arguments) > 1 && !init.IsUndefined())
	if err != nil {
		return js.Value{}, err
	}
	if err := s.keepGlobal(g, src, call.This); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, s.r.SetHostData(call.This, &globalObj{g: g, typ: typ, src: src})
}

func (s *realm) keepGlobal(g wa.Global, src source, o js.Value) error {
	if s.globals == nil {
		s.globals = map[wa.Global]source{}
	}
	s.globals[g] = src
	return s.keep("g:"+src.key(), o)
}

// makeGlobal instantiates a module defining a global of typ holding init (its type's default when
// absent: zero, or undefined for externref, null for funcref).
func (s *realm) makeGlobal(apiName string, typ binary.GlobalType, init js.Value, hasInit bool) (source, wa.Global, error) {
	t := typ.ValType
	var raw uint64
	var bin []byte
	var err error
	switch t {
	case tI32, tI64, tF32, tF64:
		if hasInit {
			if raw, err = s.toWasm(init, t); err != nil {
				return source{}, nil, err
			}
		}
		bin, err = globalModule(t, typ.Mutable, raw)
	case tExternref:
		if !hasInit {
			init = js.Value{}
		}
		return s.refGlobal(typ, init)
	case tFuncref:
		if !hasInit {
			init = s.val(nil)
		}
		return s.refGlobal(typ, init)
	default:
		return source{}, nil, s.typeError(apiName, typeIncompatible)
	}
	if err != nil {
		return source{}, nil, s.typeError(apiName, err.Error())
	}
	name := s.name("global")
	mod, err := s.rt.InstantiateWithConfig(s.ctx, bin, wazy.NewModuleConfig().WithName(name).WithStartFunctions())
	if err != nil {
		return source{}, nil, s.typeError(apiName, wazyMessage(err))
	}
	return source{name, "g"}, mod.ExportedGlobal("g"), nil
}

// refGlobal makes a reference-typed global holding v: a mutable one is defined null and set; an
// immutable one is initialized by a constant expression naming its value (refglobal.go).
func (s *realm) refGlobal(typ binary.GlobalType, v js.Value) (source, wa.Global, error) {
	if typ.Mutable {
		bin, err := globalModule(typ.ValType, true, 0)
		if err != nil {
			return source{}, nil, err
		}
		name := s.name("global")
		mod, err := s.rt.InstantiateWithConfig(s.ctx, bin, wazy.NewModuleConfig().WithName(name).WithStartFunctions())
		if err != nil {
			return source{}, nil, s.typeError("WebAssembly.Global()", wazyMessage(err))
		}
		g := mod.ExportedGlobal("g")
		x, err := s.toWasm(v, typ.ValType)
		if err != nil {
			return source{}, nil, err
		}
		g.(wa.MutableGlobal).Set(x)
		return source{name, "g"}, g, nil
	}
	return s.immutableRefGlobal(typ.ValType, v)
}

// globalImport is the source a global import links to: a Global of the import's type, or (for an
// immutable global) a number or reference made into one.
func (s *realm) globalImport(apiName, where string, imp binary.Import, v js.Value) (source, error) {
	want := imp.DescGlobal
	if g, ok := s.globalOf(v); ok {
		if g.typ.Mutable != want.Mutable {
			return source{}, s.throwNew(s.linkError, apiName+": "+where+": imported global does not match the expected mutability")
		}
		if g.typ.ValType != want.ValType {
			return source{}, s.throwNew(s.linkError, apiName+": "+where+": imported global does not match the expected type")
		}
		return g.src, nil
	}
	if want.Mutable {
		return source{}, s.throwNew(s.linkError, apiName+": "+where+": imported mutable global must be a WebAssembly.Global object")
	}
	switch want.ValType {
	case tI64:
		if !v.IsBigInt() {
			return source{}, s.throwNew(s.linkError, apiName+": "+where+": global import must be a BigInt value")
		}
	case tI32, tF32, tF64:
		if !v.IsNumber() {
			return source{}, s.throwNew(s.linkError, apiName+": "+where+": global import must be a number, valid Wasm reference, or WebAssembly.Global object")
		}
	}
	src, _, err := s.makeGlobal(apiName, want, v, true)
	return src, err
}

func (s *realm) defineGlobalProto() error {
	r := s.r
	this := func(call js.FunctionCall, api string) (*globalObj, error) {
		g, ok := s.globalOf(call.This)
		if !ok {
			return nil, s.typeError(api, "Receiver is not a WebAssembly.Global")
		}
		return g, nil
	}
	read := func(g *globalObj) (js.Value, error) { return s.toJS(g.g.Get(), g.typ.ValType) }
	if err := s.method(s.global.proto, "valueOf", 0, func(call js.FunctionCall) (js.Value, error) {
		g, err := this(call, "WebAssembly.Global.valueOf()")
		if err != nil {
			return js.Value{}, err
		}
		return read(g)
	}); err != nil {
		return err
	}
	get, err := r.NewFunction("get value", func(call js.FunctionCall) (js.Value, error) {
		g, err := this(call, "get WebAssembly.Global.value")
		if err != nil {
			return js.Value{}, err
		}
		return read(g)
	})
	if err != nil {
		return err
	}
	set, err := r.NewFunction("set value", func(call js.FunctionCall) (js.Value, error) {
		const api = "set WebAssembly.Global.value"
		g, err := this(call, api)
		if err != nil {
			return js.Value{}, err
		}
		if !g.typ.Mutable {
			return js.Value{}, s.typeError(api, "Can't set the value of an immutable global.")
		}
		if len(call.Arguments) == 0 {
			return js.Value{}, s.typeError(api, "Argument 0 is required")
		}
		x, err := s.toWasm(call.Argument(0), g.typ.ValType)
		if err != nil {
			return js.Value{}, err
		}
		g.g.(wa.MutableGlobal).Set(x)
		return js.Value{}, nil
	})
	if err != nil {
		return err
	}
	return s.global.proto.DefineAccessorProperty("value", get, set, true, true)
}
