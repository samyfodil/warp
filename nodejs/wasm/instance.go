package wasm

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/wazy"
	wa "github.com/samyfodil/wazy/api"
	"github.com/samyfodil/wazy/binary"
)

// instance is a WebAssembly.Instance's Go data: the wazy module instance and the name it is
// registered under, so other instances can import from it.
type instance struct {
	mod    wa.Module
	name   string
	module *module
	// funcImports is, per imported function, the exported function it was given (none for a JS
	// function), so that the instance exporting it again exports that same function.
	funcImports []source
	// memImport is the Memory object it imported, its exports' too, until they are made.
	memImport js.Value
}

func (*instance) IsWasmModule() bool { return false }

var (
	exportsKey    = js.NewPrivate("WebAssembly.Instance exports")
	wasmExportKey = js.NewPrivate("WebAssembly exported function")
)

// jsThrow carries a JS exception through wasm: a host function panics with it, wazy recovers the
// panic into the call's error, and the JS caller rethrows the value.
type jsThrow struct{ err error }

func (t *jsThrow) Error() string { return t.err.Error() }

// source is where an import comes from: a module registered under name, its export as.
type source struct {
	module, name string
}

func (src source) key() string { return src.module + "\x00" + src.name }

func (s *realm) newInstance(call js.FunctionCall) (js.Value, error) {
	m, ok := s.moduleOf(call.Argument(0))
	if !ok {
		return js.Value{}, s.typeError("WebAssembly.Instance()", "Argument 0 must be a WebAssembly.Module")
	}
	inst, err := s.link("WebAssembly.Instance()", m, call.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	if err := s.r.SetHostData(call.This, inst); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, s.attachExports(call.This, inst)
}

// instantiateModule is WebAssembly.instantiate's instantiation of a Module object.
func (s *realm) instantiateModule(api string, m *module, _ js.Value, imports js.Value) (js.Value, error) {
	inst, err := s.link(api, m, imports)
	if err != nil {
		return js.Value{}, err
	}
	o, err := s.r.NewHostObject(s.instance.proto, inst)
	if err != nil {
		return js.Value{}, err
	}
	return o, s.attachExports(o, inst)
}

func (s *realm) defineInstanceProto() error {
	get, err := s.r.NewFunction("get exports", func(call js.FunctionCall) (js.Value, error) {
		d, _ := s.r.HostData(call.This)
		if _, ok := d.(*instance); !ok {
			return js.Value{}, s.typeError("WebAssembly.Instance.exports()", "Receiver is not a WebAssembly.Instance")
		}
		return call.This.GetPrivate(exportsKey)
	})
	if err != nil {
		return err
	}
	return s.instance.proto.DefineAccessorProperty("exports", get, js.Value{}, true, true)
}

// importNamespace is one import module name's items as the importer asks for them.
type importItem struct {
	index int
	imp   binary.Import
	ft    *binary.FunctionType
	value js.Value
	host  bool // a JS function the host module calls
	src   source
}

// link resolves m's imports from imports as the JS API reads them and instantiates m.
func (s *realm) link(api string, m *module, imports js.Value) (*instance, error) {
	d := m.decoded
	if len(d.ImportSection) > 0 && !imports.IsObject() {
		return nil, s.typeError(api, "Imports argument must be present and must be an object")
	}
	if !imports.IsUndefined() && !imports.IsObject() {
		return nil, s.typeError(api, "Argument 1 must be an object")
	}
	byNS := map[string][]*importItem{}
	var order []string
	var funcImports []source
	var memImport js.Value
	for i, imp := range d.ImportSection {
		ns, err := imports.Get(imp.Module)
		if err != nil {
			return nil, err
		}
		where := "Import #" + strconv.Itoa(i) + " \"" + imp.Module + "\""
		if !ns.IsObject() {
			return nil, s.typeError(api, where+": module is not an object or function")
		}
		v, err := ns.Get(imp.Name)
		if err != nil {
			return nil, err
		}
		where += " \"" + imp.Name + "\""
		it := &importItem{index: i, imp: imp, value: v}
		switch byte(imp.Type) {
		case externFunc:
			it.ft = &d.TypeSection[imp.DescFunc]
			if !v.IsFunction() {
				return nil, s.throwNew(s.linkError, api+": "+where+": function import requires a callable")
			}
			if src, ok := s.exportedFunctionSource(v); ok {
				it.src = src
			} else {
				it.host = true
			}
			funcImports = append(funcImports, it.src)
		case externMemory:
			mo, ok := s.memoryOf(v)
			if !ok {
				return nil, s.throwNew(s.linkError, api+": "+where+": memory import must be a WebAssembly.Memory object")
			}
			it.src, memImport = mo.src, v
		case externGlobal:
			src, err := s.globalImport(api, where, imp, v)
			if err != nil {
				return nil, err
			}
			it.src = src
		case externTable:
			t, ok := s.tableOf(v)
			if !ok {
				return nil, s.throwNew(s.linkError, api+": "+where+": table import requires a WebAssembly.Table")
			}
			it.src = t.src
		case externTag:
			it.ft = &d.TypeSection[imp.DescTag]
			t, ok := s.tagOf(v)
			if !ok {
				return nil, s.throwNew(s.linkError, api+": "+where+": tag import requires a WebAssembly.Tag")
			}
			if !tagMatches(t.tag, it.ft) {
				return nil, s.throwNew(s.linkError, api+": "+where+": imported tag does not match the expected type")
			}
			it.src = t.src
		}
		if _, seen := byNS[imp.Module]; !seen {
			order = append(order, imp.Module)
		}
		byNS[imp.Module] = append(byNS[imp.Module], it)
	}
	resolved := map[string]wa.Module{}
	for _, ns := range order {
		mod, err := s.namespaceModule(api, ns, byNS[ns])
		if err != nil {
			return nil, err
		}
		resolved[ns] = mod
	}
	name := s.name("instance")
	ctx := apiWithResolver(s.ctx, resolved)
	cfg := wazy.NewModuleConfig().WithName(name).WithStartFunctions()
	mod, err := s.call(func() (wa.Module, error) { return s.rt.InstantiateModule(ctx, m.compiled, cfg) })
	if err != nil {
		var exc wa.Exception
		if _, ok := asThrow(err); ok || errors.As(err, &exc) {
			return nil, s.escaped(err)
		}
		msg := wazyMessage(err)
		if strings.Contains(err.Error(), "wasm error:") || strings.Contains(msg, "out of bounds") {
			return nil, s.trapError(err)
		}
		return nil, s.throwNew(s.linkError, api+": "+msg)
	}
	return &instance{mod: mod, name: name, module: m, funcImports: funcImports, memImport: memImport}, nil
}

func apiWithResolver(ctx context.Context, resolved map[string]wa.Module) context.Context {
	return wa.WithImportResolver(ctx, func(name string) wa.Module { return resolved[name] })
}

// call runs wasm (an instantiation's start function, an export) and keeps JS's views of memories
// current around it.
func (s *realm) call(f func() (wa.Module, error)) (wa.Module, error) {
	m, err := f()
	if rerr := s.refreshMemories(); rerr != nil && err == nil {
		err = rerr
	}
	return m, err
}

// namespaceModule is the module an import namespace resolves to: a host module of its JS functions
// when that is all it imports, else a glue module importing each item from where it lives.
func (s *realm) namespaceModule(apiName, ns string, items []*importItem) (wa.Module, error) {
	var host []*importItem
	allHost := true
	for _, it := range items {
		if it.host {
			host = append(host, it)
		} else {
			allHost = false
		}
	}
	var hostMod wa.Module
	hostName := ""
	if len(host) > 0 {
		hostName = s.name("host")
		b := s.rt.NewHostModuleBuilder(hostName)
		exported := map[string]bool{}
		for _, it := range host {
			if exported[it.imp.Name] {
				continue
			}
			exported[it.imp.Name] = true
			params, results, err := apiTypes(it.ft)
			if err != nil {
				return nil, s.throwNew(s.linkError, apiName+": "+err.Error())
			}
			b.NewFunctionBuilder().WithGoModuleFunction(s.hostFunction(it.value, it.ft), params, results).Export(it.imp.Name)
		}
		m, err := b.Instantiate(s.ctx)
		if err != nil {
			return nil, s.throwNew(s.linkError, apiName+": "+wazyMessage(err))
		}
		hostMod = m
		if allHost {
			return hostMod, nil
		}
	}
	var glue []glueItem
	for _, it := range items {
		src := it.src
		if it.host {
			src = source{hostName, it.imp.Name}
		}
		glue = append(glue, glueItem{module: src.module, name: src.name, as: it.imp.Name, imp: it.imp, funcType: it.ft})
	}
	bin, err := glueModule(glue)
	if err != nil {
		return nil, s.throwNew(s.linkError, apiName+": "+err.Error())
	}
	m, err := s.rt.InstantiateWithConfig(s.ctx, bin, wazy.NewModuleConfig().WithName(s.name("glue")).WithStartFunctions())
	if err != nil {
		return nil, s.throwNew(s.linkError, apiName+": "+wazyMessage(err))
	}
	return m, nil
}

func apiTypes(ft *binary.FunctionType) ([]wa.ValueType, []wa.ValueType, error) {
	conv := func(ts []binary.ValueType) ([]wa.ValueType, error) {
		out := make([]wa.ValueType, len(ts))
		for i, t := range ts {
			if t>>8 != 0 {
				return nil, errUnsupportedType
			}
			out[i] = wa.ValueType(t)
		}
		return out, nil
	}
	p, err := conv(ft.Params)
	if err != nil {
		return nil, nil, err
	}
	r, err := conv(ft.Results)
	return p, r, err
}

// hostFunction is a JS function as a wasm import: its arguments made JS values, its result made wasm
// values by the import's type; a JS exception unwinds wasm to the JS caller.
func (s *realm) hostFunction(fn js.Value, ft *binary.FunctionType) wa.GoModuleFunction {
	params := append([]binary.ValueType(nil), ft.Params...)
	results := append([]binary.ValueType(nil), ft.Results...)
	return wa.GoModuleFunc(func(_ context.Context, _ wa.Module, stack []uint64) {
		if err := s.refreshMemories(); err != nil {
			panic(s.thrown(err))
		}
		args := make([]js.Value, len(params))
		for i, t := range params {
			v, err := s.toJS(stack[i], t)
			if err != nil {
				panic(s.thrown(err))
			}
			args[i] = v
		}
		ret, err := fn.Call(js.Value{}, args...)
		if err != nil {
			panic(s.thrown(err))
		}
		switch len(results) {
		case 0:
		case 1:
			x, err := s.toWasm(ret, results[0])
			if err != nil {
				panic(s.thrown(err))
			}
			stack[0] = x
		default:
			vals, err := s.r.Iterate(ret)
			if err != nil {
				panic(s.thrown(err))
			}
			if len(vals) != len(results) {
				panic(s.thrown(s.r.ThrowTypeError("multi-return length mismatch")))
			}
			for i, t := range results {
				x, err := s.toWasm(vals[i], t)
				if err != nil {
					panic(s.thrown(err))
				}
				stack[i] = x
			}
		}
	})
}

// trapError is a wasm trap as V8 reports it: a RuntimeError with V8's words (a stack overflow is a
// RangeError).
func (s *realm) trapError(err error) error {
	msg := wazyMessage(err)
	if i := strings.Index(msg, "failed: wasm error: "); i >= 0 {
		msg = msg[i+len("failed: wasm error: "):]
	}
	switch msg {
	case "stack overflow":
		return s.rangeErrorPlain("Maximum call stack size exceeded")
	case "integer divide by zero":
		msg = "divide by zero"
	case "integer overflow":
		msg = "divide result unrepresentable"
	case "invalid conversion to integer":
		msg = "float unrepresentable in integer range"
	case "out of bounds memory access":
		msg = "memory access out of bounds"
	case "invalid table access":
		msg = "table index is out of bounds"
	case "indirect call type mismatch":
		msg = "null function or function signature mismatch"
	case "unaligned atomic":
		msg = "operation does not support unaligned accesses"
	case "out of bounds array access":
		msg = "array element access out of bounds"
	case "cast failure":
		msg = "illegal cast"
	case "null reference":
		msg = "dereferencing a null pointer"
	}
	return s.throwNew(s.runtimeError, msg)
}

func (s *realm) rangeErrorPlain(msg string) error { return s.throwKind("RangeError", msg) }

// attachExports makes an instance's exports object: null-prototype, frozen, an export's value by its
// kind, a function the same object wherever it is exported.
func (s *realm) attachExports(obj js.Value, inst *instance) error {
	defer func() { inst.memImport = js.Value{} }()
	r := s.r
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	null, err := r.ToValue(nil)
	if err != nil {
		return err
	}
	if err := exports.SetPrototype(null); err != nil {
		return err
	}
	d := inst.module.decoded
	byFunc := map[uint32]js.Value{}
	for _, e := range d.ExportSection {
		var v js.Value
		switch byte(e.Type) {
		case externFunc:
			if f, ok := byFunc[e.Index]; ok {
				v = f
				break
			}
			if int(e.Index) < len(inst.funcImports) && inst.funcImports[e.Index] != (source{}) {
				v, _ = s.stored("e:" + inst.funcImports[e.Index].key())
			}
			if v.IsUndefined() {
				if v, err = s.exportedFunction(inst, e.Name, e.Index); err != nil {
					return err
				}
				s.unresolvedOnce(inst)
			}
			byFunc[e.Index] = v
		case externMemory:
			if !inst.memImport.IsUndefined() {
				v = inst.memImport
				break
			}
			shared := len(d.MemorySection) > 0 && d.MemorySection[0].IsShared
			if v, err = s.memoryObject(inst.mod.ExportedMemory(e.Name), source{inst.name, e.Name}, shared); err != nil {
				return err
			}
		case externGlobal:
			if v, err = s.globalObject(inst.mod.ExportedGlobal(e.Name), source{inst.name, e.Name}, s.exportedGlobalType(d, e.Index)); err != nil {
				return err
			}
		case externTable:
			if v, err = s.tableObject(source{inst.name, e.Name}, s.exportedTableType(d, e.Index)); err != nil {
				return err
			}
		case externTag:
			if v, err = s.tagObject(inst.mod.ExportedTag(e.Name), source{inst.name, e.Name}); err != nil {
				return err
			}
		default:
			continue
		}
		if err := exports.DefineDataProperty(e.Name, v, true, true, true); err != nil {
			return err
		}
	}
	if _, err := s.freeze.Call(js.Value{}, exports); err != nil {
		return err
	}
	return obj.SetPrivate(exportsKey, exports)
}

// exportedFunction is an exported function's JS function: named by its function index, its length
// the parameter count; calling it calls the export.
func (s *realm) exportedFunction(inst *instance, name string, index uint32) (js.Value, error) {
	def := inst.mod.ExportedFunction(name).Definition()
	ft := s.funcType(inst.module.decoded, index)
	params := append([]binary.ValueType(nil), ft.Params...)
	results := append([]binary.ValueType(nil), ft.Results...)
	s.rememberExport(source{inst.name, name}, ft)
	f, err := s.r.NewFunction(strconv.Itoa(int(index)), func(call js.FunctionCall) (js.Value, error) {
		args := make([]uint64, len(params))
		for i, t := range params {
			x, err := s.toWasm(call.Argument(i), t)
			if err != nil {
				return js.Value{}, err
			}
			args[i] = x
		}
		fn := inst.mod.ExportedFunction(name) // a fresh one: an export may be called again while it runs
		var res []uint64
		_, err := s.call(func() (wa.Module, error) {
			var cerr error
			res, cerr = fn.Call(s.ctx, args...)
			return nil, cerr
		})
		if err != nil {
			return js.Value{}, s.escaped(err)
		}
		switch len(results) {
		case 0:
			return js.Value{}, nil
		case 1:
			return s.toJS(res[0], results[0])
		}
		vals := make([]js.Value, len(results))
		for i, t := range results {
			v, err := s.toJS(res[i], t)
			if err != nil {
				return js.Value{}, err
			}
			vals[i] = v
		}
		return s.r.NewArray(vals...)
	})
	if err != nil {
		return js.Value{}, err
	}
	if err := f.DefineDataProperty("length", s.val(len(def.ParamTypes())), false, false, true); err != nil {
		return js.Value{}, err
	}
	src := source{inst.name, name}
	if err := f.SetPrivate(wasmExportKey, s.val(src.key())); err != nil {
		return js.Value{}, err
	}
	return f, s.keep("e:"+src.key(), f)
}

// unresolvedOnce marks inst's exported functions as ones whose funcrefs are still to be read.
func (s *realm) unresolvedOnce(inst *instance) {
	if n := len(s.unresolved); n > 0 && s.unresolved[n-1] == inst {
		return
	}
	s.unresolved = append(s.unresolved, inst)
}

// exportedFunctionSource is where an exported function lives, for another instance importing it.
func (s *realm) exportedFunctionSource(v js.Value) (source, bool) {
	if !v.HasPrivate(wasmExportKey) {
		return source{}, false
	}
	x, err := v.GetPrivate(wasmExportKey)
	if err != nil {
		return source{}, false
	}
	// The module name is s.name's, "\x00" and then no NUL; the export name may hold any.
	mod, name, ok := strings.Cut(strings.TrimPrefix(x.String(), "\x00"), "\x00")
	return source{"\x00" + mod, name}, ok
}

// funcType is the type of function index (imports first).
func (s *realm) funcType(d *binary.Module, index uint32) *binary.FunctionType {
	n := uint32(0)
	for _, imp := range d.ImportSection {
		if byte(imp.Type) != externFunc {
			continue
		}
		if n == index {
			return &d.TypeSection[imp.DescFunc]
		}
		n++
	}
	return &d.TypeSection[d.FunctionSection[index-n]]
}

func (s *realm) exportedGlobalType(d *binary.Module, index uint32) binary.GlobalType {
	n := uint32(0)
	for _, imp := range d.ImportSection {
		if byte(imp.Type) != externGlobal {
			continue
		}
		if n == index {
			return imp.DescGlobal
		}
		n++
	}
	return d.GlobalSection[index-n].Type
}

func (s *realm) exportedTableType(d *binary.Module, index uint32) binary.Table {
	n := uint32(0)
	for _, imp := range d.ImportSection {
		if byte(imp.Type) != externTable {
			continue
		}
		if n == index {
			return imp.DescTable
		}
		n++
	}
	return d.TableSection[index-n]
}
