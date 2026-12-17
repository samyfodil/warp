package modules

import (
	"runtime"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
)

const loaderScript = "node:internal/modules/cjs/loader"

const isWindows = runtime.GOOS == "windows"

func init() {
	builtin.RegisterInternal("internal/modules/cjs/loader", func(r *js.Runtime, module js.Value) error {
		m, err := modOf(r)
		if err != nil {
			return err
		}
		return r.Unscoped(func() error { return m.loaderLoad(module) })
	})
}

// cjsMod is internal/modules/cjs/loader, the CommonJS loader. What node keeps in the module's
// variables is here; Module, its prototype, caches and extensions, and what the loader calls through
// them, are JS values a program may patch, read and called through their properties as node's code
// does.
type cjsMod struct {
	m            *mod
	r            *js.Runtime
	f            *frames
	debug, timer *builtin.Debug

	prim, process, fs, path, util js.Value
	builtinModule                 js.Value // realm's BuiltinModule
	pjson                         js.Value // internal/modules/package_json_reader
	internalModuleStat, fsBinding js.Value
	assert                        js.Value
	pathToFileURL, fileURLToPath  js.Value
	isURL                         js.Value
	compileForCJS, containsESM    js.Value // contextify's compileFunctionForCJSLoader, containsModuleSyntax
	safeGetenv                    js.Value
	moduleFacade, kEvaluated      js.Value // module_wrap's createRequiredModuleFacade, kEvaluated
	isInsideNodeModules           js.Value
	dynamicImportDefault          js.Value // vm_dynamic_import_default_internal
	emitExperimentalWarning       js.Value
	isUnderNodeModules            js.Value
	stripTSModuleTypes            js.Value

	// internal/modules/helpers' functions
	toRealPath, getCjsConditions, initCjsConditions, loadBuiltinModule js.Value
	makeRequireFunction, setStartedCJS, stripBOM                       js.Value
	// internal/modules/customization_hooks'
	toURL, toFilename, loadHooks, resolveHooks, loadWithHooks, resolveWithHooks, registerHooks js.Value

	// the module's private symbols and symbols
	kModuleSource, kModuleExportNames, kModuleCircularVisited, kModuleExport, kModuleParent js.Value
	kIsMain, kIsCachedByESMLoader, kRequiredModule, kIsExecuting, kURL, kFormat             js.Value

	module, proto js.Value // Module, Module.prototype

	// the functions it defines, for their frames and identity
	loadFn, resolveFilenameFn, findPathFn, nodeModulePathsFn, resolveLookupPathsFn js.Value
	createRequireFn, initPathsFn, preloadFn, syncFn                                js.Value
	protoLoadFn, protoRequireFn, protoCompileFn                                    js.Value
	loadMTSFn, loadCTSFn, loadTSFn, loadJSFn, loadJSONFn, loadNodeFn               js.Value
	initializeFn, findExtFn, resolveForCJSFn, loadSourceFn, wrapSafeFn, wrapLoadFn js.Value
	statFn                                                                         js.Value // stat, _stat's first value

	stat, readPackage, readPackageDefault js.Value // _stat and _readPackage
	patched                               bool
	wrap, wrapper                         js.Value              // Module.wrap and Module.wrapper
	modulePaths                           js.Value              // an array, _resolveLookupPaths' own
	relativeResolveCache                  map[string]js.PropKey // a filename by parent path and request, as a key of Module._cache
	requireDepth                          int
	isPreloading                          bool
	statCache                             map[string]float64 // node's statCache, nil outside a top-level require
	requireModuleWarningMode              js.Value
	reportRequired                        int // shouldReportRequiredModules(): 0 unread, 1 false, 2 true
	onRequire                             js.Value
	startTimer, endTimer                  js.Value
	circularProxy                         js.Value
	safeMap, includes                     js.Value

	defaultLoadT, defaultResolveT *js.FunctionTemplate

	kID, kPath, kExports, kFilename, kLoaded, kChildren, kPaths js.PropKey
	kCache, kPathCache, kExtensions, kRequire, kLoad, kCompile  js.PropKey
	kTraceSync, kUnderLoad, kParentFilename                     js.PropKey
}

// loaderLoad runs the module: as node's, it sets module.exports first, for the modules it requires
// that require it back.
func (m *mod) loaderLoad(module js.Value) error {
	r := m.r
	l := &cjsMod{m: m, r: r, f: newFrames(r, loaderScript), debug: builtin.Debuglog(r, "module"),
		timer: builtin.Debuglog(r, "module_timer"), relativeResolveCache: map[string]js.PropKey{}}
	m.cjs = l
	if err := l.keys(); err != nil {
		return err
	}
	if err := l.symbols(); err != nil {
		return err
	}
	if err := l.functions(); err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, e := range []struct {
		name string
		v    js.Value
	}{
		{"kModuleSource", l.kModuleSource}, {"kModuleExport", l.kModuleExport},
		{"kModuleExportNames", l.kModuleExportNames}, {"kModuleCircularVisited", l.kModuleCircularVisited},
		{"initializeCJS", l.initializeFn}, {"Module", l.module},
		{"findLongestRegisteredExtension", l.findExtFn}, {"resolveForCJSWithHooks", l.resolveForCJSFn},
		{"loadSourceForCJSWithHooks", l.loadSourceFn}, {"wrapSafe", l.wrapSafeFn}, {"wrapModuleLoad", l.wrapLoadFn},
		{"kIsMainSymbol", l.kIsMain}, {"kIsCachedByESMLoader", l.kIsCachedByESMLoader},
		{"kRequiredModuleSymbol", l.kRequiredModule}, {"kIsExecuting", l.kIsExecuting},
	} {
		if err := exports.Set(e.name, e.v); err != nil {
			return err
		}
	}
	if err := module.Set("exports", exports); err != nil {
		return err
	}
	if err := l.deps(); err != nil {
		return err
	}
	return l.statics()
}

