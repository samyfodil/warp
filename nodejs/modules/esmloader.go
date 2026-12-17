package modules

import (
	"strings"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
)

const esmLoaderScript = "node:internal/modules/esm/loader"

func init() { register("internal/modules/esm/loader", (*mod).esmLoaderExports) }

var (
	// loaderBrand is the brand of ModuleLoader's private methods.
	loaderBrand          = js.NewPrivate("ModuleLoader")
	loaderConditions     = js.NewPrivate("ModuleLoader#defaultConditions")
	loaderResolveCache   = js.NewPrivate("ModuleLoader#resolveCache")
	loaderCustomizations = js.NewPrivate("ModuleLoader#customizations")
)

// The frame names of the async arrows import and executeModuleJob hand onImport.tracePromise: V8
// infers it from the call and the object literal after the arrow.
const traceArrow = "onImport.tracePromise.__proto__"

// esmLoader is node's esm/loader: ModuleLoader, the loader of the ES modules import and require(esm)
// load, and CustomizedModuleLoader, which hands resolve and load to the hooks thread.
type esmLoader struct {
	m     *mod
	f     *frames
	debug *builtin.Debug

	// module variables
	hooksProxy, cascaded                                                js.Value
	defaultResolve, defaultLoad, defaultLoadSync, importMetaInitializer js.Value
	translatorsExports, moduleJobExports                                js.Value
	emittedLoaderFlagWarning                                            bool

	loaderClass, customizedClass js.Value
	// ModuleLoader's methods, the callees of their frames
	setCustomizationsFn, createModuleWrapFn, executeModuleJobFn, evalFn, forImportFn, forRequireInCJSFn js.Value
	importSyncFn, forRequireFn, translateForRequireFn, loadAndTranslateFn, importFn, registerFn         js.Value
	resolveFn, resolveSyncFn, defaultResolveFn, loadFn, validateFn, metaFn, forceFn                     js.Value
	// #resolveAndMaybeBlockOnLoaderThread and #loadAndMaybeBlockOnLoaderThread, which the hooks
	// chains are given bound, and the async arrows of import and executeModuleJob
	resolveOnThreadFn, loadOnThreadFn, importArrowFn, executeArrowFn js.Value
	createFn, getHooksProxyFn, cascadedFn, registerExportFn          js.Value

	requireBuiltin, process, onImport, assert, emptyObject                     js.Value
	getDefaultConditions, compileSourceTextModule, forceDefaultLoader          js.Value
	isURL, pathToFileURL, urlParse, urlToFilename                              js.Value
	moduleWrap, throwIfPromiseRejected, kEvaluated, kEvaluating, kInstantiated js.Value
	importedCJS, kRequiredModule, kIsExecuting                                 js.Value
	resolveHooks, loadHooks, resolveWithHooks, loadWithHooks                   js.Value
	jsonStringify, encodeURIComponent                                          js.Value
}

func (m *mod) esmLoaderExports() (js.Value, error) {
	l := &esmLoader{m: m, f: newFrames(m.r, esmLoaderScript), debug: builtin.Debuglog(m.r, "esm"),
		hooksProxy: m.undefined, cascaded: m.undefined}
	if err := l.setup(); err != nil {
		return js.Value{}, err
	}
	return m.object(js.Value{}, "createModuleLoader", l.createFn, "getHooksProxy", l.getHooksProxyFn,
		"getOrInitializeCascadedLoader", l.cascadedFn, "register", l.registerExportFn)
}

func (l *esmLoader) setup() error {
	r := l.m.r
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	if l.requireBuiltin, err = builtin.RequireBuiltin(r); err != nil {
		return err
	}
	mods := map[string]js.Value{}
	for _, id := range []string{"internal/modules/cjs/loader", "internal/assert", "internal/url",
		"internal/modules/esm/utils", "internal/modules/helpers", "internal/modules/customization_hooks",
		"diagnostics_channel"} {
		if mods[id], err = builtin.Require(r, id); err != nil {
			return err
		}
	}
	moduleWrap, err := builtin.Binding(r, "module_wrap")
	if err != nil {
		return err
	}
	symbols, err := builtin.Binding(r, "symbols")
	if err != nil {
		return err
	}
	if l.process, err = require.Require(r, "process"); err != nil {
		return err
	}
	l.assert, l.emptyObject = mods["internal/assert"], l.m.emptyObject
	for _, p := range []struct {
		dst  *js.Value
		from js.Value
		name string
	}{
		{&l.kRequiredModule, mods["internal/modules/cjs/loader"], "kRequiredModuleSymbol"},
		{&l.kIsExecuting, mods["internal/modules/cjs/loader"], "kIsExecuting"},
		{&l.importedCJS, symbols, "imported_cjs_symbol"},
		{&l.isURL, mods["internal/url"], "isURL"},
		{&l.pathToFileURL, mods["internal/url"], "pathToFileURL"},
		{&l.urlParse, mods["internal/url"], "URLParse"},
		{&l.compileSourceTextModule, mods["internal/modules/esm/utils"], "compileSourceTextModule"},
		{&l.getDefaultConditions, mods["internal/modules/esm/utils"], "getDefaultConditions"},
		{&l.forceDefaultLoader, mods["internal/modules/esm/utils"], "forceDefaultLoader"},
		{&l.moduleWrap, moduleWrap, "ModuleWrap"},
		{&l.kEvaluated, moduleWrap, "kEvaluated"},
		{&l.kEvaluating, moduleWrap, "kEvaluating"},
		{&l.kInstantiated, moduleWrap, "kInstantiated"},
		{&l.throwIfPromiseRejected, moduleWrap, "throwIfPromiseRejected"},
		{&l.urlToFilename, mods["internal/modules/helpers"], "urlToFilename"},
		{&l.resolveHooks, mods["internal/modules/customization_hooks"], "resolveHooks"},
		{&l.resolveWithHooks, mods["internal/modules/customization_hooks"], "resolveWithHooks"},
		{&l.loadHooks, mods["internal/modules/customization_hooks"], "loadHooks"},
		{&l.loadWithHooks, mods["internal/modules/customization_hooks"], "loadWithHooks"},
		{&l.jsonStringify, prim, "JSONStringify"},
		{&l.encodeURIComponent, prim, "encodeURIComponent"},
	} {
		if *p.dst, err = p.from.Get(p.name); err != nil {
			return err
		}
	}
	tracingChannel, err := mods["diagnostics_channel"].Get("tracingChannel")
	if err != nil {
		return err
	}
	if l.onImport, err = r.Call(tracingChannel, js.Value{}, l.m.str("module.import")); err != nil {
		return err
	}
	return l.classes()
}

type loaderMethod struct {
	dst    *js.Value
	name   string
	length int
	async  bool
	fn     js.Func
}

func (l *esmLoader) classes() error {
	r := l.m.r
	var err error
	if l.loaderClass, err = goutil.Class(r, "ModuleLoader", 1, r.NewScopedFunction, l.newLoader); err != nil {
		return err
	}
	if l.customizedClass, err = goutil.Class(r, "CustomizedModuleLoader", 0, r.NewScopedFunction, l.newCustomized); err != nil {
		return err
	}
	var unused js.Value
	for _, c := range []struct {
		class   js.Value
		methods []loaderMethod
		null    bool
	}{
		{l.loaderClass, []loaderMethod{
			{&l.setCustomizationsFn, "setCustomizations", 1, false, l.setCustomizations},
			{&l.createModuleWrapFn, "createModuleWrap", 2, false, l.createModuleWrap},
			{&l.executeModuleJobFn, "executeModuleJob", 2, true, l.executeModuleJob},
			{&l.evalFn, "eval", 2, false, l.eval},
			{&l.forImportFn, "getModuleJobForImport", 3, true, l.getModuleJobForImport},
			{&l.forRequireInCJSFn, "getModuleJobForRequireInImportedCJS", 3, false, l.getModuleJobForRequireInImportedCJS},
			{&l.importSyncFn, "importSyncForRequire", 5, false, l.importSyncForRequire},
			{&l.forRequireFn, "getModuleJobForRequire", 3, false, l.getModuleJobForRequire},
			{&l.translateForRequireFn, "loadAndTranslateForRequireInImportedCJS", 3, false, l.loadAndTranslateForRequireInImportedCJS},
			{&l.loadAndTranslateFn, "loadAndTranslate", 3, true, l.loadAndTranslate},
			{&l.importFn, "import", 3, true, l.importCall},
			{&l.registerFn, "register", 5, false, l.register},
			{&l.resolveFn, "resolve", 3, false, l.resolve},
			{&l.resolveSyncFn, "resolveSync", 2, false, l.resolveSync},
			{&l.defaultResolveFn, "defaultResolve", 3, false, l.defaultResolveCall},
			{&l.loadFn, "load", 2, true, l.load},
			{&l.validateFn, "validateLoadResult", 2, false, l.validateLoadResult},
			{&l.metaFn, "importMetaInitialize", 2, false, l.importMetaInitialize},
			{&l.forceFn, "forceLoadHooks", 0, false, l.forceLoadHooks},
		}, true},
		{l.customizedClass, []loaderMethod{
			{&unused, "register", 5, false, l.customizedRequest("register", "register", 888, true, 3, 0, 1, 2, 4)},
			{&unused, "resolve", 3, false, l.customizedRequest("resolve", "resolve", 901, false, -1, 0, 1, 2)},
			{&unused, "resolveSync", 3, false, l.customizedRequest("resolveSync", "resolve", 906, true, -1, 0, 1, 2)},
			{&unused, "load", 2, false, l.customizedRequest("load", "load", 916, false, -1, 0, 1)},
			{&unused, "loadSync", 2, false, l.customizedRequest("loadSync", "load", 919, true, -1, 0, 1)},
			{&unused, "importMetaInitialize", 3, false, l.customizedImportMetaInitialize},
			{&unused, "forceLoadHooks", 0, false, l.customizedForceLoadHooks},
		}, false},
	} {
		proto, err := c.class.Get("prototype")
		if err != nil {
			return err
		}
		for _, f := range c.methods {
			if f.async {
				*f.dst, err = goutil.AsyncFunction(r, f.name, f.length, f.fn)
			} else {
				*f.dst, err = r.NewScopedMethod(f.name, f.length, f.fn)
			}
			if err != nil {
				return err
			}
			if err := proto.DefineDataProperty(f.name, *f.dst, true, false, true); err != nil {
				return err
			}
		}
		if c.null {
			if err := proto.SetPrototype(l.m.null); err != nil {
				return err
			}
		}
	}
	for _, f := range []loaderMethod{
		{&l.resolveOnThreadFn, "#resolveAndMaybeBlockOnLoaderThread", 2, false, func(c js.FunctionCall) (js.Value, error) {
			return l.resolveOnThread(c.This, c.Argument(0), c.Argument(1))
		}},
		{&l.loadOnThreadFn, "#loadAndMaybeBlockOnLoaderThread", 2, false, func(c js.FunctionCall) (js.Value, error) {
			return l.loadOnThread(c.This, c.Argument(0), c.Argument(1))
		}},
		{&l.importArrowFn, "", 0, false, l.importArrow},
		{&l.executeArrowFn, "", 0, false, l.executeArrow},
	} {
		if *f.dst, err = r.NewScopedMethod(f.name, f.length, f.fn); err != nil {
			return err
		}
	}
	for _, f := range []loaderMethod{
		{&l.createFn, "createModuleLoader", 0, false, l.createModuleLoader},
		{&l.getHooksProxyFn, "getHooksProxy", 0, false, func(c js.FunctionCall) (js.Value, error) {
			return l.getHooksProxy(c.This)
		}},
		{&l.cascadedFn, "getOrInitializeCascadedLoader", 0, false, func(c js.FunctionCall) (js.Value, error) {
			return l.getOrInitializeCascadedLoader(c.This)
		}},
		{&l.registerExportFn, "register", 1, false, l.registerExport},
	} {
		if *f.dst, err = goutil.ScopedFunction(r, f.name, f.length, f.fn); err != nil {
			return err
		}
	}
	return nil
}

