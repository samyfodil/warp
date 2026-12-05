package runtime

import (
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/py/stdlib"
	"github.com/samyfodil/warp/internal/value"
)

// Imports from source at run time (docs/56 §7.57): a module no program compiled in comes from the
// embedded stdlib, a frozen module as the compiled-in ones are, or from a file on the parent
// package's __path__ or sys.path, as CPython's FrozenImporter and PathFinder find them.

// A frozenMod is a frozen module: compiled in (idx), or embedded stdlib source compiled when used.
type frozenMod struct {
	name        string
	idx         int // the compiled-in module index, -1 for embedded source
	src         string
	pkg, stdlib bool
	// orig is the stdlib module whose source it is, as CPython's frozen table names it ("<p" for
	// package p's __init__, "" for code that has no file).
	orig string
	file string // what its code names as its file: <frozen file>
}

// frozenBootstrap are the frozen names CPython's start-up runs importlib's two bootstrap modules as.
var frozenBootstrap = map[string]string{"_frozen_importlib": "importlib._bootstrap", "_frozen_importlib_external": "importlib._bootstrap_external"}

// frozenModule finds the frozen module named name: one compiled into the program, or one of the
// stdlib modules CPython freezes; the rest of the stdlib is files (docs/56 §7.94).
func (r *Runtime) frozenModule(name string) (frozenMod, bool) {
	orig, pkg, frozen := stdlib.Frozen(name)
	if idx, ok := r.pyModules[name]; ok {
		pf := r.pyFunc(r.pyModuleFunc[idx])
		std := pf.Source == ""
		if !std {
			orig = ""
		}
		return frozenMod{name: name, idx: idx, pkg: pf.Package, stdlib: std, orig: orig}, true
	}
	if _, goModule := r.goModule(name); goModule || name == "builtins" || !frozen {
		return frozenMod{}, false
	}
	src, ok := stdlib.FrozenSource(name)
	if !ok {
		return frozenMod{}, false
	}
	file := strings.TrimPrefix(orig, "<")
	if file == "" {
		file = name
	}
	return frozenMod{name: name, idx: -1, src: src, pkg: pkg, stdlib: true, orig: orig, file: file}, true
}

// code is the function index of a frozen module's body, compiling embedded source the first time.
func (r *Runtime) frozenCode(f frozenMod) (int, error) {
	if f.idx >= 0 {
		return r.pyModuleFunc[f.idx], nil
	}
	pkg := f.file
	if !f.pkg {
		pkg, _, _ = cutLast(f.file)
	}
	u, err := r.compileModule(f.src, f.src, "<frozen "+f.file+">", pkg)
	if err != nil {
		return 0, err
	}
	return u.base, nil
}

// srcModule records how a module imported from source at run time was found, for its spec.
type srcModule struct {
	file string // "" for a frozen module
	path []string
}

// importSource imports name from embedded stdlib source or from a file on the search path; ok is
// false when neither has it.
func (r *Runtime) importSource(name string) (Value, bool, error) {
	if f, ok := r.frozenModule(name); ok {
		if f.idx >= 0 {
			m, err := r.runPyModule(name, f.idx)
			return m, true, err
		}
		m, err := r.runFrozenSource(name, f)
		return m, true, err
	}
	dirs, err := r.searchPath(name)
	if err != nil {
		return Value{}, false, err
	}
	_, last, _ := cutLast(name)
	var namespace []string
	for _, d := range dirs {
		base := filepath.Join(d, last)
		if d == "" {
			base = last
		}
		if st, err := r.hostOS().FS.Stat(r.resolve(base)); err == nil && st.IsDir() {
			if src, raw, ok, err := r.readSource(filepath.Join(base, "__init__.py")); err != nil {
				return Value{}, true, err
			} else if ok {
				m, err := r.runSourceModule(name, src, raw, filepath.Join(base, "__init__.py"), true, []string{base})
				return m, true, err
			}
			namespace = append(namespace, base)
			continue
		}
		if src, raw, ok, err := r.readSource(base + ".py"); err != nil {
			return Value{}, true, err
		} else if ok {
			m, err := r.runSourceModule(name, src, raw, base+".py", false, nil)
			return m, true, err
		}
	}
	if len(namespace) > 0 {
		m, err := r.namespacePackage(name, namespace)
		return m, true, err
	}
	return Value{}, false, nil
}

