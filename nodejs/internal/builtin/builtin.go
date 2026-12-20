// Package builtin runs the core modules that are Node's own lib/*.js under node's own builtin
// loader: lib/internal/bootstrap/realm.js, whose BuiltinModule runs each file once per Runtime,
// wrapped as
//
//	(function (exports, require, module, process, internalBinding, primordials) { ... })
//
// The builtin ids are the files registered here (node's "internal/..." modules and the public
// modules ported this way) and the core modules written in Go (buffer, events, fs, path, util,
// ...), which BuiltinModule loads through require. internalBinding(name) is a Go binding
// registered with RegisterBinding: node's C++ bindings, written in Go.
//
// primordials is node's own lib/internal/per_context/primordials.js, run once per Runtime; the
// sources are node v23.11.1's, unchanged where they can be and annotated where they are not.
//
// A package that ports a node module registers its sources (RegisterFS) and its bindings from its
// init, and registers the public module with require.RegisterCoreModule through CoreModule.
package builtin

import (
	"embed"
	stderrors "errors"
	"io/fs"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/require"
)

//go:embed lib
var libFS embed.FS

var (
	mu        sync.RWMutex
	sources   = map[string]string{}
	bindings  = map[string]func(*js.Runtime) (js.Value, error){}
	extenders = map[string][]func(*js.Runtime, js.Value) error{}
	internals = map[string]func(*js.Runtime, js.Value) error{}
	regErr    error // what RegisterFS could not read: an init cannot return it, so the first Runtime does
)

func init() {
	RegisterFS(libFS, "lib")
	CoreModule("timers", "timers")
	CoreModule("timers/promises", "timers/promises")
	CoreModule("async_hooks", "async_hooks")
	CoreModule("perf_hooks", "perf_hooks")
	require.RegisterCoreModule("diagnostics_channel", requireDiagnosticsChannel)
	require.RegisterCoreModule("constants", requireConstants)
	CoreModule("assert", "assert")
	CoreModule("assert/strict", "assert/strict")
}

// Register adds the source of the module id (node's name for it: "stream",
// "internal/streams/readable").
func Register(id, src string) {
	mu.Lock()
	defer mu.Unlock()
	sources[id] = src
}

// RegisterFS registers every .js file under root in fsys, named by its path below root without
// the extension, as node names lib/<id>.js. A failure to read fsys is reported by the first
// Runtime that loads a builtin module.
func RegisterFS(fsys fs.FS, root string) {
	err := fs.WalkDir(fsys, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(p) != ".js" {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		Register(strings.TrimSuffix(strings.TrimPrefix(p, root+"/"), ".js"), string(b))
		return nil
	})
	if err != nil {
		mu.Lock()
		regErr = stderrors.Join(regErr, err)
		mu.Unlock()
	}
}

// RegisterInternal registers the internal module id ("internal/querystring") as written in Go:
// node's lib files require it, user code cannot. load fills the module object's exports, once per
// Runtime.
func RegisterInternal(id string, load func(r *js.Runtime, module js.Value) error) {
	mu.Lock()
	defer mu.Unlock()
	internals[id] = load
}

// RegisterBinding makes fn the internalBinding(name) of every Runtime; it runs once per Runtime,
// on the first internalBinding(name).
func RegisterBinding(name string, fn func(*js.Runtime) (js.Value, error)) {
	mu.Lock()
	defer mu.Unlock()
	bindings[name] = fn
}

// ExtendBinding makes fn add to internalBinding(name) of every Runtime, after the function
// RegisterBinding gave makes it: a binding whose members two packages own (node's crypto binding:
// the crypto module's and TLS's).
func ExtendBinding(name string, fn func(r *js.Runtime, binding js.Value) error) {
	mu.Lock()
	defer mu.Unlock()
	extenders[name] = append(extenders[name], fn)
}

// CoreModule registers the public module name, whose exports are those of the builtin module id.
func CoreModule(name, id string) {
	require.RegisterCoreModule(name, func(r *js.Runtime, module js.Value) error {
		exports, err := Require(r, id)
		if err != nil {
			return err
		}
		return module.Set("exports", exports)
	})
}

type stateKey struct{}

type state struct {
	bindings    map[string]js.Value
	private     map[string]js.Value // node's private symbols, by name
	primordials js.Value
	require     js.Value // the internal loaders the builtins binding's setInternalLoaders was given
	binding     js.Value
	loader      *realm   // the Runtime's realm, once its loaders are made
	started     bool     // the realm has started
	compiled    []string // the builtin ids compiled, in order (getCacheUsage)
}

