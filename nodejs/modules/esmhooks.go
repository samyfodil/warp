package modules

import (
	"strings"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
)

const esmHooksScript = "node:internal/modules/esm/hooks"

func init() { register("internal/modules/esm/hooks", (*mod).esmHooksExports) }

var (
	hooksChains    = js.NewPrivate("Hooks#chains")
	hooksValidated = js.NewPrivate("Hooks#validatedUrls")
	proxyLock      = js.NewPrivate("HooksProxy#lock")
	proxyWorker    = js.NewPrivate("HooksProxy#worker")
	proxyLastID    = js.NewPrivate("HooksProxy#workerNotificationLastId")
	proxyPending   = js.NewPrivate("HooksProxy#numberOfPendingAsyncResponses")
	proxyReady     = js.NewPrivate("HooksProxy#isReady")
	proxyMeta      = js.NewPrivate("HooksProxy#importMetaInitializer")
)

// esmHooks is node's esm/hooks: Hooks, the chains of resolve and load hooks the hooks thread runs, and
// HooksProxy, the main thread's requests to that thread.
type esmHooks struct {
	m *mod
	f *frames
	// nextFrames are the frames of nextResolve and nextLoad, whose sites share lines and columns.
	nextFrames map[string]*frames
	debug      *builtin.Debug

	importAssertionWarned, globalPreloadWarned bool
	importMetaInitializer, messageChannel      js.Value // module variables, set on first use

	hooksClass, proxyClass                                                       js.Value
	registerFn, addFn, resolveFn, resolveSyncFn, loadFn, forceFn, metaFn         js.Value
	waitFn, asyncRequestFn, syncRequestFn, proxyMetaFn                           js.Value
	process, requireBuiltin, defaultResolve, throwIfInvalidParentURL             js.Value
	getDefaultConditions, loaderWorkerID, validateString, validateObject         js.Value
	urlParse, receiveMessageOnPort, isAnyArrayBuffer, isArrayBufferView          js.Value
	kEmptyObject, deserializeError, sharedMemoryByteLength, workerToMain         js.Value
	kUnsettledTopLevelAwait, arrayPush, arrayPushApply, atomicsLoad, atomicsWait js.Value
	atomicsWaitAsync, int32Array, objectAssign, objectDefineProperty, promise    js.Value
	reflectSet, safeSet, setHas, setAdd, sharedArrayBuffer                       js.Value
}

// hookMeta is the meta a chain's run keeps, which no hook sees.
type hookMeta struct {
	chainFinished, shortCircuited bool
	context                       js.Value
	hookErrIdentifier, hookName   string
	hooks                         js.Value // the Hooks whose chain runs
}

func (m *mod) esmHooksExports() (js.Value, error) {
	h := &esmHooks{m: m, f: newFrames(m.r, esmHooksScript), debug: builtin.Debuglog(m.r, "esm"),
		nextFrames: map[string]*frames{"nextResolve": newFrames(m.r, esmHooksScript), "nextLoad": newFrames(m.r, esmHooksScript)}}
	if err := h.setup(); err != nil {
		return js.Value{}, err
	}
	return m.object(js.Value{}, "Hooks", h.hooksClass, "HooksProxy", h.proxyClass)
}

func (h *esmHooks) setup() error {
	r := h.m.r
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	if h.requireBuiltin, err = builtin.RequireBuiltin(r); err != nil {
		return err
	}
	global, err := prim.Get("globalThis")
	if err != nil {
		return err
	}
	if h.sharedArrayBuffer, err = global.Get("SharedArrayBuffer"); err != nil {
		return err
	}
	mods := map[string]js.Value{}
	for _, id := range []string{"internal/errors", "internal/url", "worker_threads", "internal/util/types",
		"internal/validators", "internal/util", "internal/modules/esm/resolve", "internal/modules/esm/utils",
		"internal/error_serdes", "internal/modules/esm/shared_constants"} {
		if mods[id], err = builtin.Require(r, id); err != nil {
			return err
		}
	}
	errorsBinding, err := builtin.Binding(r, "errors")
	if err != nil {
		return err
	}
	exitCodes, err := errorsBinding.Get("exitCodes")
	if err != nil {
		return err
	}
	if h.process, err = require.Require(r, "process"); err != nil {
		return err
	}
	for _, p := range []struct {
		dst  *js.Value
		from js.Value
		name string
	}{
		{&h.arrayPush, prim, "ArrayPrototypePush"},
		{&h.arrayPushApply, prim, "ArrayPrototypePushApply"},
		{&h.atomicsLoad, prim, "AtomicsLoad"},
		{&h.atomicsWait, prim, "AtomicsWait"},
		{&h.atomicsWaitAsync, prim, "AtomicsWaitAsync"},
		{&h.int32Array, prim, "Int32Array"},
		{&h.objectAssign, prim, "ObjectAssign"},
		{&h.objectDefineProperty, prim, "ObjectDefineProperty"},
		{&h.promise, prim, "Promise"},
		{&h.reflectSet, prim, "ReflectSet"},
		{&h.safeSet, prim, "SafeSet"},
		{&h.kUnsettledTopLevelAwait, exitCodes, "kUnsettledTopLevelAwait"},
		{&h.urlParse, mods["internal/url"], "URLParse"},
		{&h.receiveMessageOnPort, mods["worker_threads"], "receiveMessageOnPort"},
		{&h.isAnyArrayBuffer, mods["internal/util/types"], "isAnyArrayBuffer"},
		{&h.isArrayBufferView, mods["internal/util/types"], "isArrayBufferView"},
		{&h.validateObject, mods["internal/validators"], "validateObject"},
		{&h.validateString, mods["internal/validators"], "validateString"},
		{&h.kEmptyObject, mods["internal/util"], "kEmptyObject"},
		{&h.defaultResolve, mods["internal/modules/esm/resolve"], "defaultResolve"},
		{&h.throwIfInvalidParentURL, mods["internal/modules/esm/resolve"], "throwIfInvalidParentURL"},
		{&h.getDefaultConditions, mods["internal/modules/esm/utils"], "getDefaultConditions"},
		{&h.loaderWorkerID, mods["internal/modules/esm/utils"], "loaderWorkerId"},
		{&h.deserializeError, mods["internal/error_serdes"], "deserializeError"},
		{&h.sharedMemoryByteLength, mods["internal/modules/esm/shared_constants"], "SHARED_MEMORY_BYTE_LENGTH"},
		{&h.workerToMain, mods["internal/modules/esm/shared_constants"], "WORKER_TO_MAIN_THREAD_NOTIFICATION"},
	} {
		if *p.dst, err = p.from.Get(p.name); err != nil {
			return err
		}
	}
	setProto, err := h.safeSet.Get("prototype")
	if err != nil {
		return err
	}
	if h.setHas, err = setProto.Get("has"); err != nil {
		return err
	}
	if h.setAdd, err = setProto.Get("add"); err != nil {
		return err
	}
	return h.classes()
}

