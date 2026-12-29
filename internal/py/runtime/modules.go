package runtime

import (
	"math"
	"math/big"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/py/stdlib"
	"github.com/samyfodil/warp/internal/value"
)

// Modules are docs/56 §7.10: the standard-library modules the runtime implements, each made once
// per runtime at its first import.

type moduleSpec struct {
	funcs  []moduleFunc
	consts func(r *Runtime) ([]moduleConst, error)
	// accelerator marks a module CPython's standard library uses only when present (_json, _heapq):
	// a run sees it unless Options.NoAccelerators, when imports fall back to the pure-Python code.
	accelerator bool
	// present, when set, says whether the run's host gives the module (CPython builds _scproxy on
	// macOS only).
	present func(r *Runtime) bool
	// embedded, for a module an embedding gives this run (Options.Modules), fills the module once it
	// exists.
	embedded func(mod Value) error
	// on, for a function only some platforms have, says whether the run's has it.
	on map[string]func(r *Runtime) bool
}

// onlyOn makes function mod.name one the given platforms have only.
func onlyOn(mod, name string, platforms ...string) {
	sp := spec(mod)
	if sp.on == nil {
		sp.on = map[string]func(r *Runtime) bool{}
	}
	sp.on[name] = func(r *Runtime) bool { return slices.Contains(platforms, r.platform()) }
}

// notOn makes Go module mod's function name one the given platforms' CPython lacks.
func notOn(mod, name string, platforms ...string) {
	sp := spec(mod)
	if sp.on == nil {
		sp.on = map[string]func(r *Runtime) bool{}
	}
	sp.on[name] = func(r *Runtime) bool { return !slices.Contains(platforms, r.platform()) }
}

// hasFunc reports whether this run's module sp has its function name: nt has posixmodule.c's
// Windows set.
func (r *Runtime) hasFunc(sp *moduleSpec, name string) bool {
	if sp == moduleSpecs["posix"] && r.platform() == "windows" {
		return ntFuncs[name]
	}
	on, ok := sp.on[name]
	return !ok || on(r)
}

// publishedName is the name the run's platform gives Go module mod: CPython's posixmodule.c is nt
// on Windows.
func (r *Runtime) publishedName(mod string) string {
	if mod == "posix" && r.platform() == "windows" {
		return "nt"
	}
	return mod
}

// goModule is the Go module that name names, absent when it is an accelerator the run has not
// enabled or the host does not give it.
func (r *Runtime) goModule(name string) (*moduleSpec, bool) {
	if init, ok := r.opts.Modules[name]; ok {
		return &moduleSpec{embedded: init}, true
	}
	key := name
	switch {
	case name == "nt" && r.platform() == "windows":
		key = "posix"
	case name == "nt", name == "posix" && r.platform() == "windows":
		return nil, false
	}
	sp, ok := moduleSpecs[key]
	if !ok || sp.accelerator && r.opts.NoAccelerators || sp.present != nil && !sp.present(r) {
		return nil, false
	}
	return sp, true
}

type moduleFunc struct {
	name string
	id   int
}

type moduleConst struct {
	name string
	v    Value
}

// Version is sys.version, CPython's Py_GetVersion.
func Version() string { return "3.12.3 (warp) [" + goruntime.Version() + "]" }

var moduleSpecs = map[string]*moduleSpec{}

func spec(mod string) *moduleSpec {
	if moduleSpecs[mod] == nil {
		moduleSpecs[mod] = &moduleSpec{}
	}
	return moduleSpecs[mod]
}

var (
	builtinModulesOnce sync.Once
	builtinModules     map[uint64]string
	// builtinModuleOf names the module of a builtin a module holds outside its function list (an
	// accelerator only some runs see).
	builtinModuleOf = map[int]string{}
)

// functionStr is _PyObject_FunctionStr for builtin id, as call errors name it: Type.name for a
// builtin type's method, module.name for a function of a module other than builtins, else its name.
func (r *Runtime) functionStr(id uint64) string {
	if d := descOf(id); d.entry != nil {
		return types[d.objclass].name + "." + d.entry.name
	}
	if cls := nativeMethodClass(id); cls != "" {
		return cls + "." + builtins[id].name
	}
	if mod := r.builtinModuleName(id); mod != "" && mod != "builtins" {
		return mod + "." + builtins[id].name
	}
	return builtins[id].name
}

var (
	nativeMethodsOnce sync.Once
	nativeMethods     map[uint64]string
)

// nativeMethodClass is the qualified name of the native class (ioMembers, hostMembers) whose method
// builtin id is, "" for any other builtin.
func nativeMethodClass(id uint64) string {
	nativeMethodsOnce.Do(func() {
		nativeMethods = map[uint64]string{}
		for _, table := range []map[string][]member{ioMembers, hostMembers} {
			for cls, ms := range table {
				for _, m := range ms {
					nativeMethods[uint64(m.id)] = cls[strings.LastIndexByte(cls, '.')+1:]
				}
			}
		}
	})
	return nativeMethods[id]
}

// builtinModule is the module of builtin function id, as its __module__ names it: builtins for a
// global builtin, "" for a method.
func builtinModule(id uint64) string {
	builtinModulesOnce.Do(func() {
		builtinModules = map[uint64]string{}
		for mod, sp := range moduleSpecs {
			for _, f := range sp.funcs {
				builtinModules[uint64(f.id)] = mod
			}
		}
	})
	if m, ok := builtinModuleOf[int(id)]; ok {
		return m
	}
	if m := builtinModules[id]; m != "" {
		return m
	}
	if g, ok := globalBuiltins[builtins[id].name]; ok && uint64(g) == id {
		return "builtins"
	}
	return ""
}

// builtinModuleName is builtinModule(id) as this run publishes the module.
func (r *Runtime) builtinModuleName(id uint64) string { return r.publishedName(builtinModule(id)) }