// get is r's builtin loader, made on first use: node's primordials, then the Runtime's realm
// (internal/bootstrap/realm), whose loaders BuiltinModule and requireBuiltin load the builtin modules.
func get(r *js.Runtime) (_ *state, err error) {
	if s, ok := r.Data(stateKey{}).(*state); ok {
		return s, nil
	}
	mu.RLock()
	err = regErr
	mu.RUnlock()
	if err != nil {
		return nil, err
	}
	s := &state{bindings: map[string]js.Value{}}
	r.SetData(stateKey{}, s)
	if _, err := codeGenOf(r); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			r.SetData(stateKey{}, nil) // a half-built state must not answer the next call
		}
	}()
	prim, err := r.NewObject()
	if err != nil {
		return nil, err
	}
	install, err := r.CompileFunction(js.Value{}, source("internal/per_context/primordials"), builtinOrigin("internal/per_context/primordials"),
		[]string{"exports", "primordials"}, nil)
	if err != nil {
		return nil, err
	}
	if _, err = r.Call(install, js.Value{}, js.Value{}, prim); err != nil {
		return nil, err
	}
	s.primordials = prim
	// Making the process object runs the realm over it (BootstrapRealm), where node's
	// CreateProcessObject is followed by realm.js; a process object made already gets it now.
	proc, err := processObject(r)
	if err != nil {
		return nil, err
	}
	if err := s.runRealm(r, proc); err != nil {
		return nil, err
	}
	if s.loader == nil {
		return nil, stderrors.New("internal/bootstrap/realm did not make the internal loaders")
	}
	return s, nil
}

// runRealm runs the Runtime's realm over proc, once.
func (s *state) runRealm(r *js.Runtime, proc js.Value) error {
	if s.started {
		return nil
	}
	s.started = true
	_, err := bootstrapRealm(r, s, js.Value{}, proc, js.Value{}, js.Value{}, s.primordials)
	return err
}

// loaders is the Runtime's realm, an error while it is not made.
func (s *state) loaders() (*realm, error) {
	if s.loader == nil {
		return nil, stderrors.New("internal/bootstrap/realm has not made the internal loaders")
	}
	return s.loader, nil
}

// BootstrapRealm runs internal/bootstrap/realm over the process object being made, which gives it
// moduleLoadList, binding and _linkedBinding after what node's CreateProcessObject made. The process
// module calls it; it does nothing once the realm has run.
func BootstrapRealm(r *js.Runtime, proc js.Value) error {
	if s, ok := r.Data(stateKey{}).(*state); ok {
		return s.runRealm(r, proc)
	}
	_, err := get(r)
	return err
}

// processObject is the process object the builtin modules get: the global one, or the process
// module's when the Runtime has no global process.
func processObject(r *js.Runtime) (js.Value, error) {
	proc, err := r.Get("process")
	if err != nil || !proc.IsUndefined() {
		return proc, err
	}
	return require.Require(r, "process")
}

// internalBinding is node's GetInternalBinding: binding name, made once, under Unscoped: the state
// keeps it.
func internalBinding(r *js.Runtime, s *state, name string) (js.Value, error) {
	if v, ok := s.bindings[name]; ok {
		return v, nil
	}
	mu.RLock()
	fn, ok := bindings[name]
	ext := extenders[name]
	mu.RUnlock()
	if !ok {
		return js.Value{}, errors.Throw(errors.NewNativeError(r, "Error", "ERR_INVALID_MODULE", "No such binding: "+name))
	}
	var v js.Value
	err := r.Unscoped(func() (err error) {
		if v, err = fn(r); err != nil {
			return err
		}
		if err := templateInstance(r, v); err != nil {
			return err
		}
		s.bindings[name] = v
		for _, e := range ext {
			if err := e(r, v); err != nil {
				delete(s.bindings, name)
				return err
			}
		}
		return nil
	})
	return v, err
}

