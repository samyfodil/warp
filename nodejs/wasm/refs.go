package wasm

import (
	"strconv"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/wazy"
	wa "github.com/samyfodil/wazy/api"
	"github.com/samyfodil/wazy/binary"
)

// References between JS and wasm. A wasm function JS holds is one of the exported functions it was
// given; its funcref (the value wasm passes, the same whichever module names the function) is read
// through a module importing it whose export returns ref.func of it: for one function when JS hands
// it to wasm, for all of an instance's exports at once when wasm hands JS a funcref not yet known.
// A funcref that is none of them is a function of a module this runtime compiled: its type is found
// by ref.test against the function types those modules declare, and the JS function made for it
// calls it through call_ref.

// funcInfo is what is known of a wasm function JS can hold.
type funcInfo struct {
	src source
	ft  *binary.FunctionType
}

// rememberExport records an exported function's source and type, for its funcref.
func (s *realm) rememberExport(src source, ft *binary.FunctionType) {
	if s.exportTypes == nil {
		s.exportTypes = map[source]*binary.FunctionType{}
	}
	s.exportTypes[src] = ft
}

// rememberTypes adds a compiled module's function types to the ones a funcref's type is sought
// among.
func (s *realm) rememberTypes(d *binary.Module) {
	for i := range d.TypeSection {
		ft := &d.TypeSection[i]
		if _, _, err := apiTypes(ft); err != nil {
			continue
		}
		known := false
		for _, t := range s.knownTypes {
			if sameType(t, ft) {
				known = true
				break
			}
		}
		if !known {
			s.knownTypes = append(s.knownTypes, ft)
			s.probe = nil
		}
	}
}

// funcRefOf is the funcref of an exported function v.
func (s *realm) funcRefOf(v js.Value) (uint64, bool) {
	src, ok := s.exportedFunctionSource(v)
	if !ok {
		return 0, false
	}
	if ref, ok := s.funcRefs[src]; ok {
		return ref, true
	}
	if err := s.readRefs([]source{src}); err != nil {
		return 0, false
	}
	ref, ok := s.funcRefs[src]
	return ref, ok
}

// readRefs reads the funcrefs of exported functions srcs, recording each function under its funcref.
func (s *realm) readRefs(srcs []source) error {
	spec := &moduleSpec{}
	getter := spec.typeIndex(&binary.FunctionType{Results: []binary.ValueType{tFuncref}})
	for i, src := range srcs {
		ft := s.exportTypes[src]
		spec.typeIndex(ft)
		spec.imports = append(spec.imports, glueItem{module: src.module, name: src.name, imp: binary.Import{Type: externFunc}, funcType: ft})
		var body wasmBuf
		body.byte(0xd2) // ref.func i
		body.u32(uint64(i))
		spec.funcs = append(spec.funcs, fnDef{typ: getter, body: body})
		spec.declared = append(spec.declared, i)
		spec.exports = append(spec.exports, specExport{"r" + strconv.Itoa(i), externFunc, len(srcs) + i})
	}
	mod, err := s.instantiateSpec(spec, "ref")
	if err != nil {
		return err
	}
	if s.funcRefs == nil {
		s.funcRefs = map[source]uint64{}
	}
	for i, src := range srcs {
		res, err := mod.ExportedFunction("r" + strconv.Itoa(i)).Call(s.ctx)
		if err != nil {
			return err
		}
		s.funcRefs[src] = res[0]
		f, ok := s.stored("e:" + src.key())
		if !ok {
			continue
		}
		if _, known := s.stored("r:" + itoa(res[0])); !known {
			if err := s.keep("r:"+itoa(res[0]), f); err != nil {
				return err
			}
		}
	}
	return nil
}

// resolveExports reads the funcrefs of the exported functions of every instance whose exports have
// not been read yet, so that a funcref wasm hands JS finds the function JS already has.
func (s *realm) resolveExports() error {
	pending := s.unresolved
	s.unresolved = nil
	for _, inst := range pending {
		var srcs []source
		seen := map[uint32]bool{}
		for _, e := range inst.module.decoded.ExportSection {
			if byte(e.Type) != externFunc || seen[e.Index] {
				continue
			}
			seen[e.Index] = true
			if src := (source{inst.name, e.Name}); s.funcRefs[src] == 0 {
				srcs = append(srcs, src)
			}
		}
		if len(srcs) == 0 {
			continue
		}
		if err := s.readRefs(srcs); err != nil {
			return err
		}
	}
	return nil
}

