package builtin

import (
	"slices"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/require"
)

// internal/bootstrap/realm (lib/internal/bootstrap/realm.js) in Go: a realm's loaders. It gives the
// process it runs over moduleLoadList, binding and _linkedBinding, makes internalBinding,
// BuiltinModule (whose map holds a BuiltinModule per builtin id) and requireBuiltin, which runs a
// builtin module once, hands the two loaders to the builtins binding's setInternalLoaders and sets
// Error.prepareStackTrace up. Its state is node's, in the realm's objects: the SafeMap of the modules
// and the SafeSets of the ids users may require.
//
// The Runtime's own realm (native) makes its bindings and compiles its modules in Go, a module
// written in Go run with no function made for it; Binding and Require are its internalBinding and
// requireBuiltin. A realm that internalBinding('builtins').compileFunction('internal/bootstrap/realm')
// made runs over the process, getLinkedBinding, getInternalBinding and primordials it is called with,
// as node's does.
//
// A loaded module's exports are returned with no frame entered and no call of its
// compileForInternalLoader, which only reads the data properties its constructor made: no frame can
// show, and node's lib (the only code that sees BuiltinModule) replaces no method of it.

const realmID = "internal/bootstrap/realm"

var (
	// processBindingAllowList are the bindings process.binding gives, runtimeDeprecatedList the ones it
	// gives with DEP0111, legacyWrapperList the ones internal/legacy/processbinding makes.
	processBindingAllowList = []string{"buffer", "cares_wrap", "config", "constants", "contextify", "fs",
		"fs_event_wrap", "icu", "inspector", "js_stream", "os", "pipe_wrap", "process_wrap", "spawn_sync",
		"stream_wrap", "tcp_wrap", "tls_wrap", "tty_wrap", "udp_wrap", "uv", "zlib"}
	runtimeDeprecatedList = []string{"async_wrap", "crypto", "http_parser", "signal_wrap", "url", "v8"}
	legacyWrapperList     = []string{"natives", "util"}

	// schemelessBlockList are the modules only the node: scheme reaches, experimentalModuleList the
	// ones enabled at run time.
	schemelessBlockList    = []string{"sea", "sqlite", "quic", "test", "test/reporters"}
	experimentalModuleList = []string{"sqlite", "quic"}
)

// listed reports whether v is a string of list (a SafeSet's has).
func listed(list []string, v js.Value) bool { return v.IsString() && slices.Contains(list, v.String()) }

// typeofObject is typeof v === 'object'.
func typeofObject(v js.Value) bool { return v.IsNull() || v.IsObject() && !v.IsFunction() }

// The primordials realm.js takes.
const (
	pArrayFrom = iota
	pArrayFilter
	pArrayIncludes
	pArrayPush
	pArraySlice
	pError
	pObjectDefineProperty
	pObjectKeys
	pHasOwn
	pObjectSetPrototypeOf
	pReflectGet
	pSafeMap
	pSafeSet
	pString
	pStringSlice
	pStartsWith
	pTypeError
	numRealmPrims
)

var realmPrims = [numRealmPrims]string{"ArrayFrom", "ArrayPrototypeFilter", "ArrayPrototypeIncludes",
	"ArrayPrototypePush", "ArrayPrototypeSlice", "Error", "ObjectDefineProperty", "ObjectKeys",
	"ObjectPrototypeHasOwnProperty", "ObjectSetPrototypeOf", "ReflectGet", "SafeMap", "SafeSet", "String",
	"StringPrototypeSlice", "StringPrototypeStartsWith", "TypeError"}

// BuiltinModule's methods, static and then of its prototype, in its order.
const (
	mAllowRequireByUsers = iota
	mSetRealmAllowRequireByUsers
	mExposeInternals
	mExists
	mCanBeRequiredByUsers
	mCanBeRequiredWithoutScheme
	mNormalizeRequirableID
	mIsBuiltin
	mGetSchemeOnlyModuleNames
	mGetAllBuiltinModuleIDs
	mCompileForPublicLoader
	mGetESMFacade
	mSyncExports
	mCompileForInternalLoader
	numBuiltinMethods
	numStatic = mCompileForPublicLoader
)

var builtinMethods = [numBuiltinMethods]struct {
	name   string
	length int
}{
	{"allowRequireByUsers", 1}, {"setRealmAllowRequireByUsers", 1}, {"exposeInternals", 0}, {"exists", 1},
	{"canBeRequiredByUsers", 1}, {"canBeRequiredWithoutScheme", 1}, {"normalizeRequirableId", 1}, {"isBuiltin", 1},
	{"getSchemeOnlyModuleNames", 0}, {"getAllBuiltinModuleIds", 0}, {"compileForPublicLoader", 0},
	{"getESMFacade", 0}, {"syncExports", 0}, {"compileForInternalLoader", 0},
}

type realm struct {
	r      *js.Runtime
	l      *goutil.Lib
	f      *goutil.Frames
	native *state // the Runtime's loader, for its own realm; nil for one compileFunction made

	process, getLinked, getInternal, primordials js.Value
	prim                                         [numRealmPrims]js.Value

	moduleLoadList js.Value
	linked         js.Value // process.binding's and _linkedBinding's bindingObj
	bindings       js.Value // internalBinding's bindingObj, of a realm not native (the state's is a native one's)
	compile        js.Value // the builtins binding's compileFunction
	moduleWrap     js.Value // the module_wrap binding's ModuleWrap
	selfID         js.Value

	public, internal       js.Value // publicBuiltinIds, internalBuiltinIds
	byUsers, withoutScheme js.Value // canBeRequiredByUsersList, canBeRequiredByUsersWithoutSchemeList

	class, proto, loaderExports                                      js.Value
	bindingFn, linkedFn, internalBindingFn, requireFn, requireDepsFn js.Value
	methods                                                          [numBuiltinMethods]js.Value

	publicT, internalT, schemeT, includesT, facadeT *js.FunctionTemplate
}

