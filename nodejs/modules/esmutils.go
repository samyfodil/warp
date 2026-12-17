package modules

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

const utilsScript = "node:internal/modules/esm/utils"

func init() { register("internal/modules/esm/utils", (*mod).utilsExports) }

// esmUtils is the state of node's lib/internal/modules/esm/utils: the default conditions, the
// registries of the import() and import.meta callbacks of vm's scripts, functions and modules, keyed
// by their referrers' symbols, and the callbacks module_wrap calls with those symbols.
type esmUtils struct {
	m *mod
	f *frames

	hdo                                js.Value // util's host_defined_option_symbol
	sourceTextDefault, internalDefault js.Value // the symbols binding's
	mainContextDefault, missingFlag    js.Value
	noCallback                         js.Value

	isArray, freeze, safeSet js.Value // primordials
	weakMapGet, weakMapSet   js.Value
	weakMapHas               js.Value
	registries               js.Value // moduleRegistries, a SafeWeakMap

	moduleWrap, setImportCallback, setMetaCallback js.Value // module_wrap's
	assert, emitExperimentalWarning, getCWDURL     js.Value
	normalizeReferrerURL, maybeCacheSourceMap      js.Value
	loadPreloadModules, initializeFrozenIntrinsics js.Value

	conditions, conditionsSet js.Value // defaultConditions and defaultConditionsSet: undefined until initializeESM
	forceDefault              js.Value

	registerFn, initializeESMFn, getConditionsFn, getConditionsSetFn js.Value
	forceDefaultFn, compileFn, initializeHooksFn                     js.Value
	importMetaFn, importFn                                           js.Value // the callbacks module_wrap calls
}

func (m *mod) utilsExports() (js.Value, error) {
	r := m.r
	u := &esmUtils{m: m, f: newFrames(r, utilsScript),
		forceDefault: r.Bool(false)}
	util, err := builtin.Binding(r, "util")
	if err != nil {
		return js.Value{}, err
	}
	privateSymbols, err := util.Get("privateSymbols")
	if err != nil {
		return js.Value{}, err
	}
	if u.hdo, err = privateSymbols.Get("host_defined_option_symbol"); err != nil {
		return js.Value{}, err
	}
	symbols, err := builtin.Binding(r, "symbols")
	if err != nil {
		return js.Value{}, err
	}
	moduleWrap, err := builtin.Binding(r, "module_wrap")
	if err != nil {
		return js.Value{}, err
	}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return js.Value{}, err
	}
	modules := map[string]js.Value{}
	for _, id := range []string{"internal/source_map/source_map_cache", "internal/process/pre_execution", "internal/util",
		"internal/assert", "internal/modules/helpers"} {
		if modules[id], err = builtin.Require(r, id); err != nil {
			return js.Value{}, err
		}
	}
	for _, p := range []struct {
		dst  *js.Value
		from js.Value
		name string
	}{
		{&u.sourceTextDefault, symbols, "source_text_module_default_hdo"},
		{&u.internalDefault, symbols, "vm_dynamic_import_default_internal"},
		{&u.mainContextDefault, symbols, "vm_dynamic_import_main_context_default"},
		{&u.missingFlag, symbols, "vm_dynamic_import_missing_flag"},
		{&u.noCallback, symbols, "vm_dynamic_import_no_callback"},
		{&u.moduleWrap, moduleWrap, "ModuleWrap"},
		{&u.setImportCallback, moduleWrap, "setImportModuleDynamicallyCallback"},
		{&u.setMetaCallback, moduleWrap, "setInitializeImportMetaObjectCallback"},
		{&u.isArray, prim, "ArrayIsArray"}, {&u.freeze, prim, "ObjectFreeze"}, {&u.safeSet, prim, "SafeSet"},
		{&u.weakMapGet, prim, "WeakMapPrototypeGet"}, {&u.weakMapSet, prim, "WeakMapPrototypeSet"},
		{&u.weakMapHas, prim, "WeakMapPrototypeHas"},
		{&u.maybeCacheSourceMap, modules["internal/source_map/source_map_cache"], "maybeCacheSourceMap"},
		{&u.loadPreloadModules, modules["internal/process/pre_execution"], "loadPreloadModules"},
		{&u.initializeFrozenIntrinsics, modules["internal/process/pre_execution"], "initializeFrozenIntrinsics"},
		{&u.emitExperimentalWarning, modules["internal/util"], "emitExperimentalWarning"},
		{&u.getCWDURL, modules["internal/util"], "getCWDURL"},
		{&u.normalizeReferrerURL, modules["internal/modules/helpers"], "normalizeReferrerURL"},
	} {
		if *p.dst, err = p.from.Get(p.name); err != nil {
			return js.Value{}, err
		}
	}
	u.assert = modules["internal/assert"]
	safeWeakMap, err := prim.Get("SafeWeakMap")
	if err != nil {
		return js.Value{}, err
	}
	if u.registries, err = r.Construct(safeWeakMap, safeWeakMap); err != nil {
		return js.Value{}, err
	}
	for _, f := range []struct {
		dst    *js.Value
		name   string
		length int
		fn     js.Func
	}{
		{&u.registerFn, "registerModule", 2, u.registerModule},
		{&u.initializeESMFn, "initializeESM", 0, u.initializeESM},
		{&u.getConditionsFn, "getDefaultConditions", 0, u.getDefaultConditions},
		{&u.getConditionsSetFn, "getConditionsSet", 1, u.getConditionsSet},
		{&u.forceDefaultFn, "forceDefaultLoader", 0, u.forceDefaultLoader},
		{&u.compileFn, "compileSourceTextModule", 3, u.compileSourceTextModule},
		{&u.importMetaFn, "initializeImportMetaObject", 3, u.initializeImportMetaObject},
	} {
		if *f.dst, err = goutil.Function(r, f.name, f.length, f.fn); err != nil {
			return js.Value{}, err
		}
	}
	if u.importFn, err = goutil.AsyncFunction(r, "importModuleDynamicallyCallback", 4, u.importModuleDynamically); err != nil {
		return js.Value{}, err
	}
	u.initializeHooksFn, err = goutil.AsyncFunction(r, "initializeHooks", 0, u.initializeHooks)
	if err != nil {
		return js.Value{}, err
	}
	m.utils = u
	return u.m.object(js.Value{}, "registerModule", u.registerFn, "initializeESM", u.initializeESMFn,
		"initializeHooks", u.initializeHooksFn, "getDefaultConditions", u.getConditionsFn,
		"getConditionsSet", u.getConditionsSetFn, "loaderWorkerId", "internal/modules/esm/worker",
		"forceDefaultLoader", u.forceDefaultFn, "compileSourceTextModule", u.compileFn)
}