// templateInstance gives binding v, when made with Object.prototype, the prototype node's bindings
// have: a binding's exports is an instance of its ObjectTemplate (GetInternalBindingExportObject),
// so of the function of no name V8 makes for the template, whose prototype holds its constructor.
// A binding that sets its own prototype (constants: null) keeps it.
func templateInstance(r *js.Runtime, v js.Value) error {
	if !v.IsObject() || v.IsFunction() {
		return nil
	}
	p, err := v.Prototype()
	if err != nil {
		return err
	}
	plain, err := r.NewObject()
	if err != nil {
		return err
	}
	objectProto, err := plain.Prototype()
	if err != nil || !p.StrictEquals(objectProto) {
		return err
	}
	t, err := r.NewConstructorTemplate("", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
	if err != nil {
		return err
	}
	t.LegacyAccessors()
	ctor, err := t.New(js.Value{})
	if err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	return v.SetPrototype(proto)
}

func source(id string) string {
	mu.RLock()
	defer mu.RUnlock()
	return sources[id]
}

// Exists is BuiltinModule.exists(id): whether id is one of builtinIDs.
func Exists(id string) bool {
	if id == realmID {
		return true
	}
	mu.RLock()
	_, ok := sources[id]
	if !ok {
		_, ok = internals[id]
	}
	mu.RUnlock()
	if ok {
		return true
	}
	if strings.HasPrefix(id, "node:") {
		return false
	}
	for _, name := range require.CoreModuleNames() {
		if name == id {
			return true
		}
	}
	return false
}

// builtinIDs are the ids of the builtin modules: node's lib files registered here, the internal
// modules and the core modules written in Go, and the realm's own.
func builtinIDs() []string {
	mu.RLock()
	ids := make([]string, 0, len(sources)+len(internals)+1)
	ids = append(ids, realmID)
	for id := range sources {
		ids = append(ids, id)
	}
	for id := range internals {
		ids = append(ids, id)
	}
	for _, name := range require.CoreModuleNames() {
		if !strings.HasPrefix(name, "node:") {
			ids = append(ids, name)
		}
	}
	mu.RUnlock()
	sort.Strings(ids)
	return slices.Compact(ids)
}

// builtinParams are a builtin module's parameters.
var builtinParams = []string{"exports", "require", "module", "process", "internalBinding", "primordials"}

// inSnapshot are the builtin modules node 23 builds into its startup snapshot, the per-context
// scripts and internalBinding('builtins').getCacheUsage().compiledInSnapshot. Its snapshot builder
// compiles them with ScriptCompiler::kEagerCompile, so their functions keep no inferred name (the
// loader's `Module._extensions['.js'] = function` shows as "Object..js"). The code cache of the rest
// it makes compiling lazily, so theirs are what V8 infers in any script (esm/loader's
// `onImport.tracePromise(async () => {...}, { __proto__: null, ... })` shows as
// "onImport.tracePromise.__proto__").
var inSnapshot = map[string]bool{
	"internal/per_context/primordials": true, "internal/per_context/domexception": true, "internal/per_context/messageport": true,
	"async_hooks": true, "buffer": true, "diagnostics_channel": true, "events": true, "fs": true, "internal/assert": true,
	"internal/async_context_frame": true, "internal/async_hooks": true, "internal/blob": true, "internal/bootstrap/node": true,
	"internal/bootstrap/realm": true, "internal/bootstrap/switches/does_own_process_state": true,
	"internal/bootstrap/switches/is_main_thread": true, "internal/bootstrap/web/exposed-wildcard": true,
	"internal/bootstrap/web/exposed-window-or-worker": true, "internal/buffer": true, "internal/console/constructor": true,
	"internal/console/global": true, "internal/constants": true, "internal/dns/utils": true, "internal/encoding": true,
	"internal/errors": true, "internal/event_target": true, "internal/events/abort_listener": true, "internal/fixed_queue": true,
	"internal/fs/utils": true, "internal/inspector_async_hook": true, "internal/linkedlist": true,
	"internal/modules/cjs/loader": true, "internal/modules/customization_hooks": true, "internal/modules/esm/utils": true,
	"internal/modules/helpers": true, "internal/modules/package_json_reader": true, "internal/modules/run_main": true,
	"internal/modules/typescript": true, "internal/net": true, "internal/options": true, "internal/perf/utils": true,
	"internal/priority_queue": true, "internal/process/execution": true, "internal/process/per_thread": true,
	"internal/process/permission": true, "internal/process/pre_execution": true, "internal/process/promises": true,
	"internal/process/signal": true, "internal/process/task_queues": true, "internal/process/warning": true,
	"internal/querystring": true, "internal/source_map/source_map_cache": true, "internal/streams/utils": true,
	"internal/timers": true, "internal/url": true, "internal/util": true, "internal/util/debuglog": true,
	"internal/util/inspect": true, "internal/util/inspector": true, "internal/util/types": true,
	"internal/v8/startup_snapshot": true, "internal/validators": true, "internal/vm": true, "internal/webidl": true,
	"internal/worker/js_transferable": true, "path": true, "querystring": true, "timers": true, "url": true, "util": true,
}

// builtinOrigin is the origin of builtin module id: compiled eagerly when node's snapshot holds it.
func builtinOrigin(id string) js.ScriptOrigin {
	return js.ScriptOrigin{Name: "node:" + id, EagerCompile: inSnapshot[id]}
}

// lookupBuiltin is how builtin module id runs: the source of one of node's lib files, the load of an
// internal module written in Go, or a core module written in Go (core).
func lookupBuiltin(id string) (src string, load func(*js.Runtime, js.Value) error, core bool) {
	mu.RLock()
	src = sources[id]
	load = internals[id]
	mu.RUnlock()
	if src != "" || load != nil {
		return src, load, false
	}
	return "", nil, require.IsCoreModule(id)
}

// compileFunction is BuiltinLoader::LookupAndCompile: the function that runs builtin module id,
// taking (exports, require, module, process, internalBinding, primordials), or the realm's function
// of (process, getLinkedBinding, getInternalBinding, primordials). A core module written in Go is the
// one require gives, so it has one instance whichever loader asks.
func compileFunction(r *js.Runtime, id string) (js.Value, error) {
	if id == realmID {
		return newRealmFunction(r)
	}
	src, load, core := lookupBuiltin(id)
	if src != "" {
		return r.CompileFunction(js.Value{}, src, builtinOrigin(id), builtinParams, nil)
	}
	if load != nil {
		return r.NewFunction(id, func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, load(r, call.Argument(2))
		})
	}
	if !core {
		return js.Value{}, errors.Throw(errors.NewNativeError(r, "Error", "ERR_UNKNOWN_BUILTIN_MODULE", "No such built-in module: "+id))
	}
	return r.NewFunction(id, func(call js.FunctionCall) (js.Value, error) {
		exports, err := require.Require(r, id)
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, call.Argument(2).Set("exports", exports)
	})
}