func (l *cjsMod) keys() error {
	for _, k := range []struct {
		dst  *js.PropKey
		name string
	}{
		{&l.kID, "id"}, {&l.kPath, "path"}, {&l.kExports, "exports"}, {&l.kFilename, "filename"},
		{&l.kLoaded, "loaded"}, {&l.kChildren, "children"}, {&l.kPaths, "paths"}, {&l.kCache, "_cache"},
		{&l.kPathCache, "_pathCache"}, {&l.kExtensions, "_extensions"}, {&l.kRequire, "require"},
		{&l.kLoad, "load"}, {&l.kCompile, "_compile"}, {&l.kTraceSync, "traceSync"}, {&l.kUnderLoad, "_load"},
		{&l.kParentFilename, "parentFilename"},
	} {
		var err error
		if *k.dst, err = l.r.PropKey(k.name); err != nil {
			return err
		}
	}
	return nil
}

// symbols are util's private symbols the module keeps on a Module, and its own symbols.
func (l *cjsMod) symbols() error {
	r := l.r
	util, err := builtin.Binding(r, "util")
	if err != nil {
		return err
	}
	private, err := util.Get("privateSymbols")
	if err != nil {
		return err
	}
	for _, s := range []struct {
		dst  *js.Value
		name string
	}{
		{&l.kModuleSource, "module_source_private_symbol"},
		{&l.kModuleExportNames, "module_export_names_private_symbol"},
		{&l.kModuleCircularVisited, "module_circular_visited_private_symbol"},
		{&l.kModuleExport, "module_export_private_symbol"},
		{&l.kModuleParent, "module_parent_private_symbol"},
	} {
		if *s.dst, err = private.Get(s.name); err != nil {
			return err
		}
	}
	if l.isInsideNodeModules, err = util.Get("isInsideNodeModules"); err != nil {
		return err
	}
	for _, s := range []struct {
		dst  *js.Value
		name string
	}{
		{&l.kIsMain, "kIsMainSymbol"}, {&l.kIsCachedByESMLoader, "kIsCachedByESMLoader"},
		{&l.kRequiredModule, "kRequiredModuleSymbol"}, {&l.kIsExecuting, "kIsExecuting"},
		{&l.kURL, "kURL"}, {&l.kFormat, "kFormat"},
	} {
		if *s.dst, err = r.NewSymbol(s.name); err != nil {
			return err
		}
	}
	return nil
}

// functions makes Module and the functions the module defines, before its requires, as node's are
// hoisted.
func (l *cjsMod) functions() error {
	r := l.r
	var err error
	if l.module, err = r.NewScopedConstructor("Module", l.moduleCall); err != nil {
		return err
	}
	if l.proto, err = l.module.Get("prototype"); err != nil {
		return err
	}
	// V8 names a module by its map's constructor, Module, past the accessor node puts at
	// Module.prototype.constructor.
	if err := r.SetClassName(l.proto, "Module"); err != nil {
		return err
	}
	for _, f := range []struct {
		dst    *js.Value
		name   string
		length int
		fn     js.Func
	}{
		{&l.initializeFn, "initializeCJS", 0, l.initializeCJS},
		{&l.findExtFn, "findLongestRegisteredExtension", 1, l.findLongestRegisteredExtensionCall},
		{&l.resolveForCJSFn, "resolveForCJSWithHooks", 3, l.resolveForCJSWithHooksCall},
		{&l.loadSourceFn, "loadSource", 3, l.loadSourceCall},
		{&l.wrapSafeFn, "wrapSafe", 4, l.wrapSafeCall},
		{&l.wrapLoadFn, "wrapModuleLoad", 3, l.wrapModuleLoadCall},
		{&l.statFn, "stat", 1, l.statCall},
		{&l.createRequireFn, "createRequire", 1, l.createRequire},
		{&l.syncFn, "syncBuiltinESMExports", 0, l.syncBuiltinESMExports},
		{&l.findPathFn, "", 3, l.findPath},
		{&l.nodeModulePathsFn, "", 1, l.nodeModulePaths},
		{&l.resolveLookupPathsFn, "", 2, l.resolveLookupPaths},
		{&l.loadFn, "", 3, l.load},
		{&l.resolveFilenameFn, "", 4, l.resolveFilename},
		{&l.initPathsFn, "", 0, l.initPaths},
		{&l.preloadFn, "", 1, l.preloadModules},
		{&l.protoLoadFn, "", 1, l.protoLoad},
		{&l.protoRequireFn, "", 1, l.protoRequire},
		{&l.protoCompileFn, "", 3, l.protoCompile},
		{&l.loadMTSFn, "loadMTS", 2, l.loadMTS},
		{&l.loadCTSFn, "loadCTS", 2, l.loadCTS},
		{&l.loadTSFn, "loadTS", 2, l.loadTS},
	} {
		if *f.dst, err = goutil.ScopedFunction(r, f.name, f.length, f.fn); err != nil {
			return err
		}
	}
	l.stat = l.statFn
	if l.defaultLoadT, err = r.NewConstructorTemplate("defaultLoad", 2, l.defaultLoad); err != nil {
		return err
	}
	l.defaultResolveT, err = r.NewConstructorTemplate("defaultResolve", 2, l.defaultResolve)
	return err
}