func (h *esmHooks) classes() error {
	r := h.m.r
	var err error
	if h.hooksClass, err = goutil.Class(r, "Hooks", 0, r.NewScopedFunction, h.newHooks); err != nil {
		return err
	}
	if h.proxyClass, err = goutil.Class(r, "HooksProxy", 0, r.NewScopedFunction, h.newProxy); err != nil {
		return err
	}
	type method struct {
		dst    *js.Value
		name   string
		length int
		async  bool
		fn     js.Func
	}
	for _, c := range []struct {
		class   js.Value
		methods []method
	}{
		{h.hooksClass, []method{
			{&h.registerFn, "register", 4, true, h.register},
			{&h.addFn, "addCustomLoader", 3, false, h.addCustomLoader},
			{&h.resolveFn, "resolve", 2, true, h.resolve},
			{&h.resolveSyncFn, "resolveSync", 3, false, h.resolveSync},
			{&h.loadFn, "load", 1, true, h.load},
			{&h.forceFn, "forceLoadHooks", 0, false, h.forceLoadHooks},
			{&h.metaFn, "importMetaInitialize", 3, false, h.importMetaInitialize},
		}},
		{h.proxyClass, []method{
			{&h.waitFn, "waitForWorker", 0, false, h.waitForWorker},
			{&h.asyncRequestFn, "makeAsyncRequest", 2, true, h.makeAsyncRequest},
			{&h.syncRequestFn, "makeSyncRequest", 2, false, h.makeSyncRequest},
			{&h.proxyMetaFn, "importMetaInitialize", 3, false, h.proxyImportMetaInitialize},
		}},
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
		if err := proto.SetPrototype(h.m.null); err != nil {
			return err
		}
	}
	return nil
}

func (h *esmHooks) call(f js.Value, args ...js.Value) (js.Value, error) {
	return h.m.r.Call(f, js.Value{}, args...)
}

func (h *esmHooks) get(o js.Value, key string) (js.Value, error) {
	return goutil.Get(h.m.r, o, h.m.str(key))
}

// throwError throws new codes[code](...args).
func (h *esmHooks) throwError(code string, args ...js.Value) error {
	return nerrors.Throw(nerrors.New(h.m.r, "", code, args...))
}

// own is this.#name: this's private p, or the TypeError reading it off an object of another class
// throws.
func (h *esmHooks) own(this js.Value, p js.Private, name string) (js.Value, error) {
	if !this.IsObject() || !this.HasPrivate(p) {
		return js.Value{}, h.m.r.ThrowTypeError("Cannot read private member %s from an object whose class did not declare it", name)
	}
	return this.GetPrivate(p)
}

// initPrivate is a class field's definition of this.#name.
func (h *esmHooks) initPrivate(this js.Value, p js.Private, name string, v js.Value) error {
	if this.HasPrivate(p) {
		return h.m.r.ThrowTypeError("Cannot initialize %s twice on the same object", name)
	}
	return this.SetPrivate(p, v)
}

// log is debug(msg, ...args) of the esm section, its arguments made only when it is on.
func (h *esmHooks) log(msg string, args func() ([]js.Value, error)) error {
	if !h.debug.On() {
		return nil
	}
	a, err := args()
	if err != nil {
		return err
	}
	return h.debug.Log(append([]js.Value{h.m.str(msg)}, a...)...)
}

// newHooks is Hooks' constructor: its fields, the chains holding node's default resolve and load.
func (h *esmHooks) newHooks(c js.FunctionCall) (js.Value, error) {
	r, this := h.m.r, c.This
	return js.Value{}, h.f.construct("Hooks", 131, 13, this, func() error {
		load, err := h.call(h.requireBuiltin, h.m.str("internal/modules/esm/load"))
		if err != nil {
			return err
		}
		h.f.constructAt("Hooks", 131, 50)
		defaultLoad, err := h.get(load, "defaultLoad")
		if err != nil {
			return err
		}
		resolveEntry, err := h.m.object(js.Value{}, "fn", h.defaultResolve, "url", resolveScript)
		if err != nil {
			return err
		}
		loadEntry, err := h.m.object(js.Value{}, "fn", defaultLoad, "url", "node:internal/modules/esm/load")
		if err != nil {
			return err
		}
		resolveChain, err := r.NewArray(resolveEntry)
		if err != nil {
			return err
		}
		loadChain, err := r.NewArray(loadEntry)
		if err != nil {
			return err
		}
		chains, err := h.m.object(js.Value{}, "resolve", resolveChain, "load", loadChain)
		if err != nil {
			return err
		}
		if err := h.initPrivate(this, hooksChains, "#chains", chains); err != nil {
			return err
		}
		h.f.constructAt("Hooks", 137, 19)
		validated, err := r.Construct(h.safeSet, js.Value{})
		if err != nil {
			return err
		}
		if err := h.initPrivate(this, hooksValidated, "#validatedUrls", validated); err != nil {
			return err
		}
		return this.DefineDataProperty("allowImportMetaResolve", r.Bool(false), true, true, true)
	})
}

// register is Hooks' async register(urlOrSpecifier, parentURL, data, isInternal): the hooks a
// loader module exports added to the chains, the module imported or, internal, required.
func (h *esmHooks) register(c js.FunctionCall) (js.Value, error) {
	const fn = "register"
	this := c.This.Keep()
	url, parent, data, internal := c.Argument(0).Keep(), c.Argument(1).Keep(), c.Argument(2).Keep(), c.Argument(3)
	return h.m.callAsync(h.f.site(fn, 149, 28), this, h.registerFn, func(a asyncCall) error {
		loader, err := h.call(h.requireBuiltin, h.m.str("internal/modules/esm/loader"))
		if err != nil {
			return err
		}
		h.f.at(fn, 149, 67)
		cascaded, err := h.m.invoke(loader, "getOrInitializeCascadedLoader", "require(...).getOrInitializeCascadedLoader")
		if err != nil {
			return err
		}
		add := func(exports js.Value) error {
			h.f.at(fn, 157, 16)
			res, err := h.m.invoke(this, "addCustomLoader", "this.addCustomLoader", url, exports, data)
			if err != nil {
				return err
			}
			return a.then(res, h.f.site(fn, 157, 5), this, func(js.Value) error { return a.ret(js.Value{}) })
		}
		if internal.ToBoolean() {
			h.f.at(fn, 151, 7)
			exports, err := h.call(h.requireBuiltin, url)
			if err != nil {
				return err
			}
			return add(exports)
		}
		h.f.at(fn, 152, 34)
		p, err := h.m.invoke(cascaded, "import", "cascadedLoader.import", url, parent, h.kEmptyObject)
		if err != nil {
			return err
		}
		return a.then(p, h.f.site(fn, 152, 7), this, add)
	})
}