// modFn registers a module function: a builtin no global name reaches.
func modFn(mod, name string, fn func(r *Runtime, args []Value) (Value, error)) int {
	id := len(builtins)
	b := builtin{name: name, fn: fn}
	if s, ok := cpythonSigs[mod+"."+name]; ok {
		b.fn = s.positional(mod, name, fn)
		if s.style == sigKw {
			b.kw = s.byKeyword(mod, name, fn)
		}
	}
	builtins = append(builtins, b)
	spec(mod).funcs = append(spec(mod).funcs, moduleFunc{name, id})
	return id
}

// modKw registers a module function that takes keyword arguments (as defKw does for builtins).
func modKw(mod, name string, names []string, impl kwImpl) int {
	id := modFn(mod, name, func(r *Runtime, args []Value) (Value, error) { return impl(r, args, nil) })
	sig, checked := cpythonSigs[mod+"."+name]
	builtins[id].kw = func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if checked {
			if err := sig.valid(r.publishedName(mod), name, args, kwn, kwv); err != nil {
				return Value{}, err
			}
		}
		kw := make(map[string]Value, len(kwn))
		for i, k := range kwn {
			if indexOf(names, k) < 0 {
				return Value{}, raise("TypeError", "%s() got an unexpected keyword argument '%s'", name, k)
			}
			kw[k] = kwv[i]
		}
		return impl(r, args, kw)
	}
	return id
}

// importModule imports a module by its dotted name: a parent first, which then holds the child as
// its attribute, as a package does.
func (r *Runtime) importModule(name string) (Value, error) {
	if m, ok := r.loaded(name); ok {
		// The thread importing it, which this one may wait for, can take it out of sys.modules.
		r.hold(m)
		return m, r.ensureInitialized(name, m)
	}
	if r.importBlocked(name) {
		return Value{}, r.importErr("ModuleNotFoundError", "import of "+name+" halted; None in sys.modules", name)
	}
	if name == "__main__" {
		return r.mainModule()
	}
	i, err := r.enterImport(name)
	if err != nil {
		return Value{}, err
	}
	m, err := r.findAndLoad(name)
	// Letting the module lock go runs code, where another thread may take the GIL: the module and
	// the exception, which nothing counts until a handler binds it, stay alive meanwhile.
	r.hold(m)
	pe := r.fly(err)
	lerr := r.leaveImport(i)
	r.landed(pe)
	if err == nil {
		err = lerr
	}
	return m, err
}

// findAndLoad is _find_and_load_unlocked: name looked for again, as another thread may have
// imported it while this one waited for its lock, else imported, its parent first.
func (r *Runtime) findAndLoad(name string) (Value, error) {
	if m, ok := r.loaded(name); ok {
		return m, nil
	}
	parent, child, dotted := cutLast(name)
	if sp, goModule := r.goModule(name); goModule && dotted && sp.embedded == nil {
		// A Go module with a dotted name (sys.stdout) stands alone; its parent may be importing it.
		// An embedding's dotted module is a package's submodule, imported as one.
		return r.importModuleOnce(name)
	}
	var p Value
	if dotted {
		var err error
		if p, err = r.importModule(parent); err != nil {
			return Value{}, err
		}
	}
	m, err := r.importModuleOnce(name)
	if err != nil || !dotted {
		return m, err
	}
	return m, r.dictSetStr(r.moduleDict(p), child, m)
}

func cutLast(name string) (string, string, bool) {
	i := strings.LastIndexByte(name, '.')
	if i < 0 {
		return "", name, false
	}
	return name[:i], name[i+1:], true
}

func (r *Runtime) importModuleOnce(name string) (Value, error) {
	if m, ok := r.loaded(name); ok {
		return m, nil
	}
	if idx, ok := r.pyModules[name]; ok {
		return r.runPyModule(name, idx)
	}
	if name == "builtins" && r.builtinsMod.Kind != 0 {
		return r.builtinsMod, r.recordModule(name, r.builtinsMod)
	}
	if r.importlibReady {
		if m, done, err := r.importBySpec(name); done || err != nil {
			return m, err
		}
	}
	sp, ok := r.goModule(name)
	if !ok {
		if m, found, err := r.importSource(name); found || err != nil {
			return m, err
		}
		return Value{}, r.importErr("ModuleNotFoundError", "No module named '"+name+"'", name)
	}
	d, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	dict := mem.Ref(d.Payload)
	n, err := r.newStr(name)
	if err != nil {
		return Value{}, err
	}
	pkg, _, _ := cutLast(name)
	p, err := r.newStr(pkg)
	if err != nil {
		return Value{}, err
	}
	for _, c := range []moduleConst{{"__name__", n}, {"__doc__", None}, {"__package__", p}, {"__loader__", None}, {"__spec__", None}} {
		if err := r.dictSetStr(dict, c.name, c.v); err != nil {
			return Value{}, err
		}
	}
	for _, f := range sp.funcs {
		if !r.hasFunc(sp, f.name) {
			continue
		}
		if err := r.dictSetStr(dict, f.name, Value{Kind: model.KBuiltin, Payload: uint64(f.id)}); err != nil {
			return Value{}, err
		}
	}
	if sp.consts != nil {
		cs, err := sp.consts(r)
		if err != nil {
			return Value{}, err
		}
		for _, c := range cs {
			if err := r.dictSetStr(dict, c.name, c.v); err != nil {
				return Value{}, err
			}
		}
	}
	m, err := r.newModuleObj(n, d)
	if err != nil {
		return Value{}, err
	}
	if err := r.recordModule(name, m); err != nil {
		return Value{}, err
	}
	if sp.embedded != nil {
		// The embedding's Go code, as a host function's body is.
		var h HostMark
		r.markHost(&h)
		err := sp.embedded(m)
		r.hostReturned(&h)
		if err != nil {
			r.dropModule(name)
			if r.sysModules != 0 {
				if k, kerr := r.newStr(name); kerr == nil {
					r.dictDelete(r.sysModules, k)
				}
			}
			return Value{}, err
		}
	}
	if name == "builtins" {
		r.forever(m)
		r.forever(Value{Kind: model.KDict, Payload: uint64(dict)})
		r.builtinsMod, r.builtinsDict = m, dict
	}
	return m, r.specModule(m, name)
}