// newRealmFunction is what compileFunction('internal/bootstrap/realm') gives: the realm's function of
// (process, getLinkedBinding, getInternalBinding, primordials).
func newRealmFunction(r *js.Runtime) (js.Value, error) {
	var fn js.Value
	fn, err := goutil.Function(r, "", 4, func(c js.FunctionCall) (js.Value, error) {
		_, err := bootstrapRealm(r, nil, fn, c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3))
		return js.Value{}, err
	})
	if err != nil {
		return js.Value{}, err
	}
	fn = fn.Keep()
	return fn, nil
}

// bootstrapRealm runs internal/bootstrap/realm, the function callee, over process with
// getLinkedBinding, getInternalBinding and primordials; native is the Runtime's loader when the
// realm is its own, which needs neither binding getter.
func bootstrapRealm(r *js.Runtime, native *state, callee, process, getLinked, getInternal, primordials js.Value) (*realm, error) {
	m := &realm{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:"+realmID), native: native,
		process: process.Keep(), getLinked: getLinked.Keep(), getInternal: getInternal.Keep(), primordials: primordials.Keep()}
	_, err := m.l.In(m.f, "", 70, 5, js.Value{}, callee, m.run)
	return m, err
}

// keep is v kept, unless x failed (v is then nothing).
func keep(x *goutil.Run, v js.Value) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	return v.Keep()
}

// made is what mk made, kept, unless x failed before.
func made(x *goutil.Run, mk func() (js.Value, error)) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	v, err := mk()
	x.Fail(err)
	return keep(x, v)
}

// declare is the realm's function declaration name.
func (m *realm) declare(x *goutil.Run, name string, length int, fn js.Func) js.Value {
	return made(x, func() (js.Value, error) { return m.l.Function(name, length, fn) })
}

// nullObject is { __proto__: null }.
func (m *realm) nullObject(x *goutil.Run) js.Value {
	return made(x, func() (js.Value, error) { return m.r.NewObjectWithPrototype(x.Null()) })
}

// descriptor is the property descriptor { __proto__: null, ...kv }.
func (m *realm) descriptor(x *goutil.Run, kv ...any) js.Value {
	o := m.nullObject(x)
	for i := 0; i+1 < len(kv) && x.Err == nil; i += 2 {
		x.Fail(o.DefineDataProperty(kv[i].(string), kv[i+1].(js.Value), true, true, true))
	}
	return o
}

// run is the realm function's body.
func (m *realm) run(x *goutil.Run) js.Value {
	r := m.r
	for i, name := range realmPrims {
		m.prim[i] = keep(x, x.Get(70, 5, m.primordials, name))
	}
	m.requireFn = m.declare(x, "requireBuiltin", 1, m.requireBuiltin)
	m.requireDepsFn = m.declare(x, "requireWithFallbackInDeps", 1, m.requireWithFallbackInDeps)

	m.moduleLoadList = keep(x, x.Array())
	x.Call(75, 1, m.prim[pObjectDefineProperty], js.Value{}, "ObjectDefineProperty", m.process, x.Str("moduleLoadList"),
		m.descriptor(x, "value", m.moduleLoadList, "configurable", r.Bool(true), "enumerable", r.Bool(true),
			"writable", r.Bool(false)))

	m.linked = m.nullObject(x)
	m.bindingFn = m.declare(x, "binding", 1, m.binding)
	x.Set(145, 11, m.process, "binding", m.bindingFn)
	m.linkedFn = m.declare(x, "_linkedBinding", 1, m.linkedBinding)
	x.Set(170, 11, m.process, "_linkedBinding", m.linkedFn)

	if m.native == nil {
		m.bindings = m.nullObject(x)
	}
	m.internalBindingFn = m.declare(x, "internalBinding", 1, m.internalBinding)

	m.selfID = keep(x, x.Str(realmID))
	builtins := x.Do(202, 5, func() (js.Value, error) { return m.callInternalBinding(x.Str("builtins")) })
	ids := x.Get(199, 3, builtins, "builtinIds")
	m.compile = keep(x, x.Get(200, 3, builtins, "compileFunction"))
	setInternalLoaders := x.Get(201, 3, builtins, "setInternalLoaders")

	wrap := x.Do(204, 24, func() (js.Value, error) { return m.callInternalBinding(x.Str("module_wrap")) })
	m.moduleWrap = keep(x, x.Get(204, 9, wrap, "ModuleWrap"))
	x.Call(205, 1, m.prim[pObjectSetPrototypeOf], js.Value{}, "ObjectSetPrototypeOf", x.Get(205, 33, m.moduleWrap, "prototype"), x.Null())

	isPublic := x.Closure(&m.publicT, "", 1, m.isPublic, js.Value{}, false)
	m.public = keep(x, x.Invoke(214, 4, ids, "filter", "builtinIds.filter", isPublic))
	isInternal := x.Closure(&m.internalT, "", 1, m.isInternal, js.Value{}, false)
	m.internal = keep(x, x.Invoke(220, 4, ids, "filter", "builtinIds.filter", isInternal))
	m.byUsers = keep(x, x.Construct(223, 32, m.prim[pSafeSet], m.public))
	notSchemeOnly := x.Closure(&m.schemeT, "", 1, m.notSchemeOnly, js.Value{}, false)
	m.withoutScheme = keep(x, x.Construct(225, 3, m.prim[pSafeSet],
		x.Invoke(225, 32, m.public, "filter", "publicBuiltinIds.filter", notSchemeOnly)))

	m.defineClass(x, ids)

	m.loaderExports = keep(x, x.Object("internalBinding", m.internalBindingFn, "BuiltinModule", m.class, "require", m.requireFn))
	if m.native != nil && x.Err == nil {
		m.native.loader = m
	}
	x.Call(477, 1, setInternalLoaders, js.Value{}, "setInternalLoaders", m.internalBindingFn, m.requireFn)
	x.Do(480, 1, func() (js.Value, error) {
		return m.l.In(m.f, "setupPrepareStackTrace", 452, 7, js.Value{}, js.Value{}, m.setupPrepareStackTrace)
	})
	return js.Value{}
}