// deps takes what node's module takes from the modules it requires, and the bindings it uses.
func (l *cjsMod) deps() error {
	r := l.r
	var err error
	if l.prim, err = builtin.Primordials(r); err != nil {
		return err
	}
	if l.safeMap, err = l.prim.Get("SafeMap"); err != nil {
		return err
	}
	if l.includes, err = l.prim.Get("ArrayPrototypeIncludes"); err != nil {
		return err
	}
	realm, err := builtin.Require(r, "internal/bootstrap/realm")
	if err != nil {
		return err
	}
	if l.builtinModule, err = realm.Get("BuiltinModule"); err != nil {
		return err
	}
	if l.process, err = require.Require(r, "process"); err != nil {
		return err
	}
	l.path = l.m.path.Module()
	type from struct {
		dst  *js.Value
		name string
	}
	for _, d := range []struct {
		id    string
		names []from
	}{
		{"internal/url", []from{{&l.pathToFileURL, "pathToFileURL"}, {&l.fileURLToPath, "fileURLToPath"}, {&l.isURL, "isURL"}}},
		{"internal/util", []from{{&l.emitExperimentalWarning, "emitExperimentalWarning"}, {&l.isUnderNodeModules, "isUnderNodeModules"}}},
		{"internal/assert", nil},
		{"fs", nil},
		{"internal/modules/helpers", []from{{&l.getCjsConditions, "getCjsConditions"}, {&l.initCjsConditions, "initializeCjsConditions"},
			{&l.loadBuiltinModule, "loadBuiltinModule"}, {&l.makeRequireFunction, "makeRequireFunction"},
			{&l.setStartedCJS, "setHasStartedUserCJSExecution"}, {&l.stripBOM, "stripBOM"}, {&l.toRealPath, "toRealPath"}}},
		{"internal/modules/customization_hooks", []from{{&l.toURL, "convertCJSFilenameToURL"}, {&l.toFilename, "convertURLToCJSFilename"},
			{&l.loadHooks, "loadHooks"}, {&l.loadWithHooks, "loadWithHooks"}, {&l.registerHooks, "registerHooks"},
			{&l.resolveHooks, "resolveHooks"}, {&l.resolveWithHooks, "resolveWithHooks"}}},
		{"internal/modules/typescript", []from{{&l.stripTSModuleTypes, "stripTypeScriptModuleTypes"}}},
		{"internal/modules/package_json_reader", []from{{&l.readPackageDefault, "readPackage"}}},
	} {
		v, err := builtin.Require(r, d.id)
		if err != nil {
			return err
		}
		switch d.id {
		case "internal/assert":
			l.assert = v
		case "fs":
			l.fs = v
		case "internal/util":
			l.util = v
		case "internal/modules/package_json_reader":
			l.pjson = v
		}
		for _, n := range d.names {
			if *n.dst, err = v.Get(n.name); err != nil {
				return err
			}
		}
	}
	l.readPackage = l.readPackageDefault
	for _, b := range []struct {
		binding string
		names   []from
	}{
		{"module_wrap", []from{{&l.kEvaluated, "kEvaluated"}, {&l.moduleFacade, "createRequiredModuleFacade"}}},
		{"contextify", []from{{&l.containsESM, "containsModuleSyntax"}, {&l.compileForCJS, "compileFunctionForCJSLoader"}}},
		{"fs", []from{{&l.internalModuleStat, "internalModuleStat"}}},
		{"credentials", []from{{&l.safeGetenv, "safeGetenv"}}},
		{"symbols", []from{{&l.dynamicImportDefault, "vm_dynamic_import_default_internal"}}},
	} {
		v, err := builtin.Binding(r, b.binding)
		if err != nil {
			return err
		}
		if b.binding == "fs" {
			l.fsBinding = v
		}
		for _, n := range b.names {
			if *n.dst, err = v.Get(n.name); err != nil {
				return err
			}
		}
	}
	return nil
}