// importBySpec is _find_and_load_unlocked once importlib is up: sys.meta_path finds the module
// (_bootstrap._find_spec), so a finder or path hook a program installs, a zip on sys.path and a
// sourceless .pyc are found as CPython finds them. A module of the builtin or frozen importer is
// left to the native import (done false); a SourceFileLoader's source module compiles and runs
// natively with the spec found; any other loader loads it through importlib (_bootstrap._load).
func (r *Runtime) importBySpec(name string) (Value, bool, error) {
	bm, ok := r.modules["_frozen_importlib"]
	if !ok {
		return Value{}, false, nil
	}
	bd := r.moduleDict(bm)
	path := None
	if parent, _, dotted := cutLast(name); dotted {
		p, ok := r.loaded(parent)
		if !ok {
			return Value{}, false, nil
		}
		pp, err := r.getAttr(p, "__path__")
		if err != nil {
			if !r.errIs(err, "AttributeError") {
				return Value{}, true, err
			}
			return Value{}, true, r.importErr("ModuleNotFoundError", fmt.Sprintf("No module named %s; %s is not a package", strRepr(name), strRepr(parent)), name)
		}
		path = pp
	}
	find, ok := r.dictGetStr(bd, "_find_spec")
	if !ok {
		return Value{}, false, nil
	}
	n, err := r.newStr(name)
	if err != nil {
		return Value{}, true, err
	}
	spec, err := r.call(find, []Value{n, path})
	if err != nil {
		return Value{}, true, err
	}
	if spec.Kind == model.KNone {
		return Value{}, true, r.importErr("ModuleNotFoundError", "No module named "+strRepr(name), name)
	}
	r.hold(spec)
	loader, err := r.getAttr(spec, "loader")
	if err != nil {
		return Value{}, true, err
	}
	for _, k := range []string{"BuiltinImporter", "FrozenImporter"} {
		if c, ok := r.dictGetStr(bd, k); ok && (loader == c || r.classOf(loader) == c) {
			return Value{}, false, nil
		}
	}
	if em, ok := r.modules["_frozen_importlib_external"]; ok {
		if c, ok := r.dictGetStr(r.moduleDict(em), "SourceFileLoader"); ok && r.classOf(loader) == c {
			if m, done, err := r.loadSourceSpec(name, spec); done || err != nil {
				return m, true, err
			}
		}
	}
	load, ok := r.dictGetStr(bd, "_load")
	if !ok {
		return Value{}, false, nil
	}
	m, err := r.call(load, []Value{spec})
	return m, true, err
}

// loadSourceSpec runs the source module spec names natively: its origin's source, a package when
// the spec has submodule_search_locations.
func (r *Runtime) loadSourceSpec(name string, spec Value) (Value, bool, error) {
	origin, err := r.getAttr(spec, "origin")
	if err != nil {
		return Value{}, true, err
	}
	file, ok := r.strValue(origin)
	if !ok {
		return Value{}, false, nil
	}
	locs, err := r.getAttr(spec, "submodule_search_locations")
	if err != nil {
		return Value{}, true, err
	}
	var path []string
	pkg := locs.Kind != model.KNone
	if pkg {
		items, err := r.items(locs)
		if err != nil {
			return Value{}, true, err
		}
		for _, it := range items {
			if s, ok := r.strValue(it); ok {
				path = append(path, s)
			}
		}
	}
	src, raw, ok, err := r.readSource(file)
	if err != nil || !ok {
		return Value{}, ok, err
	}
	if r.foundSpecs == nil {
		r.foundSpecs = map[string]Value{}
	}
	r.recount(r.foundSpecs[name], spec)
	r.foundSpecs[name] = spec
	m, err := r.runSourceModule(name, src, raw, file, pkg, path)
	r.disown(r.foundSpecs[name])
	delete(r.foundSpecs, name)
	return m, true, err
}