// newLoader is ModuleLoader's constructor(customizations): its fields, then this.setCustomizations.
func (l *esmLoader) newLoader(c js.FunctionCall) (js.Value, error) {
	const name = "ModuleLoader"
	r, this, customizations := l.m.r, c.This, c.Argument(0)
	return js.Value{}, l.f.construct(name, 148, 24, this, func() error {
		if this.HasPrivate(loaderBrand) {
			return r.ThrowTypeError("Cannot initialize private methods of class ModuleLoader twice on the same object")
		}
		if err := this.SetPrivate(loaderBrand, r.Bool(true)); err != nil {
			return err
		}
		conditions, err := r.Call(l.getDefaultConditions, js.Value{})
		if err != nil {
			return err
		}
		if err := initPrivate(r, this, loaderConditions, "#defaultConditions", conditions); err != nil {
			return err
		}
		l.f.constructAt(name, 153, 19)
		resolveCache, err := l.newCache("ResolveCache")
		if err != nil {
			return err
		}
		if err := initPrivate(r, this, loaderResolveCache, "#resolveCache", resolveCache); err != nil {
			return err
		}
		l.f.constructAt(name, 158, 15)
		loadCache, err := l.newCache("LoadCache")
		if err != nil {
			return err
		}
		if err := this.DefineDataProperty("loadCache", loadCache, true, true, true); err != nil {
			return err
		}
		l.f.constructAt(name, 163, 17)
		translators, err := l.translators()
		if err != nil {
			return err
		}
		if err := this.DefineDataProperty("translators", translators, true, true, true); err != nil {
			return err
		}
		if err := this.DefineDataProperty("allowImportMetaResolve", l.m.undefined, true, true, true); err != nil {
			return err
		}
		if err := initPrivate(r, this, loaderCustomizations, "#customizations", l.m.undefined); err != nil {
			return err
		}
		l.f.constructAt(name, 185, 10)
		_, err = l.m.invoke(this, "setCustomizations", "this.setCustomizations", customizations)
		return err
	})
}

// newCache is newResolveCache() or newLoadCache(): a new cache of module_map's class name.
func (l *esmLoader) newCache(name string) (js.Value, error) {
	mm, err := l.m.r.Call(l.requireBuiltin, js.Value{}, l.m.str("internal/modules/esm/module_map"))
	if err != nil {
		return js.Value{}, err
	}
	class, err := mm.Get(name)
	if err != nil {
		return js.Value{}, err
	}
	return l.m.r.Construct(class, js.Value{})
}

// translators is getTranslators(): esm/translators' map of the translators by format.
func (l *esmLoader) translators() (js.Value, error) {
	if l.translatorsExports.IsNullish() {
		t, err := l.m.r.Call(l.requireBuiltin, js.Value{}, l.m.str("internal/modules/esm/translators"))
		if err != nil {
			return js.Value{}, err
		}
		l.translatorsExports = t.Keep()
	}
	return l.translatorsExports.Get("translators")
}

// jobClass is require('internal/modules/esm/module_job')[name], required at line:col of fn's frame.
func (l *esmLoader) jobClass(name, fn string, line, col int) (js.Value, error) {
	if l.moduleJobExports.IsNullish() {
		l.f.at(fn, line, col)
		j, err := l.m.r.Call(l.requireBuiltin, js.Value{}, l.m.str("internal/modules/esm/module_job"))
		if err != nil {
			return js.Value{}, err
		}
		l.moduleJobExports = j.Keep()
	}
	return l.moduleJobExports.Get(name)
}

// lazy is `v ??= require(id)[name]`, required at line:col of fn's frame.
func (l *esmLoader) lazy(v *js.Value, id, name, fn string, line, col int) error {
	if !v.IsNullish() {
		return nil
	}
	l.f.at(fn, line, col)
	exports, err := l.m.r.Call(l.requireBuiltin, js.Value{}, l.m.str(id))
	if err != nil {
		return err
	}
	x, err := goutil.Get(l.m.r, exports, l.m.str(name))
	if err != nil {
		return err
	}
	*v = x.Keep()
	return nil
}

// private is this.#name read at line:col of fn's frame.
func (l *esmLoader) private(this js.Value, p js.Private, name, fn string, line, col int) (js.Value, error) {
	if !this.IsObject() || !this.HasPrivate(p) {
		l.f.at(fn, line, col)
	}
	return privateField(l.m.r, this, p, name)
}

// brand is the check a call this.#method(...) makes of this at line:col of fn's frame.
func (l *esmLoader) brand(this js.Value, fn string, line, col int) error {
	if this.IsObject() && this.HasPrivate(loaderBrand) {
		return nil
	}
	l.f.at(fn, line, col)
	return l.m.r.ThrowTypeError("Receiver must be an instance of class ModuleLoader")
}

// text is `${v}` at line:col of fn's frame.
func (l *esmLoader) text(v js.Value, fn string, line, col int) (js.Value, error) {
	if v.IsString() {
		return v, nil
	}
	l.f.at(fn, line, col)
	s, err := v.ToString()
	if err != nil {
		return js.Value{}, err
	}
	return l.m.str(s), nil
}

// destructure is v[key] for a pattern taking v, which the source spells src, apart at line:col of
// fn's frame.
func (l *esmLoader) destructure(v js.Value, key, src, fn string, line, col int) (js.Value, error) {
	if v.IsNullish() {
		l.f.at(fn, line, col)
	}
	return goutil.Destructure(l.m.r, v, key, src)
}

// throw throws new codes[code](...args), or the TypeError of a code internal/errors does not have.
func (l *esmLoader) throw(code string, args ...js.Value) error {
	if nerrors.NodeError == nil {
		_, err := nerrors.New(l.m.r, "", code, args...)
		return err
	}
	e, ok, err := nerrors.NodeError(l.m.r, "", code, args...)
	if err != nil {
		return err
	}
	if !ok {
		return l.m.r.ThrowTypeError("%s is not a constructor", code)
	}
	return l.m.r.Throw(e)
}

// fail is assert.fail(message) at line:col of fn's frame.
func (l *esmLoader) fail(message, fn string, line, col int) error {
	l.f.at(fn, line, col)
	_, err := l.m.invoke(l.assert, "fail", "assert.fail", l.m.str(message))
	return err
}

// check is assert(ok, message...) at line:col of fn's frame.
func (l *esmLoader) check(ok bool, fn string, line, col int, message ...js.Value) error {
	if ok {
		return nil
	}
	l.f.at(fn, line, col)
	_, err := l.m.r.Call(l.assert, js.Value{}, append([]js.Value{l.m.r.Bool(false)}, message...)...)
	return err
}

// inspectBrk is `isMain && getOptionValue('--inspect-brk')`.
func (l *esmLoader) inspectBrk(isMain js.Value) js.Value {
	if !isMain.ToBoolean() {
		return isMain
	}
	v, err := l.m.r.ToValue(builtin.OptionValue("--inspect-brk"))
	if err != nil {
		return l.m.undefined
	}
	return v
}

func requireModuleOn() bool {
	on, _ := builtin.OptionValue("--experimental-require-module").(bool)
	return on
}