// getDefaultConditions is node's getDefaultConditions(): the frozen default conditions, which
// initializeESM makes.
func (u *esmUtils) getDefaultConditions(c js.FunctionCall) (out js.Value, err error) {
	err = u.f.method("getDefaultConditions", 56, 3, c.This, u.getConditionsFn, func() error {
		out = u.conditions
		return u.assertMade(u.conditions)
	})
	return out, err
}

// assertMade is node's assert(v !== undefined), in the running frame.
func (u *esmUtils) assertMade(v js.Value) error {
	if !v.IsUndefined() {
		return nil
	}
	_, err := u.m.r.Call(u.assert, js.Value{}, u.m.r.Bool(false))
	return err
}

// defaultConditions is a plain call of getDefaultConditions at line:col of fn.
func (u *esmUtils) defaultConditions(fn string, line, col int) (js.Value, error) {
	if !u.conditions.IsUndefined() {
		return u.conditions, nil
	}
	u.f.at(fn, line, col)
	return u.conditions, u.f.in("getDefaultConditions", 56, 3, func() error { return u.assertMade(u.conditions) })
}

// getConditionsSet is node's getConditionsSet(conditions): the default conditions' set for none or
// the default ones, else a new SafeSet of the array.
func (u *esmUtils) getConditionsSet(c js.FunctionCall) (out js.Value, err error) {
	const fn = "getConditionsSet"
	r, conditions := u.m.r, c.Argument(0)
	err = u.f.method(fn, 94, 50, c.This, u.getConditionsSetFn, func() error {
		if !conditions.IsUndefined() {
			def, err := u.defaultConditions(fn, 94, 50)
			if err != nil {
				return err
			}
			if !conditions.StrictEquals(def) {
				u.f.at(fn, 95, 10)
				isArray, err := r.Call(u.isArray, js.Value{}, conditions)
				if err != nil {
					return err
				}
				if !isArray.ToBoolean() {
					u.f.at(fn, 96, 13)
					return nerrors.ThrowNew(r, "", "ERR_INVALID_ARG_VALUE", "conditions", conditions, "expected an array")
				}
				u.f.at(fn, 99, 12)
				out, err = r.Construct(u.safeSet, u.safeSet, conditions)
				return err
			}
		}
		u.f.at(fn, 101, 10)
		out = u.conditionsSet
		if !out.IsUndefined() {
			return nil
		}
		return u.f.in("getDefaultConditionsSet", 66, 3, func() error { return u.assertMade(out) })
	})
	return out, err
}