// loaded is the module imported as name: sys.modules decides once sys exists, so a program can
// replace a module or drop one to have it imported afresh, as CPython's import does.
func (r *Runtime) loaded(name string) (Value, bool) {
	if r.sysModules == 0 {
		m, ok := r.modules[name]
		return m, ok
	}
	m, ok := r.dictGetStr(r.sysModules, name)
	if ok && m.Kind == model.KNone {
		return Value{}, false
	}
	return m, ok
}

// recordModule enters an imported module in the registry and in sys.modules, once sys exists.
func (r *Runtime) recordModule(name string, m Value) error {
	r.setModule(name, m)
	if r.sysModules == 0 {
		return nil
	}
	return r.dictSetStr(r.sysModules, name, m)
}

// seedModuleDict starts a module's namespace with the names a module object starts with
// (module_init_dict), in that order, which what importlib sets then keeps.
func (r *Runtime) seedModuleDict(d mem.Ref, name Value) error {
	for _, a := range []moduleConst{{"__name__", name}, {"__doc__", None}, {"__package__", None}, {"__loader__", None}, {"__spec__", None}} {
		if err := r.dictSetStr(d, a.name, a.v); err != nil {
			return err
		}
	}
	return nil
}

// dropOrigname takes __origname__ out of a frozen module's namespace once it has its spec, whose
// loader_state holds the name: only a module importlib's _setup fixes up keeps it, until it pops
// it (FrozenImporter._fix_up_module).
func (r *Runtime) dropOrigname(d mem.Ref) error {
	if spec, ok := r.dictGetStr(d, "__spec__"); !ok || spec.Kind == model.KNone {
		return nil
	}
	k, err := r.newStr("__origname__")
	if err != nil {
		return err
	}
	_, err = r.dictDelete(d, k)
	return err
}

// moduleBuiltins gives a module's namespace __builtins__, the builtins dict, as the exec importlib
// runs a module's code with does.
func (r *Runtime) moduleBuiltins(d mem.Ref) error {
	if _, err := r.importModule("builtins"); err != nil {
		return err
	}
	return r.dictSetStr(d, "__builtins__", Value{Kind: model.KDict, Payload: uint64(r.builtinsDict)})
}

// runPyModule imports a compiled-in Python module: its module object, recorded before its body
// runs so a circular import sees it partly built, then its module function (docs/56 §7.25).
func (r *Runtime) runPyModule(name string, idx int) (Value, error) {
	d, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	n, err := r.newStr(name)
	if err != nil {
		return Value{}, err
	}
	if err := r.seedModuleDict(mem.Ref(d.Payload), n); err != nil {
		return Value{}, err
	}
	// A stdlib module compiled in is what CPython calls frozen, which carries the name it was
	// frozen as for importlib's FrozenImporter (docs/56 §7.55).
	if orig, _, ok := stdlib.Frozen(name); ok && orig != "" && r.pyFunc(r.pyModuleFunc[idx]).Source == "" {
		o, err := r.newStr(orig)
		if err != nil {
			return Value{}, err
		}
		if err := r.dictSetStr(mem.Ref(d.Payload), "__origname__", o); err != nil {
			return Value{}, err
		}
	}
	if err := r.packageAttrs(mem.Ref(d.Payload), name, r.pyFunc(r.pyModuleFunc[idx])); err != nil {
		return Value{}, err
	}
	m, err := r.newModuleObj(n, d)
	if err != nil {
		return Value{}, err
	}
	end, err := r.enterModule(name, m)
	if err != nil {
		return Value{}, err
	}
	defer end()
	if err := r.dropOrigname(mem.Ref(d.Payload)); err != nil {
		return Value{}, err
	}
	if err := r.moduleBuiltins(mem.Ref(d.Payload)); err != nil {
		return Value{}, err
	}
	body, err := r.newFunctionIn(r.pyModuleFunc[idx], 0, mem.Ref(d.Payload))
	if err != nil {
		return Value{}, err
	}
	if _, err := r.runInitializing(name, body); err != nil {
		r.dropModule(name)
		if r.sysModules != 0 {
			n, nerr := r.newStr(name)
			if nerr != nil {
				return Value{}, nerr
			}
			if _, derr := r.dictDelete(r.sysModules, n); derr != nil {
				return Value{}, derr
			}
		}
		return Value{}, err
	}
	return m, nil
}

// newModule is types.ModuleType(name, doc): an empty module, in no registry.
func (r *Runtime) newModule(name, doc Value) (Value, error) {
	d, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	for _, kv := range []struct {
		k string
		v Value
	}{{"__name__", name}, {"__doc__", doc}, {"__package__", None}, {"__loader__", None}, {"__spec__", None}} {
		if err := r.dictSetStr(mem.Ref(d.Payload), kv.k, kv.v); err != nil {
			return Value{}, err
		}
	}
	m, err := r.newModuleObj(name, d)
	if err != nil {
		return Value{}, err
	}
	return m, nil
}

// A module is an object cell (docs/56 §7.44 step 8b) whose two private leading entries hold its
// name and its dict (the program's own module: the globals view).
var modFieldNames = [2]string{"\x00PyName", "\x00PyDict"}

func (r *Runtime) newModuleObj(name, dict Value) (Value, error) {
	obj, err := r.heap.NewObject(value.ObjBodySize, 0)
	if err != nil {
		return Value{}, err
	}
	m := r.held(Value{Kind: model.KModule, Payload: uint64(obj)})
	for f, v := range [2]Value{name, dict} {
		k, err := r.internKey(modFieldNames[f])
		if err != nil {
			return Value{}, err
		}
		if err := r.heap.AppendProp(obj, k, v, value.PropPrivate|value.PropWritable); err != nil {
			return Value{}, err
		}
	}
	return m, nil
}