// addCustomLoader is Hooks' addCustomLoader(url, exports, data): the resolve and load hooks of
// exports put atop the chains, and what their initialize returns for data.
func (h *esmHooks) addCustomLoader(c js.FunctionCall) (out js.Value, err error) {
	const fn = "addCustomLoader"
	r, this := h.m.r, c.This
	url, exports, data := c.Argument(0), c.Argument(1), c.Argument(2)
	err = h.f.method(fn, 173, 9, this, h.addFn, func() error {
		var initialize, resolve, load js.Value
		if err := h.f.in("pluckHooks", 658, 3, func() (err error) {
			initialize, resolve, load, err = h.pluckHooks(exports)
			return err
		}); err != nil {
			return err
		}
		for _, k := range []struct {
			hook js.Value
			key  string
			line int
		}{{resolve, "resolve", 176}, {load, "load", 180}} {
			if !k.hook.ToBoolean() {
				continue
			}
			h.f.at(fn, k.line, 25)
			chains, err := h.own(this, hooksChains, "#chains")
			if err != nil {
				return err
			}
			chain, err := chains.Get(k.key)
			if err != nil {
				return err
			}
			next, err := lastOf(chain)
			if err != nil {
				return err
			}
			entry, err := h.m.object(h.m.null, "fn", k.hook, "url", url, "next", next)
			if err != nil {
				return err
			}
			h.f.at(fn, k.line+1, 7)
			if _, err := h.call(h.arrayPush, chain, entry); err != nil {
				return err
			}
		}
		if initialize.IsNullish() {
			return nil
		}
		h.f.at(fn, 183, 24)
		if !initialize.IsFunction() {
			return r.ThrowTypeError("initialize is not a function")
		}
		out, err = r.Call(initialize, js.Value{}, data)
		return err
	})
	return out, err
}

// lastOf is chain[chain.length - 1].
func lastOf(chain js.Value) (js.Value, error) {
	n, err := chain.Get("length")
	if err != nil {
		return js.Value{}, err
	}
	l, err := n.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	return chain.GetIndex(int64(l) - 1)
}

// pluckHooks is node's pluckHooks({ globalPreload, initialize, resolve, load }): the hooks a loader's
// exports give, warning once that globalPreload is gone.
func (h *esmHooks) pluckHooks(exports js.Value) (initialize, resolve, load js.Value, err error) {
	var v [4]js.Value
	for i, k := range []string{"globalPreload", "initialize", "resolve", "load"} {
		if exports.IsNullish() {
			_, err = goutil.Destructure(h.m.r, exports, k, "")
			return
		}
		if v[i], err = goutil.Get(h.m.r, exports, h.m.str(k)); err != nil {
			return
		}
	}
	globalPreload := v[0]
	if v[2].ToBoolean() {
		resolve = v[2]
	}
	if v[3].ToBoolean() {
		load = v[3]
	}
	if v[1].ToBoolean() {
		return v[1], resolve, load, nil
	}
	if globalPreload.ToBoolean() && !h.globalPreloadWarned {
		h.f.at("pluckHooks", 675, 13)
		if _, err = h.m.invoke(h.process, "emitWarning", "process.emitWarning",
			h.m.str("`globalPreload` has been removed; use `initialize` instead."), h.m.str("UnsupportedWarning")); err != nil {
			return
		}
		h.globalPreloadWarned = true
	}
	return js.Value{}, resolve, load, nil
}

// emitImportAssertionWarning warns once that importAssertions is importAttributes now.
func (h *esmHooks) emitImportAssertionWarning() error {
	if h.importAssertionWarned {
		return nil
	}
	h.importAssertionWarned = true
	_, err := h.m.invoke(h.process, "emitWarning", "process.emitWarning",
		h.m.str("Use `importAttributes` instead of `importAssertions`"), h.m.str("ExperimentalWarning"))
	return err
}

// warnAssertion is a call of emitImportAssertionWarning.
func (h *esmHooks) warnAssertion() error {
	return h.f.in("emitImportAssertionWarning", 74, 13, h.emitImportAssertionWarning)
}

// defineAlias is node's defineImportAssertionAlias(context): context with importAssertions an
// accessor of its importAttributes that warns.
func (h *esmHooks) defineAlias(context js.Value) (out js.Value, err error) {
	r := h.m.r
	err = h.f.in("defineImportAssertionAlias", 79, 10, func() error {
		var get, set js.Value
		get, err := r.NewMethod("get", 0, func(c js.FunctionCall) (v js.Value, err error) {
			err = h.f.method("get", 83, 7, c.This, get, func() error {
				if err := h.warnAssertion(); err != nil {
					return err
				}
				h.f.at("get", 84, 19)
				v, err = h.get(c.This, "importAttributes")
				return err
			})
			return v, err
		})
		if err != nil {
			return err
		}
		get = get.Keep()
		set, err = r.NewMethod("set", 1, func(c js.FunctionCall) (v js.Value, err error) {
			err = h.f.method("set", 87, 7, c.This, set, func() error {
				if err := h.warnAssertion(); err != nil {
					return err
				}
				h.f.at("set", 88, 14)
				v, err = h.call(h.reflectSet, c.This, h.m.str("importAttributes"), c.Argument(0))
				return err
			})
			return v, err
		})
		if err != nil {
			return err
		}
		set = set.Keep()
		desc, err := h.m.object(h.m.null, "configurable", true, "get", get, "set", set)
		if err != nil {
			return err
		}
		out, err = h.call(h.objectDefineProperty, context, h.m.str("importAssertions"), desc)
		return err
	})
	return out, err
}

// validateArgs is a chain's check of what a hook hands its next hook: a resolve hook's specifier
// and context, a load hook's url and context.
func (h *esmHooks) validateArgs(meta *hookMeta, id string, arg0, ctx js.Value) error {
	const fn = "validateArgs"
	r := h.m.r
	if meta.hookName == "resolve" {
		return h.f.in(fn, 221, 7, func() error {
			if _, err := h.call(h.validateString, arg0, h.m.str(id+" specifier")); err != nil {
				return err
			}
			if !ctx.ToBoolean() {
				return nil
			}
			h.f.at(fn, 226, 18)
			_, err := h.call(h.validateObject, ctx, h.m.str(id+" context"))
			return err
		})
	}
	return h.f.in(fn, 350, 15, func() error {
		if !arg0.IsString() {
			return h.throwError("ERR_INVALID_ARG_TYPE", h.m.str(id+" url"), h.m.str("a URL string"), arg0)
		}
		h.f.at(fn, 358, 18)
		validated, err := h.own(meta.hooks, hooksValidated, "#validatedUrls")
		if err != nil {
			return err
		}
		h.f.at(fn, 358, 32)
		has, err := r.Call(h.setHas, validated, arg0)
		if err != nil {
			return err
		}
		if !has.ToBoolean() {
			h.f.at(fn, 360, 14)
			can, err := h.call(h.m.urlCanParse, arg0)
			if err != nil {
				return err
			}
			if !can.ToBoolean() {
				h.f.at(fn, 361, 17)
				return h.throwError("ERR_INVALID_ARG_VALUE", h.m.str(id+" url"), arg0, h.m.str("should be a URL string"))
			}
			h.f.at(fn, 368, 29)
			if _, err := r.Call(h.setAdd, validated, arg0); err != nil {
				return err
			}
		}
		if !ctx.ToBoolean() {
			return nil
		}
		h.f.at(fn, 371, 18)
		_, err = h.call(h.validateObject, ctx, h.m.str(id+" context"))
		return err
	})
}