// initializeESM is node's initializeESM(forceDefaultLoader = false): it makes the default
// conditions, from the options, and gives module_wrap the import.meta and import() callbacks.
func (u *esmUtils) initializeESM(c js.FunctionCall) (js.Value, error) {
	const fn = "initializeESM"
	r := u.m.r
	return js.Value{}, u.f.method(fn, 284, 3, c.This, u.initializeESMFn, func() error {
		u.forceDefault = c.Argument(0)
		if u.forceDefault.IsUndefined() {
			u.forceDefault = r.Bool(false)
		}
		if err := u.f.in("initializeDefaultConditions", 79, 23, u.initializeDefaultConditions); err != nil {
			return err
		}
		u.f.at(fn, 287, 3)
		if _, err := r.Call(u.setMetaCallback, js.Value{}, u.importMetaFn); err != nil {
			return err
		}
		u.f.at(fn, 288, 3)
		_, err := r.Call(u.setImportCallback, js.Value{}, u.importFn)
		return err
	})
}

// initializeDefaultConditions makes the frozen default conditions, node, import, module-sync under
// --experimental-require-module, node-addons but under --no-addons, and --conditions's, and their set.
func (u *esmUtils) initializeDefaultConditions() error {
	r := u.m.r
	conditions := []js.Value{u.m.str("node"), u.m.str("import")}
	if b, _ := builtin.OptionValue("--experimental-require-module").(bool); b {
		conditions = append(conditions, u.m.str("module-sync"))
	}
	if b, _ := builtin.OptionValue("--no-addons").(bool); !b {
		conditions = append(conditions, u.m.str("node-addons"))
	}
	user, _ := builtin.OptionValue("--conditions").([]any)
	for _, c := range user {
		s, _ := c.(string)
		conditions = append(conditions, u.m.str(s))
	}
	a, err := r.NewArray(conditions...)
	if err != nil {
		return err
	}
	if u.conditions, err = r.Call(u.freeze, js.Value{}, a); err != nil {
		return err
	}
	u.f.at("initializeDefaultConditions", 86, 26)
	u.conditionsSet, err = r.Construct(u.safeSet, u.safeSet, u.conditions)
	return err
}

// forceDefaultLoader is node's forceDefaultLoader(): what initializeESM was handed.
func (u *esmUtils) forceDefaultLoader(js.FunctionCall) (js.Value, error) { return u.forceDefault, nil }

// registerModule is node's registerModule(referrer, registry): the registry of the import() and
// import.meta callbacks of referrer, a script, function or module compiled with its own, under the
// symbol referrer holds, and with registry.callbackReferrer defaulting to referrer.
func (u *esmUtils) registerModule(c js.FunctionCall) (js.Value, error) {
	const fn = "registerModule"
	r := u.m.r
	referrer, registry := c.Argument(0), c.Argument(1)
	return js.Value{}, u.f.method(fn, 167, 28, c.This, u.registerFn, func() error {
		id, err := goutil.Get(r, referrer, u.hdo)
		if err != nil {
			return err
		}
		for _, s := range []js.Value{u.noCallback, u.missingFlag, u.mainContextDefault, u.internalDefault} {
			if id.StrictEquals(s) {
				return nil
			}
		}
		u.f.at(fn, 179, 3)
		key := u.m.str("callbackReferrer")
		cb, err := goutil.Get(r, registry, key)
		if err != nil {
			return err
		}
		if cb.IsNullish() {
			u.f.at(fn, 179, 29)
			if err := goutil.Set(r, registry, key, referrer); err != nil {
				return err
			}
		}
		u.f.at(fn, 180, 20)
		_, err = r.Call(u.weakMapSet, js.Value{}, u.registries, id, registry)
		return err
	})
}