// loadCacheCall is this.loadCache[op](url, type, ...rest) at line, its columns where the source
// reads loadCache, op and, past 0, attrs.type (type is attrs itself at 0).
func (l *esmLoader) loadCacheCall(this js.Value, op, fn string, line, cacheCol, opCol, typeCol int, url, attrs js.Value, rest ...js.Value) (js.Value, error) {
	r := l.m.r
	if this.IsNullish() {
		l.f.at(fn, line, cacheCol)
	}
	cache, err := goutil.Get(r, this, l.m.str("loadCache"))
	if err != nil {
		return js.Value{}, err
	}
	if cache.IsNullish() {
		l.f.at(fn, line, opCol)
	}
	f, err := goutil.Get(r, cache, l.m.str(op))
	if err != nil {
		return js.Value{}, err
	}
	typ := attrs
	if typeCol > 0 {
		if attrs.IsNullish() {
			l.f.at(fn, line, typeCol)
		}
		if typ, err = goutil.Get(r, attrs, l.m.str("type")); err != nil {
			return js.Value{}, err
		}
	}
	if !f.IsFunction() {
		l.f.at(fn, line, opCol)
		return js.Value{}, r.ThrowTypeError("this.loadCache.%s is not a function", op)
	}
	return r.Call(f, cache, append([]js.Value{url, typ}, rest...)...)
}

// watchImport is `if (process.env.WATCH_REPORT_DEPENDENCIES && process.send) process.send({
// 'watch:import': [url] })` at line.
func (l *esmLoader) watchImport(fn string, line int, url js.Value) error {
	r := l.m.r
	env, err := l.process.Get("env")
	if err != nil {
		return err
	}
	l.f.at(fn, line, 21)
	report, err := goutil.Get(r, env, l.m.str("WATCH_REPORT_DEPENDENCIES"))
	if err != nil || !report.ToBoolean() {
		return err
	}
	send, err := l.process.Get("send")
	if err != nil || !send.ToBoolean() {
		return err
	}
	urls, err := r.NewArray(url)
	if err != nil {
		return err
	}
	msg, err := l.m.object(js.Value{}, "watch:import", urls)
	if err != nil {
		return err
	}
	l.f.at(fn, line+1, 15)
	_, err = l.m.invoke(l.process, "send", "process.send", msg)
	return err
}

// log is debug(msg, ...args) of the esm section, its arguments made only when it is on.
func (l *esmLoader) log(msg string, args func() ([]js.Value, error)) error {
	if !l.debug.On() {
		return nil
	}
	a, err := args()
	if err != nil {
		return err
	}
	return l.debug.Log(append([]js.Value{l.m.str(msg)}, a...)...)
}

// setCustomizations is ModuleLoader's setCustomizations(customizations): this.#customizations, and
// allowImportMetaResolve as they say, true without them.
func (l *esmLoader) setCustomizations(c js.FunctionCall) (js.Value, error) {
	const fn = "setCustomizations"
	r, this, customizations := l.m.r, c.This, c.Argument(0)
	return l.m.undefined, l.f.method(fn, 237, 26, this, l.setCustomizationsFn, func() error {
		if !this.IsObject() || !this.HasPrivate(loaderCustomizations) {
			return r.ThrowTypeError("Cannot write private member #customizations to an object whose class did not declare it")
		}
		if err := this.SetPrivate(loaderCustomizations, customizations); err != nil {
			return err
		}
		allow, line := r.Bool(true), 241
		if customizations.ToBoolean() {
			l.f.at(fn, 239, 52)
			var err error
			if allow, err = goutil.Get(r, customizations, l.m.str("allowImportMetaResolve")); err != nil {
				return err
			}
			line = 239
		}
		l.f.at(fn, line, 12)
		return goutil.Set(r, this, l.m.str("allowImportMetaResolve"), allow)
	})
}

// createModuleWrap is ModuleLoader's createModuleWrap(source, url): the module source compiles to.
func (l *esmLoader) createModuleWrap(c js.FunctionCall) (out js.Value, err error) {
	err = l.f.method("createModuleWrap", 252, 12, c.This, l.createModuleWrapFn, func() error {
		out, err = l.m.r.Call(l.compileSourceTextModule, js.Value{}, c.Argument(1), c.Argument(0), c.This)
		return err
	})
	return out, err
}

// executeModuleJob is ModuleLoader's async executeModuleJob(url, wrap, isEntryPoint = false): a
// job of wrap run under the module.import tracing channel, for { namespace, module }.
func (l *esmLoader) executeModuleJob(c js.FunctionCall) (js.Value, error) {
	const fn = "executeModuleJob"
	r, this := l.m.r, c.This.Keep()
	return l.m.callAsync(l.f.site(fn, 263, 27), this, l.executeModuleJobFn, func(a asyncCall) error {
		entry := c.Argument(2)
		if entry.IsUndefined() {
			entry = r.Bool(false)
		}
		jobClass, err := l.jobClass("ModuleJob", fn, 263, 27)
		if err != nil {
			return err
		}
		l.f.at(fn, 264, 35)
		arrow, err := r.Bind(l.executeArrowFn, 0, this, c.Argument(0), c.Argument(1), entry, jobClass)
		if err != nil {
			return err
		}
		ctx, err := l.m.object(l.m.null, "parentURL", "<eval>", "url", c.Argument(0))
		if err != nil {
			return err
		}
		p, err := l.m.invoke(l.onImport, "tracePromise", "onImport.tracePromise", arrow, ctx)
		if err != nil {
			return err
		}
		return a.then(p, l.f.site(fn, 264, 20), this, func(module js.Value) error {
			l.f.at(fn, 278, 25)
			ns, err := l.m.invoke(module, "getNamespace", "module.getNamespace")
			if err != nil {
				return err
			}
			out, err := l.m.object(l.m.null, "namespace", ns, "module", module)
			if err != nil {
				return err
			}
			return a.ret(out)
		})
	})
}

// executeArrow is executeModuleJob's async arrow, bound (this, url, wrap, isEntryPoint, ModuleJob):
// the job made, cached and run, for its module.
func (l *esmLoader) executeArrow(c js.FunctionCall) (js.Value, error) {
	r := l.m.r
	this, url, wrap, entry, jobClass := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4)
	return l.m.callAsync(l.f.site(traceArrow, 265, 19), js.Value{}, l.executeArrowFn, func(a asyncCall) error {
		job, err := r.Construct(jobClass, js.Value{}, this, url, l.m.undefined, wrap, r.Bool(false), r.Bool(false))
		if err != nil {
			return err
		}
		if _, err := l.loadCacheCall(this, "set", traceArrow, 267, 12, 22, 0, url, l.m.undefined, job); err != nil {
			return err
		}
		l.f.at(traceArrow, 268, 36)
		p, err := l.m.invoke(job, "run", "job.run", entry)
		if err != nil {
			return err
		}
		return a.then(p, l.f.site(traceArrow, 268, 26), js.Value{}, func(res js.Value) error {
			module, err := l.destructure(res, "module", "(intermediate value)", traceArrow, 268, 15)
			if err != nil {
				return err
			}
			return a.ret(module)
		})
	})
}

// eval is ModuleLoader's eval(source, url, isEntryPoint = false): source compiled and run as the
// module at url.
func (l *esmLoader) eval(c js.FunctionCall) (out js.Value, err error) {
	const fn = "eval"
	this := c.This
	err = l.f.method(fn, 291, 23, this, l.evalFn, func() error {
		wrap, err := l.m.invoke(this, "createModuleWrap", "this.createModuleWrap", c.Argument(0), c.Argument(1))
		if err != nil {
			return err
		}
		entry := c.Argument(2)
		if entry.IsUndefined() {
			entry = l.m.r.Bool(false)
		}
		l.f.at(fn, 292, 17)
		out, err = l.m.invoke(this, "executeModuleJob", "this.executeModuleJob", c.Argument(1), wrap, entry)
		return err
	})
	return out, err
}

// getModuleJobForImport is ModuleLoader's async getModuleJobForImport(specifier, parentURL,
// importAttributes): the job of the module the request resolves to, cached or made.
func (l *esmLoader) getModuleJobForImport(c js.FunctionCall) (js.Value, error) {
	const fn = "getModuleJobForImport"
	this := c.This.Keep()
	parent, attrs := c.Argument(1).Keep(), c.Argument(2).Keep()
	return l.m.callAsync(l.f.site(fn, 305, 38), this, l.forImportFn, func(a asyncCall) error {
		p, err := l.m.invoke(this, "resolve", "this.resolve", c.Argument(0), parent, attrs)
		if err != nil {
			return err
		}
		return a.then(p, l.f.site(fn, 305, 27), this, func(resolved js.Value) error {
			if err := l.brand(this, fn, 306, 17); err != nil {
				return err
			}
			l.f.at(fn, 306, 41)
			job, err := l.jobFromResolveResult(this, resolved, parent, attrs, false)
			if err != nil {
				return err
			}
			return a.ret(job)
		})
	})
}

// getModuleJobForRequireInImportedCJS is ModuleLoader's
// getModuleJobForRequireInImportedCJS(specifier, parentURL, importAttributes): the job of a
// require() in an imported CommonJS module, its requests linked.
func (l *esmLoader) getModuleJobForRequireInImportedCJS(c js.FunctionCall) (out js.Value, err error) {
	const fn = "getModuleJobForRequireInImportedCJS"
	this, parent, attrs := c.This, c.Argument(1), c.Argument(2)
	err = l.f.method(fn, 319, 32, this, l.forRequireInCJSFn, func() error {
		resolved, err := l.m.invoke(this, "resolveSync", "this.resolveSync", c.Argument(0), parent, attrs)
		if err != nil {
			return err
		}
		if err := l.brand(this, fn, 320, 17); err != nil {
			return err
		}
		l.f.at(fn, 320, 41)
		out, err = l.jobFromResolveResult(this, resolved, parent, attrs, true)
		return err
	})
	return out, err
}