func (s *realm) instantiateSpec(spec *moduleSpec, kind string) (wa.Module, error) {
	bin, err := spec.encode()
	if err != nil {
		return nil, err
	}
	return s.rt.InstantiateWithConfig(s.ctx, bin, wazy.NewModuleConfig().WithName(s.name(kind)).WithStartFunctions())
}

// funcRefValue is the JS function for a funcref: the exported function it is, or one made to call it.
func (s *realm) funcRefValue(ref uint64) (js.Value, error) {
	if v, ok := s.stored("r:" + itoa(ref)); ok {
		return v, nil
	}
	if len(s.unresolved) > 0 {
		if err := s.resolveExports(); err != nil {
			return js.Value{}, err
		}
		if v, ok := s.stored("r:" + itoa(ref)); ok {
			return v, nil
		}
	}
	ti, err := s.probeType(ref)
	if err != nil {
		return js.Value{}, err
	}
	if ti < 0 {
		return js.Value{}, s.r.ThrowTypeError("%s", typeIncompatible)
	}
	ft := s.knownTypes[ti]
	caller, err := s.callerFor(ti)
	if err != nil {
		return js.Value{}, err
	}
	params := append([]binary.ValueType(nil), ft.Params...)
	results := append([]binary.ValueType(nil), ft.Results...)
	f, err := s.r.NewFunction("", func(call js.FunctionCall) (js.Value, error) {
		args := make([]uint64, 1+len(params))
		args[0] = ref
		for i, t := range params {
			x, err := s.toWasm(call.Argument(i), t)
			if err != nil {
				return js.Value{}, err
			}
			args[1+i] = x
		}
		fn := caller.ExportedFunction("c")
		var res []uint64
		_, err := s.call(func() (wa.Module, error) {
			var cerr error
			res, cerr = fn.Call(s.ctx, args...)
			return nil, cerr
		})
		if err != nil {
			if t, ok := asThrow(err); ok {
				return js.Value{}, t.err
			}
			return js.Value{}, s.trapError(err)
		}
		return s.results(res, results)
	})
	if err != nil {
		return js.Value{}, err
	}
	if err := f.DefineDataProperty("length", s.val(len(params)), false, false, true); err != nil {
		return js.Value{}, err
	}
	return f, s.keep("r:"+itoa(ref), f)
}

// results makes a wasm call's results JS: undefined, one value, or an array of them.
func (s *realm) results(res []uint64, types []binary.ValueType) (js.Value, error) {
	switch len(types) {
	case 0:
		return js.Value{}, nil
	case 1:
		return s.toJS(res[0], types[0])
	}
	vals := make([]js.Value, len(types))
	for i, t := range types {
		v, err := s.toJS(res[i], t)
		if err != nil {
			return js.Value{}, err
		}
		vals[i] = v
	}
	return s.r.NewArray(vals...)
}

// probeType is the index in knownTypes of a funcref's type, -1 for none of them.
func (s *realm) probeType(ref uint64) (int, error) {
	if s.probe == nil {
		spec := &moduleSpec{}
		for _, t := range s.knownTypes {
			spec.typeIndex(t)
		}
		probe := len(spec.types)
		spec.types = append(spec.types, &binary.FunctionType{Params: []binary.ValueType{tFuncref}, Results: []binary.ValueType{tI32}})
		var body wasmBuf
		for i := range s.knownTypes {
			body.byte(0x20) // local.get 0
			body.u32(0)
			body.byte(0xfb) // ref.test (ref $i)
			body.u32(20)
			body.s64(int64(i))
			body.byte(0x04) // if
			body.byte(0x40)
			body.byte(0x41) // i32.const i
			body.s64(int64(i))
			body.byte(0x0f) // return
			body.byte(0x0b) // end
		}
		body.byte(0x41)
		body.s64(-1)
		spec.funcs = []fnDef{{typ: probe, body: body}}
		spec.exports = []specExport{{"p", externFunc, 0}}
		mod, err := s.instantiateSpec(spec, "probe")
		if err != nil {
			return -1, s.r.ThrowTypeError("%s", typeIncompatible)
		}
		s.probe = mod
	}
	res, err := s.probe.ExportedFunction("p").Call(s.ctx, ref)
	if err != nil || len(res) != 1 {
		return -1, nil
	}
	return int(int32(uint32(res[0]))), nil
}