// validateOutput is a chain's check that a hook returned an object.
func (h *esmHooks) validateOutput(meta *hookMeta, id string, output js.Value) error {
	line := 230
	if meta.hookName == "load" {
		line = 375
	}
	return h.f.in("validateOutput", line, 15, func() error {
		if output.TypeOf() == "object" && !output.IsNull() {
			return nil
		}
		return h.throwError("ERR_INVALID_RETURN_VALUE", h.m.str("an object"), h.m.str(id), output)
	})
}

// shortCircuited is output?.shortCircuit === true.
func (h *esmHooks) shortCircuited(output js.Value) (bool, error) {
	if output.IsNullish() {
		return false, nil
	}
	v, err := h.get(output, "shortCircuit")
	return v.StrictEquals(h.m.r.Bool(true)), err
}

// hookEntry is a chain entry taken apart, and the next function of the entry below it.
type hookEntry struct {
	hook, url, next, nextNext js.Value
	nextName                  string
}

// nextHookFactory is node's nextHookFactory(current, meta, validators): the next<HookName>
// function that runs current's hook, handing it the next function of the entry below.
func (h *esmHooks) nextHookFactory(current js.Value, meta *hookMeta) (js.Value, error) {
	const fn = "nextHookFactory"
	r := h.m.r
	var e hookEntry
	for _, k := range []struct {
		dst  *js.Value
		key  string
		line int
	}{{&e.hook, "fn", 708}, {&e.url, "url", 709}, {&e.next, "next", 710}} {
		h.f.at(fn, k.line, 5)
		v, err := h.get(current, k.key)
		if err != nil {
			return js.Value{}, err
		}
		*k.dst = v.Keep()
	}
	e.nextName = "next" + strings.ToUpper(meta.hookName[:1]) + meta.hookName[1:]
	if e.next.ToBoolean() {
		h.f.at(fn, 722, 20)
		next, err := h.nextHookValue(e.next, meta)
		if err != nil {
			return js.Value{}, err
		}
		e.nextNext = next.Keep()
	} else {
		var tooFar js.Value
		tooFar, err := goutil.Function(r, "chainAdvancedTooFar", 0, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, h.f.method("chainAdvancedTooFar", 726, 13, c.This, tooFar, func() error {
				return h.throwError("ERR_INTERNAL_ASSERTION",
					h.m.str("ESM custom loader '"+meta.hookName+"' advanced beyond the end of the chain."))
			})
		})
		if err != nil {
			return js.Value{}, err
		}
		tooFar = tooFar.Keep()
		e.nextNext = tooFar
	}
	h.f.at(fn, 732, 10)
	var self js.Value
	self, err := goutil.AsyncFunction(r, e.nextName, 0, func(c js.FunctionCall) (js.Value, error) {
		return h.nextHook(c, self, meta, &e)
	})
	if err != nil {
		return js.Value{}, err
	}
	self = self.Keep()
	return self, nil
}

// nextHookValue is nextHookFactory(current, meta, ...) called in its own frame.
func (h *esmHooks) nextHookValue(current js.Value, meta *hookMeta) (out js.Value, err error) {
	err = h.f.in("nextHookFactory", 708, 5, func() (err error) {
		out, err = h.nextHookFactory(current, meta)
		return err
	})
	return out, err
}

// nextHook is a call of next<HookName>(arg0, context): the hook run with the chain's context, what
// it gave the next hook and returned checked.
func (h *esmHooks) nextHook(c js.FunctionCall, self js.Value, meta *hookMeta, e *hookEntry) (js.Value, error) {
	r, name := h.m.r, e.nextName
	f := h.nextFrames[name]
	arg0, context := c.Argument(0).Keep(), c.Argument(1).Keep()
	return h.m.callAsync(f.site(name, 735, 35), js.Value{}, self, func(a asyncCall) error {
		url, err := text(e.url)
		if err != nil {
			return err
		}
		meta.hookErrIdentifier = url + " '" + meta.hookName + "'"
		f.at(name, 737, 7)
		if err := h.validateArgs(meta, meta.hookErrIdentifier+" hook's "+name+"()", arg0, context); err != nil {
			return err
		}
		f.at(name, 739, 35)
		if url, err = text(e.url); err != nil {
			return err
		}
		outputID := url + " '" + meta.hookName + "' hook's " + name + "()"
		if !e.next.ToBoolean() {
			meta.chainFinished = true
		}
		if context.ToBoolean() {
			f.at(name, 745, 9)
			if _, err := h.call(h.objectAssign, meta.context, context); err != nil {
				return err
			}
		}
		f.at(name, 748, 28)
		if !e.hook.IsFunction() {
			return r.ThrowTypeError("hook is not a function")
		}
		res, err := r.Call(e.hook, js.Value{}, arg0, meta.context, e.nextNext)
		if err != nil {
			return err
		}
		return a.then(res, f.site(name, 748, 22), js.Value{}, func(output js.Value) error {
			f.at(name, 749, 7)
			if err := h.validateOutput(meta, outputID, output); err != nil {
				return err
			}
			f.at(name, 751, 19)
			short, err := h.shortCircuited(output)
			if err != nil {
				return err
			}
			if short {
				meta.shortCircuited = true
			}
			return a.ret(output)
		})
	})
}

// chainOf is this.#chains[kind], read at line:col of fn.
func (h *esmHooks) chainOf(this js.Value, kind, fn string, line, col int) (js.Value, error) {
	h.f.at(fn, line, col)
	chains, err := h.own(this, hooksChains, "#chains")
	if err != nil {
		return js.Value{}, err
	}
	return chains.Get(kind)
}

// run starts a chain: its top entry's next function called with arg0 and context, its importAssertions
// aliased, at line of fn (the factory at fcol, the alias at acol and the call at ccol).
func (h *esmHooks) run(fn string, line, fcol, acol, ccol int, chain, arg0, context js.Value, meta *hookMeta) (js.Value, error) {
	h.f.at(fn, line-2, fcol)
	top, err := lastOf(chain)
	if err != nil {
		return js.Value{}, err
	}
	next, err := h.nextHookValue(top, meta)
	if err != nil {
		return js.Value{}, err
	}
	h.f.at(fn, line, acol)
	aliased, err := h.defineAlias(context)
	if err != nil {
		return js.Value{}, err
	}
	h.f.at(fn, line, ccol)
	return h.m.r.Call(next, js.Value{}, arg0, aliased)
}

// settle is a chain's end: what its run returned checked, and the chain finished or short-circuited.
func (h *esmHooks) settle(fn string, out js.Value, meta *hookMeta, line, shortCol, incompleteLine int) error {
	h.f.at(fn, line, 5)
	if err := h.validateOutput(meta, meta.hookErrIdentifier, out); err != nil {
		return err
	}
	h.f.at(fn, line+2, shortCol)
	short, err := h.shortCircuited(out)
	if err != nil {
		return err
	}
	if short {
		meta.shortCircuited = true
	}
	if !meta.chainFinished && !meta.shortCircuited {
		h.f.at(fn, incompleteLine, 13)
		return h.throwError("ERR_LOADER_CHAIN_INCOMPLETE", h.m.str(meta.hookErrIdentifier))
	}
	return nil
}