// defineClass makes BuiltinModule and its map, a BuiltinModule per id of ids.
func (m *realm) defineClass(x *goutil.Run, ids js.Value) {
	if x.Err != nil {
		return
	}
	r := m.r
	class := x.Do(232, 1, func() (js.Value, error) {
		return goutil.Class(r, "BuiltinModule", 1, r.NewScopedFunction, m.construct)
	})
	m.class = keep(x, class)
	m.proto = keep(x, x.Get(232, 1, class, "prototype"))
	if x.Err != nil {
		return
	}
	bodies := [numBuiltinMethods]js.Func{m.allowRequireByUsers, m.setRealmAllowRequireByUsers, m.exposeInternals,
		m.exists, m.canBeRequiredByUsers, m.canBeRequiredWithoutScheme, m.normalizeRequirableID, m.isBuiltin,
		m.getSchemeOnlyModuleNames, m.getAllBuiltinModuleIDs, m.compileForPublicLoader, m.getESMFacade,
		m.syncExports, m.compileForInternalLoaderMethod}
	var methods [numBuiltinMethods]goutil.Method
	for i, b := range builtinMethods {
		methods[i] = goutil.NewMethod(b.name, b.name, b.length, bodies[i]).Into(&m.methods[i])
	}
	x.Fail(goutil.DefineMethods(r, class, methods[:numStatic]...))
	if x.Err == nil {
		x.Fail(goutil.DefineMethods(r, m.proto, methods[numStatic:]...))
	}
	for i, body := range bodies {
		if x.Err == nil {
			x.Fail(goutil.AddBody(r, m.methods[i], body))
		}
	}

	modules := m.newModules(x, ids)
	x.Do(237, 3, func() (js.Value, error) {
		return js.Value{}, class.DefineDataProperty("map", modules, true, true, true)
	})
}

// newModules is static map's new SafeMap(ArrayPrototypeMap(builtinIds, (id) => [id, new
// BuiltinModule(id)])), each BuiltinModule made as its constructor makes one.
func (m *realm) newModules(x *goutil.Run, ids js.Value) js.Value {
	r := m.r
	modules := x.Construct(237, 16, m.prim[pSafeMap])
	n := x.Num(238, 5, x.Get(238, 5, ids, "length"))
	keys := make([]js.PropKey, len(builtinModuleKeys))
	for i, k := range builtinModuleKeys {
		key, ok := m.l.Prop(k)
		if !ok {
			x.Fail(errors.Throw(r.NewError("Error", "no property key "+k)))
		}
		keys[i] = key
	}
	vals := make([]js.Value, len(builtinModuleKeys))
	for i := 0; i < int(n) && x.Err == nil; i++ {
		id := x.GetK(238, 5, ids, x.Number(float64(i)))
		vals[0] = m.filename(x, 242, 21, id)
		vals[1] = id
		vals[2] = x.Object()
		vals[3], vals[4] = r.Bool(false), r.Bool(false)
		vals[5], vals[6] = js.Value{}, js.Value{}
		mod := x.Do(238, 48, func() (js.Value, error) { return r.NewObjectWith(m.proto, keys, vals) })
		x.Do(237, 16, func() (js.Value, error) { return js.Value{}, modules.MapSet(id, mod) })
	}
	return modules
}

// builtinModuleKeys are a BuiltinModule's own properties, in its constructor's order.
var builtinModuleKeys = []string{"filename", "id", "exports", "loaded", "loading", "module", "exportKeys"}

// filename is `${id}.js`.
func (m *realm) filename(x *goutil.Run, line, col int, id js.Value) js.Value {
	s := x.ToStr(line, col, id)
	if x.Err != nil {
		return js.Value{}
	}
	return x.Text(s.String() + ".js")
}

// construct is BuiltinModule's constructor(id).
func (m *realm) construct(c js.FunctionCall) (js.Value, error) {
	this, id := c.This, c.Argument(0)
	err := m.f.Construct("BuiltinModule", 242, 24, this, func() error {
		x := &goutil.Run{L: m.l, F: m.f, Name: "BuiltinModule", Ctor: true}
		x.Set(242, 10, this, "filename", m.filename(x, 242, 24, id))
		x.Set(243, 10, this, "id", id)
		x.Set(246, 10, this, "exports", x.Object())
		x.Set(248, 10, this, "loaded", x.Bool(false))
		x.Set(249, 10, this, "loading", x.Bool(false))
		x.Set(257, 10, this, "module", js.Value{})
		x.Set(262, 10, this, "exportKeys", js.Value{})
		return x.Err
	})
	return js.Value{}, err
}