// PrivateSymbol is r's node private symbol name (src/env_properties.h's
// PER_ISOLATE_PRIVATE_SYMBOL_PROPERTIES), the same one for every binding that reads it.
func PrivateSymbol(r *js.Runtime, name string) (js.Value, error) {
	s, err := get(r)
	if err != nil {
		return js.Value{}, err
	}
	if v, ok := s.private[name]; ok {
		return v, nil
	}
	i := slices.IndexFunc(privateSymbols, func(p [2]string) bool { return p[0] == name })
	if i < 0 {
		return js.Value{}, stderrors.New("no private symbol " + name)
	}
	desc := privateSymbols[i][1]
	sym, err := r.NewPrivateSymbol(desc)
	if err != nil {
		return js.Value{}, err
	}
	if s.private == nil {
		s.private = map[string]js.Value{}
	}
	sym = sym.Keep() // a scoped caller's local otherwise
	s.private[name] = sym
	return sym, nil
}

// privateSymbols is node's PER_ISOLATE_PRIVATE_SYMBOL_PROPERTIES, in its order: name, description.
var privateSymbols = [][2]string{
	{"arrow_message_private_symbol", "node:arrowMessage"},
	{"contextify_context_private_symbol", "node:contextify:context"},
	{"decorated_private_symbol", "node:decorated"},
	{"transfer_mode_private_symbol", "node:transfer_mode"},
	{"host_defined_option_symbol", "node:host_defined_option_symbol"},
	{"js_transferable_wrapper_private_symbol", "node:js_transferable_wrapper"},
	{"entry_point_module_private_symbol", "node:entry_point_module"},
	{"entry_point_promise_private_symbol", "node:entry_point_promise"},
	{"module_source_private_symbol", "node:module_source"},
	{"module_export_names_private_symbol", "node:module_export_names"},
	{"module_circular_visited_private_symbol", "node:module_circular_visited"},
	{"module_export_private_symbol", "node:module_export"},
	{"module_parent_private_symbol", "node:module_parent"},
	{"napi_type_tag", "node:napi:type_tag"},
	{"napi_wrapper", "node:napi:wrapper"},
	{"untransferable_object_private_symbol", "node:untransferableObject"},
	{"exit_info_private_symbol", "node:exit_info_private_symbol"},
	{"promise_trace_id", "node:promise_trace_id"},
	{"source_map_data_private_symbol", "node:source_map_data_private_symbol"},
}