// badProperty throws ERR_INVALID_RETURN_PROPERTY_VALUE(expected, id, name, v) at line:13 of fn.
func (h *esmHooks) badProperty(fn string, line int, expected, id, name string, v js.Value) error {
	h.f.at(fn, line, 13)
	return h.throwError("ERR_INVALID_RETURN_PROPERTY_VALUE", h.m.str(expected), h.m.str(id), h.m.str(name), v)
}

// resolve is Hooks' async resolve(originalSpecifier, parentURL, importAttributes): the resolve
// chain run, its { format, importAttributes, url } checked.
func (h *esmHooks) resolve(c js.FunctionCall) (js.Value, error) {
	const fn = "resolve"
	r, this := h.m.r, c.This.Keep()
	specifier, parent, attributes := c.Argument(0).Keep(), c.Argument(1).Keep(), c.Argument(2).Keep()
	return h.m.callAsync(h.f.site(fn, 204, 5), this, h.resolveFn, func(a asyncCall) error {
		var err error
		if attributes.IsUndefined() {
			if attributes, err = h.m.object(h.m.null); err != nil {
				return err
			}
		}
		if _, err := h.call(h.throwIfInvalidParentURL, parent); err != nil {
			return err
		}
		chain, err := h.chainOf(this, "resolve", fn, 206, 24)
		if err != nil {
			return err
		}
		h.f.at(fn, 208, 19)
		conditions, err := h.call(h.getDefaultConditions)
		if err != nil {
			return err
		}
		context, err := h.m.object(js.Value{}, "conditions", conditions, "importAttributes", attributes, "parentURL", parent)
		if err != nil {
			return err
		}
		meta := &hookMeta{context: context.Keep(), hookName: "resolve", hooks: this}
		res, err := h.run(fn, 240, 25, 61, 30, chain, specifier, context, meta)
		if err != nil {
			return err
		}
		return a.then(res, h.f.site(fn, 240, 24), this, func(resolution js.Value) error {
			id := meta.hookErrIdentifier
			if err := h.settle(fn, resolution, meta, 243, 21, 248); err != nil {
				return err
			}
			h.f.at(fn, 252, 7)
			format, err := h.get(resolution, "format")
			if err != nil {
				return err
			}
			h.f.at(fn, 253, 7)
			url, err := h.get(resolution, "url")
			if err != nil {
				return err
			}
			if !url.IsString() {
				return h.badProperty(fn, 260, "a URL string", id, "url", url)
			}
			h.f.at(fn, 269, 16)
			validated, err := h.own(this, hooksValidated, "#validatedUrls")
			if err != nil {
				return err
			}
			h.f.at(fn, 269, 30)
			has, err := r.Call(h.setHas, validated, url)
			if err != nil {
				return err
			}
			if !has.ToBoolean() {
				h.f.at(fn, 271, 12)
				can, err := h.call(h.m.urlCanParse, url)
				if err != nil {
					return err
				}
				if !can.ToBoolean() {
					h.f.at(fn, 272, 15)
					return h.throwError("ERR_INVALID_RETURN_PROPERTY_VALUE", h.m.str("a URL string"), h.m.str(id), h.m.str("url"), url)
				}
				h.f.at(fn, 280, 27)
				if _, err := r.Call(h.setAdd, validated, url); err != nil {
					return err
				}
			}
			h.f.at(fn, 283, 10)
			hasAttributes, err := resolution.Has("importAttributes")
			if err != nil {
				return err
			}
			assertions := false
			if !hasAttributes {
				h.f.at(fn, 283, 54)
				if assertions, err = resolution.Has("importAssertions"); err != nil {
					return err
				}
			}
			var resolved js.Value
			if assertions {
				h.f.at(fn, 284, 7)
				if err := h.warnAssertion(); err != nil {
					return err
				}
				h.f.at(fn, 285, 45)
				resolved, err = h.get(resolution, "importAssertions")
			} else {
				h.f.at(fn, 287, 45)
				resolved, err = h.get(resolution, "importAttributes")
			}
			if err != nil {
				return err
			}
			if !resolved.IsNullish() && resolved.TypeOf() != "object" {
				return h.badProperty(fn, 294, "an object", id, "importAttributes", resolved)
			}
			if !format.IsNullish() && !format.IsString() {
				return h.badProperty(fn, 306, "a string", id, "format", format)
			}
			out, err := h.m.object(h.m.null, "format", format, "importAttributes", resolved, "url", url)
			if err != nil {
				return err
			}
			return a.ret(out)
		})
	})
}

// resolveSync is Hooks' resolveSync, which the hooks thread does not implement.
func (h *esmHooks) resolveSync(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, h.f.method("resolveSync", 323, 11, c.This, h.resolveSyncFn, func() error {
		return h.throwError("ERR_METHOD_NOT_IMPLEMENTED", h.m.str("resolveSync()"))
	})
}

// load is Hooks' async load(url, context = {}): the load chain run, its { format, responseURL,
// source } checked.
func (h *esmHooks) load(c js.FunctionCall) (js.Value, error) {
	const fn = "load"
	r, this := h.m.r, c.This.Keep()
	url, context := c.Argument(0).Keep(), c.Argument(1).Keep()
	return h.m.callAsync(h.f.site(fn, 337, 24), this, h.loadFn, func(a asyncCall) error {
		var err error
		if context.IsUndefined() {
			if context, err = r.NewObject(); err != nil {
				return err
			}
			context = context.Keep()
		}
		chain, err := h.chainOf(this, "load", fn, 337, 24)
		if err != nil {
			return err
		}
		meta := &hookMeta{context: context, hookName: "load", hooks: this}
		res, err := h.run(fn, 385, 22, 40, 26, chain, url, context, meta)
		if err != nil {
			return err
		}
		return a.then(res, h.f.site(fn, 385, 20), this, func(loaded js.Value) error {
			id := meta.hookErrIdentifier
			if err := h.settle(fn, loaded, meta, 388, 17, 393); err != nil {
				return err
			}
			var format, source, responseURL js.Value
			for _, k := range []struct {
				dst       *js.Value
				key       string
				line, col int
			}{{&format, "format", 397, 7}, {&source, "source", 398, 7}, {&responseURL, "responseURL", 400, 30}} {
				h.f.at(fn, k.line, k.col)
				if *k.dst, err = h.get(loaded, k.key); err != nil {
					return err
				}
			}
			if responseURL.IsUndefined() {
				responseURL = url
			}
			var href js.Value
			if responseURL.IsString() {
				h.f.at(fn, 408, 24)
				parsed, err := h.call(h.urlParse, responseURL)
				if err != nil {
					return err
				}
				if !parsed.IsNullish() {
					h.f.at(fn, 411, 25)
					if href, err = h.get(parsed, "href"); err != nil {
						return err
					}
				}
			}
			if !href.StrictEquals(responseURL) {
				return h.badProperty(fn, 412, "undefined or a fully resolved URL string", id, "responseURL", responseURL)
			}
			if format.IsNullish() {
				h.f.at(fn, 421, 7)
				loadModule, err := h.call(h.requireBuiltin, h.m.str("internal/modules/esm/load"))
				if err != nil {
					return err
				}
				h.f.at(fn, 421, 44)
				if _, err := h.m.invoke(loadModule, "throwUnknownModuleFormat", "require(...).throwUnknownModuleFormat", url, format); err != nil {
					return err
				}
			}
			if !format.IsString() {
				return h.badProperty(fn, 425, "a string", id, "format", format)
			}
			if !source.IsNullish() && !source.IsString() {
				h.f.at(fn, 436, 8)
				ok, err := h.call(h.isAnyArrayBuffer, source)
				if err != nil {
					return err
				}
				if !ok.ToBoolean() {
					h.f.at(fn, 437, 8)
					if ok, err = h.call(h.isArrayBufferView, source); err != nil {
						return err
					}
				}
				if !ok.ToBoolean() {
					return h.badProperty(fn, 439, "a string, an ArrayBuffer, or a TypedArray", id, "source", source)
				}
			}
			out, err := h.m.object(h.m.null, "format", format, "responseURL", responseURL, "source", source)
			if err != nil {
				return err
			}
			return a.ret(out)
		})
	})
}