// isPublic is publicBuiltinIds' (id) => !StringPrototypeStartsWith(id, 'internal/') &&
// !experimentalModuleList.has(id).
func (m *realm) isPublic(c js.FunctionCall) (js.Value, error) {
	id := c.Argument(0)
	if id.IsString() {
		s := id.String()
		return m.r.Bool(!strings.HasPrefix(s, "internal/") && !slices.Contains(experimentalModuleList, s)), nil
	}
	return m.l.In(m.f, "", 215, 6, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Bool(!m.startsWith(x, 215, 6, id, "internal/"))
	})
}

// isInternal is internalBuiltinIds' (id) => StringPrototypeStartsWith(id, 'internal/') && id !== selfId.
func (m *realm) isInternal(c js.FunctionCall) (js.Value, error) {
	id := c.Argument(0)
	if id.IsString() {
		s := id.String()
		return m.r.Bool(strings.HasPrefix(s, "internal/") && s != realmID), nil
	}
	return m.l.In(m.f, "", 220, 19, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Bool(m.startsWith(x, 220, 19, id, "internal/"))
	})
}

// notSchemeOnly is (id) => !schemelessBlockList.has(id).
func (m *realm) notSchemeOnly(c js.FunctionCall) (js.Value, error) {
	return m.r.Bool(!listed(schemelessBlockList, c.Argument(0))), nil
}

// startsWith is StringPrototypeStartsWith(v, prefix) at line:col.
func (m *realm) startsWith(x *goutil.Run, line, col int, v js.Value, prefix string) bool {
	if v.IsString() {
		return strings.HasPrefix(v.String(), prefix)
	}
	return x.Call(line, col, m.prim[pStartsWith], js.Value{}, "StringPrototypeStartsWith", v, x.Str(prefix)).ToBoolean()
}

// throw is `throw new ctor(msg)` at line:col.
func (m *realm) throw(x *goutil.Run, line, col, ctor int, msg string) {
	e := x.Construct(line, col, m.prim[ctor], x.Text(msg))
	if x.Err == nil {
		x.Fail(m.r.Throw(e))
	}
}

// push is ArrayPrototypePush(moduleLoadList, entry) at line:col.
func (m *realm) push(x *goutil.Run, line, col int, entry string) {
	x.Call(line, col, m.prim[pArrayPush], js.Value{}, "ArrayPrototypePush", m.moduleLoadList, x.Text(entry))
}

// binding is process.binding(module).
func (m *realm) binding(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "binding", 146, 14, c.This, m.bindingFn, func(x *goutil.Run) js.Value {
		module := x.Call(146, 14, m.prim[pString], js.Value{}, "String", c.Argument(0))
		if mod := x.GetK(147, 27, m.linked, module); x.Err != nil || typeofObject(mod) {
			return mod
		}
		switch {
		case listed(runtimeDeprecatedList, module):
			x.Invoke(154, 15, m.process, "emitWarning", "process.emitWarning",
				x.Text("Access to process.binding('"+module.String()+"') is deprecated."), x.Str("DeprecationWarning"), x.Str("DEP0111"))
			return x.Do(158, 14, func() (js.Value, error) { return m.callInternalBinding(module) })
		case listed(legacyWrapperList, module):
			legacy := x.Do(161, 14, func() (js.Value, error) { return m.require(x.Str("internal/legacy/processbinding")) })
			return x.CallK(161, 62, 70, legacy, module, "requireBuiltin(...)[module]")
		case listed(processBindingAllowList, module):
			return x.Do(164, 14, func() (js.Value, error) { return m.callInternalBinding(module) })
		}
		if x.Err == nil {
			m.throw(x, 167, 11, pError, "No such module: "+module.String())
		}
		return js.Value{}
	})
}

// linkedBinding is process._linkedBinding(module).
func (m *realm) linkedBinding(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "_linkedBinding", 171, 14, c.This, m.linkedFn, func(x *goutil.Run) js.Value {
		module := x.Call(171, 14, m.prim[pString], js.Value{}, "String", c.Argument(0))
		mod := x.GetK(172, 25, m.linked, module)
		if x.Err != nil || typeofObject(mod) {
			return mod
		}
		if m.native != nil {
			x.Do(174, 34, func() (js.Value, error) {
				return js.Value{}, errors.Throw(errors.NewNativeError(m.r, "Error", "ERR_INVALID_MODULE", "No such binding was linked: "+module.String()))
			})
			return js.Value{}
		}
		mod = x.Call(174, 34, m.getLinked, js.Value{}, "getLinkedBinding", module)
		x.SetK(174, 11, m.linked, module, mod)
		return mod
	})
}

// internalBinding is internalBinding(module).
func (m *realm) internalBinding(c js.FunctionCall) (js.Value, error) {
	return m.callInternalBinding(c.Argument(0))
}

// callInternalBinding is internalBinding(module): a binding made before is returned with no frame.
func (m *realm) callInternalBinding(module js.Value) (js.Value, error) {
	if m.native != nil {
		return m.nativeBinding(module.String())
	}
	return m.l.In(m.f, "internalBinding", 188, 15, js.Value{}, m.internalBindingFn, func(x *goutil.Run) js.Value {
		mod := x.GetK(188, 15, m.bindings, module)
		if x.Err != nil || typeofObject(mod) {
			return mod
		}
		mod = x.Call(190, 34, m.getInternal, js.Value{}, "getInternalBinding", module)
		x.SetK(190, 11, m.bindings, module, mod)
		if s := x.ToStr(191, 7, module); x.Err == nil {
			m.push(x, 191, 7, "Internal Binding "+s.String())
		}
		return mod
	})
}