// jobFromResolveResult is #getJobFromResolveResult(resolveResult, parentURL, importAttributes,
// isForRequireInImportedCJS): the cached job of the URL resolved, or a new one.
func (l *esmLoader) jobFromResolveResult(this, resolved, parent, attrs js.Value, forRequire bool) (out js.Value, err error) {
	const fn = "#getJobFromResolveResult"
	r := l.m.r
	err = l.f.in(fn, 333, 13, func() error {
		url, err := l.destructure(resolved, "url", "resolveResult", fn, 333, 13)
		if err != nil {
			return err
		}
		format, err := resolved.Get("format")
		if err != nil {
			return err
		}
		resolvedAttrs, err := resolved.Get("importAttributes")
		if err != nil {
			return err
		}
		if resolvedAttrs.IsNullish() {
			resolvedAttrs = attrs
		}
		job, err := l.loadCacheCall(this, "get", fn, 335, 20, 30, 64, url, resolvedAttrs)
		if err != nil {
			return err
		}
		if job.IsUndefined() {
			if err := l.brand(this, fn, 338, 18); err != nil {
				return err
			}
			l.f.at(fn, 338, 34)
			if job, err = l.createModuleJob(this, url, resolvedAttrs, parent, format, r.Bool(forRequire)); err != nil {
				return err
			}
		}
		out = job
		return nil
	})
	return out, err
}

// importSyncForRequire is ModuleLoader's importSyncForRequire(mod, filename, source, isMain, parent):
// the module graph require() loads, made, instantiated and evaluated, for { wrap, namespace }.
func (l *esmLoader) importSyncForRequire(c js.FunctionCall) (out js.Value, err error) {
	const fn = "importSyncForRequire"
	r, this := l.m.r, c.This
	mod, filename, source, isMain, parent := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4)
	err = l.f.method(fn, 355, 17, this, l.importSyncFn, func() error {
		fileURL, err := r.Call(l.pathToFileURL, js.Value{}, filename)
		if err != nil {
			return err
		}
		l.f.at(fn, 355, 41)
		url, err := goutil.Get(r, fileURL, l.m.str("href"))
		if err != nil {
			return err
		}
		job, err := l.loadCacheCall(this, "get", fn, 356, 20, 30, 0, url, l.m.str(kImplicitTypeAttribute))
		if err != nil {
			return err
		}
		if err := l.log("importSyncForRequire", func() ([]js.Value, error) {
			pf, err := l.parentFilename(parent)
			return []js.Value{pf, l.m.str("->"), filename, job}, err
		}); err != nil {
			return err
		}
		if !job.IsUndefined() {
			out, err = l.requiredJob(job, mod, filename, parent)
			return err
		}
		l.f.at(fn, 420, 18)
		wrap, err := r.Call(l.compileSourceTextModule, js.Value{}, url, source, this)
		if err != nil {
			return err
		}
		inspectBrk := l.inspectBrk(isMain)
		jobSync, err := l.jobClass("ModuleJobSync", fn, 423, 31)
		if err != nil {
			return err
		}
		l.f.at(fn, 424, 11)
		if job, err = r.Construct(jobSync, js.Value{}, this, url, l.emptyObject, wrap, isMain, inspectBrk); err != nil {
			return err
		}
		if _, err := l.loadCacheCall(this, "set", fn, 425, 10, 20, 0, url, l.m.str(kImplicitTypeAttribute), job); err != nil {
			return err
		}
		module, err := l.requiredModule(job, mod, fn, 426, 32)
		if err != nil {
			return err
		}
		l.f.at(fn, 427, 47)
		ran, err := l.m.invoke(job, "runSync", "job.runSync", parent)
		if err != nil {
			return err
		}
		ns, err := goutil.Get(r, ran, l.m.str("namespace"))
		if err != nil {
			return err
		}
		out, err = l.m.object(js.Value{}, "wrap", module, "namespace", ns)
		return err
	})
	return out, err
}

// parentFilename is parent?.filename.
func (l *esmLoader) parentFilename(parent js.Value) (js.Value, error) {
	if parent.IsNullish() {
		return l.m.undefined, nil
	}
	return parent.Get("filename")
}

// requiredModule is `mod[kRequiredModuleSymbol] = job.module`, assigned at line:col of fn's frame.
func (l *esmLoader) requiredModule(job, mod js.Value, fn string, line, col int) (js.Value, error) {
	module, err := goutil.Get(l.m.r, job, l.m.str("module"))
	if err != nil {
		return js.Value{}, err
	}
	if !mod.IsObject() {
		l.f.at(fn, line, col)
	}
	return module, goutil.Set(l.m.r, mod, l.kRequiredModule, module)
}

// requiredJob is importSyncForRequire of a module whose job the loader has: its namespace when it is
// evaluated, evaluated now when it is instantiated, else the error of a race or a cycle.
func (l *esmLoader) requiredJob(job, mod, filename, parent js.Value) (js.Value, error) {
	const fn = "importSyncForRequire"
	r := l.m.r
	module, err := l.requiredModule(job, mod, fn, 371, 34)
	if err != nil {
		return js.Value{}, err
	}
	pf, err := l.parentFilename(parent)
	if err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 372, 30)
	parentFilename, err := r.Call(l.urlToFilename, js.Value{}, pf)
	if err != nil {
		return js.Value{}, err
	}
	if !module.ToBoolean() {
		msg, err := l.raceMessage(filename, parentFilename, fn, 375, 21)
		if err != nil {
			return js.Value{}, err
		}
		if err := l.fail(msg, fn, 375, 16); err != nil {
			return js.Value{}, err
		}
	}
	async, err := goutil.Get(r, module, l.m.str("async"))
	if err != nil {
		return js.Value{}, err
	}
	if async.ToBoolean() {
		l.f.at(fn, 378, 15)
		return js.Value{}, l.throw("ERR_REQUIRE_ASYNC_MODULE", filename, parentFilename)
	}
	l.f.at(fn, 380, 33)
	status, err := l.m.invoke(module, "getStatus", "job.module.getStatus")
	if err != nil {
		return js.Value{}, err
	}
	if err := l.log("Module status", func() ([]js.Value, error) { return []js.Value{filename, status}, nil }); err != nil {
		return js.Value{}, err
	}
	switch {
	case status.StrictEquals(l.kEvaluated):
		l.f.at(fn, 383, 58)
		ns, err := l.m.invoke(module, "getNamespaceSync", "job.module.getNamespaceSync", filename, parentFilename)
		if err != nil {
			return js.Value{}, err
		}
		return l.m.object(js.Value{}, "wrap", module, "namespace", ns)
	case status.StrictEquals(l.kInstantiated):
		if module, err = l.requiredModule(job, mod, fn, 392, 36); err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 393, 35)
		ran, err := l.m.invoke(job, "runSync", "job.runSync", parent)
		if err != nil {
			return js.Value{}, err
		}
		ns, err := l.destructure(ran, "namespace", "job.runSync(...)", fn, 393, 13)
		if err != nil {
			return js.Value{}, err
		}
		if !ns.ToBoolean() {
			l.f.at(fn, 394, 71)
			if ns, err = l.m.invoke(module, "getNamespace", "job.module.getNamespace"); err != nil {
				return js.Value{}, err
			}
		}
		return l.m.object(js.Value{}, "wrap", module, "namespace", ns)
	}
	instantiated, err := job.Get("instantiated")
	if err != nil {
		return js.Value{}, err
	}
	if instantiated.ToBoolean() {
		l.f.at(fn, 401, 9)
		if _, err := r.Call(l.throwIfPromiseRejected, js.Value{}, instantiated); err != nil {
			return js.Value{}, err
		}
	}
	if !status.StrictEquals(l.kEvaluating) {
		s, err := status.ToString()
		if err != nil {
			return js.Value{}, err
		}
		race, err := l.raceMessage(filename, parentFilename, fn, 405, 21)
		if err != nil {
			return js.Value{}, err
		}
		if err := l.fail("Unexpected module status "+s+". "+race, fn, 404, 16); err != nil {
			return js.Value{}, err
		}
	}
	name, err := l.text(filename, fn, 407, 51)
	if err != nil {
		return js.Value{}, err
	}
	message := "Cannot require() ES Module " + name.String() + " in a cycle."
	if parentFilename.ToBoolean() {
		p, err := l.text(parentFilename, fn, 409, 30)
		if err != nil {
			return js.Value{}, err
		}
		message += " (from " + p.String() + ")"
	}
	message += "A cycle involving require(esm) is disallowed to maintain " +
		"invariants madated by the ECMAScript specification" +
		"Try making at least part of the dependency in the graph lazily loaded."
	l.f.at(fn, 414, 13)
	return js.Value{}, l.throw("ERR_REQUIRE_CYCLE_MODULE", l.m.str(message))
}

// raceMessage is getRaceMessage(filename, parentFilename), called at line:col of fn's frame.
func (l *esmLoader) raceMessage(filename, parentFilename js.Value, fn string, line, col int) (msg string, err error) {
	const race = "getRaceMessage"
	body := func() error {
		name, err := l.text(filename, race, 106, 51)
		if err != nil {
			return err
		}
		msg = "Cannot require() ES Module " + name.String() + " because it is not yet fully loaded. " +
			"This may be caused by a race condition if the module is simultaneously dynamically " +
			"import()-ed via Promise.all(). Try await-ing the import() sequentially in a loop instead."
		if parentFilename.ToBoolean() {
			p, err := l.text(parentFilename, race, 110, 30)
			if err != nil {
				return err
			}
			msg += " (from " + p.String() + ")"
		}
		return nil
	}
	if filename.IsString() && (parentFilename.IsString() || !parentFilename.ToBoolean()) {
		return msg, body()
	}
	l.f.at(fn, line, col)
	return msg, l.f.in(race, 106, 51, body)
}