// statics gives Module, its prototype and BuiltinModule's what node's module defines on them, in
// its order.
func (l *cjsMod) statics() error {
	r := l.r
	method := func(name string, length int, fn js.Func) (js.Value, error) {
		return r.NewScopedMethod(name, length, fn)
	}
	statGet, err := method("get", 0, func(js.FunctionCall) (js.Value, error) { return l.stat, nil })
	if err != nil {
		return err
	}
	statSet, err := method("set", 1, func(c js.FunctionCall) (js.Value, error) {
		return l.experimentalSet("Module._stat", 271, &l.stat, c)
	})
	if err != nil {
		return err
	}
	if err := l.module.DefineAccessorProperty("_stat", statGet, statSet, false, true); err != nil {
		return err
	}
	for _, name := range []string{"_cache", "_pathCache", "_extensions"} {
		o, err := r.NewObjectWithPrototype(l.m.null)
		if err != nil {
			return err
		}
		if err := l.module.Set(name, o); err != nil {
			return err
		}
	}
	if l.modulePaths, err = r.NewArray(); err != nil {
		return err
	}
	globalPaths, err := r.NewArray()
	if err != nil {
		return err
	}
	if err := l.module.Set("globalPaths", globalPaths); err != nil {
		return err
	}
	if err := l.wrappers(); err != nil {
		return err
	}
	preloading, err := method("get", 0, func(js.FunctionCall) (js.Value, error) { return r.ToValue(l.isPreloading) })
	if err != nil {
		return err
	}
	builtinProto, err := l.builtinModule.Get("prototype")
	if err != nil {
		return err
	}
	for _, o := range []js.Value{l.proto, builtinProto} {
		if err := o.DefineAccessorProperty("isPreloading", preloading, js.Value{}, false, false); err != nil {
			return err
		}
	}
	if err := l.parentAccessor(); err != nil {
		return err
	}
	debuglog, err := builtin.Require(r, "internal/util/debuglog")
	if err != nil {
		return err
	}
	debug, err := l.method(debuglog, "debuglog", l.str("module"))
	if err != nil {
		return err
	}
	deprecated, err := l.method(l.util, "pendingDeprecate", debug, l.str("Module._debug is deprecated."), l.str("DEP0077"))
	if err != nil {
		return err
	}
	if err := l.module.Set("_debug", deprecated); err != nil {
		return err
	}
	isBuiltin, err := l.builtinModule.Get("isBuiltin")
	if err != nil {
		return err
	}
	if err := l.module.Set("isBuiltin", isBuiltin); err != nil {
		return err
	}
	readGet, err := method("get", 0, func(js.FunctionCall) (js.Value, error) { return l.readPackage, nil })
	if err != nil {
		return err
	}
	readSet, err := method("set", 1, func(c js.FunctionCall) (js.Value, error) {
		return l.experimentalSet("Module._readPackage", 486, &l.readPackage, c)
	})
	if err != nil {
		return err
	}
	if err := l.module.DefineAccessorProperty("_readPackage", readGet, readSet, false, true); err != nil {
		return err
	}
	for _, s := range []struct {
		name string
		v    js.Value
	}{
		{"_findPath", l.findPathFn}, {"_nodeModulePaths", l.nodeModulePathsFn},
		{"_resolveLookupPaths", l.resolveLookupPathsFn}, {"_load", l.loadFn}, {"_resolveFilename", l.resolveFilenameFn},
	} {
		if err := l.module.Set(s.name, s.v); err != nil {
			return err
		}
	}
	for _, p := range []struct {
		name string
		v    js.Value
	}{{"load", l.protoLoadFn}, {"require", l.protoRequireFn}, {"_compile", l.protoCompileFn}} {
		if err := l.proto.Set(p.name, p.v); err != nil {
			return err
		}
	}
	if err := l.extensionHandlers(); err != nil {
		return err
	}
	if l.circularProxy, err = l.newCircularProxy(); err != nil {
		return err
	}
	for _, s := range []struct {
		name string
		v    js.Value
	}{
		{"createRequire", l.createRequireFn}, {"_initPaths", l.initPathsFn}, {"_preloadModules", l.preloadFn},
		{"syncBuiltinESMExports", l.syncFn},
	} {
		if err := l.module.Set(s.name, s.v); err != nil {
			return err
		}
	}
	ctor, err := goutil.ScopedFunction(r, "get", 0, func(js.FunctionCall) (js.Value, error) { return l.module, nil })
	if err != nil {
		return err
	}
	if err := l.proto.DefineAccessorProperty("constructor", ctor, js.Value{}, false, false); err != nil {
		return err
	}
	if err := l.module.Set("Module", l.module); err != nil {
		return err
	}
	return l.module.Set("registerHooks", l.registerHooks)
}

// experimentalSet is the setter of Module._stat or Module._readPackage: the experimental warning,
// then the new value.
func (l *cjsMod) experimentalSet(feature string, line int, dst *js.Value, c js.FunctionCall) (js.Value, error) {
	return js.Value{}, l.f.Method("set", line-1, 3, c.This, js.Value{}, func() error {
		l.f.At("set", line, 5)
		if _, err := l.r.Call(l.emitExperimentalWarning, js.Value{}, l.str(feature)); err != nil {
			return err
		}
		*dst = c.Argument(0).Keep()
		return nil
	})
}

// wrappers are Module.wrap and Module.wrapper: accessors whose setters, and a set or define on the
// wrapper array through its proxy, make the loader compile through Module.wrap.
func (l *cjsMod) wrappers() error {
	r := l.r
	var err error
	if l.wrap, err = goutil.ScopedFunction(r, "wrap", 1, l.wrapCall); err != nil {
		return err
	}
	head, tail := l.str("(function (exports, require, module, __filename, __dirname) { "), l.str("\n});")
	wrapper, err := r.NewArray(head, tail)
	if err != nil {
		return err
	}
	handler, err := r.NewObjectWithPrototype(l.m.null)
	if err != nil {
		return err
	}
	reflectSet, err := l.prim.Get("ReflectSet")
	if err != nil {
		return err
	}
	define, err := l.prim.Get("ObjectDefineProperty")
	if err != nil {
		return err
	}
	for _, t := range []struct {
		name   string
		length int
		line   int
		fn     js.Value
	}{{"set", 4, 359, reflectSet}, {"defineProperty", 3, 364, define}} {
		trap, err := r.NewScopedMethod(t.name, t.length, func(c js.FunctionCall) (js.Value, error) {
			var out js.Value
			err := l.f.Method(t.name, t.line, 12, c.This, js.Value{}, func() (err error) {
				l.patched = true
				out, err = r.Call(t.fn, js.Value{}, c.Arguments...)
				return err
			})
			return out, err
		})
		if err != nil {
			return err
		}
		if err := handler.Set(t.name, trap); err != nil {
			return err
		}
	}
	proxy, err := l.prim.Get("Proxy")
	if err != nil {
		return err
	}
	if l.wrapper, err = r.New(proxy, wrapper, handler); err != nil {
		return err
	}
	for _, a := range []struct {
		name string
		dst  *js.Value
	}{{"wrap", &l.wrap}, {"wrapper", &l.wrapper}} {
		get, err := r.NewScopedMethod("get", 0, func(js.FunctionCall) (js.Value, error) { return *a.dst, nil })
		if err != nil {
			return err
		}
		set, err := r.NewScopedMethod("set", 1, func(c js.FunctionCall) (js.Value, error) {
			l.patched = true
			*a.dst = c.Argument(0).Keep()
			return js.Value{}, nil
		})
		if err != nil {
			return err
		}
		if err := l.module.DefineAccessorProperty(a.name, get, set, false, false); err != nil {
			return err
		}
	}
	return nil
}