// nativeBinding is the native realm's internalBinding(name), the state's bindings its bindingObj.
func (m *realm) nativeBinding(name string) (js.Value, error) {
	s := m.native
	if v, ok := s.bindings[name]; ok {
		return v, nil
	}
	_, err := m.l.In(m.f, "internalBinding", 188, 15, js.Value{}, m.internalBindingFn, func(x *goutil.Run) js.Value {
		mod := x.Do(190, 34, func() (js.Value, error) { return internalBinding(m.r, s, name) })
		if x.Err == nil {
			m.push(x, 191, 7, "Internal Binding "+name)
		}
		return mod
	})
	if err != nil {
		return js.Value{}, err
	}
	return s.bindings[name], nil
}

// requireBuiltin is requireBuiltin(id).
func (m *realm) requireBuiltin(c js.FunctionCall) (js.Value, error) { return m.require(c.Argument(0)) }

// require is requireBuiltin(id).
func (m *realm) require(id js.Value) (js.Value, error) {
	if id.StrictEquals(m.selfID) {
		return m.loaderExports, nil
	}
	if exports, ok := m.loaded(id); ok {
		return exports, nil
	}
	return m.l.In(m.f, "requireBuiltin", 430, 29, js.Value{}, m.requireFn, func(x *goutil.Run) js.Value {
		mod := m.mapOp(x, 430, "get", id)
		if x.Err != nil {
			return js.Value{}
		}
		if !mod.ToBoolean() {
			if s := x.ToStr(433, 19, id); x.Err == nil {
				m.throw(x, 433, 19, pTypeError, "Missing internal module '"+s.String()+"'")
			}
			return js.Value{}
		}
		return x.Invoke(434, 14, mod, "compileForInternalLoader", "mod.compileForInternalLoader")
	})
}

// loaded is the exports of BuiltinModule.map.get(id) when it has loaded or is loading.
func (m *realm) loaded(id js.Value) (js.Value, bool) {
	modules, err := m.l.Get(m.class, "map")
	if err != nil || !modules.IsMap() {
		return js.Value{}, false
	}
	mod, err := modules.MapGet(id)
	if err != nil || !mod.IsObject() {
		return js.Value{}, false
	}
	if done, err := m.l.Get(mod, "loaded"); err != nil || !done.ToBoolean() {
		if loading, err := m.l.Get(mod, "loading"); err != nil || !loading.ToBoolean() {
			return js.Value{}, false
		}
	}
	exports, err := m.l.Get(mod, "exports")
	return exports, err == nil
}

// mapOp is BuiltinModule.map.op(id) ("get" or "has") on line: map read at 15+14, op at 15+18.
func (m *realm) mapOp(x *goutil.Run, line int, op string, id js.Value) js.Value {
	modules := x.Get(line, 29, m.class, "map")
	if x.Err != nil {
		return js.Value{}
	}
	if modules.IsMap() {
		if op == "get" {
			return x.Do(line, 33, func() (js.Value, error) { return modules.MapGet(id) })
		}
		return x.Do(line, 33, func() (js.Value, error) {
			has, err := modules.MapHas(id)
			return m.r.Bool(has), err
		})
	}
	return x.Invoke(line, 33, modules, op, "BuiltinModule.map."+op, id)
}

// requireWithFallbackInDeps is requireWithFallbackInDeps(request).
func (m *realm) requireWithFallbackInDeps(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "requireWithFallbackInDeps", 440, 7, js.Value{}, m.requireDepsFn, func(x *goutil.Run) js.Value {
		request := c.Argument(0)
		if m.startsWith(x, 440, 7, request, "node:") {
			request = x.Call(441, 15, m.prim[pStringSlice], js.Value{}, "StringPrototypeSlice", request, x.Number(5))
		} else if x.Err == nil && !m.mapOp(x, 442, "has", request).ToBoolean() {
			if s := x.ToStr(443, 15, request); x.Err == nil {
				request = x.Text("internal/deps/" + s.String())
			}
		}
		if x.Err != nil {
			return js.Value{}
		}
		return x.Do(445, 10, func() (js.Value, error) { return m.require(request) })
	})
}

// setupPrepareStackTrace is setupPrepareStackTrace().
func (m *realm) setupPrepareStackTrace(x *goutil.Run) js.Value {
	errorsBinding := x.Do(452, 7, func() (js.Value, error) { return m.callInternalBinding(x.Str("errors")) })
	setEnhance := x.Get(450, 5, errorsBinding, "setEnhanceStackForFatalException")
	setPrepare := x.Get(451, 5, errorsBinding, "setPrepareStackTraceCallback")
	internalErrors := x.Do(460, 7, func() (js.Value, error) { return m.require(x.Str("internal/errors")) })
	callback := x.Get(454, 5, internalErrors, "prepareStackTraceCallback")
	prepare := x.Get(455, 5, internalErrors, "ErrorPrepareStackTrace")
	enhancers := x.Get(456, 5, internalErrors, "fatalExceptionStackEnhancers")
	before := x.Get(457, 7, enhancers, "beforeInspector")
	after := x.Get(458, 7, enhancers, "afterInspector")
	x.Call(463, 3, setPrepare, js.Value{}, "setPrepareStackTraceCallback", callback)
	x.Call(465, 3, setEnhance, js.Value{}, "setEnhanceStackForFatalException", before, after)
	x.Call(467, 3, m.prim[pObjectDefineProperty], js.Value{}, "ObjectDefineProperty", m.prim[pError], x.Str("prepareStackTrace"),
		m.descriptor(x, "writable", x.Bool(true), "enumerable", x.Bool(false), "configurable", x.Bool(true), "value", prepare))
	return js.Value{}
}