func (r *Runtime) moduleNameValue(m Value) Value {
	return r.heap.ReadCellValue(uint32(m.Payload), leadOff(0))
}
func (r *Runtime) moduleDictValue(m Value) Value {
	return r.heap.ReadCellValue(uint32(m.Payload), leadOff(1))
}
func (r *Runtime) moduleName(m Value) string {
	return r.m.ReadString(mem.Ref(r.moduleNameValue(m).Payload))
}
func (r *Runtime) moduleDict(m Value) mem.Ref { return mem.Ref(r.moduleDictValue(m).Payload) }

// importStar is from m import * (import_all_from): each name m.__all__ lists, in its order, else
// each name of m's dict not starting with an underscore, bound to its attribute. A package first
// imports the listed names it does not have as its submodules (_handle_fromlist). A name the module
// code never mentions has no global slot and no reader, and is not bound.
func (r *Runtime) importStar(m Value, g mem.Ref, loc Value) error {
	bind := func(k, v Value) error {
		switch {
		case loc.Kind != 0:
			return r.setItem(loc, k, v)
		case g != 0:
			return r.dictSetStr(g, r.m.ReadString(mem.Ref(k.Payload)), v)
		}
		return r.globalsSetItem(k, v)
	}
	modName := func() string {
		if nv, err := r.getAttr(m, "__name__"); err == nil {
			if s, ok := r.strValue(nv); ok {
				return s
			}
		}
		return "?"
	}
	all, err := r.getAttr(m, "__all__")
	if err != nil {
		if !r.errIs(err, "AttributeError") {
			return err
		}
		keys, vals := r.dictRecords(r.moduleDict(m))
		for i, k := range keys {
			name, ok := r.strValue(k)
			if !ok {
				return raise("TypeError", "Key in %s.__dict__ must be str, not %s", modName(), r.typeName(k))
			}
			if strings.HasPrefix(name, "_") {
				continue
			}
			if err := bind(r.unwrap(k), vals[i]); err != nil {
				return err
			}
		}
		return nil
	}
	names, err := r.items(all)
	if err != nil {
		return err
	}
	r.hold(names...)
	if _, err := r.getAttr(m, "__path__"); err == nil {
		for _, n := range names {
			name, ok := r.strValue(n)
			if !ok {
				return raise("TypeError", "Item in %s.__all__ must be str, not %s", modName(), r.typeName(n))
			}
			if _, err := r.getAttr(m, name); err == nil {
				continue
			} else if !r.errIs(err, "AttributeError") {
				return err
			}
			sub := modName() + "." + name
			if _, err := r.importModule(sub); err != nil {
				if !r.errIs(err, "ModuleNotFoundError") || r.importErrName(err) != sub || r.importBlocked(sub) {
					return err
				}
			}
		}
	} else if !r.errIs(err, "AttributeError") {
		return err
	}
	for _, n := range names {
		name, ok := r.strValue(n)
		if !ok {
			return raise("TypeError", "Item in %s.__all__ must be str, not %s", modName(), r.typeName(n))
		}
		v, err := r.getAttr(m, name)
		if err != nil {
			return err
		}
		if err := bind(r.unwrap(n), v); err != nil {
			return err
		}
	}
	return nil
}

// importBlocked reports whether sys.modules holds None for name, which halts its import.
func (r *Runtime) importBlocked(name string) bool {
	if r.sysModules == 0 {
		return false
	}
	m, ok := r.dictGetStr(r.sysModules, name)
	return ok && m.Kind == model.KNone
}

// floatArg converts a number argument as PyFloat_AsDouble does (math's functions, struct's float
// codes): a float or int, else what __float__ gives (a float), else __index__.
func (r *Runtime) floatArg(v Value) (float64, error) {
	if isInstance(v) {
		if fn, ok := r.special(v, "__float__"); ok {
			if b, based := r.baseOf(v); !based || b.Kind != model.KFloat || fn.Kind != model.KBuiltin {
				f, err := r.callSpecial(fn, v)
				if err != nil {
					return 0, err
				}
				if fb := r.unwrap(f); fb.Kind == model.KFloat {
					return math.Float64frombits(fb.Payload), nil
				}
				return 0, raise("TypeError", "%s.__float__ returned non-float (type %s)", r.typeName(v), r.typeName(f))
			}
		}
		if b, based := r.baseOf(v); !based || !isIntLike(b) && b.Kind != model.KFloat {
			if _, ok := r.special(v, "__index__"); ok {
				iv, err := r.toIndex(v)
				if err != nil {
					return 0, err
				}
				return r.floatArg(iv)
			}
		}
	}
	v = r.unwrap(v)
	switch {
	case v.Kind == model.KFloat:
		return math.Float64frombits(v.Payload), nil
	case v.Kind == model.KInt || v.Kind == model.KBool:
		return float64(int64(v.Payload)), nil
	case v.Kind == value.KindBigInt:
		f, acc := new(big.Float).SetInt(r.bigOf(v)).Float64()
		if math.IsInf(f, 0) && acc != big.Exact {
			return 0, raise("OverflowError", "int too large to convert to float")
		}
		return f, nil
	}
	return 0, raise("TypeError", "must be real number, not %s", r.typeName(v))
}

func domain() error { return raise("ValueError", "math domain error") }

// checked applies CPython's error rules to a libm result: NaN from a non-NaN argument is a domain
// error, infinity from finite arguments a range error.
func checked(res float64, args ...float64) (Value, error) {
	finite, nan := true, false
	for _, a := range args {
		finite = finite && !math.IsInf(a, 0) && !math.IsNaN(a)
		nan = nan || math.IsNaN(a)
	}
	switch {
	case math.IsNaN(res) && !nan:
		return Value{}, domain()
	case math.IsInf(res, 0) && finite:
		return Value{}, raise("OverflowError", "math range error")
	}
	return Float(res), nil
}