// wrapCall is the first Module.wrap(script): Module.wrapper[0] + script + Module.wrapper[1].
func (l *cjsMod) wrapCall(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	err := l.f.Method("wrap", 346, 17, c.This, js.Value{}, func() error {
		w, err := l.module.Get("wrapper")
		if err != nil {
			return err
		}
		l.f.At("wrap", 346, 24)
		head, err := goutil.Get(l.r, w, l.num(0))
		if err != nil {
			return err
		}
		if out, err = goutil.Add(l.r, head, c.Argument(0)); err != nil {
			return err
		}
		l.f.At("wrap", 346, 46)
		if w, err = l.module.Get("wrapper"); err != nil {
			return err
		}
		l.f.At("wrap", 346, 53)
		tail, err := goutil.Get(l.r, w, l.num(1))
		if err != nil {
			return err
		}
		out, err = goutil.Add(l.r, out, tail)
		return err
	})
	return out, err
}

// parentAccessor is Module.prototype.parent, its getter and setter of this[kModuleParent] deprecated
// (DEP0144, pending).
func (l *cjsMod) parentAccessor() error {
	r := l.r
	get, err := goutil.ScopedFunction(r, "getModuleParent", 0, func(c js.FunctionCall) (js.Value, error) {
		var out js.Value
		err := l.f.Method("getModuleParent", 401, 14, c.This, js.Value{}, func() (err error) {
			out, err = goutil.Get(r, c.This, l.kModuleParent)
			return err
		})
		return out, err
	})
	if err != nil {
		return err
	}
	set, err := goutil.ScopedFunction(r, "setModuleParent", 1, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, l.f.Method("setModuleParent", 410, 23, c.This, js.Value{}, func() error {
			return goutil.Set(r, c.This, l.kModuleParent, c.Argument(0))
		})
	})
	if err != nil {
		return err
	}
	msg := l.str("module.parent is deprecated due to accuracy issues. Please use require.main to find program entry point instead.")
	code := l.str("DEP0144")
	if get, err = l.method(l.util, "pendingDeprecate", get, msg, code); err != nil {
		return err
	}
	if set, err = l.method(l.util, "pendingDeprecate", set, msg, code); err != nil {
		return err
	}
	return l.proto.DefineAccessorProperty("parent", get, set, false, false)
}

// moduleCall is Module(id, parent), id the empty string by default: a module's id, path, exports,
// parent, filename, loaded and children, it among its parent's children.
func (l *cjsMod) moduleCall(c js.FunctionCall) (js.Value, error) {
	r := l.r
	this := c.This
	construct := !c.NewTarget.IsUndefined()
	at := l.f.At
	if construct {
		at = l.f.ConstructAt
	}
	body := func() error {
		id := c.Argument(0)
		if id.IsUndefined() {
			id = l.str("")
		}
		if err := l.set(this, l.kID, id); err != nil {
			return err
		}
		at("Module", 319, 20)
		dir, err := l.dirname(id)
		if err != nil {
			return err
		}
		at("Module", 319, 13)
		if err := l.set(this, l.kPath, dir); err != nil {
			return err
		}
		exports, err := r.NewObject()
		if err != nil {
			return err
		}
		at("Module", 320, 3)
		if err := this.DefineDataProperty("exports", exports, true, true, true); err != nil {
			return err
		}
		parent := c.Argument(1)
		at("Module", 321, 23)
		if err := this.SetKeyValue(l.kModuleParent, parent); err != nil {
			return err
		}
		at("Module", 322, 3)
		if err := l.updateChildren(parent, this, false); err != nil {
			return err
		}
		for _, p := range []struct {
			k    js.PropKey
			col  int
			line int
			v    js.Value
		}{{l.kFilename, 17, 323, l.m.null}, {l.kLoaded, 15, 324, l.bool(false)}} {
			at("Module", p.line, p.col)
			if err := l.set(this, p.k, p.v); err != nil {
				return err
			}
		}
		children, err := r.NewArray()
		if err != nil {
			return err
		}
		at("Module", 325, 17)
		return l.set(this, l.kChildren, children)
	}
	if construct {
		return js.Value{}, l.f.Construct("Module", 318, 11, this, body)
	}
	return js.Value{}, l.f.Method("Module", 318, 11, this, l.module, body)
}

// newModule is new Module(id, parent).
func (l *cjsMod) newModule(id, parent js.Value) (js.Value, error) {
	return l.r.New(l.module, id, parent)
}