func (h *esmHooks) forceLoadHooks(js.FunctionCall) (js.Value, error) { return js.Value{}, nil }

// importMetaInitialize is Hooks' importMetaInitialize(meta, context, loader): initializeImportMeta's.
func (h *esmHooks) importMetaInitialize(c js.FunctionCall) (out js.Value, err error) {
	const fn = "importMetaInitialize"
	err = h.f.method(fn, 460, 31, c.This, h.metaFn, func() error {
		if h.importMetaInitializer.IsNullish() {
			m, err := h.call(h.requireBuiltin, h.m.str("internal/modules/esm/initialize_import_meta"))
			if err != nil {
				return err
			}
			h.f.at(fn, 460, 86)
			v, err := h.get(m, "initializeImportMeta")
			if err != nil {
				return err
			}
			h.importMetaInitializer = v.Keep()
		}
		h.f.at(fn, 461, 12)
		if !h.importMetaInitializer.IsFunction() {
			return h.m.r.ThrowTypeError("importMetaInitializer is not a function")
		}
		out, err = h.call(h.importMetaInitializer, c.Argument(0), c.Argument(1), c.Argument(2))
		return err
	})
	return out, err
}

// newProxy is HooksProxy's constructor: the hooks thread started, its lock shared, and the process
// ended when it exits.
func (h *esmHooks) newProxy(c js.FunctionCall) (js.Value, error) {
	const fn = "HooksProxy"
	r, this := h.m.r, c.This
	return js.Value{}, h.f.construct(fn, 641, 28, this, func() error {
		for _, p := range []struct {
			key  js.Private
			name string
			v    js.Value
		}{
			{proxyLock, "#lock", js.Value{}},
			{proxyWorker, "#worker", js.Value{}},
			{proxyLastID, "#workerNotificationLastId", r.Number(0)},
			{proxyPending, "#numberOfPendingAsyncResponses", r.Number(0)},
			{proxyReady, "#isReady", r.Bool(false)},
		} {
			if err := h.initPrivate(this, p.key, p.name, p.v); err != nil {
				return err
			}
		}
		meta, err := h.call(h.requireBuiltin, h.m.str("internal/modules/esm/initialize_import_meta"))
		if err != nil {
			return err
		}
		h.f.constructAt(fn, 641, 83)
		initializer, err := h.get(meta, "initializeImportMeta")
		if err != nil {
			return err
		}
		if err := h.initPrivate(this, proxyMeta, "#importMetaInitializer", initializer); err != nil {
			return err
		}
		h.f.constructAt(fn, 500, 32)
		workerModule, err := h.call(h.requireBuiltin, h.m.str("internal/worker"))
		if err != nil {
			return err
		}
		internalWorker, err := goutil.Destructure(r, workerModule, "InternalWorker", "require(...)")
		if err != nil {
			return err
		}
		if err := h.channel(func(line, col int) { h.f.constructAt(fn, line, col) }); err != nil {
			return err
		}
		h.f.constructAt(fn, 503, 18)
		shared, err := r.Construct(h.sharedArrayBuffer, js.Value{}, h.sharedMemoryByteLength)
		if err != nil {
			return err
		}
		h.f.constructAt(fn, 504, 18)
		lock, err := r.Construct(h.int32Array, js.Value{}, shared)
		if err != nil {
			return err
		}
		if err := this.SetPrivate(proxyLock, lock); err != nil {
			return err
		}
		workerData, err := h.m.object(js.Value{}, "lock", shared)
		if err != nil {
			return err
		}
		options, err := h.m.object(js.Value{}, "stderr", false, "stdin", false, "stdout", false,
			"trackUnmanagedFds", false, "workerData", workerData)
		if err != nil {
			return err
		}
		h.f.constructAt(fn, 506, 20)
		worker, err := r.Construct(internalWorker, js.Value{}, h.loaderWorkerID, options)
		if err != nil {
			return err
		}
		if err := this.SetPrivate(proxyWorker, worker); err != nil {
			return err
		}
		h.f.constructAt(fn, 515, 18)
		if _, err := h.m.invoke(worker, "unref", "this.#worker.unref"); err != nil {
			return err
		}
		h.f.constructAt(fn, 516, 37)
		exit, err := h.get(h.process, "exit")
		if err != nil {
			return err
		}
		h.f.constructAt(fn, 516, 18)
		_, err = h.m.invoke(worker, "on", "this.#worker.on", h.m.str("exit"), exit)
		return err
	})
}

// channel is MessageChannel ??= require('internal/worker/io').MessageChannel, at sites at gives.
func (h *esmHooks) channel(at func(line, col int)) error {
	if !h.messageChannel.IsNullish() {
		return nil
	}
	at(501, 24)
	io, err := h.call(h.requireBuiltin, h.m.str("internal/worker/io"))
	if err != nil {
		return err
	}
	at(501, 54)
	mc, err := h.get(io, "MessageChannel")
	if err != nil {
		return err
	}
	h.messageChannel = mc.Keep()
	return nil
}