func lazyInit42() {
	modFn("math", "gcd", mathGcdFn)
	modFn("math", "lcm", mathLcmFn)
	modFn("math", "factorial", mathFactorialFn)
	modFn("math", "comb", mathCombFn)
	modFn("math", "perm", mathPermFn)
	modFn("math", "isqrt", mathIsqrtFn)
	modFn("math", "fsum", mathFsumFn)
	prod := modFn("math", "prod", mathProdFn)
	prodSig := cpythonSigs["math.prod"]
	builtins[prod].kw = prodSig.byKeyword("math", "prod", mathProdKwFn)
	modFn("math", "dist", mathDistFn)
	spec("math").consts = func(r *Runtime) ([]moduleConst, error) {
		return []moduleConst{{"pi", Float(math.Pi)}, {"e", Float(math.E)}, {"tau", Float(2 * math.Pi)},
			{"inf", Float(math.Inf(1))}, {"nan", Float(math.NaN())}}, nil
	}

	modFn("sys", "addaudithook", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("addaudithook", args, 1, 1); err != nil {
			return Value{}, err
		}
		if err := r.audit("sys.addaudithook", nil); err != nil {
			if r.errIs(err, "RuntimeError") {
				return None, nil
			}
			return Value{}, err
		}
		r.own(args[0])
		r.auditHooks = append(r.auditHooks, args[0])
		return None, nil
	})
	modFn("sys", "audit", func(r *Runtime, args []Value) (Value, error) {
		if len(args) == 0 {
			return Value{}, raise("TypeError", "audit() missing 1 required positional argument: 'event'")
		}
		event, ok := r.strValue(args[0])
		if !ok {
			return Value{}, raise("TypeError", "expected str for argument 'event', not %s", r.typeName(args[0]))
		}
		return None, r.audit(event, args[1:])
	})
	exit := func(r *Runtime, args []Value) (Value, error) {
		if err := arity("exit", args, 0, 1); err != nil {
			return Value{}, err
		}
		e, err := r.newExc(typeIDs["SystemExit"], args)
		if err != nil {
			return Value{}, err
		}
		return Value{}, r.excError(e)
	}
	modFn("sys", "exit", exit)
	spec("sys").consts = func(r *Runtime) ([]moduleConst, error) {
		maxsize, err := r.newBig(big.NewInt(math.MaxInt64))
		if err != nil {
			return nil, err
		}
		strs := map[string]string{"version": Version(), "byteorder": "little", "platform": map[string]string{"windows": "win32"}[r.platform()]}
		if strs["platform"] == "" {
			strs["platform"] = r.platform()
		}
		out := []moduleConst{{"maxsize", maxsize}}
		for _, k := range []string{"version", "byteorder", "platform"} {
			s, err := r.newStr(strs[k])
			if err != nil {
				return nil, err
			}
			out = append(out, moduleConst{k, s})
		}
		final, err := r.newStr("final")
		if err != nil {
			return nil, err
		}
		vit, err := r.structSeqType("sys", "version_info", []string{"major", "minor", "micro", "releaselevel", "serial"})
		if err != nil {
			return nil, err
		}
		vi, err := r.newStructSeq(vit, []Value{Int(3), Int(12), Int(3), final, Int(0)})
		if err != nil {
			return nil, err
		}
		argvStrs := r.opts.Config.Argv
		if len(argvStrs) == 0 {
			argvStrs = []string{r.art.SourceName}
		}
		argv, err := r.strList(argvStrs)
		if err != nil {
			return nil, err
		}
		r.hold(argv)
		mods, err := r.newDict()
		if err != nil {
			return nil, err
		}
		for n, m := range r.modules {
			if err := r.dictSetStr(mem.Ref(mods.Payload), n, m); err != nil {
				return nil, err
			}
		}
		r.forever(mods)
		r.sysModules = mem.Ref(mods.Payload)
		if _, ok := r.modules["__main__"]; !ok {
			if _, err := r.mainModule(); err != nil {
				return nil, err
			}
		}
		var builtin []string
		for n := range moduleSpecs {
			n = r.publishedName(n)
			if _, ok := r.goModule(n); ok && !strings.Contains(n, ".") && n != "builtins" {
				builtin = append(builtin, n)
			}
		}
		for n := range r.opts.Modules {
			if _, ok := moduleSpecs[n]; !ok && !strings.Contains(n, ".") {
				builtin = append(builtin, n)
			}
		}
		builtin = append(builtin, "builtins")
		sort.Strings(builtin)
		names := make([]Value, len(builtin))
		for i, n := range builtin {
			if names[i], err = r.newStr(n); err != nil {
				return nil, err
			}
		}
		r.hold(names...)
		bmn, err := r.newTuple(names)
		if err != nil {
			return nil, err
		}
		out = append(out, moduleConst{"builtin_module_names", bmn})
		out = append(out, moduleConst{"version_info", vi}, moduleConst{"argv", argv}, moduleConst{"modules", mods})
		extra, err := r.sysExtras(vi)
		if err != nil {
			return nil, err
		}
		return append(out, extra...), nil
	}
}

// ExitCode is the process exit status an uncaught exception asks for: SystemExit's code (0 for none,
// 1 for a non-int, which is printed), os._exit's code, else 1. ok is false for an error that is not
// a Python exception.
func (r *Runtime) ExitCode(err error) (code int, message string, ok bool) {
	if e, isExit := err.(*exitError); isExit {
		return e.code, "", true
	}
	pe, isPy := err.(*PyError)
	if !isPy {
		return 0, "", false
	}
	if pe.Type != "SystemExit" || pe.Exc.Kind != model.KExc {
		return 1, "", true
	}
	args := mem.Ref(r.excArgs(mem.Ref(pe.Exc.Payload)).Payload)
	if r.tupleLen(args) == 0 {
		return 0, "", true
	}
	switch a := r.tupleAt(args, 0); {
	case a.Kind == model.KNone:
		return 0, "", true
	case a.Kind == model.KInt || a.Kind == model.KBool:
		return int(int64(a.Payload)), "", true
	default:
		s, _ := r.toStr(a)
		return 1, s, true
	}
}