// method runs body as BuiltinModule's method i on this, from line:col.
func (m *realm) method(i, line, col int, this js.Value, body func(x *goutil.Run) js.Value) (js.Value, error) {
	return m.l.In(m.f, builtinMethods[i].name, line, col, this, m.methods[i], body)
}

// allowRequireByUsers is BuiltinModule.allowRequireByUsers(id).
func (m *realm) allowRequireByUsers(c js.FunctionCall) (js.Value, error) {
	id := c.Argument(0)
	return m.method(mAllowRequireByUsers, 266, 9, c.This, func(x *goutil.Run) js.Value {
		if id.StrictEquals(m.selfID) {
			m.throw(x, 269, 13, pError, "Should not allow "+realmID)
			return js.Value{}
		}
		x.Do(271, 30, func() (js.Value, error) { return js.Value{}, m.byUsers.SetAdd(id) })
		if !listed(schemelessBlockList, id) {
			x.Do(273, 46, func() (js.Value, error) { return js.Value{}, m.withoutScheme.SetAdd(id) })
		}
		return js.Value{}
	})
}

// setRealmAllowRequireByUsers is BuiltinModule.setRealmAllowRequireByUsers(ids).
func (m *realm) setRealmAllowRequireByUsers(c js.FunctionCall) (js.Value, error) {
	ids := c.Argument(0)
	return m.method(mSetRealmAllowRequireByUsers, 278, 5, c.This, func(x *goutil.Run) js.Value {
		includes := x.Closure(&m.includesT, "", 1, m.isPublicID, js.Value{}, false)
		byUsers := x.Construct(279, 7, m.prim[pSafeSet],
			x.Call(279, 19, m.prim[pArrayFilter], js.Value{}, "ArrayPrototypeFilter", ids, includes))
		m.byUsers = keep(x, byUsers)
		notSchemeOnly := x.Closure(&m.schemeT, "", 1, m.notSchemeOnly, js.Value{}, false)
		withoutScheme := x.Construct(281, 7, m.prim[pSafeSet],
			x.Call(281, 19, m.prim[pArrayFilter], js.Value{}, "ArrayPrototypeFilter", ids, notSchemeOnly))
		m.withoutScheme = keep(x, withoutScheme)
		return js.Value{}
	})
}

// isPublicID is (id) => ArrayPrototypeIncludes(publicBuiltinIds, id).
func (m *realm) isPublicID(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "", 279, 53, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Call(279, 53, m.prim[pArrayIncludes], js.Value{}, "ArrayPrototypeIncludes", m.public, c.Argument(0))
	})
}

// exposeInternals is BuiltinModule.exposeInternals().
func (m *realm) exposeInternals(c js.FunctionCall) (js.Value, error) {
	return m.method(mExposeInternals, 287, 21, c.This, func(x *goutil.Run) js.Value {
		for i := 0; x.Err == nil && x.Lt(287, 23, x.Number(float64(i)), x.Get(287, 44, m.internal, "length")); i++ {
			fn := x.Get(288, 21, m.class, "allowRequireByUsers")
			id := x.GetK(288, 41, m.internal, x.Number(float64(i)))
			x.CallFn(288, 21, fn, m.class, "BuiltinModule.allowRequireByUsers", id)
		}
		return js.Value{}
	})
}

// exists is BuiltinModule.exists(id).
func (m *realm) exists(c js.FunctionCall) (js.Value, error) {
	return m.method(mExists, 293, 12, c.This, func(x *goutil.Run) js.Value {
		modules := x.Get(293, 26, m.class, "map")
		if x.Err == nil && modules.IsMap() {
			return x.Do(293, 30, func() (js.Value, error) {
				has, err := modules.MapHas(c.Argument(0))
				return m.r.Bool(has), err
			})
		}
		return x.Invoke(293, 30, modules, "has", "BuiltinModule.map.has", c.Argument(0))
	})
}

// canBeRequiredByUsers is BuiltinModule.canBeRequiredByUsers(id), which cannot throw.
func (m *realm) canBeRequiredByUsers(c js.FunctionCall) (js.Value, error) {
	has, err := m.byUsers.SetHas(c.Argument(0))
	return m.r.Bool(has), err
}

// canBeRequiredWithoutScheme is BuiltinModule.canBeRequiredWithoutScheme(id), which cannot throw.
func (m *realm) canBeRequiredWithoutScheme(c js.FunctionCall) (js.Value, error) {
	has, err := m.withoutScheme.SetHas(c.Argument(0))
	return m.r.Bool(has), err
}

// static is BuiltinModule[name](arg), read at line:getCol and called at line:col.
func (m *realm) static(x *goutil.Run, line, col int, name string, arg js.Value) js.Value {
	fn := x.Get(line, col, m.class, name)
	return x.CallFn(line, col, fn, m.class, "BuiltinModule."+name, arg)
}

// normalizeRequirableID is BuiltinModule.normalizeRequirableId(id).
func (m *realm) normalizeRequirableID(c js.FunctionCall) (js.Value, error) {
	id := c.Argument(0)
	return m.method(mNormalizeRequirableID, 305, 9, c.This, func(x *goutil.Run) js.Value {
		if m.startsWith(x, 305, 9, id, "node:") {
			normalized := m.slice5(x, 306, 28, id)
			if m.static(x, 307, 25, "canBeRequiredByUsers", normalized).ToBoolean() {
				return normalized
			}
		} else if x.Err == nil && m.static(x, 310, 30, "canBeRequiredWithoutScheme", id).ToBoolean() {
			return id
		}
		return js.Value{}
	})
}