// waitForWorker is HooksProxy's waitForWorker(): once, the wait for the hooks thread to come online,
// what its initialization threw thrown here.
func (h *esmHooks) waitForWorker(c js.FunctionCall) (js.Value, error) {
	const fn = "waitForWorker"
	r, this := h.m.r, c.This
	return js.Value{}, h.f.method(fn, 520, 15, this, h.waitFn, func() error {
		ready, err := h.own(this, proxyReady, "#isReady")
		if err != nil || ready.ToBoolean() {
			return err
		}
		h.f.at(fn, 521, 29)
		workerModule, err := h.call(h.requireBuiltin, h.m.str("internal/worker"))
		if err != nil {
			return err
		}
		kIsOnline, err := goutil.Destructure(r, workerModule, "kIsOnline", "require(...)")
		if err != nil {
			return err
		}
		worker, err := this.GetPrivate(proxyWorker)
		if err != nil {
			return err
		}
		h.f.at(fn, 522, 24)
		online, err := goutil.Get(r, worker, kIsOnline)
		if err != nil {
			return err
		}
		if !online.ToBoolean() {
			h.f.at(fn, 523, 9)
			if err := h.log("wait for signal from worker", func() ([]js.Value, error) { return nil, nil }); err != nil {
				return err
			}
			lock, err := this.GetPrivate(proxyLock)
			if err != nil {
				return err
			}
			h.f.at(fn, 524, 9)
			if _, err := h.call(h.atomicsWait, lock, h.workerToMain, r.Number(0)); err != nil {
				return err
			}
			h.f.at(fn, 525, 39)
			response, err := h.m.invoke(worker, "receiveMessageSync", "this.#worker.receiveMessageSync")
			if err != nil || response.IsNullish() {
				return err
			}
			h.f.at(fn, 526, 42)
			message, err := h.get(response, "message")
			if err != nil {
				return err
			}
			h.f.at(fn, 526, 50)
			status, err := h.get(message, "status")
			if err != nil || is(status, "exit") {
				return err
			}
			h.f.at(fn, 529, 15)
			if _, err := h.unwrapMessage(this, response); err != nil {
				return err
			}
		}
		return this.SetPrivate(proxyReady, r.Bool(true))
	})
}

// args is a call's ...args from index i.
func (h *esmHooks) args(c js.FunctionCall, i int) (js.Value, error) {
	var rest []js.Value
	if len(c.Arguments) > i {
		rest = c.Arguments[i:]
	}
	return h.m.r.NewArray(rest...)
}

// requestLog is the { method, args[, transferList] } a request's debug lines carry.
func (h *esmHooks) requestLog(method, args, transferList js.Value, withTransfer bool) func() ([]js.Value, error) {
	return func() ([]js.Value, error) {
		fields := []any{"method", method, "args", args}
		if withTransfer {
			fields = append(fields, "transferList", transferList)
		}
		o, err := h.m.object(js.Value{}, fields...)
		return []js.Value{o}, err
	}
}

// pending adds d to this.#numberOfPendingAsyncResponses, giving the count before (postfix) or after.
func (h *esmHooks) pending(this js.Value, d float64) (before, after float64, err error) {
	v, err := this.GetPrivate(proxyPending)
	if err != nil {
		return 0, 0, err
	}
	before, err = v.ToNumber()
	if err != nil {
		return 0, 0, err
	}
	after = before + d
	return before, after, this.SetPrivate(proxyPending, h.m.r.Number(after))
}

// makeAsyncRequest is HooksProxy's async makeAsyncRequest(method, transferList, ...args): method run
// on the hooks thread, its answer read off a channel of its own once the thread notifies.
func (h *esmHooks) makeAsyncRequest(c js.FunctionCall) (js.Value, error) {
	const fn = "makeAsyncRequest"
	r, this := h.m.r, c.This.Keep()
	method, transferList := c.Argument(0).Keep(), c.Argument(1).Keep()
	args, err := h.args(c, 2)
	if err != nil {
		return js.Value{}, err
	}
	args = args.Keep()
	return h.m.callAsync(h.f.site(fn, 544, 10), this, h.asyncRequestFn, func(a asyncCall) error {
		if _, err := h.m.invoke(this, "waitForWorker", "this.waitForWorker"); err != nil {
			return err
		}
		if err := h.channel(func(line, col int) { h.f.at(fn, line+45, col) }); err != nil {
			return err
		}
		h.f.at(fn, 547, 30)
		channel, err := r.Construct(h.messageChannel, js.Value{})
		if err != nil {
			return err
		}
		channel = channel.Keep()
		h.f.at(fn, 550, 5)
		if err := h.log("post async message to worker", h.requestLog(method, args, transferList, true)); err != nil {
			return err
		}
		h.f.at(fn, 551, 49)
		port2, err := h.get(channel, "port2")
		if err != nil {
			return err
		}
		final, err := r.NewArray(port2)
		if err != nil {
			return err
		}
		if transferList.ToBoolean() {
			h.f.at(fn, 553, 7)
			if _, err := h.call(h.arrayPushApply, final, transferList); err != nil {
				return err
			}
		}
		worker, err := this.GetPrivate(proxyWorker)
		if err != nil {
			return err
		}
		worker = worker.Keep()
		h.f.at(fn, 558, 30)
		if port2, err = h.get(channel, "port2"); err != nil {
			return err
		}
		message, err := h.m.object(h.m.null, "method", method, "args", args, "port", port2)
		if err != nil {
			return err
		}
		h.f.at(fn, 555, 18)
		if _, err := h.m.invoke(worker, "postMessage", "this.#worker.postMessage", message, final); err != nil {
			return err
		}
		before, _, err := h.pending(this, 1)
		if err != nil {
			return err
		}
		if before == 0 {
			h.f.at(fn, 568, 20)
			if _, err := h.m.invoke(worker, "ref", "this.#worker.ref"); err != nil {
				return err
			}
		}
		var wait func() error
		wait = func() error {
			h.f.at(fn, 573, 7)
			if err := h.log("wait for async response from worker", h.requestLog(method, args, js.Value{}, false)); err != nil {
				return err
			}
			lock, err := this.GetPrivate(proxyLock)
			if err != nil {
				return err
			}
			last, err := this.GetPrivate(proxyLastID)
			if err != nil {
				return err
			}
			h.f.at(fn, 574, 13)
			res, err := h.call(h.atomicsWaitAsync, lock, h.workerToMain, last)
			if err != nil {
				return err
			}
			h.f.at(fn, 574, 110)
			v, err := h.get(res, "value")
			if err != nil {
				return err
			}
			return a.then(v, h.f.site(fn, 574, 7), this, func(js.Value) error {
				lock, err := this.GetPrivate(proxyLock)
				if err != nil {
					return err
				}
				h.f.at(fn, 575, 40)
				id, err := h.call(h.atomicsLoad, lock, h.workerToMain)
				if err != nil {
					return err
				}
				if err := this.SetPrivate(proxyLastID, id); err != nil {
					return err
				}
				h.f.at(fn, 577, 56)
				port1, err := h.get(channel, "port1")
				if err != nil {
					return err
				}
				h.f.at(fn, 577, 18)
				response, err := h.call(h.receiveMessageOnPort, port1)
				if err != nil {
					return err
				}
				if response.IsNullish() {
					return wait()
				}
				return h.answered(a, this, worker, channel, method, args, response.Keep())
			})
		}
		return wait()
	})
}

// answered is makeAsyncRequest's end, once the hooks thread answered.
func (h *esmHooks) answered(a asyncCall, this, worker, channel, method, args, response js.Value) error {
	const fn = "makeAsyncRequest"
	h.f.at(fn, 579, 5)
	if err := h.log("got async response from worker", func() ([]js.Value, error) {
		o, err := h.requestLog(method, args, js.Value{}, false)()
		if err != nil {
			return nil, err
		}
		lock, err := this.GetPrivate(proxyLock)
		return append(o, lock), err
	}); err != nil {
		return err
	}
	_, after, err := h.pending(this, -1)
	if err != nil {
		return err
	}
	if after == 0 {
		h.f.at(fn, 583, 20)
		if _, err := h.m.invoke(worker, "unref", "this.#worker.unref"); err != nil {
			return err
		}
	}
	h.f.at(fn, 586, 24)
	body, err := h.unwrapMessage(this, response)
	if err != nil {
		return err
	}
	body = body.Keep()
	h.f.at(fn, 587, 22)
	port1, err := h.get(channel, "port1")
	if err != nil {
		return err
	}
	h.f.at(fn, 587, 28)
	if _, err := h.m.invoke(port1, "close", "asyncCommChannel.port1.close"); err != nil {
		return err
	}
	return a.ret(body)
}