// getModuleJobForRequire is ModuleLoader's getModuleJobForRequire(specifier, parentURL,
// importAttributes): the job of a module of the graph require() loads, cached or made linked.
func (l *esmLoader) getModuleJobForRequire(c js.FunctionCall) (out js.Value, err error) {
	const fn = "getModuleJobForRequire"
	r, this := l.m.r, c.This
	specifier, parent, attrs := c.Argument(0), c.Argument(1), c.Argument(2)
	err = l.f.method(fn, 439, 20, this, l.forRequireFn, func() error {
		parsed, err := r.Call(l.urlParse, js.Value{}, specifier)
		if err != nil {
			return err
		}
		if !parsed.IsNullish() {
			protocol, err := parsed.Get("protocol")
			if err != nil {
				return err
			}
			if isString(protocol, "https:") || isString(protocol, "http:") {
				l.f.at(fn, 443, 15)
				return l.throw("ERR_NETWORK_IMPORT_DISALLOWED", specifier, parent,
					l.m.str("ES modules cannot be loaded by require() from the network"))
			}
			if err := l.check(isString(protocol, "file:") || isString(protocol, "node:") || isString(protocol, "data:"), fn, 446, 7); err != nil {
				return err
			}
		}
		if err := l.brand(this, fn, 451, 32); err != nil {
			return err
		}
		l.f.at(fn, 451, 50)
		resolved, err := l.cachedResolve(this, "#cachedResolveSync", "resolveSync", 718, specifier, parent, attrs)
		if err != nil {
			return err
		}
		url, err := l.destructure(resolved, "url", "resolveResult", fn, 452, 13)
		if err != nil {
			return err
		}
		format, err := resolved.Get("format")
		if err != nil {
			return err
		}
		if !requireModuleOn() {
			l.f.at(fn, 454, 13)
			return l.throw("ERR_REQUIRE_ESM", url, r.Bool(true))
		}
		resolvedAttrs, err := resolved.Get("importAttributes")
		if err != nil {
			return err
		}
		if resolvedAttrs.IsNullish() {
			resolvedAttrs = attrs
		}
		job, err := l.loadCacheCall(this, "get", fn, 457, 20, 30, 64, url, resolvedAttrs)
		if err != nil {
			return err
		}
		if !job.IsUndefined() {
			out = job
			return l.cachedForRequire(job, specifier, parent)
		}
		out, err = l.newJobForRequire(this, url, format, specifier, parent, attrs)
		return err
	})
	return out, err
}

// cachedForRequire is getModuleJobForRequire's check of a job the loader has: an error when its
// module is being evaluated, which is a cycle.
func (l *esmLoader) cachedForRequire(job, specifier, parent js.Value) error {
	const fn = "getModuleJobForRequire"
	r := l.m.r
	module, err := job.Get("module")
	if err != nil {
		return err
	}
	l.f.at(fn, 461, 22)
	status, err := l.m.invoke(module, "getStatus", "job.module.getStatus")
	if err != nil || !status.StrictEquals(l.kEvaluating) {
		return err
	}
	l.f.at(fn, 462, 32)
	parentFilename, err := r.Call(l.urlToFilename, js.Value{}, parent)
	if err != nil {
		return err
	}
	return l.cycle("Cannot import Module ", specifier, parentFilename, fn, 463, 47, 467)
}

// cycle throws ERR_REQUIRE_CYCLE_MODULE of `${what}${specifier} in a cycle.` and, when there is
// one, the parent's filename: specifier made a string at line:col, and the error at errLine.
func (l *esmLoader) cycle(what string, specifier, parentFilename js.Value, fn string, line, col, errLine int) error {
	s, err := l.text(specifier, fn, line, col)
	if err != nil {
		return err
	}
	message := what + s.String() + " in a cycle."
	if parentFilename.ToBoolean() {
		p, err := l.text(parentFilename, fn, line+2, 32)
		if err != nil {
			return err
		}
		message += " (from " + p.String() + ")"
	}
	l.f.at(fn, errLine, 15)
	return l.throw("ERR_REQUIRE_CYCLE_MODULE", l.m.str(message))
}

// newJobForRequire is the rest of getModuleJobForRequire for a module the loader has no job of: its
// source loaded and translated synchronously, and a ModuleJobSync of it cached.
func (l *esmLoader) newJobForRequire(this, url, format, specifier, parent, attrs js.Value) (js.Value, error) {
	const fn = "getModuleJobForRequire"
	r := l.m.r
	ctx, err := l.m.object(js.Value{}, "format", format, "importAttributes", attrs)
	if err != nil {
		return js.Value{}, err
	}
	if err := l.brand(this, fn, 476, 29); err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 476, 38)
	loaded, err := l.loadSync(this, url, ctx)
	if err != nil {
		return js.Value{}, err
	}
	if loaded.IsNullish() {
		l.f.at(fn, 479, 36)
	}
	finalFormat, err := goutil.Get(r, loaded, l.m.str("format"))
	if err != nil {
		return js.Value{}, err
	}
	if isString(finalFormat, "commonjs") {
		finalFormat = l.m.str("commonjs-sync")
	}
	if isString(finalFormat, "wasm") {
		if err := l.fail("WASM is currently unsupported by require(esm)", fn, 482, 14); err != nil {
			return js.Value{}, err
		}
	}
	source, err := loaded.Get("source")
	if err != nil {
		return js.Value{}, err
	}
	isMain := r.Bool(parent.IsUndefined())
	if err := l.brand(this, fn, 487, 23); err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 487, 33)
	wrap, err := l.translate(this, url, finalFormat, source, isMain)
	if err != nil {
		return js.Value{}, err
	}
	if err := l.checkWrap(wrap, url, fn, 488); err != nil {
		return js.Value{}, err
	}
	if err := l.watchImport(fn, 490, url); err != nil {
		return js.Value{}, err
	}
	cjsModule, err := wrap.GetKey(l.importedCJS)
	if err != nil {
		return js.Value{}, err
	}
	if cjsModule.ToBoolean() {
		if err := l.check(isString(finalFormat, "commonjs-sync"), fn, 496, 7); err != nil {
			return js.Value{}, err
		}
		executing, err := cjsModule.GetKey(l.kIsExecuting)
		if err != nil {
			return js.Value{}, err
		}
		if executing.ToBoolean() {
			l.f.at(fn, 499, 32)
			parentFilename, err := r.Call(l.urlToFilename, js.Value{}, parent)
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, l.cycle("Cannot import CommonJS Module ", specifier, parentFilename, fn, 500, 56, 504)
		}
	}
	inspectBrk := l.inspectBrk(isMain)
	jobSync, err := l.jobClass("ModuleJobSync", fn, 509, 31)
	if err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 510, 11)
	job, err := r.Construct(jobSync, js.Value{}, this, url, attrs, wrap, isMain, inspectBrk)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := l.loadCacheCall(this, "set", fn, 512, 10, 20, 46, url, attrs, job); err != nil {
		return js.Value{}, err
	}
	return job, nil
}

// checkWrap is assert(wrap instanceof ModuleWrap, `Translator used for require(${url}) should not
// be async`) at line.
func (l *esmLoader) checkWrap(wrap, url js.Value, fn string, line int) error {
	ok, err := l.m.r.InstanceOf(wrap, l.moduleWrap)
	if err != nil || ok {
		return err
	}
	u, err := l.text(url, fn, line, 71)
	if err != nil {
		return err
	}
	return l.check(false, fn, line, 5, l.m.str("Translator used for require("+u.String()+") should not be async"))
}

// translate is #translate(url, format, source, isMain): the module the translator of format makes of
// source, a ModuleWrap or its promise.
func (l *esmLoader) translate(this, url, format, source, isMain js.Value) (out js.Value, err error) {
	const fn = "#translate"
	r := l.m.r
	err = l.f.in(fn, 527, 10, func() error {
		if _, err := l.m.invoke(this, "validateLoadResult", "this.validateLoadResult", url, format); err != nil {
			return err
		}
		l.f.at(fn, 528, 24)
		translators, err := l.translators()
		if err != nil {
			return err
		}
		l.f.at(fn, 528, 41)
		translator, err := l.m.invoke(translators, "get", "getTranslators(...).get", format)
		if err != nil {
			return err
		}
		if !translator.ToBoolean() {
			l.f.at(fn, 531, 13)
			return l.throw("ERR_UNKNOWN_MODULE_FORMAT", format, url)
		}
		l.f.at(fn, 534, 12)
		out, err = r.Call(translator, this, url, source, isMain)
		return err
	})
	return out, err
}

// loadAndTranslateForRequireInImportedCJS is ModuleLoader's
// loadAndTranslateForRequireInImportedCJS(url, loadContext, isMain): the module url loads and
// translates to, synchronously.
func (l *esmLoader) loadAndTranslateForRequireInImportedCJS(c js.FunctionCall) (out js.Value, err error) {
	const fn = "loadAndTranslateForRequireInImportedCJS"
	r, this, url, isMain := l.m.r, c.This, c.Argument(0), c.Argument(2)
	err = l.f.method(fn, 546, 53, this, l.translateForRequireFn, func() error {
		if err := l.brand(this, fn, 546, 53); err != nil {
			return err
		}
		l.f.at(fn, 546, 62)
		loaded, err := l.loadSync(this, url, c.Argument(1))
		if err != nil {
			return err
		}
		format, err := l.destructure(loaded, "format", "this[#loadSync](...)", fn, 546, 21)
		if err != nil {
			return err
		}
		source, err := loaded.Get("source")
		if err != nil {
			return err
		}
		if isString(format, "wasm") {
			l.f.at(fn, 549, 13)
			return l.throw("ERR_UNKNOWN_MODULE_FORMAT", format, url)
		}
		if (isString(format, "module") || isString(format, "module-typescript")) && !requireModuleOn() {
			l.f.at(fn, 554, 15)
			return l.throw("ERR_REQUIRE_ESM", url, r.Bool(true))
		}
		finalFormat := format
		switch {
		case isString(format, "commonjs"):
			finalFormat = l.m.str("require-commonjs")
		case isString(format, "commonjs-typescript"):
			finalFormat = l.m.str("require-commonjs-typescript")
		}
		if err := l.brand(this, fn, 566, 23); err != nil {
			return err
		}
		l.f.at(fn, 566, 33)
		wrap, err := l.translate(this, url, finalFormat, source, isMain)
		if err != nil {
			return err
		}
		out = wrap
		return l.checkWrap(wrap, url, fn, 567)
	})
	return out, err
}