// packageAttrs sets a compiled-in module's __package__ (itself for a package, else its parent),
// a package's __path__, and __file__ for a module outside the frozen stdlib (docs/56 §7.39).
func (r *Runtime) packageAttrs(d mem.Ref, name string, pf *bytecode.PyFunc) error {
	pkg := name
	if !pf.Package {
		pkg, _, _ = cutLast(name)
	}
	p, err := r.newStr(pkg)
	if err != nil {
		return err
	}
	if err := r.dictSetStr(d, "__package__", p); err != nil {
		return err
	}
	if pf.Package {
		// A frozen stdlib package has no directory, so an empty __path__, as CPython's frozen
		// packages; a package beside the program has its directory.
		var dirs []Value
		if pf.Source != "" {
			dir, err := r.newStr(filepath.Dir(pf.File))
			if err != nil {
				return err
			}
			dirs = append(dirs, dir)
		}
		path, err := r.newList(dirs)
		if err != nil {
			return err
		}
		if err := r.dictSetStr(d, "__path__", path); err != nil {
			return err
		}
	}
	if pf.Source != "" {
		f, err := r.newStr(pf.File)
		if err != nil {
			return err
		}
		return r.dictSetStr(d, "__file__", f)
	}
	return nil
}

// mainModule is __main__: a module whose namespace is the program's globals, made when something
// imports it (unittest.main does).
func (r *Runtime) mainModule() (Value, error) {
	n, err := r.newStr("__main__")
	if err != nil {
		return Value{}, err
	}
	m, err := r.newModuleObj(n, Value{Kind: model.KGlobals, Payload: 0})
	if err != nil {
		return Value{}, err
	}
	return m, r.recordModule("__main__", m)
}

func isMainModule(r *Runtime, m Value) bool { return r.moduleDictValue(m).Kind == model.KGlobals }

func lazyInit43() {
	// __import__(name, globals=None, locals=None, fromlist=(), level=0) imports a compiled-in
	// module: the top-level package of a dotted name unless fromlist names something.
	importImpl := func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if err := arity("__import__", args, 1, 5); err != nil {
			return Value{}, err
		}
		name, err := r.strArg(args[0], "__import__")
		if err != nil {
			return Value{}, err
		}
		get := func(i int, k string) Value {
			if len(args) > i {
				return args[i]
			}
			if v, ok := kw[k]; ok {
				return v
			}
			return None
		}
		if level := get(4, "level"); isIntLike(level) && int64(level.Payload) > 0 {
			return Value{}, raise("ImportError", "__import__ of a relative name is not supported")
		}
		m, err := r.importModule(name)
		if err != nil {
			return Value{}, err
		}
		if fl := get(3, "fromlist"); fl.Kind != model.KNone {
			if xs, err := r.items(fl); err == nil && len(xs) > 0 {
				return m, nil
			}
		}
		if top, _, dotted := strings.Cut(name, "."); dotted {
			return r.importModule(top)
		}
		return m, nil
	}
	def("__import__", 0, func(r *Runtime, args []Value) (Value, error) { return importImpl(r, args, nil) })
	defKw(0, "__import__", []string{"globals", "locals", "fromlist", "level"}, importImpl)
}

// multiarch is sys.implementation._multiarch, CPython's PLATFORM_TRIPLET: "" where it has none.
func (r *Runtime) multiarch() string {
	switch r.platform() + "/" + goruntime.GOARCH {
	case "linux/amd64":
		return "x86_64-linux-gnu"
	case "linux/arm64":
		return "aarch64-linux-gnu"
	case "darwin/amd64", "darwin/arm64":
		return "darwin"
	}
	return ""
}