// initializeCJS prepares the loader for CommonJS code, before any runs: Module.builtinModules,
// the conditions, the global paths, Module.runMain and the TypeScript extensions.
func (l *cjsMod) initializeCJS(c js.FunctionCall) (js.Value, error) {
	const fn = "initializeCJS"
	return l.call(fn, 442, 55, c, l.initializeFn, func() (js.Value, error) {
		r := l.r
		modules, err := l.method(l.builtinModule, "getAllBuiltinModuleIds")
		if err != nil {
			return js.Value{}, err
		}
		l.f.At(fn, 442, 39)
		if err := l.module.Set("builtinModules", modules); err != nil {
			return js.Value{}, err
		}
		if on, _ := builtin.OptionValue("--experimental-quic").(bool); !on {
			l.f.At(fn, 444, 23)
			notQuic, err := r.NewScopedFunction("", func(c js.FunctionCall) (js.Value, error) {
				return l.bool(c.Argument(0).String() != "node:quic" || !c.Argument(0).IsString()), nil
			})
			if err != nil {
				return js.Value{}, err
			}
			if modules, err = l.method(modules, "filter", notQuic); err != nil {
				return js.Value{}, err
			}
		}
		l.f.At(fn, 446, 27)
		if modules, err = l.primordial("ObjectFreeze", modules); err != nil {
			return js.Value{}, err
		}
		l.f.At(fn, 446, 25)
		if err := l.module.Set("builtinModules", modules); err != nil {
			return js.Value{}, err
		}
		l.f.At(fn, 448, 3)
		if _, err := r.Call(l.initCjsConditions, js.Value{}); err != nil {
			return js.Value{}, err
		}
		options, err := builtin.Require(r, "internal/options")
		if err != nil {
			return js.Value{}, err
		}
		l.f.At(fn, 450, 8)
		embedder, err := l.method(options, "getEmbedderOptions")
		if err != nil {
			return js.Value{}, err
		}
		l.f.At(fn, 450, 29)
		noGlobal, err := goutil.Get(r, embedder, l.str("noGlobalSearchPaths"))
		if err != nil {
			return js.Value{}, err
		}
		if !noGlobal.ToBoolean() {
			l.f.At(fn, 451, 12)
			if _, err := l.method(l.module, "_initPaths"); err != nil {
				return js.Value{}, err
			}
		}
		l.f.At(fn, 456, 5)
		runMain, err := builtin.Require(r, "internal/modules/run_main")
		if err != nil {
			return js.Value{}, err
		}
		l.f.At(fn, 456, 42)
		entry, err := runMain.Get("executeUserEntryPoint")
		if err != nil {
			return js.Value{}, err
		}
		l.f.At(fn, 455, 18)
		if err := l.module.Set("runMain", entry); err != nil {
			return js.Value{}, err
		}
		ts, _ := builtin.OptionValue("--experimental-strip-types").(bool)
		requireModule, _ := builtin.OptionValue("--experimental-require-module").(bool)
		for _, e := range []struct {
			on        bool
			ext       string
			line, col int
			fn        js.Value
		}{{ts, ".cts", 460, 32, l.loadCTSFn}, {ts, ".ts", 461, 31, l.loadTSFn}, {ts && requireModule, ".mts", 465, 34, l.loadMTSFn}} {
			if !e.on {
				continue
			}
			exts, err := l.module.GetProp(l.kExtensions)
			if err != nil {
				return js.Value{}, err
			}
			l.f.At(fn, e.line, e.col)
			if err := goutil.Set(r, exts, l.str(e.ext), e.fn); err != nil {
				return js.Value{}, err
			}
		}
		return js.Value{}, nil
	})
}

// createRequire is module.createRequire(filename): the require of a module at filename, a file URL
// or an absolute path (a directory with a trailing separator).
func (l *cjsMod) createRequire(c js.FunctionCall) (js.Value, error) {
	const fn = "createRequire"
	return l.call(fn, 1961, 7, c, l.createRequireFn, func() (js.Value, error) {
		r := l.r
		filename := c.Argument(0)
		isURL, err := r.Call(l.isURL, js.Value{}, filename)
		if err != nil {
			return js.Value{}, err
		}
		reason := "must be a file URL object, file URL string, or absolute path string"
		var filepath string
		switch {
		case isURL.ToBoolean() || filename.IsString() && !l.m.path.IsAbsolute(filename.String()):
			l.f.At(fn, 1964, 18)
			p, err := r.Call(l.fileURLToPath, js.Value{}, filename)
			if err != nil {
				if _, ok := thrown(err); !ok {
					return js.Value{}, err
				}
				l.f.At(fn, 1966, 13)
				return js.Value{}, nerrors.ThrowNew(r, "", "ERR_INVALID_ARG_VALUE", "filename", filename, reason)
			}
			filepath = p.String()
		case !filename.IsString():
			l.f.At(fn, 1970, 11)
			return js.Value{}, nerrors.ThrowNew(r, "", "ERR_INVALID_ARG_VALUE", "filename", filename, reason)
		default:
			filepath = filename.String()
		}
		l.f.At(fn, 1974, 10)
		return l.createRequireFromPath(filepath)
	})
}