// callerFor is a module whose export c(f, ...params) calls f, of knownTypes[ti], through call_ref.
func (s *realm) callerFor(ti int) (wa.Module, error) {
	if m, ok := s.callers[ti]; ok {
		return m, nil
	}
	ft := s.knownTypes[ti]
	spec := &moduleSpec{}
	t := spec.typeIndex(ft)
	c := spec.typeIndex(&binary.FunctionType{Params: append([]binary.ValueType{tFuncref}, ft.Params...), Results: ft.Results})
	var body wasmBuf
	for i := range ft.Params {
		body.byte(0x20)
		body.u32(uint64(i + 1))
	}
	body.byte(0x20)
	body.u32(0)
	body.byte(0xfb) // ref.cast (ref $t)
	body.u32(22)
	body.s64(int64(t))
	body.byte(0x14) // call_ref $t
	body.u32(uint64(t))
	spec.funcs = []fnDef{{typ: c, body: body}}
	spec.exports = []specExport{{"c", externFunc, 0}}
	mod, err := s.instantiateSpec(spec, "caller")
	if err != nil {
		return nil, s.r.ThrowTypeError("%s", typeIncompatible)
	}
	if s.callers == nil {
		s.callers = map[int]wa.Module{}
	}
	s.callers[ti] = mod
	return mod, nil
}

// immutableRefGlobal makes an immutable reference global holding v: ref.null, ref.func of the
// imported function, or for an externref a value wasm can name in a constant expression (an i31
// made external), whose reference then stands for v.
func (s *realm) immutableRefGlobal(t binary.ValueType, v js.Value) (source, wa.Global, error) {
	spec := &moduleSpec{}
	var init wasmBuf
	switch {
	case v.IsNull():
		init.byte(0xd0)
		init.byte(byte(t))
	case t == tFuncref:
		if _, ok := s.funcRefOf(v); !ok {
			return source{}, nil, s.r.ThrowTypeError("%s", typeIncompatible)
		}
		src, _ := s.exportedFunctionSource(v)
		ft := s.exportTypes[src]
		spec.typeIndex(ft)
		spec.imports = []glueItem{{module: src.module, name: src.name, imp: binary.Import{Type: externFunc}, funcType: ft}}
		spec.declared = []int{0}
		init.byte(0xd2)
		init.u32(0)
	default: // a non-null externref
		s.i31Next++
		init.byte(0x41)
		init.s64(int64(s.i31Next))
		init.byte(0xfb) // ref.i31
		init.u32(28)
		init.byte(0xfb) // extern.convert_any
		init.u32(27)
	}
	spec.globals = []specGlobal{{binary.GlobalType{ValType: t}, init}}
	spec.exports = []specExport{{"g", externGlobal, 0}}
	name := s.name("global")
	bin, err := spec.encode()
	if err != nil {
		return source{}, nil, s.typeError("WebAssembly.Global()", err.Error())
	}
	mod, err := s.rt.InstantiateWithConfig(s.ctx, bin, wazy.NewModuleConfig().WithName(name).WithStartFunctions())
	if err != nil {
		return source{}, nil, s.typeError("WebAssembly.Global()", wazyMessage(err))
	}
	g := mod.ExportedGlobal("g")
	if t == tExternref && !v.IsNull() {
		if err := s.externs.Set(strconv.FormatUint(g.Get(), 10), v); err != nil {
			return source{}, nil, err
		}
	}
	return source{name, "g"}, g, nil
}

func asThrow(err error) (*jsThrow, bool) {
	for e := err; e != nil; {
		if t, ok := e.(*jsThrow); ok {
			return t, true
		}
		u, ok := e.(interface{ Unwrap() error })
		if !ok {
			return nil, false
		}
		e = u.Unwrap()
	}
	return nil, false
}