// sysExtras are the sys attributes programs and the stdlib read without depending on a host:
// empty option and path lists, flags all off, the implementation, float_info.
func (r *Runtime) sysExtras(vi Value) ([]moduleConst, error) {
	var out []moduleConst
	cfg := &r.opts.Config
	lists := map[string][]string{"warnoptions": cfg.WarnOptions, "path": r.defaultPath(), "orig_argv": cfg.OrigArgv}
	for _, name := range []string{"warnoptions", "path", "meta_path", "path_hooks", "orig_argv"} {
		l, err := r.strList(lists[name])
		if err != nil {
			return nil, err
		}
		out = append(out, moduleConst{name, r.held(l)})
	}
	strs := map[string]string{"copyright": "Copyright (c) the warp authors.\n\nPython's standard library: Copyright (c) 2001-2024 Python Software Foundation.\nAll Rights Reserved.",
		"executable": cfg.Executable, "_base_executable": cfg.Executable, "prefix": r.prefix(),
		"exec_prefix": r.prefix(), "base_prefix": r.prefix(), "base_exec_prefix": r.prefix(), "platlibdir": "lib",
		"abiflags": "", "pycache_prefix": cfg.PycachePrefix}
	switch r.platform() {
	case "darwin":
		// CPython has it on Apple platforms only: the framework name, empty for a build that is not one.
		strs["_framework"] = ""
	case "windows":
		// PC/pyconfig.h's: the DLL's version, the build tree's root from PCbuild, and the directory of
		// the extension modules. Windows' CPython has no ABI flags.
		strs["winver"], strs["_vpath"], strs["platlibdir"] = "3.12", `..\..`, "DLLs"
		delete(strs, "abiflags")
		if ws, ok := hostCap[hostos.WindowsSystem](r); ok {
			h, err := r.newUint64(uint64(ws.ModuleHandle()))
			if err != nil {
				return nil, err
			}
			out = append(out, moduleConst{"dllhandle", r.held(h)})
		}
	}
	for k, v := range strs {
		sv, err := r.newStr(v)
		if err != nil {
			return nil, err
		}
		if k == "pycache_prefix" && v == "" {
			sv = None
		}
		out = append(out, moduleConst{k, r.held(sv)})
	}
	ints := map[string]int64{"hexversion": 0x030c03f0, "maxunicode": 0x10ffff, "api_version": 1013}
	for k, v := range ints {
		out = append(out, moduleConst{k, Int(v)})
	}
	out = append(out, moduleConst{"dont_write_bytecode", Bool(cfg.Flags.DontWriteBytecode != 0)})
	pic, err := r.newDict()
	if err != nil {
		return nil, err
	}
	out = append(out, moduleConst{"path_importer_cache", pic})
	xo, err := r.newDict()
	if err != nil {
		return nil, err
	}
	r.hold(xo)
	for _, x := range cfg.XOptions {
		k, v, hasV := strings.Cut(x, "=")
		val := Bool(true)
		if hasV {
			if val, err = r.newStr(v); err != nil {
				return nil, err
			}
		}
		if err := r.dictSetStr(mem.Ref(xo.Payload), k, val); err != nil {
			return nil, err
		}
	}
	out = append(out, moduleConst{"_xoptions", xo})
	for name, id := range sysHookIDs {
		out = append(out, moduleConst{name, Value{Kind: model.KBuiltin, Payload: uint64(id)}})
	}
	iit, err := r.structSeqType("sys", "int_info", []string{"bits_per_digit", "sizeof_digit", "default_max_str_digits", "str_digits_check_threshold"})
	if err != nil {
		return nil, err
	}
	ii, err := r.newStructSeq(iit, []Value{Int(30), Int(4), Int(defaultMaxStrDigits), Int(maxStrDigitsThreshold)})
	if err != nil {
		return nil, err
	}
	r.hold(ii)
	stdNames := make([]Value, len(cpythonStdlibModuleNames))
	for i, n := range cpythonStdlibModuleNames {
		if stdNames[i], err = r.newStr(n); err != nil {
			return nil, err
		}
		r.hold(stdNames[i])
	}
	nl, err := r.newList(stdNames)
	if err != nil {
		return nil, err
	}
	stdlibNames, err := r.call(typeValue(tyFrozenset), []Value{nl})
	if err != nil {
		return nil, err
	}
	r.hold(stdlibNames)
	// warp's threads are goroutines on the host's threads, locked with Go's mutex and condition;
	// Windows' CPython names its threads nt and says nothing of its locks.
	tit, err := r.structSeqType("sys", "thread_info", []string{"name", "lock", "version"})
	if err != nil {
		return nil, err
	}
	tname, tlock := "pthread", "mutex+cond"
	if r.platform() == "windows" {
		tname, tlock = "nt", ""
	}
	tnameV, err := r.newStr(tname)
	if err != nil {
		return nil, err
	}
	tlockV := None
	if tlock != "" {
		if tlockV, err = r.newStr(tlock); err != nil {
			return nil, err
		}
	}
	ti, err := r.newStructSeq(tit, []Value{tnameV, tlockV, None})
	if err != nil {
		return nil, err
	}
	r.hold(ti)
	short, err := r.newStr("short")
	if err != nil {
		return nil, err
	}
	gitName, err := r.newStr("warp")
	if err != nil {
		return nil, err
	}
	empty, err := r.newStr("")
	if err != nil {
		return nil, err
	}
	git, err := r.newTuple([]Value{gitName, empty, empty})
	if err != nil {
		return nil, err
	}
	out = append(out, moduleConst{"int_info", ii}, moduleConst{"stdlib_module_names", stdlibNames}, moduleConst{"thread_info", ti},
		moduleConst{"float_repr_style", short}, moduleConst{"_git", git}, moduleConst{"_stdlib_dir", None})
	var names []string
	var vals []Value
	for _, f := range cfg.flagFields() {
		names = append(names, f.name)
		v := Int(int64(f.v))
		if f.name == "dev_mode" || f.name == "safe_path" {
			v = Bool(f.v != 0)
		}
		if f.name == "int_max_str_digits" && f.v == 0 {
			v = Int(defaultMaxStrDigits)
		}
		vals = append(vals, v)
	}
	flt, err := r.structSeqType("sys", "flags", names)
	if err != nil {
		return nil, err
	}
	fl, err := r.newStructSeq(flt, vals)
	if err != nil {
		return nil, err
	}
	r.hold(fl)
	name, err := r.newStr("warp")
	if err != nil {
		return nil, err
	}
	tag, err := r.newStr(pycCacheTag())
	if err != nil {
		return nil, err
	}
	implAttrs := []moduleConst{{"name", name}, {"version", vi}, {"hexversion", Int(0x030c03f0)}, {"cache_tag", tag}}
	if ma := r.multiarch(); ma != "" {
		// The platform triplet CPython's build records, which names the _sysconfigdata module.
		mv, err := r.newStr(ma)
		if err != nil {
			return nil, err
		}
		implAttrs = append(implAttrs, moduleConst{"_multiarch", r.held(mv)})
	}
	impl, err := r.newNamespace(implAttrs...)
	if err != nil {
		return nil, err
	}
	fit, err := r.structSeqType("sys", "float_info", []string{"max", "max_exp", "max_10_exp", "min", "min_exp",
		"min_10_exp", "dig", "mant_dig", "epsilon", "radix", "rounds"})
	if err != nil {
		return nil, err
	}
	fi, err := r.newStructSeq(fit, []Value{Float(math.MaxFloat64), Int(1024), Int(308), Float(2.2250738585072014e-308),
		Int(-1021), Int(-307), Int(15), Int(53), Float(2.220446049250313e-16), Int(2), Int(1)})
	if err != nil {
		return nil, err
	}
	alg, err := r.newStr("siphash13")
	if err != nil {
		return nil, err
	}
	hit, err := r.structSeqType("sys", "hash_info", []string{"width", "modulus", "inf", "nan", "imag", "algorithm",
		"hash_bits", "seed_bits", "cutoff"})
	if err != nil {
		return nil, err
	}
	hi, err := r.newStructSeq(hit, []Value{Int(64), Int(1<<61 - 1), Int(314159), Int(0), Int(1000003), alg, Int(64),
		Int(128), Int(0)})
	if err != nil {
		return nil, err
	}
	return append(out, moduleConst{"flags", fl}, moduleConst{"implementation", impl}, moduleConst{"float_info", fi},
		moduleConst{"hash_info", hi}), nil
}