// initializeImportMetaObject is the callback module_wrap calls to fill in a module's import.meta:
// the default loader's for the modules it compiles, the registry's initializeImportMeta for vm's.
func (u *esmUtils) initializeImportMetaObject(c js.FunctionCall) (js.Value, error) {
	const fn = "initializeImportMetaObject"
	r := u.m.r
	symbol, meta, wrap := c.Argument(0), c.Argument(1), c.Argument(2)
	return js.Value{}, u.f.in(fn, 200, 14, func() error {
		if symbol.StrictEquals(u.sourceTextDefault) {
			u.f.at(fn, 201, 5)
			return u.f.in("defaultInitializeImportMetaForModule", 189, 65, func() error {
				loader, err := u.cascadedLoader()
				if err != nil {
					return err
				}
				const def = "defaultInitializeImportMetaForModule"
				u.f.at(def, 190, 25)
				init, err := goutil.Get(r, loader, u.m.str("importMetaInitialize"))
				if err != nil {
					return err
				}
				u.f.at(def, 190, 64)
				url, err := goutil.Get(r, wrap, u.m.str("url"))
				if err != nil {
					return err
				}
				context, err := u.m.object(js.Value{}, "url", url)
				if err != nil {
					return err
				}
				u.f.at(def, 190, 25)
				_, err = r.Call(init, loader, meta, context)
				return err
			})
		}
		u.f.at(fn, 204, 33)
		data, err := r.Call(u.weakMapGet, js.Value{}, u.registries, symbol)
		if err != nil {
			return err
		}
		if !data.ToBoolean() {
			u.f.at(fn, 205, 3)
			url, err := goutil.Get(r, wrap, u.m.str("url"))
			if err != nil {
				return err
			}
			s, err := url.ToString()
			if err != nil {
				return err
			}
			msg, err := r.ToValue("import.meta registry not found for " + s)
			if err != nil {
				return err
			}
			_, err = r.Call(u.assert, js.Value{}, data, msg)
			return err
		}
		u.f.at(fn, 206, 11)
		init, err := goutil.Get(r, data, u.m.str("initializeImportMeta"))
		if err != nil {
			return err
		}
		u.f.at(fn, 206, 33)
		callbackReferrer, err := goutil.Get(r, data, u.m.str("callbackReferrer"))
		if err != nil || init.IsUndefined() {
			return err
		}
		u.f.at(fn, 208, 12)
		_, err = r.Call(init, js.Value{}, meta, callbackReferrer)
		return err
	})
}

// cascadedLoader is require('internal/modules/esm/loader').getOrInitializeCascadedLoader().
func (u *esmUtils) cascadedLoader() (js.Value, error) {
	loader, err := builtin.Require(u.m.r, "internal/modules/esm/loader")
	if err != nil {
		return js.Value{}, err
	}
	get, err := loader.Get("getOrInitializeCascadedLoader")
	if err != nil {
		return js.Value{}, err
	}
	return u.m.r.Call(get, loader)
}

// importModuleDynamically is node's async importModuleDynamicallyCallback(referrerSymbol, specifier,
// attributes, referrerName), the callback module_wrap calls for import(): the default loader's
// import for what node compiles itself and for vm's USE_MAIN_CONTEXT_DEFAULT_LOADER (with its
// experimental warning), the registry's importModuleDynamically for vm's own callbacks, and
// otherwise the error saying there is none.
func (u *esmUtils) importModuleDynamically(c js.FunctionCall) (js.Value, error) {
	v, err := u.importModuleDynamicallyBody(c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3))
	return goutil.Settle(u.m.r, v, err)
}