// Binding is internalBinding(name) for r, made on first use.
func Binding(r *js.Runtime, name string) (js.Value, error) {
	s, err := get(r)
	if err != nil {
		return js.Value{}, err
	}
	if s.loader != nil {
		return s.loader.nativeBinding(name)
	}
	return internalBinding(r, s, name)
}

// Primordials is r's primordials object, for a binding written in JS.
func Primordials(r *js.Runtime) (js.Value, error) {
	s, err := get(r)
	if err != nil {
		return js.Value{}, err
	}
	return s.primordials, nil
}

// RequireBuiltin is the realm's requireBuiltin: the require each module of node's lib is given.
func RequireBuiltin(r *js.Runtime) (js.Value, error) {
	m, err := loaders(r)
	if err != nil {
		return js.Value{}, err
	}
	return m.requireFn, nil
}

// loaders is r's realm.
func loaders(r *js.Runtime) (*realm, error) {
	s, err := get(r)
	if err != nil {
		return nil, err
	}
	return s.loaders()
}

// Require returns the exports of the builtin module id, loading it on first use: node's
// requireBuiltin. It returns what the module threw, as require.Require does.
func Require(r *js.Runtime, id string) (js.Value, error) {
	m, err := loaders(r)
	if err != nil {
		return js.Value{}, err
	}
	return m.require(m.l.Key(strings.TrimPrefix(id, "node:")))
}

// DefineLazyProperties is node's DefineLazyProperties (internalBinding('util')): on target, a lazy
// data property per key (V8's SetLazyDataProperty) whose value, on first read, is the builtin
// module id's exports[key].
func DefineLazyProperties(r *js.Runtime, target, id js.Value, keys []js.Value, enumerable bool) error {
	m, err := loaders(r)
	if err != nil {
		return err
	}
	id = id.Keep() // the getters read it after the caller's call returned
	for _, key := range keys {
		key := key.Keep()
		err := target.SetLazyDataProperty(key, func() (js.Value, error) {
			mod, err := m.require(id)
			if err != nil {
				return js.Value{}, err
			}
			return mod.GetKey(key)
		}, enumerable)
		if err != nil {
			return err
		}
	}
	return nil
}