// loadAndTranslate is ModuleLoader's async loadAndTranslate(url, loadContext, isMain): the module url
// loads and translates to.
func (l *esmLoader) loadAndTranslate(c js.FunctionCall) (js.Value, error) {
	const fn = "loadAndTranslate"
	this := c.This.Keep()
	url, isMain := c.Argument(0).Keep(), c.Argument(2).Keep()
	return l.m.callAsync(l.f.site(fn, 580, 43), this, l.loadAndTranslateFn, func(a asyncCall) error {
		p, err := l.m.invoke(this, "load", "this.load", url, c.Argument(1))
		if err != nil {
			return err
		}
		return a.then(p, l.f.site(fn, 580, 32), this, func(loaded js.Value) error {
			format, err := l.destructure(loaded, "format", "(intermediate value)", fn, 580, 13)
			if err != nil {
				return err
			}
			source, err := loaded.Get("source")
			if err != nil {
				return err
			}
			if err := l.brand(this, fn, 581, 17); err != nil {
				return err
			}
			l.f.at(fn, 581, 27)
			out, err := l.translate(this, url, format, source, isMain)
			if err != nil {
				return err
			}
			return a.ret(out)
		})
	})
}

// createModuleJob is #createModuleJob(url, importAttributes, parentURL, format,
// isForRequireInImportedCJS): a ModuleJob of the module url loads and translates to, cached.
func (l *esmLoader) createModuleJob(this, url, attrs, parent, format, forRequire js.Value) (out js.Value, err error) {
	const fn = "#createModuleJob"
	r := l.m.r
	err = l.f.in(fn, 597, 21, func() error {
		ctx, err := l.m.object(js.Value{}, "format", format, "importAttributes", attrs)
		if err != nil {
			return err
		}
		isMain := r.Bool(parent.IsUndefined())
		var module js.Value
		if forRequire.ToBoolean() {
			l.f.at(fn, 602, 36)
			module, err = l.m.invoke(this, "loadAndTranslateForRequireInImportedCJS", "this.loadAndTranslateForRequireInImportedCJS", url, ctx, isMain)
		} else {
			l.f.at(fn, 604, 36)
			module, err = l.m.invoke(this, "loadAndTranslate", "this.loadAndTranslate", url, ctx, isMain)
		}
		if err != nil {
			return err
		}
		inspectBrk := l.inspectBrk(isMain)
		if err := l.watchImport(fn, 612, url); err != nil {
			return err
		}
		jobClass, err := l.jobClass("ModuleJob", fn, 616, 27)
		if err != nil {
			return err
		}
		l.f.at(fn, 617, 17)
		job, err := r.Construct(jobClass, js.Value{}, this, url, attrs, module, isMain, inspectBrk, forRequire)
		if err != nil {
			return err
		}
		if _, err := l.loadCacheCall(this, "set", fn, 627, 10, 20, 46, url, attrs, job); err != nil {
			return err
		}
		out = job
		return nil
	})
	return out, err
}

// importCall is ModuleLoader's async import(specifier, parentURL, importAttributes, isEntryPoint =
// false): the namespace of the module the request imports, under the module.import tracing channel.
func (l *esmLoader) importCall(c js.FunctionCall) (js.Value, error) {
	const fn = "import"
	r, this := l.m.r, c.This
	return l.m.callAsync(l.f.site(fn, 642, 21), this, l.importFn, func(a asyncCall) error {
		entry := c.Argument(3)
		if entry.IsUndefined() {
			entry = r.Bool(false)
		}
		arrow, err := r.Bind(l.importArrowFn, 0, this, c.Argument(0), c.Argument(1), c.Argument(2), entry)
		if err != nil {
			return err
		}
		ctx, err := l.m.object(l.m.null, "parentURL", c.Argument(1), "url", c.Argument(0))
		if err != nil {
			return err
		}
		p, err := l.m.invoke(l.onImport, "tracePromise", "onImport.tracePromise", arrow, ctx)
		if err != nil {
			return err
		}
		return a.ret(p)
	})
}

// importArrow is import's async arrow, bound (this, specifier, parentURL, importAttributes,
// isEntryPoint): the job of the request run, for its module's namespace.
func (l *esmLoader) importArrow(c js.FunctionCall) (js.Value, error) {
	this, entry := c.Argument(0), c.Argument(4).Keep()
	return l.m.callAsync(l.f.site(traceArrow, 643, 36), js.Value{}, l.importArrowFn, func(a asyncCall) error {
		p, err := l.m.invoke(this, "getModuleJobForImport", "this.getModuleJobForImport", c.Argument(1), c.Argument(2), c.Argument(3))
		if err != nil {
			return err
		}
		return a.then(p, l.f.site(traceArrow, 643, 25), js.Value{}, func(job js.Value) error {
			l.f.at(traceArrow, 644, 42)
			p, err := l.m.invoke(job, "run", "moduleJob.run", entry)
			if err != nil {
				return err
			}
			return a.then(p, l.f.site(traceArrow, 644, 26), js.Value{}, func(res js.Value) error {
				module, err := l.destructure(res, "module", "(intermediate value)", traceArrow, 644, 15)
				if err != nil {
					return err
				}
				l.f.at(traceArrow, 645, 21)
				ns, err := l.m.invoke(module, "getNamespace", "module.getNamespace")
				if err != nil {
					return err
				}
				return a.ret(ns)
			})
		})
	})
}

// register is ModuleLoader's register(specifier, parentURL, data, transferList, isInternal): the
// loader registered with the customizations, a CustomizedModuleLoader made when there are none.
func (l *esmLoader) register(c js.FunctionCall) (out js.Value, err error) {
	const fn = "register"
	r, this := l.m.r, c.This
	err = l.f.method(fn, 657, 15, this, l.registerFn, func() error {
		customizations, err := l.private(this, loaderCustomizations, "#customizations", fn, 657, 15)
		if err != nil {
			return err
		}
		if !customizations.ToBoolean() {
			l.f.at(fn, 662, 30)
			customized, err := r.Construct(l.customizedClass, js.Value{})
			if err != nil {
				return err
			}
			l.f.at(fn, 662, 12)
			if _, err := l.m.invoke(this, "setCustomizations", "this.setCustomizations", customized); err != nil {
				return err
			}
		}
		if customizations, err = l.private(this, loaderCustomizations, "#customizations", fn, 664, 17); err != nil {
			return err
		}
		l.f.at(fn, 664, 33)
		f, err := goutil.Get(r, customizations, l.m.str("register"))
		if err != nil {
			return err
		}
		specifier, err := l.text(c.Argument(0), fn, 664, 45)
		if err != nil {
			return err
		}
		parent, err := l.text(c.Argument(1), fn, 664, 61)
		if err != nil {
			return err
		}
		l.f.at(fn, 664, 33)
		if !f.IsFunction() {
			return r.ThrowTypeError("this[#customizations].register is not a function")
		}
		out, err = r.Call(f, customizations, specifier, parent, c.Argument(2), c.Argument(3), c.Argument(4))
		return err
	})
	return out, err
}

// resolve is ModuleLoader's resolve(specifier, parentURL, importAttributes): the { url, format } the
// request resolves to, by the hooks there are, or by default and cached.
func (l *esmLoader) resolve(c js.FunctionCall) (out js.Value, err error) {
	const fn = "resolve"
	this := c.This
	err = l.f.method(fn, 679, 5, this, l.resolveFn, func() error {
		specifier, err := l.text(c.Argument(0), fn, 679, 5)
		if err != nil {
			return err
		}
		parent, attrs := c.Argument(1), c.Argument(2)
		hooks, err := l.resolveHooks.Length()
		if err != nil {
			return err
		}
		if hooks > 0 {
			l.f.at(fn, 682, 19)
			out, err = l.m.invoke(this, "resolveSync", "this.resolveSync", specifier, parent, attrs)
			return err
		}
		customizations, err := l.private(this, loaderCustomizations, "#customizations", fn, 684, 14)
		if err != nil {
			return err
		}
		if customizations.ToBoolean() {
			l.f.at(fn, 685, 35)
			out, err = l.m.invoke(customizations, "resolve", "this[#customizations].resolve", specifier, parent, attrs)
			return err
		}
		if err := l.brand(this, fn, 687, 17); err != nil {
			return err
		}
		l.f.at(fn, 687, 38)
		out, err = l.cachedResolve(this, "#cachedDefaultResolve", "defaultResolve", 699, specifier, parent, attrs)
		return err
	})
	return out, err
}

// cachedResolve is #cachedDefaultResolve or #cachedResolveSync (specifier, parentURL,
// importAttributes), whose body starts at line: the result #resolveCache has, or this[method]'s,
// cached.
func (l *esmLoader) cachedResolve(this js.Value, fn, method string, line int, specifier, parent, attrs js.Value) (out js.Value, err error) {
	err = l.f.in(fn, line, 43, func() error {
		cache, err := l.private(this, loaderResolveCache, "#resolveCache", fn, line, 29)
		if err != nil {
			return err
		}
		key, err := l.m.invoke(cache, "serializeKey", "this[#resolveCache].serializeKey", specifier, attrs)
		if err != nil {
			return err
		}
		l.f.at(fn, line+1, 45)
		cached, err := l.m.invoke(cache, "get", "this[#resolveCache].get", key, parent)
		if err != nil {
			return err
		}
		if !cached.IsNullish() {
			out = cached
			return nil
		}
		l.f.at(fn, line+5, 25)
		if out, err = l.m.invoke(this, method, "this."+method, specifier, parent, attrs); err != nil {
			return err
		}
		l.f.at(fn, line+6, 24)
		_, err = l.m.invoke(cache, "set", "this[#resolveCache].set", key, parent, out)
		return err
	})
	return out, err
}