func (u *esmUtils) importModuleDynamicallyBody(symbol, specifier, attributes, referrerName js.Value) (out js.Value, err error) {
	const fn = "importModuleDynamicallyCallback"
	r := u.m.r
	err = u.f.in(fn, 249, 23, func() (err error) {
		switch {
		case symbol.StrictEquals(u.mainContextDefault):
			u.f.at(fn, 250, 5)
			if _, err := r.Call(u.emitExperimentalWarning, js.Value{}, u.m.str("vm.USE_MAIN_CONTEXT_DEFAULT_LOADER")); err != nil {
				return err
			}
			u.f.at(fn, 251, 12)
			out, err = u.importForScript(specifier, attributes, referrerName)
			return err
		case symbol.StrictEquals(u.internalDefault):
			u.f.at(fn, 256, 12)
			out, err = u.importForScript(specifier, attributes, referrerName)
			return err
		case symbol.StrictEquals(u.sourceTextDefault):
			u.f.at(fn, 260, 12)
			out, err = u.importForModule(specifier, attributes, referrerName)
			return err
		}
		u.f.at(fn, 263, 24)
		has, err := r.Call(u.weakMapHas, js.Value{}, u.registries, symbol)
		if err != nil {
			return err
		}
		if has.ToBoolean() {
			u.f.at(fn, 264, 76)
			data, err := r.Call(u.weakMapGet, js.Value{}, u.registries, symbol)
			if err != nil {
				return err
			}
			u.f.at(fn, 264, 13)
			importDynamically, err := data.Get("importModuleDynamically")
			if err != nil {
				return err
			}
			u.f.at(fn, 264, 38)
			callbackReferrer, err := data.Get("callbackReferrer")
			if err != nil {
				return err
			}
			if !importDynamically.IsUndefined() {
				u.f.at(fn, 266, 14)
				out, err = r.Call(importDynamically, js.Value{}, specifier, callbackReferrer, attributes)
				return err
			}
		}
		if symbol.StrictEquals(u.missingFlag) {
			u.f.at(fn, 270, 11)
			return nerrors.ThrowNew(r, "", "ERR_VM_DYNAMIC_IMPORT_CALLBACK_MISSING_FLAG")
		}
		u.f.at(fn, 272, 9)
		return nerrors.ThrowNew(r, "", "ERR_VM_DYNAMIC_IMPORT_CALLBACK_MISSING")
	})
	return out, err
}

// importForScript is node's defaultImportModuleDynamicallyForScript(specifier, attributes,
// referrerName): the default loader's import, from the referrer's URL.
func (u *esmUtils) importForScript(specifier, attributes, referrerName js.Value) (out js.Value, err error) {
	const fn = "defaultImportModuleDynamicallyForScript"
	r := u.m.r
	err = u.f.in(fn, 232, 21, func() error {
		parentURL, err := r.Call(u.normalizeReferrerURL, js.Value{}, referrerName)
		if err != nil {
			return err
		}
		u.f.at(fn, 233, 65)
		loader, err := u.cascadedLoader()
		if err != nil {
			return err
		}
		u.f.at(fn, 234, 31)
		out, err = u.loaderImport(loader, specifier, parentURL, attributes)
		return err
	})
	return out, err
}

// importForModule is node's defaultImportModuleDynamicallyForModule(specifier, attributes,
// referrerName): the default loader's import, from the module's URL.
func (u *esmUtils) importForModule(specifier, attributes, referrerName js.Value) (out js.Value, err error) {
	const fn = "defaultImportModuleDynamicallyForModule"
	err = u.f.in(fn, 220, 65, func() error {
		loader, err := u.cascadedLoader()
		if err != nil {
			return err
		}
		u.f.at(fn, 221, 31)
		out, err = u.loaderImport(loader, specifier, referrerName, attributes)
		return err
	})
	return out, err
}

// loaderImport is cascadedLoader.import(specifier, parentURL, attributes).
func (u *esmUtils) loaderImport(loader, specifier, parentURL, attributes js.Value) (js.Value, error) {
	r := u.m.r
	imp, err := goutil.Get(r, loader, u.m.str("import"))
	if err != nil {
		return js.Value{}, err
	}
	return r.Call(imp, loader, specifier, parentURL, attributes)
}