// namespaceObject is an instance of a runtime-made class with the attributes given (sys.flags,
// sys.implementation).
func (r *Runtime) namespaceObject(class string, attrs ...moduleConst) (Value, error) {
	c, err := r.goClass("sys", class, typeValue(tyObject), nil)
	if err != nil {
		return Value{}, err
	}
	r.held(c)
	obj, err := r.newObject(c)
	if err != nil {
		return Value{}, err
	}
	r.held(obj)
	d, _, err := r.instDict(obj, true)
	if err != nil {
		return Value{}, err
	}
	for _, a := range attrs {
		if err := r.dictSetStr(d, a.name, a.v); err != nil {
			return Value{}, err
		}
	}
	return obj, nil
}

func lazyInit44() {
	for name, v := range map[string]string{"getdefaultencoding": "utf-8", "getfilesystemencoding": "utf-8"} {
		v := v
		modFn("sys", name, func(r *Runtime, args []Value) (Value, error) { return r.newStr(v) })
	}
	modFn("sys", "getfilesystemencodeerrors", func(r *Runtime, args []Value) (Value, error) { return r.newStr(r.fsErrors()) })
	modFn("sys", "intern", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("intern", args, 1, 1); err != nil {
			return Value{}, err
		}
		switch {
		case r.unwrap(args[0]).Kind != value.KindString:
			return Value{}, raise("TypeError", "intern() argument must be str, not %s", r.typeName(args[0]))
		case args[0].Kind != value.KindString:
			return Value{}, raise("TypeError", "can't intern %s", r.typeName(args[0]))
		}
		return args[0], nil
	})
}

// audit raises an audit event: each hook sys.addaudithook added is called with the event's name
// and its arguments as a tuple, and an exception a hook raises aborts the operation.
func (r *Runtime) audit(event string, args []Value) error {
	if len(r.auditHooks) == 0 {
		return nil
	}
	ev, err := r.newStr(event)
	if err != nil {
		return err
	}
	t, err := r.newTuple(args)
	if err != nil {
		return err
	}
	r.hold(t)
	for _, h := range append([]Value(nil), r.auditHooks...) {
		if _, err := r.call(h, []Value{ev, t}); err != nil {
			return err
		}
	}
	return nil
}

// specModule gives a module the spec BuiltinImporter (a Go module) or FrozenImporter (a
// compiled-in one) finds for it, once importlib is there; a program's own module has its file as
// the spec's origin.
// frozenFileAttrs gives a frozen module what FrozenImporter.create_module and _init_module_attrs do:
// __file__ from the spec's filename under sys._stdlib_dir, and a package's __path__.
func (r *Runtime) frozenFileAttrs(m, spec Value) error {
	if st, err := r.getAttr(spec, "loader_state"); err == nil && st.Kind != model.KNone {
		if fn, err := r.getAttr(st, "filename"); err == nil && fn.Kind != model.KNone {
			if err := r.setAttr(m, "__file__", fn); err != nil {
				return err
			}
		}
	}
	locs, err := r.getAttr(spec, "submodule_search_locations")
	if err != nil || locs.Kind == model.KNone {
		return nil
	}
	return r.setAttr(m, "__path__", locs)
}

func (r *Runtime) specModule(m Value, name string) error {
	if !r.importlibReady || isMainModule(r, m) {
		return nil
	}
	bm, ok := r.modules["_frozen_importlib"]
	if !ok {
		return nil
	}
	bd := r.moduleDict(bm)
	idx, frozen := r.pyModules[name]
	loaderName := "BuiltinImporter"
	if _, ok := frozenBootstrap[name]; ok || frozen {
		loaderName = "FrozenImporter"
	}
	findArgs := []Value{}
	spec, found := r.foundSpecs[name]
	if found {
		r.hold(spec)
		r.disown(spec)
	}
	delete(r.foundSpecs, name)
	if sm, ok := r.srcModules[name]; ok && !found {
		loaderName = "FrozenImporter"
		if sm.file != "" || sm.path != nil {
			// Found on a path: the spec PathFinder makes, against the parent's __path__.
			em, ok := r.modules["_frozen_importlib_external"]
			if !ok {
				return nil
			}
			bd = r.moduleDict(em)
			loaderName = "PathFinder"
			parentPath := None
			if parent, _, dotted := cutLast(name); dotted {
				if p, ok := r.loaded(parent); ok {
					if pp, err := r.getAttr(p, "__path__"); err == nil {
						parentPath = pp
					}
				}
			}
			findArgs = append(findArgs, parentPath)
		}
	}
	if !found {
		loader, ok := r.dictGetStr(bd, loaderName)
		if !ok {
			return nil
		}
		find, err := r.getAttr(loader, "find_spec")
		if err != nil {
			return err
		}
		n, err := r.newStr(name)
		if err != nil {
			return err
		}
		if spec, err = r.call(find, append([]Value{n}, findArgs...)); err != nil || spec.Kind == model.KNone {
			return err
		}
	}
	r.hold(spec)
	if _, _, std := stdlib.Frozen(name); std && loaderName == "FrozenImporter" && !(frozen && r.pyFunc(r.pyModuleFunc[idx]).Source != "") {
		if err := r.frozenFileAttrs(m, spec); err != nil {
			return err
		}
	}
	if frozen {
		if pf := r.pyFunc(r.pyModuleFunc[idx]); pf.Source != "" {
			f, err := r.newStr(pf.File)
			if err != nil {
				return err
			}
			if err := r.setAttr(spec, "origin", f); err != nil {
				return err
			}
			if err := r.setAttr(spec, "has_location", Bool(true)); err != nil {
				return err
			}
		}
	}
	init, ok := r.dictGetStr(r.moduleDict(bm), "_init_module_attrs")
	if !ok {
		return nil
	}
	_, err := r.call(init, []Value{spec, m})
	return err
}

func init() { lazyInits = append(lazyInits, lazyInit42, lazyInit43, lazyInit44) }