// resolveOnThread is #resolveAndMaybeBlockOnLoaderThread(specifier, context): resolveSync of the
// customizations, or the default resolution, cached.
func (l *esmLoader) resolveOnThread(this, specifier, context js.Value) (out js.Value, err error) {
	const fn = "#resolveAndMaybeBlockOnLoaderThread"
	r := l.m.r
	err = l.f.in(fn, 736, 14, func() error {
		customizations, err := l.private(this, loaderCustomizations, "#customizations", fn, 736, 14)
		if err != nil {
			return err
		}
		if context.IsNullish() {
			l.f.at(fn, 737, 66)
		}
		parent, err := goutil.Get(r, context, l.m.str("parentURL"))
		if err != nil {
			return err
		}
		attrs, err := context.Get("importAttributes")
		if err != nil {
			return err
		}
		if customizations.ToBoolean() {
			l.f.at(fn, 737, 35)
			out, err = l.m.invoke(customizations, "resolveSync", "this[#customizations].resolveSync", specifier, parent, attrs)
			return err
		}
		if err := l.brand(this, fn, 739, 17); err != nil {
			return err
		}
		l.f.at(fn, 739, 38)
		out, err = l.cachedResolve(this, "#cachedDefaultResolve", "defaultResolve", 699, specifier, parent, attrs)
		return err
	})
	return out, err
}

// resolveSync is ModuleLoader's resolveSync(specifier, parentURL, importAttributes = { __proto__:
// null }): resolve, always synchronous, its hooks run in the hooks chain.
func (l *esmLoader) resolveSync(c js.FunctionCall) (out js.Value, err error) {
	const fn = "resolveSync"
	r, this := l.m.r, c.This
	err = l.f.method(fn, 756, 5, this, l.resolveSyncFn, func() error {
		parent, attrs := c.Argument(1), c.Argument(2)
		var err error
		if attrs.IsUndefined() {
			if attrs, err = r.NewObjectWithPrototype(l.m.null); err != nil {
				return err
			}
		}
		specifier, err := l.text(c.Argument(0), fn, 756, 5)
		if err != nil {
			return err
		}
		hooks, err := l.resolveHooks.Length()
		if err != nil {
			return err
		}
		if hooks > 0 {
			conditions, err := l.private(this, loaderConditions, "#defaultConditions", fn, 759, 76)
			if err != nil {
				return err
			}
			if err := l.brand(this, fn, 760, 36); err != nil {
				return err
			}
			l.f.at(fn, 760, 72)
			next, err := l.m.invoke(l.resolveOnThreadFn, "bind", "this[#resolveAndMaybeBlockOnLoaderThread].bind", this)
			if err != nil {
				return err
			}
			l.f.at(fn, 759, 14)
			out, err = r.Call(l.resolveWithHooks, js.Value{}, specifier, parent, attrs, conditions, next)
			return err
		}
		if err := l.brand(this, fn, 762, 17); err != nil {
			return err
		}
		ctx, err := l.m.object(js.Value{}, "parentURL", parent, "importAttributes", attrs)
		if err != nil {
			return err
		}
		l.f.at(fn, 762, 52)
		out, err = l.resolveOnThread(this, specifier, ctx)
		return err
	})
	return out, err
}

// defaultResolveCall is ModuleLoader's defaultResolve(originalSpecifier, parentURL, importAttributes):
// esm/resolve's defaultResolve under the default conditions.
func (l *esmLoader) defaultResolveCall(c js.FunctionCall) (out js.Value, err error) {
	const fn = "defaultResolve"
	r, this := l.m.r, c.This
	err = l.f.method(fn, 771, 24, this, l.defaultResolveFn, func() error {
		if err := l.lazy(&l.defaultResolve, "internal/modules/esm/resolve", "defaultResolve", fn, 771, 24); err != nil {
			return err
		}
		conditions, err := l.private(this, loaderConditions, "#defaultConditions", fn, 775, 24)
		if err != nil {
			return err
		}
		ctx, err := l.m.object(l.m.null, "conditions", conditions, "importAttributes", c.Argument(2), "parentURL", c.Argument(1))
		if err != nil {
			return err
		}
		l.f.at(fn, 780, 12)
		out, err = r.Call(l.defaultResolve, js.Value{}, c.Argument(0), ctx)
		return err
	})
	return out, err
}

// load is ModuleLoader's async load(url, context): the { format, source } url loads to, by the hooks
// there are, or by default.
func (l *esmLoader) load(c js.FunctionCall) (js.Value, error) {
	const fn = "load"
	this := c.This
	url, context := c.Argument(0), c.Argument(1)
	return l.m.callAsync(l.f.site(fn, 791, 19), this, l.loadFn, func(a asyncCall) error {
		out, err := l.loadBody(this, url, context)
		if err != nil {
			return err
		}
		return a.ret(out)
	})
}

func (l *esmLoader) loadBody(this, url, context js.Value) (js.Value, error) {
	const fn = "load"
	hooks, err := l.loadHooks.Length()
	if err != nil {
		return js.Value{}, err
	}
	if hooks > 0 {
		if err := l.brand(this, fn, 793, 17); err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 793, 28)
		return l.loadSync(this, url, context)
	}
	customizations, err := l.private(this, loaderCustomizations, "#customizations", fn, 795, 14)
	if err != nil {
		return js.Value{}, err
	}
	if customizations.ToBoolean() {
		l.f.at(fn, 796, 35)
		return l.m.invoke(customizations, "load", "this[#customizations].load", url, context)
	}
	if err := l.lazy(&l.defaultLoad, "internal/modules/esm/load", "defaultLoad", fn, 799, 21); err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 800, 12)
	return l.m.r.Call(l.defaultLoad, js.Value{}, url, context)
}

// loadOnThread is #loadAndMaybeBlockOnLoaderThread(url, context): loadSync of the customizations, or
// the default synchronous load.
func (l *esmLoader) loadOnThread(this, url, context js.Value) (out js.Value, err error) {
	const fn = "#loadAndMaybeBlockOnLoaderThread"
	err = l.f.in(fn, 811, 14, func() error {
		customizations, err := l.private(this, loaderCustomizations, "#customizations", fn, 811, 14)
		if err != nil {
			return err
		}
		if customizations.ToBoolean() {
			l.f.at(fn, 812, 35)
			out, err = l.m.invoke(customizations, "loadSync", "this[#customizations].loadSync", url, context)
			return err
		}
		if err := l.lazy(&l.defaultLoadSync, "internal/modules/esm/load", "defaultLoadSync", fn, 814, 25); err != nil {
			return err
		}
		l.f.at(fn, 815, 12)
		out, err = l.m.r.Call(l.defaultLoadSync, js.Value{}, url, context)
		return err
	})
	return out, err
}

// loadSync is #loadSync(url, context): load, always synchronous, its hooks run in the hooks chain.
func (l *esmLoader) loadSync(this, url, context js.Value) (out js.Value, err error) {
	const fn = "#loadSync"
	r := l.m.r
	err = l.f.in(fn, 830, 19, func() error {
		hooks, err := l.loadHooks.Length()
		if err != nil {
			return err
		}
		if hooks > 0 {
			if context.IsNullish() {
				l.f.at(fn, 834, 41)
			}
			format, err := goutil.Get(r, context, l.m.str("format"))
			if err != nil {
				return err
			}
			attrs, err := context.Get("importAttributes")
			if err != nil {
				return err
			}
			conditions, err := l.private(this, loaderConditions, "#defaultConditions", fn, 834, 80)
			if err != nil {
				return err
			}
			if err := l.brand(this, fn, 835, 33); err != nil {
				return err
			}
			l.f.at(fn, 835, 66)
			next, err := l.m.invoke(l.loadOnThreadFn, "bind", "this[#loadAndMaybeBlockOnLoaderThread].bind", this)
			if err != nil {
				return err
			}
			l.f.at(fn, 834, 14)
			out, err = r.Call(l.loadWithHooks, js.Value{}, url, format, attrs, conditions, next)
			return err
		}
		if err := l.brand(this, fn, 837, 17); err != nil {
			return err
		}
		l.f.at(fn, 837, 49)
		out, err = l.loadOnThread(this, url, context)
		return err
	})
	return out, err
}

// validateLoadResult is ModuleLoader's validateLoadResult(url, format): the error of a load that
// gave no format.
func (l *esmLoader) validateLoadResult(c js.FunctionCall) (js.Value, error) {
	const fn = "validateLoadResult"
	r, url, format := l.m.r, c.Argument(0), c.Argument(1)
	if !format.IsNullish() {
		return l.m.undefined, nil
	}
	return l.m.undefined, l.f.method(fn, 842, 7, c.This, l.validateFn, func() error {
		load, err := r.Call(l.requireBuiltin, js.Value{}, l.m.str("internal/modules/esm/load"))
		if err != nil {
			return err
		}
		l.f.at(fn, 842, 44)
		_, err = l.m.invoke(load, "throwUnknownModuleFormat", "require(...).throwUnknownModuleFormat", url, format)
		return err
	})
}