func init() {
	require.SourceMapsEnabled = func(r *js.Runtime) bool { return ErrorHooksOf(r).SourceMapsEnabled }
	buffer.Builtin.PrivateSymbol = PrivateSymbol
	buffer.Builtin.Require = Require
	buffer.Builtin.OptionValue = OptionValue
	buffer.Builtin.IsInsideNodeModules = IsInsideNodeModules
	buffer.Builtin.Primordials = Primordials
	goutil.ReflectApply = func(r *js.Runtime) (js.Value, error) {
		s, err := get(r)
		if err != nil {
			return js.Value{}, err
		}
		return s.primordials.Get("ReflectApply")
	}
	// internalBinding('errors'): node's V8 error hooks and triggerUncaughtException.
	RegisterBinding("errors", func(r *js.Runtime) (js.Value, error) {
		o, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		// The callbacks node's lib registers for V8's error hooks, kept for the Runtime's error
		// reporting (ErrorHooks).
		h := ErrorHooksOf(r)
		hook := func(slot *js.Value) js.Func {
			return func(call js.FunctionCall) (js.Value, error) {
				*slot = call.Argument(0)
				return js.Value{}, nil
			}
		}
		fns := map[string]js.Func{
			"setPrepareStackTraceCallback": func(call js.FunctionCall) (js.Value, error) {
				h.PrepareStackTrace = call.Argument(0)
				r.SetPrepareStackTrace(call.Argument(0))
				return js.Value{}, nil
			},
			"setGetSourceMapErrorSource": hook(&h.SourceMapErrorSource),
			"setMaybeCacheGeneratedSourceMap": func(call js.FunctionCall) (js.Value, error) {
				h.MaybeCacheGeneratedSourceMap, h.MaybeCacheGeneratedSourceMapGo = call.Argument(0), nil
				return js.Value{}, nil
			},
			"setSourceMapsEnabled": func(call js.FunctionCall) (js.Value, error) {
				h.SourceMapsEnabled = call.Argument(0).ToBoolean()
				c, err := codeGenOf(r)
				if err != nil {
					return js.Value{}, err
				}
				return js.Value{}, c.setSourceMaps(h.SourceMapsEnabled)
			},
			"setEnhanceStackForFatalException": func(call js.FunctionCall) (js.Value, error) {
				h.EnhanceBeforeInspector, h.EnhanceAfterInspector = call.Argument(0), call.Argument(1)
				return js.Value{}, nil
			},
			"noSideEffectsToString": func(call js.FunctionCall) (js.Value, error) {
				return r.ToValue(r.NoSideEffectsToString(call.Argument(0)))
			},
			"triggerUncaughtException": func(call js.FunctionCall) (js.Value, error) {
				if TriggerUncaught == nil {
					return js.Value{}, r.Throw(call.Argument(0))
				}
				return js.Value{}, TriggerUncaught(r, call.Argument(0), call.Argument(1).ToBoolean())
			},
		}
		if err := goutil.SetFuncs(r, o, fns, "setPrepareStackTraceCallback", "setGetSourceMapErrorSource",
			"setSourceMapsEnabled", "setMaybeCacheGeneratedSourceMap", "setEnhanceStackForFatalException",
			"noSideEffectsToString", "triggerUncaughtException"); err != nil {
			return js.Value{}, err
		}
		codes, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		for _, c := range exitCodes {
			if err := codes.Set("k"+c.name, c.code); err != nil {
				return js.Value{}, err
			}
		}
		return o, o.Set("exitCodes", codes)
	})

	// internalBinding('mksnapshot'): warp builds no startup snapshot, so isBuildingSnapshotBuffer[0]
	// is always 0 and the callbacks, which only a snapshot build runs, are never called.
	RegisterBinding("mksnapshot", func(r *js.Runtime) (js.Value, error) {
		o, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		s, err := get(r)
		if err != nil {
			return js.Value{}, err
		}
		ctor, err := s.primordials.Get("Uint8Array")
		if err != nil {
			return js.Value{}, err
		}
		one, err := r.ToValue(1)
		if err != nil {
			return js.Value{}, err
		}
		building, err := r.New(ctor, one)
		if err != nil {
			return js.Value{}, err
		}
		for _, name := range []string{"setSerializeCallback", "setDeserializeCallback", "setDeserializeMainFunction"} {
			if err := goutil.SetFunc(r, o, name, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil }); err != nil {
				return js.Value{}, err
			}
		}
		if err := o.Set("anonymousMainPath", "__node_anonymous_main"); err != nil {
			return js.Value{}, err
		}
		return o, o.Set("isBuildingSnapshotBuffer", building)
	})

	// internalBinding('trace_events'): no trace category is ever enabled (warp has no tracing
	// agent yet), so each category's enabled byte is 0, there are no enabled categories, and trace
	// is never reached by node's lib, which checks the byte first.
	RegisterBinding("trace_events", func(r *js.Runtime) (js.Value, error) {
		o, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		s, err := get(r)
		if err != nil {
			return js.Value{}, err
		}
		u8, err := s.primordials.Get("Uint8Array")
		if err != nil {
			return js.Value{}, err
		}
		one, err := r.ToValue(1)
		if err != nil {
			return js.Value{}, err
		}
		fns := map[string]js.Func{
			"getCategoryEnabledBuffer": func(js.FunctionCall) (js.Value, error) { return r.New(u8, one) },
			"getEnabledCategories":     func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil },
			"isTraceCategoryEnabled":   func(js.FunctionCall) (js.Value, error) { return r.ToValue(false) },
			"trace":                    func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil },
			// The handler runs when a category's state changes, which with no agent it never does.
			"setTraceCategoryStateUpdateHandler": func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil },
		}
		return o, goutil.SetFuncs(r, o, fns, "getEnabledCategories", "setTraceCategoryStateUpdateHandler",
			"getCategoryEnabledBuffer", "isTraceCategoryEnabled", "trace")
	})

	RegisterBinding("permission", permissionBinding)

	// internalBinding('symbols'): node's per-isolate symbols (src/env_properties.h), one set per
	// Runtime.
	RegisterBinding("symbols", func(r *js.Runtime) (js.Value, error) {
		o, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		for _, s := range isolateSymbols {
			sym, err := r.NewSymbol(s.desc)
			if err != nil {
				return js.Value{}, err
			}
			if err := o.Set(s.desc, sym); err != nil { // node keys them by description
				return js.Value{}, err
			}
		}
		return o, nil
	})
}