// slice5 is StringPrototypeSlice(id, 5) at line:col.
func (m *realm) slice5(x *goutil.Run, line, col int, id js.Value) js.Value {
	if id.IsString() {
		return x.Text(id.String()[len("node:"):])
	}
	return x.Call(line, col, m.prim[pStringSlice], js.Value{}, "StringPrototypeSlice", id, x.Number(5))
}

// isBuiltin is BuiltinModule.isBuiltin(id).
func (m *realm) isBuiltin(c js.FunctionCall) (js.Value, error) {
	id := c.Argument(0)
	return m.method(mIsBuiltin, 318, 26, c.This, func(x *goutil.Run) js.Value {
		if m.static(x, 318, 26, "canBeRequiredWithoutScheme", id).ToBoolean() {
			return x.Bool(true)
		}
		if x.Err != nil || !id.IsString() || !strings.HasPrefix(id.String(), "node:") {
			return x.Bool(false)
		}
		return x.Bool(m.static(x, 321, 23, "canBeRequiredByUsers", m.slice5(x, 321, 44, id)).ToBoolean())
	})
}

// getSchemeOnlyModuleNames is BuiltinModule.getSchemeOnlyModuleNames().
func (m *realm) getSchemeOnlyModuleNames(c js.FunctionCall) (js.Value, error) {
	names := make([]js.Value, len(schemelessBlockList))
	for i, s := range schemelessBlockList {
		names[i] = m.l.Key(s)
	}
	return m.r.NewArray(names...)
}

// getAllBuiltinModuleIDs is BuiltinModule.getAllBuiltinModuleIds().
func (m *realm) getAllBuiltinModuleIDs(c js.FunctionCall) (js.Value, error) {
	return m.method(mGetAllBuiltinModuleIDs, 330, 25, c.This, func(x *goutil.Run) js.Value {
		all := x.Call(330, 25, m.prim[pArrayFrom], js.Value{}, "ArrayFrom", m.withoutScheme)
		names := make([]js.Value, len(schemelessBlockList))
		for i, s := range schemelessBlockList {
			names[i] = x.Text("node:" + s)
		}
		x.Do(331, 5, func() (js.Value, error) { return js.Value{}, all.Push(names...) })
		return all
	})
}

// compileForPublicLoader is BuiltinModule.prototype.compileForPublicLoader().
func (m *realm) compileForPublicLoader(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.method(mCompileForPublicLoader, 337, 24, this, func(x *goutil.Run) js.Value {
		fn := x.Get(337, 24, m.class, "canBeRequiredByUsers")
		can := x.CallFn(337, 24, fn, m.class, "BuiltinModule.canBeRequiredByUsers", x.Get(337, 50, this, "id"))
		if x.Err != nil {
			return js.Value{}
		}
		if !can.ToBoolean() {
			if id := x.ToStr(340, 13, x.Get(340, 47, this, "id")); x.Err == nil {
				m.throw(x, 340, 13, pError, "Should not compile "+id.String()+" for public use")
			}
			return js.Value{}
		}
		x.Invoke(342, 10, this, "compileForInternalLoader", "this.compileForInternalLoader")
		if !x.Get(343, 15, this, "exportKeys").ToBoolean() && x.Err == nil {
			var keys js.Value
			if m.startsWith(x, 346, 24, x.Get(346, 55, this, "id"), "internal/") {
				keys = x.Array()
			} else {
				keys = x.Call(347, 41, m.prim[pObjectKeys], js.Value{}, "ObjectKeys", x.Get(347, 57, this, "exports"))
			}
			x.Set(347, 12, this, "exportKeys", keys)
		}
		return x.Get(349, 17, this, "exports")
	})
}

// getESMFacade is BuiltinModule.prototype.getESMFacade().
func (m *realm) getESMFacade(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.method(mGetESMFacade, 353, 14, this, func(x *goutil.Run) js.Value {
		if module := x.Get(353, 14, this, "module"); x.Err != nil || module.ToBoolean() {
			return x.Get(353, 34, this, "module")
		}
		id := x.ToStr(354, 17, x.Get(354, 25, this, "id"))
		if x.Err != nil {
			return js.Value{}
		}
		url := x.Text("node:" + id.String())
		keys := x.Call(356, 25, m.prim[pArraySlice], js.Value{}, "ArrayPrototypeSlice", x.Get(356, 50, this, "exportKeys"))
		if !x.Call(357, 10, m.prim[pArrayIncludes], js.Value{}, "ArrayPrototypeIncludes", keys, x.Str("default")).ToBoolean() {
			x.Call(358, 7, m.prim[pArrayPush], js.Value{}, "ArrayPrototypePush", keys, x.Str("default"))
		}
		evaluate := x.Closure(&m.facadeT, "", 0, m.facadeEvaluate, this, true)
		x.Set(360, 10, this, "module", x.Construct(360, 19, m.moduleWrap, url, js.Value{}, keys, evaluate))
		x.Invoke(367, 17, x.Get(367, 10, this, "module"), "instantiate", "this.module.instantiate")
		x.Invoke(368, 17, x.Get(368, 10, this, "module"), "evaluate", "this.module.evaluate", x.Number(-1), x.Bool(false))
		return x.Get(369, 17, this, "module")
	})
}