// createRequireFromPath is the require of a module at filename, or at noop.js in it for a directory.
func (l *cjsMod) createRequireFromPath(filename string) (js.Value, error) {
	const fn = "createRequireFromPath"
	return l.in(fn, 1942, 13, func() (js.Value, error) {
		proxyPath := filename
		if len(filename) > 0 && (filename[len(filename)-1] == '/' || isWindows && filename[len(filename)-1] == '\\') {
			proxyPath = l.m.path.Join(filename, "noop.js")
		}
		p := l.str(proxyPath)
		m, err := l.newModule(p, js.Value{})
		if err != nil {
			return js.Value{}, err
		}
		l.f.At(fn, 1943, 14)
		if err := m.SetProp(l.kFilename, p); err != nil {
			return js.Value{}, err
		}
		dir, err := m.GetProp(l.kPath)
		if err != nil {
			return js.Value{}, err
		}
		l.f.At(fn, 1945, 20)
		paths, err := l.method(l.module, "_nodeModulePaths", dir)
		if err != nil {
			return js.Value{}, err
		}
		l.f.At(fn, 1945, 11)
		if err := m.SetProp(l.kPaths, paths); err != nil {
			return js.Value{}, err
		}
		l.f.At(fn, 1946, 10)
		return l.r.Call(l.makeRequireFunction, js.Value{}, m, l.m.null)
	})
}

// initPaths is Module._initPaths(): the global search paths, NODE_PATH's, then ~/.node_modules,
// ~/.node_libraries and $PREFIX/lib/node, as modulePaths and a copy in Module.globalPaths.
func (l *cjsMod) initPaths(c js.FunctionCall) (js.Value, error) {
	const fn = "" // Module._initPaths, anonymous
	return l.call(fn, 1998, 57, c, l.initPathsFn, func() (js.Value, error) {
		r := l.r
		var home, nodePath js.Value
		var err error
		if isWindows {
			l.f.At(fn, 1998, 39)
			env, err := l.process.Get("env")
			if err != nil {
				return js.Value{}, err
			}
			if home, err = goutil.Get(r, env, l.str("USERPROFILE")); err != nil {
				return js.Value{}, err
			}
			l.f.At(fn, 1999, 40)
			if env, err = l.process.Get("env"); err != nil {
				return js.Value{}, err
			}
			if nodePath, err = goutil.Get(r, env, l.str("NODE_PATH")); err != nil {
				return js.Value{}, err
			}
		} else {
			if home, err = r.Call(l.safeGetenv, js.Value{}, l.str("HOME")); err != nil {
				return js.Value{}, err
			}
			l.f.At(fn, 1999, 56)
			if nodePath, err = r.Call(l.safeGetenv, js.Value{}, l.str("NODE_PATH")); err != nil {
				return js.Value{}, err
			}
		}
		execPath, err := l.process.Get("execPath")
		if err != nil {
			return js.Value{}, err
		}
		var prefix string
		if isWindows {
			l.f.At(fn, 2004, 10)
			prefix, err = l.m.path.ResolveValue(l.path, execPath, "..")
		} else {
			l.f.At(fn, 2005, 10)
			prefix, err = l.m.path.ResolveValue(l.path, execPath, "..", "..")
		}
		if err != nil {
			return js.Value{}, err
		}
		lib, err := l.m.path.Resolve(prefix, "lib", "node")
		if err != nil {
			return js.Value{}, err
		}
		paths := []js.Value{l.str(lib)}
		if home.ToBoolean() {
			for i, d := range []string{".node_libraries", ".node_modules"} {
				l.f.At(fn, 2010+i, 39)
				p, err := l.m.path.ResolveValue(l.path, home, d)
				if err != nil {
					return js.Value{}, err
				}
				paths = append([]js.Value{l.str(p)}, paths...)
			}
		}
		if nodePath.ToBoolean() {
			l.f.At(fn, 2016, 7)
			delimiter, err := l.path.Get("delimiter")
			if err != nil {
				return js.Value{}, err
			}
			parts, err := l.primordial("StringPrototypeSplit", nodePath, delimiter)
			if err != nil {
				return js.Value{}, err
			}
			n, err := parts.Length()
			if err != nil {
				return js.Value{}, err
			}
			var keep []js.Value
			for i := int64(0); i < n; i++ {
				p, err := parts.GetIndex(i)
				if err != nil {
					return js.Value{}, err
				}
				if p.ToBoolean() {
					keep = append(keep, p)
				}
			}
			paths = append(keep, paths...)
		}
		modulePaths, err := r.NewArray(paths...)
		if err != nil {
			return js.Value{}, err
		}
		l.modulePaths = modulePaths.Keep()
		global, err := r.NewArray(paths...)
		if err != nil {
			return js.Value{}, err
		}
		l.f.At(fn, 2024, 22)
		return js.Value{}, l.module.Set("globalPaths", global)
	})
}