// ErrorHooks are the callbacks node's lib gives the errors binding for V8's error hooks.
type ErrorHooks struct {
	PrepareStackTrace            js.Value
	SourceMapErrorSource         js.Value
	MaybeCacheGeneratedSourceMap js.Value
	// MaybeCacheGeneratedSourceMapGo is the Go body of MaybeCacheGeneratedSourceMap when the
	// source map cache made it, which the code generation callback calls without a JS call.
	MaybeCacheGeneratedSourceMapGo                func(source js.Value) error
	EnhanceBeforeInspector, EnhanceAfterInspector js.Value
	SourceMapsEnabled                             bool
}

type errorHooksKey struct{}

// ErrorHooksOf is r's ErrorHooks.
func ErrorHooksOf(r *js.Runtime) *ErrorHooks {
	if h, ok := r.Data(errorHooksKey{}).(*ErrorHooks); ok {
		return h
	}
	h := &ErrorHooks{SourceMapsEnabled: OptionValue("--enable-source-maps") == true}
	r.SetData(errorHooksKey{}, h)
	return h
}

// TriggerUncaught is node's triggerUncaughtException for the errors binding: the event loop's, set
// by the eventloop package, which this one cannot import.
var TriggerUncaught func(r *js.Runtime, err js.Value, fromPromise bool) error

// exitCodes is node's EXIT_CODE_LIST (src/node_exit_code.h).
var exitCodes = []struct {
	name string
	code int
}{
	{"NoFailure", 0}, {"GenericUserError", 1}, {"InternalJSParseError", 3},
	{"InternalJSEvaluationFailure", 4}, {"V8FatalError", 5}, {"InvalidFatalExceptionMonkeyPatching", 6},
	{"ExceptionInFatalExceptionHandler", 7}, {"InvalidCommandLineArgument", 9}, {"BootstrapFailure", 10},
	{"InvalidCommandLineArgument2", 12}, {"UnsettledTopLevelAwait", 13}, {"StartupSnapshotFailure", 14},
	{"Abort", 134},
}

// isolateSymbols is node's PER_ISOLATE_SYMBOL_PROPERTIES (src/env_properties.h).
var isolateSymbols = []struct{ name, desc string }{
	{"fs_use_promises_symbol", "fs_use_promises_symbol"},
	{"async_id_symbol", "async_id_symbol"},
	{"constructor_key_symbol", "constructor_key_symbol"},
	{"handle_onclose_symbol", "handle_onclose"},
	{"no_message_symbol", "no_message_symbol"},
	{"messaging_deserialize_symbol", "messaging_deserialize_symbol"},
	{"imported_cjs_symbol", "imported_cjs_symbol"},
	{"messaging_transfer_symbol", "messaging_transfer_symbol"},
	{"messaging_clone_symbol", "messaging_clone_symbol"},
	{"messaging_transfer_list_symbol", "messaging_transfer_list_symbol"},
	{"oninit_symbol", "oninit"},
	{"owner_symbol", "owner_symbol"},
	{"onpskexchange_symbol", "onpskexchange"},
	{"resource_symbol", "resource_symbol"},
	{"trigger_async_id_symbol", "trigger_async_id_symbol"},
	{"source_text_module_default_hdo", "source_text_module_default_hdo"},
	{"vm_context_no_contextify", "vm_context_no_contextify"},
	{"vm_dynamic_import_default_internal", "vm_dynamic_import_default_internal"},
	{"vm_dynamic_import_main_context_default", "vm_dynamic_import_main_context_default"},
	{"vm_dynamic_import_missing_flag", "vm_dynamic_import_missing_flag"},
	{"vm_dynamic_import_no_callback", "vm_dynamic_import_no_callback"},
}

type envObjectKey struct{}

// SetEnvObject records process.env, the instance of node's env proxy template.
func SetEnvObject(r *js.Runtime, env js.Value) { r.SetData(envObjectKey{}, env) }

// IsEnvObject is env_proxy_ctor_template()->HasInstance(v): v is process.env.
func IsEnvObject(r *js.Runtime, v js.Value) bool {
	env, ok := r.Data(envObjectKey{}).(js.Value)
	return ok && env.SameAs(v)
}