// initializeHooks is node's async initializeHooks(): the loader's customization hooks, set on the
// cascaded loader before the --require modules load, with each --experimental-loader registered in
// turn, awaited, from the working directory's URL.
func (u *esmUtils) initializeHooks(c js.FunctionCall) (js.Value, error) {
	const fn = "initializeHooks"
	r := u.m.r
	var hooks js.Value
	var loaders []any
	var parentURL js.Value
	err := u.f.method(fn, 306, 21, c.This, u.initializeHooksFn, func() error {
		loaders, _ = builtin.OptionValue("--experimental-loader").([]any)
		mod, err := builtin.Require(r, "internal/modules/esm/hooks")
		if err != nil {
			return err
		}
		ctor, err := mod.Get("Hooks")
		if err != nil {
			return err
		}
		u.f.at(fn, 307, 65)
		loader, err := u.cascadedLoader()
		if err != nil {
			return err
		}
		u.f.at(fn, 309, 17)
		if hooks, err = r.Construct(ctor, ctor); err != nil {
			return err
		}
		u.f.at(fn, 310, 18)
		set, err := goutil.Get(r, loader, u.m.str("setCustomizations"))
		if err != nil {
			return err
		}
		if _, err := r.Call(set, loader, hooks); err != nil {
			return err
		}
		u.f.at(fn, 319, 3)
		if _, err := r.Call(u.loadPreloadModules, js.Value{}); err != nil {
			return err
		}
		u.f.at(fn, 320, 3)
		if _, err := r.Call(u.initializeFrozenIntrinsics, js.Value{}); err != nil {
			return err
		}
		u.f.at(fn, 322, 21)
		cwd, err := r.Call(u.getCWDURL, js.Value{})
		if err != nil {
			return err
		}
		u.f.at(fn, 322, 32)
		parentURL, err = goutil.Get(r, cwd, u.m.str("href"))
		return err
	})
	if err != nil || len(loaders) == 0 {
		return goutil.Settle(r, hooks, err)
	}
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	return p, u.registerLoaders(p, hooks, parentURL, loaders)
}

// registerLoaders awaits hooks.register(loaders[0], parentURL), then registers the rest, and settles
// p, initializeHooks' promise, with hooks or what a registration throws.
func (u *esmUtils) registerLoaders(p, hooks, parentURL js.Value, loaders []any) error {
	r := u.m.r
	if len(loaders) == 0 {
		return r.ResolvePromise(p, hooks)
	}
	var registered js.Value
	err := u.f.in("initializeHooks", 324, 17, func() error {
		register, err := goutil.Get(r, hooks, u.m.str("register"))
		if err != nil {
			return err
		}
		url, _ := loaders[0].(string)
		registered, err = r.Call(register, hooks, u.m.str(url), parentURL)
		return err
	})
	if err != nil {
		x, ok := goutil.Thrown(err)
		if !ok {
			return err
		}
		return r.RejectPromise(p, x)
	}
	return goutil.Await(r, registered, func(js.Value) error {
		return u.registerLoaders(p, hooks, parentURL, loaders[1:])
	}, func(reason js.Value) error {
		return r.RejectPromise(p, reason)
	})
}

// compileSourceTextModule is node's compileSourceTextModule(url, source, cascadedLoader): the
// module's ModuleWrap, which with a loader gets the default import.meta and import() handling, and
// its source map cached.
func (u *esmUtils) compileSourceTextModule(c js.FunctionCall) (out js.Value, err error) {
	const fn = "compileSourceTextModule"
	r := u.m.r
	url, source, loader := c.Argument(0), c.Argument(1), c.Argument(2)
	err = u.f.method(fn, 344, 16, c.This, u.compileFn, func() error {
		hdo := js.Value{}
		if loader.ToBoolean() {
			hdo = u.sourceTextDefault
		}
		zero := r.Number(0)
		if out, err = r.Construct(u.moduleWrap, u.moduleWrap, url, js.Value{}, source, zero, zero, hdo); err != nil {
			return err
		}
		if !loader.ToBoolean() {
			return nil
		}
		u.f.at(fn, 350, 12)
		key := u.m.str("sourceMapURL")
		sourceMapURL, err := out.GetKey(key)
		if err != nil || !sourceMapURL.ToBoolean() {
			return err
		}
		u.f.at(fn, 351, 63)
		if sourceMapURL, err = out.GetKey(key); err != nil {
			return err
		}
		u.f.at(fn, 351, 5)
		_, err = r.Call(u.maybeCacheSourceMap, js.Value{}, url, source, out, r.Bool(false), js.Value{}, sourceMapURL)
		return err
	})
	return out, err
}