// facadeEvaluate is getESMFacade's function() { builtin.syncExports(); this.setExport('default',
// builtin.exports); }, its data the builtin.
func (m *realm) facadeEvaluate(c js.FunctionCall) (js.Value, error) {
	builtin := c.Data
	return m.l.In(m.f, "", 363, 17, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		x.Invoke(363, 17, builtin, "syncExports", "builtin.syncExports")
		fn := x.Get(364, 14, c.This, "setExport")
		x.CallFn(364, 14, fn, c.This, "this.setExport", x.Str("default"), x.Get(364, 45, builtin, "exports"))
		return js.Value{}
	})
}

// syncExports is BuiltinModule.prototype.syncExports().
func (m *realm) syncExports(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.method(mSyncExports, 377, 24, this, func(x *goutil.Run) js.Value {
		names := x.Get(377, 24, this, "exportKeys")
		if !x.Get(378, 14, this, "module").ToBoolean() {
			return js.Value{}
		}
		for i := 0; x.Err == nil && x.Lt(379, 25, x.Number(float64(i)), x.Get(379, 33, names, "length")); i++ {
			name := x.GetK(380, 33, names, x.Number(float64(i)))
			if name.StrictEquals(x.Str("default")) {
				continue
			}
			module := x.Get(382, 14, this, "module")
			fn := x.Get(382, 21, module, "setExport")
			exports := x.Get(383, 43, this, "exports")
			v := x.Do(383, 31, func() (js.Value, error) {
				return m.getOwn(exports, name, x.Get(383, 68, this, "exports"))
			})
			x.CallFn(382, 21, fn, module, "this.module.setExport", name, v)
		}
		return js.Value{}
	})
}

// getOwn is getOwn(target, property, receiver).
func (m *realm) getOwn(target, property, receiver js.Value) (js.Value, error) {
	return m.l.In(m.f, "getOwn", 208, 10, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		if x.Call(208, 10, m.prim[pHasOwn], js.Value{}, "ObjectPrototypeHasOwnProperty", target, property).ToBoolean() {
			return x.Call(209, 5, m.prim[pReflectGet], js.Value{}, "ReflectGet", target, property, receiver)
		}
		return js.Value{}
	})
}

// compileForInternalLoaderMethod is BuiltinModule.prototype.compileForInternalLoader().
func (m *realm) compileForInternalLoaderMethod(c js.FunctionCall) (js.Value, error) {
	return m.method(mCompileForInternalLoader, 389, 14, c.This, func(x *goutil.Run) js.Value {
		return m.compileForInternalLoader(x, c.This)
	})
}

// compileForInternalLoader runs the module this once, in its frame.
func (m *realm) compileForInternalLoader(x *goutil.Run, this js.Value) js.Value {
	if x.Get(389, 14, this, "loaded").ToBoolean() || x.Err == nil && x.Get(389, 29, this, "loading").ToBoolean() {
		return x.Get(390, 19, this, "exports")
	}
	id := x.Get(393, 21, this, "id")
	x.Set(394, 10, this, "loading", x.Bool(true))
	requireFn := m.requireFn
	if m.startsWith(x, 397, 25, x.Get(397, 56, this, "id"), "internal/deps/") {
		requireFn = m.requireDepsFn
	}
	m.compileAndRun(x, this, id, requireFn)
	x.Set(405, 12, this, "loaded", x.Bool(true))
	err := x.Err
	x.Err = nil
	x.Set(407, 12, this, "loading", x.Bool(false))
	x.Fail(err)
	if s := x.ToStr(412, 5, id); x.Err == nil {
		m.push(x, 412, 5, "NativeModule "+s.String())
	}
	return x.Get(413, 17, this, "exports")
}

// compileAndRun is `const fn = compileFunction(id); fn(this.exports, requireFn, this, process,
// internalBinding, primordials)`. The native realm compiles a module of node's lib (BuiltinLoader::
// LookupAndCompile) and runs one written in Go with no function made for it.
func (m *realm) compileAndRun(x *goutil.Run, this, id, requireFn js.Value) {
	if x.Err != nil {
		return
	}
	if m.native == nil {
		fn := x.Call(400, 18, m.compile, js.Value{}, "compileFunction", id)
		exports := x.Get(403, 15, this, "exports")
		x.Call(403, 7, fn, js.Value{}, "fn", exports, requireFn, this, m.process, m.internalBindingFn, m.primordials)
		return
	}
	name := id.String()
	m.native.noteCompiled(name)
	src, load, core := lookupBuiltin(name)
	switch {
	case src != "":
		fn := x.Do(400, 18, func() (js.Value, error) {
			return m.r.CompileFunction(js.Value{}, src, builtinOrigin(name), builtinParams, nil)
		})
		exports := x.Get(403, 15, this, "exports")
		x.Call(403, 7, fn, js.Value{}, "fn", exports, requireFn, this, m.process, m.internalBindingFn, m.primordials)
	// A module written in Go runs as a function of its own would, unscoped: what it makes outlives
	// the call that loads it.
	case load != nil:
		mod := this.Keep()
		x.Do(403, 7, func() (js.Value, error) { return js.Value{}, m.r.Unscoped(func() error { return load(m.r, mod) }) })
	case core:
		x.Do(403, 7, func() (js.Value, error) {
			return js.Value{}, m.r.Unscoped(func() error {
				exports, err := require.Require(m.r, name)
				if err != nil {
					return err
				}
				return this.Set("exports", exports)
			})
		})
	default:
		x.Do(400, 18, func() (js.Value, error) { return compileFunction(m.r, name) })
	}
}