// makeSyncRequest is HooksProxy's makeSyncRequest(method, transferList, ...args): method run on the
// hooks thread, this thread asleep until it answers.
func (h *esmHooks) makeSyncRequest(c js.FunctionCall) (out js.Value, err error) {
	const fn = "makeSyncRequest"
	this := c.This
	method, transferList := c.Argument(0), c.Argument(1)
	args, err := h.args(c, 2)
	if err != nil {
		return js.Value{}, err
	}
	err = h.f.method(fn, 599, 10, this, h.syncRequestFn, func() error {
		if _, err := h.m.invoke(this, "waitForWorker", "this.waitForWorker"); err != nil {
			return err
		}
		h.f.at(fn, 602, 5)
		if err := h.log("post sync message to worker", h.requestLog(method, args, transferList, true)); err != nil {
			return err
		}
		worker, err := this.GetPrivate(proxyWorker)
		if err != nil {
			return err
		}
		message, err := h.m.object(h.m.null, "method", method, "args", args)
		if err != nil {
			return err
		}
		h.f.at(fn, 603, 18)
		if _, err := h.m.invoke(worker, "postMessage", "this.#worker.postMessage", message, transferList); err != nil {
			return err
		}
		var response js.Value
		for response.IsNullish() {
			h.f.at(fn, 607, 7)
			if err := h.log("wait for sync response from worker", h.requestLog(method, args, js.Value{}, false)); err != nil {
				return err
			}
			lock, err := this.GetPrivate(proxyLock)
			if err != nil {
				return err
			}
			last, err := this.GetPrivate(proxyLastID)
			if err != nil {
				return err
			}
			h.f.at(fn, 609, 7)
			if _, err := h.call(h.atomicsWait, lock, h.workerToMain, last); err != nil {
				return err
			}
			h.f.at(fn, 610, 40)
			id, err := h.call(h.atomicsLoad, lock, h.workerToMain)
			if err != nil {
				return err
			}
			if err := this.SetPrivate(proxyLastID, id); err != nil {
				return err
			}
			h.f.at(fn, 612, 31)
			if response, err = h.m.invoke(worker, "receiveMessageSync", "this.#worker.receiveMessageSync"); err != nil {
				return err
			}
		}
		h.f.at(fn, 614, 5)
		if err := h.log("got sync response from worker", h.requestLog(method, args, js.Value{}, false)); err != nil {
			return err
		}
		status, err := h.status(fn, 615, response)
		if err != nil {
			return err
		}
		if is(status, "never-settle") {
			h.f.at(fn, 616, 15)
			if _, err := h.m.invoke(h.process, "exit", "process.exit", h.kUnsettledTopLevelAwait); err != nil {
				return err
			}
		} else {
			if status, err = h.status(fn, 617, response); err != nil {
				return err
			}
			if is(status, "exit") {
				h.f.at(fn, 618, 29)
				message, err := h.get(response, "message")
				if err != nil {
					return err
				}
				h.f.at(fn, 618, 37)
				body, err := h.get(message, "body")
				if err != nil {
					return err
				}
				h.f.at(fn, 618, 15)
				if _, err := h.m.invoke(h.process, "exit", "process.exit", body); err != nil {
					return err
				}
			}
		}
		h.f.at(fn, 620, 18)
		out, err = h.unwrapMessage(this, response)
		return err
	})
	return out, err
}

// status is response.message.status, read at line of fn.
func (h *esmHooks) status(fn string, line int, response js.Value) (js.Value, error) {
	cols := map[int][2]int{615: {18, 26}, 617: {25, 33}, 624: {18, 26}}[line]
	h.f.at(fn, line, cols[0])
	message, err := h.get(response, "message")
	if err != nil {
		return js.Value{}, err
	}
	h.f.at(fn, line, cols[1])
	return h.get(message, "status")
}

// unwrapMessage is HooksProxy's #unwrapMessage(response): the body of the hooks thread's answer, or
// what it threw thrown here.
func (h *esmHooks) unwrapMessage(this, response js.Value) (out js.Value, err error) {
	const fn = "#unwrapMessage"
	r := h.m.r
	err = h.f.method(fn, 624, 18, this, js.Value{}, func() error {
		status, err := h.status(fn, 624, response)
		if err != nil {
			return err
		}
		if is(status, "never-settle") {
			h.f.at(fn, 625, 14)
			executor, err := r.NewMethod("", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
			if err != nil {
				return err
			}
			out, err = r.Construct(h.promise, js.Value{}, executor)
			return err
		}
		h.f.at(fn, 627, 39)
		message, err := h.get(response, "message")
		if err != nil {
			return err
		}
		if status, err = goutil.Destructure(r, message, "status", "response.message"); err != nil {
			return err
		}
		body, err := goutil.Destructure(r, message, "body", "response.message")
		if err != nil {
			return err
		}
		if !is(status, "error") {
			out = body
			return nil
		}
		if body.IsNullish() || body.TypeOf() != "object" {
			return r.Throw(body)
		}
		h.f.at(fn, 630, 16)
		failed, err := h.get(body, "serializationFailed")
		if err != nil {
			return err
		}
		if !failed.ToBoolean() {
			h.f.at(fn, 630, 44)
			serialized, err := h.get(body, "serialized")
			if err != nil {
				return err
			}
			failed = r.Bool(serialized.IsNullish())
		}
		if failed.ToBoolean() {
			h.f.at(fn, 631, 15)
			return h.throwError("ERR_WORKER_UNSERIALIZABLE_ERROR")
		}
		h.f.at(fn, 635, 35)
		serialized, err := h.get(body, "serialized")
		if err != nil {
			return err
		}
		h.f.at(fn, 635, 13)
		e, err := h.call(h.deserializeError, serialized)
		if err != nil {
			return err
		}
		return r.Throw(e)
	})
	return out, err
}

// proxyImportMetaInitialize is HooksProxy's importMetaInitialize(meta, context, loader).
func (h *esmHooks) proxyImportMetaInitialize(c js.FunctionCall) (js.Value, error) {
	const fn = "importMetaInitialize"
	this := c.This
	return js.Value{}, h.f.method(fn, 644, 10, this, h.proxyMetaFn, func() error {
		initializer, err := h.own(this, proxyMeta, "#importMetaInitializer")
		if err != nil {
			return err
		}
		if !initializer.IsFunction() {
			return h.m.r.ThrowTypeError("this.#importMetaInitializer is not a function")
		}
		_, err = h.m.r.Call(initializer, this, c.Argument(0), c.Argument(1), c.Argument(2))
		return err
	})
}