// preloadModules is Module._preloadModules(requests): each of --require's modules, required by a
// module internal/preload deemed in the working directory.
func (l *cjsMod) preloadModules(c js.FunctionCall) (js.Value, error) {
	const fn = "" // Module._preloadModules, anonymous
	return l.call(fn, 2032, 8, c, l.preloadFn, func() (js.Value, error) {
		r := l.r
		requests := c.Argument(0)
		if !requests.IsArray() {
			return js.Value{}, nil
		}
		l.isPreloading = true
		l.f.At(fn, 2039, 18)
		parent, err := l.newModule(l.str("internal/preload"), l.m.null)
		if err != nil {
			return js.Value{}, err
		}
		l.f.At(fn, 2041, 52)
		cwd, err := l.method(l.process, "cwd")
		if err == nil {
			l.f.At(fn, 2041, 27)
			var paths js.Value
			if paths, err = l.method(l.module, "_nodeModulePaths", cwd); err == nil {
				l.f.At(fn, 2041, 18)
				err = parent.SetProp(l.kPaths, paths)
			}
		}
		if err != nil {
			e, ok := thrown(err)
			if !ok {
				return js.Value{}, err
			}
			l.f.At(fn, 2043, 11)
			code, gerr := goutil.Get(r, e, l.str("code"))
			if gerr != nil {
				return js.Value{}, gerr
			}
			if code.String() != "ENOENT" || !code.IsString() {
				l.isPreloading = false
				return js.Value{}, err
			}
		}
		for n := int64(0); ; n++ {
			l.f.At(fn, 2048, 32)
			length, err := requests.Length()
			if err != nil {
				return js.Value{}, err
			}
			if n >= length {
				break
			}
			l.f.At(fn, 2049, 28)
			req, err := requests.GetIndex(n)
			if err != nil {
				return js.Value{}, err
			}
			l.f.At(fn, 2049, 12)
			if _, err := l.method(parent, "require", req); err != nil {
				return js.Value{}, err
			}
		}
		l.isPreloading = false
		return js.Value{}, nil
	})
}

// syncBuiltinESMExports is module.syncBuiltinESMExports(): each builtin's ES module exports updated
// from its CommonJS exports.
func (l *cjsMod) syncBuiltinESMExports(c js.FunctionCall) (js.Value, error) {
	const fn = "syncBuiltinESMExports"
	return l.call(fn, 2059, 39, c, l.syncFn, func() (js.Value, error) {
		r := l.r
		mods, err := l.builtinModule.Get("map")
		if err != nil {
			return js.Value{}, err
		}
		values, err := l.method(mods, "values")
		if err != nil {
			return js.Value{}, err
		}
		arrayFrom, err := l.prim.Get("ArrayFrom")
		if err != nil {
			return js.Value{}, err
		}
		list, err := r.Call(arrayFrom, js.Value{}, values)
		if err != nil {
			return js.Value{}, err
		}
		n, err := list.Length()
		if err != nil {
			return js.Value{}, err
		}
		for i := int64(0); i < n; i++ {
			mod, err := list.GetIndex(i)
			if err != nil {
				return js.Value{}, err
			}
			l.f.At(fn, 2060, 54)
			id, err := mod.Get("id")
			if err != nil {
				return js.Value{}, err
			}
			l.f.At(fn, 2060, 23)
			can, err := l.method(l.builtinModule, "canBeRequiredWithoutScheme", id)
			if err != nil {
				return js.Value{}, err
			}
			if can.ToBoolean() {
				l.f.At(fn, 2061, 11)
				if _, err := l.method(mod, "syncExports"); err != nil {
					return js.Value{}, err
				}
			}
		}
		return js.Value{}, nil
	})
}

// call runs fn in the frame of the function name, the JS function callee called on c.This, at
// line:col.
func (l *cjsMod) call(name string, line, col int, c js.FunctionCall, callee js.Value, fn func() (js.Value, error)) (js.Value, error) {
	var out js.Value
	err := l.f.Method(name, line, col, c.This, callee, func() (err error) {
		out, err = fn()
		return err
	})
	return out, err
}

// in runs fn in the frame of the module's function name, plainly called, at line:col.
func (l *cjsMod) in(name string, line, col int, fn func() (js.Value, error)) (js.Value, error) {
	var out js.Value
	err := l.f.In(name, line, col, func() (err error) {
		out, err = fn()
		return err
	})
	return out, err
}

// method is o[name](args...).
func (l *cjsMod) method(o js.Value, name string, args ...js.Value) (js.Value, error) {
	fn, err := goutil.Get(l.r, o, l.str(name))
	if err != nil {
		return js.Value{}, err
	}
	return l.r.Call(fn, o, args...)
}

// primordial calls primordials[name](args...).
func (l *cjsMod) primordial(name string, args ...js.Value) (js.Value, error) {
	fn, err := l.prim.Get(name)
	if err != nil {
		return js.Value{}, err
	}
	return l.r.Call(fn, js.Value{}, args...)
}

// get is o.k, strict: reading off undefined or null throws V8's TypeError.
func (l *cjsMod) get(o js.Value, k js.PropKey) (js.Value, error) {
	if o.IsObject() {
		return o.GetProp(k)
	}
	return goutil.Get(l.r, o, k.Value())
}

// set is strict o.k = v.
func (l *cjsMod) set(o js.Value, k js.PropKey, v js.Value) error {
	if o.IsObject() {
		return o.SetProp(k, v)
	}
	return goutil.Set(l.r, o, k.Value(), v)
}

func (l *cjsMod) str(s string) js.Value {
	v, _ := l.r.ToValue(s)
	return v
}

func (l *cjsMod) num(n float64) js.Value { return l.r.Number(n) }

func (l *cjsMod) bool(b bool) js.Value { return l.r.Bool(b) }

// dirname is path.dirname(p): in Go for a string, else path's own, which throws.
func (l *cjsMod) dirname(p js.Value) (js.Value, error) {
	if p.IsString() {
		return l.str(l.m.path.Dirname(p.String())), nil
	}
	return l.method(l.path, "dirname", p)
}

// assertion is node's assert(false, message...) of internal/assert, which throws.
func (l *cjsMod) assertion(msg ...js.Value) error {
	_, err := l.r.Call(l.assert, js.Value{}, append([]js.Value{l.bool(false)}, msg...)...)
	return err
}