// importMetaInitialize is ModuleLoader's importMetaInitialize(meta, context): meta initialized by the
// customizations, or by default.
func (l *esmLoader) importMetaInitialize(c js.FunctionCall) (out js.Value, err error) {
	const fn = "importMetaInitialize"
	r, this, meta, context := l.m.r, c.This, c.Argument(0), c.Argument(1)
	err = l.f.method(fn, 847, 14, this, l.metaFn, func() error {
		customizations, err := l.private(this, loaderCustomizations, "#customizations", fn, 847, 14)
		if err != nil {
			return err
		}
		if customizations.ToBoolean() {
			l.f.at(fn, 848, 35)
			out, err = l.m.invoke(customizations, "importMetaInitialize", "this[#customizations].importMetaInitialize", meta, context, this)
			return err
		}
		if err := l.lazy(&l.importMetaInitializer, "internal/modules/esm/initialize_import_meta", "initializeImportMeta", fn, 850, 31); err != nil {
			return err
		}
		l.f.at(fn, 851, 12)
		out, err = r.Call(l.importMetaInitializer, js.Value{}, meta, context, this)
		return err
	})
	return out, err
}

// forceLoadHooks is ModuleLoader's forceLoadHooks(): the customizations' forceLoadHooks, when there
// are any.
func (l *esmLoader) forceLoadHooks(c js.FunctionCall) (js.Value, error) {
	const fn = "forceLoadHooks"
	this := c.This
	return l.m.undefined, l.f.method(fn, 859, 10, this, l.forceFn, func() error {
		customizations, err := l.private(this, loaderCustomizations, "#customizations", fn, 859, 10)
		if err != nil || customizations.IsNullish() {
			return err
		}
		l.f.at(fn, 859, 27)
		_, err = l.m.invoke(customizations, "forceLoadHooks", "this[#customizations]?.forceLoadHooks")
		return err
	})
}

// newCustomized is CustomizedModuleLoader's constructor: allowImportMetaResolve, and the hooks proxy
// made when there is none.
func (l *esmLoader) newCustomized(c js.FunctionCall) (js.Value, error) {
	const name = "CustomizedModuleLoader"
	this := c.This
	return js.Value{}, l.f.construct(name, 872, 5, this, func() error {
		if err := this.DefineDataProperty("allowImportMetaResolve", l.m.r.Bool(true), true, true, true); err != nil {
			return err
		}
		_, err := l.getHooksProxy(js.Value{})
		return err
	})
}

// customizedRequest is CustomizedModuleLoader's method fn, at line: hooksProxy's makeSyncRequest,
// or makeAsyncRequest, of the hook, with the method's arguments in the order of args; transfer is the
// argument that is the transfer list, -1 for undefined.
func (l *esmLoader) customizedRequest(fn, hook string, line int, sync bool, transfer int, args ...int) js.Func {
	method := "makeAsyncRequest"
	if sync {
		method = "makeSyncRequest"
	}
	return func(c js.FunctionCall) (out js.Value, err error) {
		err = l.f.method(fn, line, 23, c.This, js.Value{}, func() error {
			list := l.m.undefined
			if transfer >= 0 {
				list = c.Argument(transfer)
			}
			a := []js.Value{l.m.str(hook), list}
			for _, i := range args {
				a = append(a, c.Argument(i))
			}
			out, err = l.m.invoke(l.hooksProxy, method, "hooksProxy."+method, a...)
			return err
		})
		return out, err
	}
}

// customizedImportMetaInitialize is CustomizedModuleLoader's importMetaInitialize(meta, context,
// loader).
func (l *esmLoader) customizedImportMetaInitialize(c js.FunctionCall) (js.Value, error) {
	return l.m.undefined, l.f.method("importMetaInitialize", 923, 16, c.This, js.Value{}, func() error {
		_, err := l.m.invoke(l.hooksProxy, "importMetaInitialize", "hooksProxy.importMetaInitialize", c.Argument(0), c.Argument(1), c.Argument(2))
		return err
	})
}

// customizedForceLoadHooks is CustomizedModuleLoader's forceLoadHooks(): the hooks worker waited for.
func (l *esmLoader) customizedForceLoadHooks(c js.FunctionCall) (js.Value, error) {
	return l.m.undefined, l.f.method("forceLoadHooks", 927, 16, c.This, js.Value{}, func() error {
		_, err := l.m.invoke(l.hooksProxy, "waitForWorker", "hooksProxy.waitForWorker")
		return err
	})
}

// createModuleLoader is createModuleLoader(): a ModuleLoader, customized by the hooks thread when
// --experimental-loader names loaders.
func (l *esmLoader) createModuleLoader(c js.FunctionCall) (out js.Value, err error) {
	err = l.f.method("createModuleLoader", 943, 8, c.This, l.createFn, func() error {
		out, err = l.create()
		return err
	})
	return out, err
}

func (l *esmLoader) create() (js.Value, error) {
	const fn = "createModuleLoader"
	r := l.m.r
	customizations := l.m.null
	force, err := r.Call(l.forceDefaultLoader, js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	if !force.ToBoolean() {
		paths, _ := builtin.OptionValue("--experimental-loader").([]any)
		if len(paths) > 0 {
			if !l.emittedLoaderFlagWarning {
				if err := l.loaderFlagWarning(paths); err != nil {
					return js.Value{}, err
				}
				l.emittedLoaderFlagWarning = true
			}
			l.f.at(fn, 965, 24)
			if customizations, err = r.Construct(l.customizedClass, js.Value{}); err != nil {
				return js.Value{}, err
			}
		}
	}
	l.f.at(fn, 969, 10)
	return r.Construct(l.loaderClass, js.Value{}, customizations)
}

// loaderFlagWarning is the ExperimentalWarning that --experimental-loader may be removed, with the
// --import of register() calls that does what it does.
func (l *esmLoader) loaderFlagWarning(paths []any) error {
	const fn = "createModuleLoader"
	r := l.m.r
	calls := make([]string, len(paths))
	for i, p := range paths {
		v, err := r.ToValue(p)
		if err != nil {
			return err
		}
		l.f.at(fn, 958, 90)
		json, err := r.Call(l.jsonStringify, js.Value{}, v)
		if err != nil {
			return err
		}
		l.f.at(fn, 954, 11)
		encoded, err := r.Call(l.encodeURIComponent, js.Value{}, json)
		if err != nil {
			return err
		}
		s := strings.ReplaceAll(encoded.String(), "'", "%27")
		s = strings.ReplaceAll(s, "%22", `"`)
		s = strings.ReplaceAll(strings.ReplaceAll(s, "%2F", "/"), "%2f", "/")
		calls[i] = "register(" + s + `, pathToFileURL("./"))`
	}
	msg := "`--experimental-loader` may be removed in the future; instead use `register()`:\n" +
		`--import 'data:text/javascript,import { register } from "node:module"; import { pathToFileURL } from "node:url"; ` +
		strings.Join(calls, "; ") + ";'"
	l.f.at(fn, 955, 17)
	_, err := l.m.invoke(l.process, "emitWarning", "process.emitWarning", l.m.str(msg), l.m.str("ExperimentalWarning"))
	return err
}

// getHooksProxy is getHooksProxy(): the HooksProxy, made on first use.
func (l *esmLoader) getHooksProxy(this js.Value) (js.Value, error) {
	const fn = "getHooksProxy"
	if l.hooksProxy.ToBoolean() {
		return l.hooksProxy, nil
	}
	err := l.f.method(fn, 979, 28, this, l.getHooksProxyFn, func() error {
		hooks, err := l.m.r.Call(l.requireBuiltin, js.Value{}, l.m.str("internal/modules/esm/hooks"))
		if err != nil {
			return err
		}
		class, err := hooks.Get("HooksProxy")
		if err != nil {
			return err
		}
		l.f.at(fn, 980, 18)
		proxy, err := l.m.r.Construct(class, js.Value{})
		if err != nil {
			return err
		}
		l.hooksProxy = proxy.Keep()
		return nil
	})
	return l.hooksProxy, err
}

// getOrInitializeCascadedLoader is getOrInitializeCascadedLoader(): the loader of the realm, made on
// first use.
func (l *esmLoader) getOrInitializeCascadedLoader(this js.Value) (js.Value, error) {
	if !l.cascaded.IsNullish() {
		return l.cascaded, nil
	}
	err := l.f.method("getOrInitializeCascadedLoader", 999, 22, this, l.cascadedFn, func() error {
		var loader js.Value
		err := l.f.method("createModuleLoader", 943, 8, js.Value{}, l.createFn, func() (err error) {
			loader, err = l.create()
			return err
		})
		if err != nil {
			return err
		}
		if l.cascaded.IsNullish() {
			l.cascaded = loader.Keep()
		}
		return nil
	})
	return l.cascaded, err
}

// registerExport is register(specifier, parentURL = undefined, options): the cascaded loader's
// register of a loader, with options.data and options.transferList.
func (l *esmLoader) registerExport(c js.FunctionCall) (js.Value, error) {
	const fn = "register"
	r := l.m.r
	specifier, parent, options := c.Argument(0), c.Argument(1), c.Argument(2)
	return l.m.undefined, l.f.method(fn, 1033, 62, c.This, l.registerExportFn, func() error {
		if !parent.IsNullish() && parent.TypeOf() == "object" {
			url, err := r.Call(l.isURL, js.Value{}, parent)
			if err != nil {
				return err
			}
			if !url.ToBoolean() {
				options = parent
				if parent, err = options.Get("parentURL"); err != nil {
					return err
				}
			}
		}
		l.f.at(fn, 1037, 3)
		loader, err := l.getOrInitializeCascadedLoader(js.Value{})
		if err != nil {
			return err
		}
		if parent.IsNullish() {
			parent = l.m.str("data:")
		}
		data, transfer := l.m.undefined, l.m.undefined
		if !options.IsNullish() {
			l.f.at(fn, 1040, 14)
			if data, err = options.Get("data"); err != nil {
				return err
			}
			l.f.at(fn, 1041, 14)
			if transfer, err = options.Get("transferList"); err != nil {
				return err
			}
		}
		l.f.at(fn, 1037, 35)
		_, err = l.m.invoke(loader, "register", "getOrInitializeCascadedLoader(...).register", specifier, parent, data, transfer)
		return err
	})
}