// searchPath is where a module is looked for: its parent package's __path__, else sys.path.
func (r *Runtime) searchPath(name string) ([]string, error) {
	var list Value
	if parent, _, dotted := cutLast(name); dotted {
		p, ok := r.loaded(parent)
		if !ok {
			return nil, nil
		}
		v, err := r.getAttr(p, "__path__")
		if err != nil {
			return nil, nil
		}
		list = v
	} else {
		sys, err := r.importModule("sys")
		if err != nil {
			return nil, err
		}
		v, ok := r.dictGetStr(r.moduleDict(sys), "path")
		if !ok {
			return nil, nil
		}
		list = v
	}
	items, err := r.items(list)
	if err != nil {
		return nil, nil
	}
	var dirs []string
	for _, it := range items {
		if it.Kind == value.KindString {
			dirs = append(dirs, r.m.ReadString(mem.Ref(it.Payload)))
		}
	}
	return dirs, nil
}

// readSource reads a source file: its text, decoded as compile() decodes bytes, and its bytes; ok is
// false when there is none.
func (r *Runtime) readSource(path string) (text, raw string, ok bool, err error) {
	f, err := r.hostOS().FS.Open(r.resolve(path))
	if err != nil {
		return "", "", false, nil
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || st.Mode()&fs.ModeType != 0 {
		return "", "", false, nil
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return "", "", false, r.osErr(err)
	}
	v, err := r.newBytes(string(b))
	if err != nil {
		return "", "", false, err
	}
	s, err := r.sourceText(v, "compile", path)
	return s, string(b), true, err
}

// runFrozenSource imports a frozen module from embedded stdlib source.
func (r *Runtime) runFrozenSource(name string, f frozenMod) (Value, error) {
	fi, err := r.frozenCode(f)
	if err != nil {
		return Value{}, err
	}
	return r.runModuleCode(name, fi, "", f.pkg, nil, f.orig)
}

// runSourceModule compiles a module's source file and runs it as module name.
func (r *Runtime) runSourceModule(name, src, raw, file string, pkg bool, path []string) (Value, error) {
	pkgName := name
	if !pkg {
		pkgName, _, _ = cutLast(name)
	}
	u, err := r.compileModule(src, raw, file, pkgName)
	if err != nil {
		return Value{}, err
	}
	return r.runModuleCode(name, u.base, file, pkg, path, "")
}

// runModuleCode makes module name, records it, and runs body fi in it: a frozen module when file
// is "", origname the stdlib module it was frozen from, else one from that file.
func (r *Runtime) runModuleCode(name string, fi int, file string, pkg bool, path []string, origname string) (Value, error) {
	pkgName := name
	if !pkg {
		pkgName, _, _ = cutLast(name)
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
	p, err := r.newStr(pkgName)
	if err != nil {
		return Value{}, err
	}
	if err := r.seedModuleDict(dict, n); err != nil {
		return Value{}, err
	}
	// In _init_module_attrs's order.
	attrs := []moduleConst{{"__package__", p}}
	if pkg {
		dirs := make([]Value, len(path))
		for i, d := range path {
			if dirs[i], err = r.newStr(d); err != nil {
				return Value{}, err
			}
			r.hold(dirs[i])
		}
		l, err := r.newList(dirs)
		if err != nil {
			return Value{}, err
		}
		attrs = append(attrs, moduleConst{"__path__", l})
	}
	if file == "" {
		if origname != "" {
			o, err := r.newStr(origname)
			if err != nil {
				return Value{}, err
			}
			attrs = append(attrs, moduleConst{"__origname__", o})
		}
	} else {
		f, err := r.newStr(file)
		if err != nil {
			return Value{}, err
		}
		attrs = append(attrs, moduleConst{"__file__", f}, moduleConst{"__cached__", None})
	}
	for _, a := range attrs {
		if err := r.dictSetStr(dict, a.name, a.v); err != nil {
			return Value{}, err
		}
	}
	m, err := r.newModuleObj(n, d)
	if err != nil {
		return Value{}, err
	}
	if r.srcModules == nil {
		r.srcModules = map[string]srcModule{}
	}
	r.srcModules[name] = srcModule{file: file, path: path}
	end, err := r.enterModule(name, m)
	if err != nil {
		return Value{}, err
	}
	defer end()
	if err := r.dropOrigname(dict); err != nil {
		return Value{}, err
	}
	if err := r.moduleBuiltins(dict); err != nil {
		return Value{}, err
	}
	body, err := r.newFunctionIn(fi, 0, dict)
	if err != nil {
		return Value{}, err
	}
	if _, err := r.runInitializing(name, body); err != nil {
		r.forgetModule(name)
		return Value{}, err
	}
	return m, nil
}

// namespacePackage is PEP 420's package of directories without an __init__.py.
func (r *Runtime) namespacePackage(name string, dirs []string) (Value, error) {
	d, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	n, err := r.newStr(name)
	if err != nil {
		return Value{}, err
	}
	vals := make([]Value, len(dirs))
	for i, s := range dirs {
		if vals[i], err = r.newStr(s); err != nil {
			return Value{}, err
		}
		r.hold(vals[i])
	}
	l, err := r.newList(vals)
	if err != nil {
		return Value{}, err
	}
	for _, a := range []moduleConst{{"__name__", n}, {"__doc__", None}, {"__package__", n}, {"__file__", None}, {"__path__", l}} {
		if err := r.dictSetStr(mem.Ref(d.Payload), a.name, a.v); err != nil {
			return Value{}, err
		}
	}
	m, err := r.newModuleObj(n, d)
	if err != nil {
		return Value{}, err
	}
	if r.srcModules == nil {
		r.srcModules = map[string]srcModule{}
	}
	r.srcModules[name] = srcModule{path: dirs}
	if err := r.specModule(m, name); err != nil {
		return Value{}, err
	}
	return m, r.recordModule(name, m)
}

// runInitializing runs a module's body, the module marked partly initialized meanwhile.
func (r *Runtime) runInitializing(name string, body Value) (Value, error) {
	return r.call(body, nil)
}

// enterModule starts module name's initialization as _load_unlocked does: the module gets its spec,
// marked _initializing, before it goes into sys.modules; the returned function ends it.
func (r *Runtime) enterModule(name string, m Value) (func(), error) {
	if r.initializing == nil {
		r.initializing = map[string]bool{}
	}
	r.initializing[name] = true
	end := func() { delete(r.initializing, name) }
	if err := r.specModule(m, name); err != nil {
		end()
		return nil, err
	}
	if spec, ok := r.dictGetStr(r.moduleDict(m), "__spec__"); ok && spec.Kind != model.KNone {
		r.hold(spec)
		if err := r.setAttr(spec, "_initializing", Bool(true)); err != nil {
			end()
			return nil, err
		}
		end = func() {
			delete(r.initializing, name)
			r.setAttr(spec, "_initializing", Bool(false))
		}
	}
	if err := r.recordModule(name, m); err != nil {
		end()
		return nil, err
	}
	return end, nil
}

// moduleHold is an import a thread has under way: the module's name and, while another thread
// runs, importlib's lock for it, which the import holds.
type moduleHold struct {
	name string
	lock Value
}

// enterImport starts the running thread's import of name, which holds importlib's module lock (as
// _find_and_load does) while another thread runs. Alone, a thread's lock could keep no other
// waiting, and taking one leaves garbage whose weakref callbacks CPython runs at once and a
// collection only later, inside whatever runs then; a thread takes the locks of the imports it has
// under way when it starts another (holdImportLocks).
func (r *Runtime) enterImport(name string) (int, error) {
	h := moduleHold{name: name}
	if len(r.threads) > 1 {
		lock, err := r.takeModuleLock(name)
		if err != nil {
			return 0, err
		}
		h.lock = lock
	}
	r.own(h.lock)
	r.cur.imports = append(r.cur.imports, h)
	return len(r.cur.imports) - 1, nil
}

// leaveImport ends import i of the running thread, letting its module lock go.
func (r *Runtime) leaveImport(i int) error {
	lock := r.cur.imports[i].lock
	for _, h := range r.cur.imports[i:] {
		r.hold(h.lock)
		r.disown(h.lock)
	}
	r.cur.imports = r.cur.imports[:i]
	if lock.Kind == 0 {
		return nil
	}
	_, err := r.callMethod(lock, "release")
	return err
}

// holdImportLocks takes importlib's lock of each import the running thread has under way, before it
// starts another thread.
func (r *Runtime) holdImportLocks() error {
	for i := range r.cur.imports {
		if r.cur.imports[i].lock.Kind != 0 {
			continue
		}
		lock, err := r.takeModuleLock(r.cur.imports[i].name)
		if err != nil {
			return err
		}
		r.own(lock)
		r.cur.imports[i].lock = lock
	}
	return nil
}

// takeModuleLock is importlib's lock for module name, acquired; none before importlib is up.
func (r *Runtime) takeModuleLock(name string) (Value, error) {
	lock, err := r.moduleLock(name)
	if err != nil || lock.Kind == 0 {
		return Value{}, err
	}
	if _, err := r.callMethod(lock, "acquire"); err != nil {
		return Value{}, err
	}
	return lock, nil
}

// moduleLock is importlib's lock for module name (_get_module_lock); none before importlib is up.
func (r *Runtime) moduleLock(name string) (Value, error) {
	get, ok := r.bootstrapFunc("_get_module_lock")
	if !ok {
		return Value{}, nil
	}
	n, err := r.newStr(name)
	if err != nil {
		return Value{}, err
	}
	lock, err := r.call(get, []Value{n})
	if err != nil {
		return Value{}, err
	}
	return r.held(lock), nil
}

// ensureInitialized is import_ensure_initialized: a module in sys.modules whose spec is still
// _initializing is another thread's import under way, waited for through its module lock
// (_lock_unlock_module, which takes the partly made module rather than deadlock). With one thread
// there is none to wait for: a module initializing is this thread's own, whose lock it holds.
func (r *Runtime) ensureInitialized(name string, m Value) error {
	if !r.importlibReady || len(r.threads) < 2 {
		return nil
	}
	var spec Value
	if m.Kind == model.KModule {
		v, ok := r.dictGetStr(r.moduleDict(m), "__spec__")
		if !ok {
			return nil
		}
		spec = v
	} else {
		v, err := r.getAttr(m, "__spec__")
		if err != nil {
			return nil
		}
		spec = v
	}
	if spec.Kind == model.KNone || !r.specInitializing(spec) {
		return nil
	}
	unlock, ok := r.bootstrapFunc("_lock_unlock_module")
	if !ok {
		return nil
	}
	n, err := r.newStr(name)
	if err != nil {
		return err
	}
	_, err = r.call(unlock, []Value{n})
	return err
}

// specInitializing is _PyModuleSpec_IsInitializing: spec._initializing is true, an error counting as
// false. An instance of a class with no _initializing, __getattribute__ or __getattr__ of its own
// answers from its own namespace; the last such class is kept for its class epoch.
func (r *Runtime) specInitializing(spec Value) bool {
	if spec.Kind == model.KObj {
		c := r.classOf(spec)
		if c != r.specClass || r.specEpoch != r.attrEpoch {
			_, custom := r.userGetattribute(spec)
			_, inClass := r.lookup(c, "_initializing")
			_, getattr := r.special(spec, "__getattr__")
			if c.Kind == model.KClass && !custom && !inClass && !getattr {
				r.recount(r.specClass, c)
				r.specClass, r.specEpoch = c, r.attrEpoch
			}
		}
		if c == r.specClass && r.specEpoch == r.attrEpoch {
			v, ok := r.dictGetStr(mem.Ref(spec.Payload), "_initializing")
			if !ok {
				return false
			}
			busy, err := r.truth(v)
			return err == nil && busy
		}
	}
	v, err := r.getAttr(spec, "_initializing")
	if err != nil {
		return false
	}
	busy, err := r.truth(v)
	return err == nil && busy
}

// bootstrapFunc is a function of importlib's _bootstrap, once importlib is up.
func (r *Runtime) bootstrapFunc(name string) (Value, bool) {
	if !r.importlibReady {
		return Value{}, false
	}
	bm, ok := r.modules["_frozen_importlib"]
	if !ok {
		return Value{}, false
	}
	return r.dictGetStr(r.moduleDict(bm), name)
}

// forgetModule drops a module whose body failed from the registry and sys.modules.
func (r *Runtime) forgetModule(name string) {
	r.dropModule(name)
	if r.sysModules != 0 {
		if n, err := r.newStr(name); err == nil {
			r.dictDelete(r.sysModules, n)
		}
	}
}

// defaultPath is sys.path at start, as getpath makes it for an installed CPython: PYTHONPATH's
// entries, the standard library's zip file (which need not exist), its directory and lib-dynload
// (the script's directory goes first once site has run, pathZero).
func (r *Runtime) defaultPath() []string {
	var out []string
	for _, p := range r.opts.Config.PythonPath {
		out = append(out, r.resolve(p))
	}
	lib := filepath.Dir(r.stdlibDir())
	if r.platform() == "windows" {
		return append(out, filepath.Join(r.prefix(), "python312.zip"), filepath.Join(r.prefix(), "DLLs"), r.stdlibDir(), r.prefix())
	}
	return append(out, filepath.Join(lib, "python312.zip"), r.stdlibDir(), filepath.Join(r.stdlibDir(), "lib-dynload"))
}

// pathZero is the entry start-up puts first on sys.path once site has run (config->sys_path_0):
// the script's directory, or Config.PathZero; false with NoPathZero or for a program with no file.
func (r *Runtime) pathZero() (string, bool) {
	cfg := &r.opts.Config
	switch {
	case cfg.NoPathZero:
		return "", false
	case cfg.PathZero != nil:
		return *cfg.PathZero, true
	}
	s := r.art.SourceName
	if s == "" || strings.HasPrefix(s, "<") {
		return "", false
	}
	dir := filepath.Dir(r.mainFile())
	if real, err := r.hostOS().Realpath(dir); err == nil {
		dir = real
	}
	return dir, true
}

// importFrom is `from m import name`: the attribute, else the submodule m.name imported now, else
// CPython's ImportError naming where m came from.
func (r *Runtime) importFrom(m Value, name string) (Value, error) {
	v, err := r.getAttr(m, name)
	if err == nil || !r.errIs(err, "AttributeError") || m.Kind != model.KModule {
		return v, err
	}
	mod := r.moduleName(m)
	if nv, nerr := r.getAttr(m, "__name__"); nerr == nil && nv.Kind == value.KindString {
		mod = r.m.ReadString(mem.Ref(nv.Payload))
	}
	sub := mod + "." + name
	if v, err := r.importModule(sub); err == nil {
		return v, nil
	} else if !r.errIs(err, "ModuleNotFoundError") || r.importErrName(err) != sub {
		return Value{}, err
	}
	where := "unknown location"
	if f, ferr := r.getAttr(m, "__file__"); ferr == nil && f.Kind == value.KindString {
		where = r.m.ReadString(mem.Ref(f.Payload))
	}
	if r.initializing[mod] {
		return Value{}, r.importErr("ImportError", "cannot import name '"+name+"' from partially initialized module '"+mod+"' (most likely due to a circular import) ("+where+")", mod)
	}
	return Value{}, r.importErr("ImportError", "cannot import name '"+name+"' from '"+mod+"' ("+where+")", mod)
}

// importErrName is the name field of an ImportError err carries.
func (r *Runtime) importErrName(err error) string {
	pe, ok := err.(*PyError)
	if !ok {
		return ""
	}
	if pe.Exc.Kind == model.KExc {
		if fs := r.impFieldsOf(pe.Exc); fs != nil && fs[1].Kind == value.KindString {
			return r.m.ReadString(mem.Ref(fs[1].Payload))
		}
	}
	return ""
}

// resolveRelative is a relative import's absolute name (one leading dot per level), from the package
// globals g say it is in, as importlib's _calc___package__ and _resolve_name.
func (r *Runtime) resolveRelative(name string, g mem.Ref) (string, error) {
	level := len(name) - len(strings.TrimLeft(name, "."))
	rest := name[level:]
	get := func(k string) Value {
		if g == 0 {
			v, _ := r.globalGet(k)
			return v
		}
		if v, ok := r.dictGetStr(g, k); ok {
			return v
		}
		return Value{}
	}
	var pkg string
	pv, spec := get("__package__"), get("__spec__")
	switch {
	case pv.Kind != 0 && pv.Kind != model.KNone:
		text, ok := r.strValue(pv)
		if !ok {
			return "", raise("TypeError", "package must be a string")
		}
		pkg = text
	case spec.Kind != 0 && spec.Kind != model.KNone:
		parent, err := r.getAttr(spec, "parent")
		if err != nil {
			return "", err
		}
		pkg = r.str(parent)
	default:
		if err := r.warn("ImportWarning", "can't resolve package from __spec__ or __package__, falling back on __name__ and __path__"); err != nil {
			return "", err
		}
		nv := get("__name__")
		if nv.Kind == 0 {
			return "", raise("KeyError", "'__name__' not in globals")
		}
		pkg = r.str(nv)
		if get("__path__").Kind == 0 {
			pkg, _, _ = cutLast(pkg)
		}
	}
	if pkg == "" {
		return "", r.importErr("ImportError", "attempted relative import with no known parent package", "")
	}
	bits := strings.Split(pkg, ".")
	if len(bits) < level {
		return "", r.importErr("ImportError", "attempted relative import beyond top-level package", "")
	}
	base := strings.Join(bits[:len(bits)-(level-1)], ".")
	if rest == "" {
		return base, nil
	}
	return base + "." + rest, nil
}

// mainFile is the program's file as its code names it: absolute, as CPython makes the path of the
// script it runs, fixed at the first use; a name in angle brackets stays as it is.
func (r *Runtime) mainFile() string {
	if r.mainPath == "" {
		r.mainPath = r.art.SourceName
		if !strings.HasPrefix(r.mainPath, "<") {
			r.mainPath = r.resolve(r.mainPath)
		}
	}
	return r.mainPath
}

// bootstrapImport does what CPython's start-up does for imports: it runs importlib's bootstrap as
// the frozen _frozen_importlib, installs it over sys and _imp (the builtin and frozen finders on
// sys.meta_path, specs for the modules already there), then _frozen_importlib_external's finders.
func (r *Runtime) bootstrapImport() error {
	sys, err := r.importModule("sys")
	if err != nil {
		return err
	}
	// builtins is in sys.modules before importlib's bootstrap runs, as CPython's core makes it.
	if _, err := r.importModule("builtins"); err != nil {
		return err
	}
	// init_importlib's order, which -v shows.
	verbose := r.opts.Config.Flags.Verbose > 0
	if verbose {
		r.writeStderr("import _frozen_importlib # frozen\n")
	}
	b, err := r.importModule("_frozen_importlib")
	if err != nil {
		return err
	}
	if verbose {
		r.writeStderr("import _imp # builtin\n")
	}
	imp, err := r.importModule("_imp")
	if err != nil {
		return err
	}
	if _, err := r.callMethod(b, "_install", sys, imp); err != nil {
		return err
	}
	// sys._stdlib_dir comes once the core is up (_PySys_UpdateConfig), after _install has fixed up
	// the frozen modules already imported: those have no __file__, the later ones do.
	dir, err := r.newStr(r.stdlibDir())
	if err != nil {
		return err
	}
	if err := r.dictSetStr(r.moduleDict(sys), "_stdlib_dir", dir); err != nil {
		return err
	}
	r.importlibReady = true
	if _, err := r.callMethod(b, "_install_external_importers"); err != nil {
		return err
	}
	if err := r.installPycMagic(); err != nil {
		return err
	}
	// zipimport's hook goes first on sys.path_hooks (_PyImportZip_Init).
	zi, err := r.importModule("zipimport")
	if err != nil {
		return err
	}
	hook, err := r.getAttr(zi, "zipimporter")
	if err != nil {
		return err
	}
	hooks, ok := r.dictGetStr(r.moduleDict(sys), "path_hooks")
	if !ok {
		return nil
	}
	_, err = r.callMethod(hooks, "insert", Int(0), hook)
	return err
}
