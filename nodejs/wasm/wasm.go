// Package wasm is the WebAssembly JavaScript API that V8 gives node (the WebAssembly namespace:
// Module, Instance, Memory, Global, Table, the error classes, validate, compile, instantiate and their
// streaming forms) on samyfodil/wazy. Wasm runs synchronously on the calling goroutine, JS imports
// re-entering the engine on it; compile and instantiate from bytes compile off the loop. A memory's
// bytes are wazy's, outside the JS arena: its buffer is an external ArrayBuffer over them, detached
// and made again when the memory grows; a shared memory's is a SharedArrayBuffer, never detached.
package wasm

import (
	"context"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
	"github.com/samyfodil/wazy"
	wa "github.com/samyfodil/wazy/api"
	"github.com/samyfodil/wazy/binary"
	"github.com/samyfodil/wazy/experimental"
)

// features are the proposals node 23's V8 runs: the core 3.0 set but memory64, and threads.
const features = (wa.CoreFeaturesV3 &^ wa.CoreFeatureMemory64) | experimental.CoreFeaturesThreads

// class is one of the namespace's constructors and its prototype.
type class struct {
	ctor, proto js.Value
}

// state is the runtime's wasm engine, which every context's WebAssembly shares.
type state struct {
	r    *js.Runtime
	rt   wazy.Runtime
	ctx  context.Context
	main *realm

	seq      int
	memories map[wa.Memory]*memoryObj
	// sharedMems are the shared memories by the store of their buffers, for a clone's.
	sharedMems map[js.SharedStore]*memoryObj
	globals    map[wa.Global]source

	exportTypes map[source]*binary.FunctionType
	funcRefs    map[source]uint64
	unresolved  []*instance
	knownTypes  []*binary.FunctionType
	probe       wa.Module
	callers     map[int]wa.Module
	i31Next     int64
	// store keeps the JS objects handed out for wasm things (a memory, a global, a table, a
	// function) by a string key, so that Go holds none of them.
	store js.Value
	// externs keeps the JS values wasm holds as externref, by handle (0 is null): wasm references
	// are not traced, so a value handed to wasm lives as long as the runtime.
	externs    js.Value
	externNext uint64

	// tags are the Tag objects' data by tag, the first one made for each; jsTag is the JS tag.
	tags  map[wa.Tag]*tagObj
	jsTag *tagObj
	// exceptions are the Exception objects of wasm exceptions, weakly; exceptionsLive is how many
	// lived at the last sweep of the dead ones.
	exceptions     map[wa.Exception]js.Global
	exceptionsLive int
}

// realm is one context's WebAssembly namespace, its classes and errors made of the context's own
// builtins, as V8 gives each context its own.
type realm struct {
	*state
	ns                                                      js.Value
	module, instance, memory, global, table, tag, exception class
	compileError, linkError, runtimeError                   js.Value
	jsTagObj                                                js.Value

	freeze, isView, captureStack js.Value
	// noCodegen is a context's refusal of wasm code generation (vm's codeGeneration.wasm false).
	noCodegen bool
}

type stateKey struct{}

func get(r *js.Runtime) (*state, error) {
	if s, ok := r.Data(stateKey{}).(*state); ok {
		return s, nil
	}
	ctx := context.Background()
	cfg := wazy.NewRuntimeConfig().WithCoreFeatures(features).WithCustomSections(true)
	s := &state{r: r, ctx: ctx, rt: wazy.NewRuntimeWithConfig(ctx, cfg)}
	r.SetData(stateKey{}, s)
	var err error
	if s.externs, err = r.NewArray(); err == nil {
		if s.store, err = r.NewObject(); err == nil {
			s.main = &realm{state: s}
			err = s.main.init()
		}
	}
	r.SetWasmMemoryMaker(s.main.memoryFromBuffer)
	if err != nil {
		r.SetData(stateKey{}, nil)
		return nil, err
	}
	return s, nil
}

func (s *realm) val(x any) js.Value {
	v, err := s.r.ToValue(x)
	if err != nil {
		return js.Value{}
	}
	return v
}

func (s *realm) stored(key string) (js.Value, bool) {
	v, err := s.store.Get(key)
	if err != nil || v.IsUndefined() {
		return js.Value{}, false
	}
	return v, true
}

func (s *realm) keep(key string, v js.Value) error { return s.store.Set(key, v) }

// name is a unique name for a module this runtime instantiates, so others can import from it.
func (s *realm) name(kind string) string {
	s.seq++
	return "\x00" + kind + "#" + strconv.Itoa(s.seq)
}

func (s *realm) init() error {
	r := s.r
	var err error
	for _, in := range []struct {
		dst          *js.Value
		holder, name string
	}{{&s.freeze, "Object", "freeze"}, {&s.isView, "ArrayBuffer", "isView"}, {&s.captureStack, "Error", "captureStackTrace"}} {
		h, err := r.Get(in.holder)
		if err != nil {
			return err
		}
		if *in.dst, err = h.Get(in.name); err != nil {
			return err
		}
	}
	if s.ns, err = r.NewObject(); err != nil {
		return err
	}
	tag, err := r.Symbol("toStringTag")
	if err != nil {
		return err
	}
	if err := s.ns.DefineDataProperty(tag, s.val("WebAssembly"), false, false, true); err != nil {
		return err
	}
	for _, f := range []struct {
		name string
		fn   js.Func
	}{
		{"compile", s.compile}, {"validate", s.validate}, {"instantiate", s.instantiate},
	} {
		if err := s.method(s.ns, f.name, 1, f.fn); err != nil {
			return err
		}
	}
	for _, c := range []struct {
		dst  *class
		name string
		fn   func(js.FunctionCall) (js.Value, error)
	}{
		{&s.module, "Module", s.newModule}, {&s.instance, "Instance", s.newInstance},
		{&s.table, "Table", s.newTable}, {&s.memory, "Memory", s.newMemory}, {&s.global, "Global", s.newGlobal},
		{&s.tag, "Tag", s.newTag}, {&s.exception, "Exception", s.newException},
	} {
		if c.dst == &s.exception {
			if err := s.defineJSTag(); err != nil {
				return err
			}
		}
		if *c.dst, err = s.defineClass(c.name, c.fn); err != nil {
			return err
		}
	}
	if err := s.defineExceptionProto(); err != nil {
		return err
	}
	if err := s.defineModuleStatics(); err != nil {
		return err
	}
	if err := s.defineInstanceProto(); err != nil {
		return err
	}
	if err := s.defineTableProto(); err != nil {
		return err
	}
	if err := s.defineMemoryProto(); err != nil {
		return err
	}
	if err := s.defineGlobalProto(); err != nil {
		return err
	}
	for _, e := range []struct {
		dst  *js.Value
		name string
	}{{&s.compileError, "CompileError"}, {&s.linkError, "LinkError"}, {&s.runtimeError, "RuntimeError"}} {
		if *e.dst, err = s.defineError(e.name); err != nil {
			return err
		}
	}
	for _, f := range []struct {
		name string
		fn   js.Func
	}{{"compileStreaming", s.compileStreaming}, {"instantiateStreaming", s.instantiateStreaming}} {
		if err := s.method(s.ns, f.name, 1, f.fn); err != nil {
			return err
		}
	}
	return nil
}

func (s *realm) method(o js.Value, name string, length int, fn js.Func) error {
	f, err := s.r.NewFunction(name, fn)
	if err != nil {
		return err
	}
	if err := f.DefineDataProperty("length", s.val(length), false, false, true); err != nil {
		return err
	}
	return o.DefineDataProperty(name, f, true, false, true)
}

// defineClass makes WebAssembly.<name>: a constructor that must be called with new, length 1, its
// prototype tagged "WebAssembly.<name>".
func (s *realm) defineClass(name string, construct func(js.FunctionCall) (js.Value, error)) (class, error) {
	r := s.r
	ctor, err := r.NewAPIConstructor(name, func(call js.FunctionCall) (js.Value, error) {
		if call.NewTarget.IsUndefined() {
			return js.Value{}, s.typeError("WebAssembly."+name+"()", "WebAssembly."+name+" must be invoked with 'new'")
		}
		return construct(call)
	})
	if err != nil {
		return class{}, err
	}
	if err := ctor.DefineDataProperty("length", s.val(1), false, false, true); err != nil {
		return class{}, err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return class{}, err
	}
	if err := ctor.DefineDataProperty("prototype", proto, false, false, false); err != nil {
		return class{}, err
	}
	tag, err := r.Symbol("toStringTag")
	if err != nil {
		return class{}, err
	}
	if err := proto.DefineDataProperty(tag, s.val("WebAssembly."+name), false, false, true); err != nil {
		return class{}, err
	}
	return class{ctor, proto}, s.ns.DefineDataProperty(name, ctor, true, false, true)
}

// defineError makes one of the native error classes, an Error subclass V8's NativeErrors are like:
// callable without new, its prototype naming it with an empty message.
func (s *realm) defineError(name string) (js.Value, error) {
	r := s.r
	errCtor, err := r.Get("Error")
	if err != nil {
		return js.Value{}, err
	}
	errProto, err := errCtor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	var ctor js.Value
	if ctor, err = r.NewConstructor(name, func(call js.FunctionCall) (js.Value, error) {
		nt := call.NewTarget
		if nt.IsUndefined() {
			nt = ctor
		}
		return r.Construct(errCtor, nt, call.Arguments...)
	}); err != nil {
		return js.Value{}, err
	}
	if err := ctor.DefineDataProperty("length", s.val(1), false, false, true); err != nil {
		return js.Value{}, err
	}
	if err := ctor.SetPrototype(errCtor); err != nil {
		return js.Value{}, err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	if err := proto.SetPrototype(errProto); err != nil {
		return js.Value{}, err
	}
	if err := ctor.DefineDataProperty("prototype", proto, false, false, false); err != nil {
		return js.Value{}, err
	}
	if err := proto.DefineDataProperty("name", s.val(name), true, false, true); err != nil {
		return js.Value{}, err
	}
	if err := proto.DefineDataProperty("message", s.val(""), true, false, true); err != nil {
		return js.Value{}, err
	}
	return ctor, s.ns.DefineDataProperty(name, ctor, true, false, true)
}

// ── errors ──────────────────────────────────────────────────────────────────────────────────────

func (s *realm) throwNew(ctor js.Value, msg string) error {
	e, err := s.r.New(ctor, s.val(msg))
	if err != nil {
		return err
	}
	return s.r.Throw(e)
}

// throwKind throws a new error of the realm's kind constructor (TypeError, RangeError), as V8 makes
// its own.
func (s *realm) throwKind(kind, msg string) error {
	e, err := s.r.NewError(kind, msg)
	if err != nil {
		return err
	}
	return s.r.Throw(e)
}

func (s *realm) typeError(api, msg string) error { return s.throwKind("TypeError", api+": "+msg) }

func (s *realm) rangeError(api, msg string) error { return s.throwKind("RangeError", api+": "+msg) }

// wazyMessage is a wazy error's message as V8 puts it: the first line, without wazy's prefixes.
func wazyMessage(err error) string {
	m := err.Error()
	if i := strings.IndexByte(m, '\n'); i >= 0 {
		m = m[:i]
	}
	return strings.TrimPrefix(m, "wasm error: ")
}

// ── promises ────────────────────────────────────────────────────────────────────────────────────

// settle is an async function's completion: v resolved, or what err throws rejected.
func (s *realm) settle(v js.Value, err error) (js.Value, error) { return goutil.Settle(s.r, v, err) }

// offLoop runs work off the event loop, then done on it, settling the promise it returns with done's
// result, as V8's asynchronous compile resolves.
func (s *realm) offLoop(work func(), done func() (js.Value, error)) (js.Value, error) {
	p, err := s.r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	finish := func(r *js.Runtime) error {
		v, err := done()
		if err != nil {
			x, ok := goutil.Thrown(err)
			if !ok {
				return err
			}
			return r.RejectPromise(p, x)
		}
		return r.ResolvePromise(p, v)
	}
	if loop := eventloop.Get(s.r); loop != nil {
		loop.RunAsyncErr(work, func(r *js.Runtime) error {
			return loop.CallbackScope(func() error { return finish(r) }) // a foreground task's scope
		})
		return p, nil
	}
	work()
	return p, finish(s.r)
}

// ── the namespace's functions ───────────────────────────────────────────────────────────────────

// bytesOf reads a BufferSource argument: ok false when it is not one.
func (s *realm) bytesOf(v js.Value) ([]byte, bool) {
	if !v.IsObject() {
		return nil, false
	}
	isView, err := s.isView.Call(js.Value{}, v)
	if err != nil {
		return nil, false
	}
	b, ok := s.r.Bytes(v)
	if !ok && isView.ToBoolean() {
		return nil, false
	}
	return append([]byte(nil), b...), ok
}

func (s *realm) validate(call js.FunctionCall) (js.Value, error) {
	b, ok := s.bytesOf(call.Argument(0))
	if !ok {
		return js.Value{}, s.typeError("WebAssembly.validate()", "Argument 0 must be a buffer source")
	}
	m, err := s.rt.CompileModule(s.ctx, b)
	if err != nil {
		return s.val(false), nil
	}
	if err := m.Close(s.ctx); err != nil {
		return js.Value{}, err
	}
	return s.val(true), nil
}

// codegenRefused is V8's CompileError for a context that refuses wasm code generation.
func (s *realm) codegenRefused(api string) error {
	if !s.noCodegen {
		return nil
	}
	return s.throwNew(s.compileError, api+": Wasm code generation disallowed by embedder")
}

func (s *realm) compile(call js.FunctionCall) (js.Value, error) {
	if err := s.codegenRefused("WebAssembly.compile()"); err != nil {
		return s.settle(js.Value{}, err)
	}
	b, ok := s.bytesOf(call.Argument(0))
	if !ok {
		return s.settle(js.Value{}, s.typeError("WebAssembly.compile()", "Argument 0 must be a buffer source"))
	}
	return s.compileAsync("WebAssembly.compile()", b, nil)
}

// compileAsync compiles b off the loop; then makes the Module, or with then what it gives of it.
func (s *realm) compileAsync(api string, b []byte, then func(js.Value) (js.Value, error)) (js.Value, error) {
	var m *module
	var cerr error
	return s.offLoop(func() { m, cerr = s.compileBytes(b) }, func() (js.Value, error) {
		if cerr != nil {
			return js.Value{}, s.throwNew(s.compileError, api+": "+wazyMessage(cerr))
		}
		mod, err := s.moduleObject(m, s.module.proto)
		if err != nil || then == nil {
			return mod, err
		}
		return then(mod)
	})
}

func (s *realm) instantiate(call js.FunctionCall) (js.Value, error) {
	src, imports := call.Argument(0), call.Argument(1)
	if m, ok := s.moduleOf(src); ok {
		inst, err := s.instantiateModule("WebAssembly.instantiate()", m, src, imports)
		return s.settle(inst, err)
	}
	b, ok := s.bytesOf(src)
	if !ok {
		return s.settle(js.Value{}, s.typeError("WebAssembly.instantiate()", "Argument 0 must be a buffer source or a WebAssembly.Module object"))
	}
	if !imports.IsUndefined() && !imports.IsObject() {
		return s.settle(js.Value{}, s.typeError("WebAssembly.instantiate()", "Argument 1 must be an object"))
	}
	if err := s.codegenRefused("WebAssembly.instantiate()"); err != nil {
		return s.settle(js.Value{}, err)
	}
	return s.compileAsync("WebAssembly.instantiate()", b, func(mod js.Value) (js.Value, error) {
		m, _ := s.moduleOf(mod)
		inst, err := s.instantiateModule("WebAssembly.instantiate()", m, mod, imports)
		if err != nil {
			return js.Value{}, err
		}
		o, err := s.r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if err := o.Set("module", mod); err != nil {
			return js.Value{}, err
		}
		return o, o.Set("instance", inst)
	})
}

// ── streaming (node's lib/internal/wasm_web_api.js) ─────────────────────────────────────────────

func (s *realm) compileStreaming(call js.FunctionCall) (js.Value, error) {
	return s.streaming("WebAssembly.compileStreaming()", call.Argument(0), func(b []byte) (js.Value, error) {
		return s.compileAsync("WebAssembly.compileStreaming()", b, nil)
	})
}

func (s *realm) instantiateStreaming(call js.FunctionCall) (js.Value, error) {
	imports := call.Argument(1)
	return s.streaming("WebAssembly.instantiateStreaming()", call.Argument(0), func(b []byte) (js.Value, error) {
		return s.compileAsync("WebAssembly.instantiateStreaming()", b, func(mod js.Value) (js.Value, error) {
			m, _ := s.moduleOf(mod)
			inst, err := s.instantiateModule("WebAssembly.instantiateStreaming()", m, mod, imports)
			if err != nil {
				return js.Value{}, err
			}
			o, err := s.r.NewObject()
			if err != nil {
				return js.Value{}, err
			}
			if err := o.Set("module", mod); err != nil {
				return js.Value{}, err
			}
			return o, o.Set("instance", inst)
		})
	})
}

// streaming is node's wasmStreamingCallback: source a Response or a promise for one, checked as node
// checks it, its body read, then compiled.
func (s *realm) streaming(api string, source js.Value, compile func([]byte) (js.Value, error)) (js.Value, error) {
	r := s.r
	resolved, err := s.settle(source, nil)
	if err != nil {
		return js.Value{}, err
	}
	onResponse, err := r.NewFunction("", func(call js.FunctionCall) (js.Value, error) {
		resp := call.Argument(0)
		fetchMod, err := builtin.Require(r, "internal/fetch")
		if err != nil {
			return js.Value{}, err
		}
		respCtor, err := fetchMod.Get("Response")
		if err != nil {
			return js.Value{}, err
		}
		ok, err := r.InstanceOf(resp, respCtor)
		if err != nil {
			return js.Value{}, err
		}
		if !ok {
			return js.Value{}, webidl.InvalidArgType(r, "source", "an instance of Response or an Promise resolving to Response", resp)
		}
		headers, err := resp.Get("headers")
		if err != nil {
			return js.Value{}, err
		}
		getFn, err := headers.Get("get")
		if err != nil {
			return js.Value{}, err
		}
		ct, err := getFn.Call(headers, s.val("Content-Type"))
		if err != nil {
			return js.Value{}, err
		}
		if !ct.EqualsString("application/wasm") {
			shown := "null"
			if ct.IsString() {
				shown = ct.String()
			}
			return js.Value{}, webidl.Coded(s.r, "TypeError", "ERR_WEBASSEMBLY_RESPONSE", "%s", "WebAssembly response has unsupported MIME type '"+shown+"'")
		}
		okV, err := resp.Get("ok")
		if err != nil {
			return js.Value{}, err
		}
		if !okV.ToBoolean() {
			status, err := resp.Get("status")
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, webidl.Coded(s.r, "TypeError", "ERR_WEBASSEMBLY_RESPONSE", "%s", "WebAssembly response has status code "+status.String())
		}
		used, err := resp.Get("bodyUsed")
		if err != nil {
			return js.Value{}, err
		}
		if used.ToBoolean() {
			return js.Value{}, webidl.Coded(s.r, "TypeError", "ERR_WEBASSEMBLY_RESPONSE", "%s", "WebAssembly response body has already been used")
		}
		abFn, err := resp.Get("arrayBuffer")
		if err != nil {
			return js.Value{}, err
		}
		bodyP, err := abFn.Call(resp)
		if err != nil {
			return js.Value{}, err
		}
		onBody, err := r.NewFunction("", func(call js.FunctionCall) (js.Value, error) {
			b, ok := s.bytesOf(call.Argument(0))
			if !ok {
				return js.Value{}, s.typeError(api, "Argument 0 must be a buffer source")
			}
			return compile(b)
		})
		if err != nil {
			return js.Value{}, err
		}
		return r.PromiseThen(bodyP, onBody, js.Value{})
	})
	if err != nil {
		return js.Value{}, err
	}
	return r.PromiseThen(resolved, onResponse, js.Value{})
}

// Enable defines the global WebAssembly, as V8 gives every context one while --expose-wasm is on
// (--jitless turns it off): the main context's now, and each context vm makes its own as it is made.
func Enable(r *js.Runtime) error {
	if !exposed(r) {
		return nil
	}
	s, err := get(r)
	if err != nil {
		return err
	}
	g, err := r.GlobalObject()
	if err != nil {
		return err
	}
	return g.DefineDataProperty("WebAssembly", s.main.ns, true, false, true)
}

// enableIn gives the context whose global is global a WebAssembly of its own, which compiles no
// code when the context refuses wasm code generation.
func enableIn(r *js.Runtime, global js.Value, opts builtin.ContextOptions) error {
	if !exposed(r) {
		return nil
	}
	s, err := get(r)
	if err != nil {
		return err
	}
	return r.InContext(global, func() error {
		rl := &realm{state: s, noCodegen: !opts.AllowWasm}
		if err := rl.init(); err != nil {
			return err
		}
		return global.DefineDataProperty("WebAssembly", rl.ns, true, false, true)
	})
}

func init() { builtin.OnNewContext(enableIn) }

// exposed is --expose-wasm, which V8 reads as it makes each context.
func exposed(r *js.Runtime) bool {
	return builtin.RuntimeOptions(r).EngineFlag("expose-wasm") != false
}

// Exposed reports whether r's contexts have a WebAssembly (--expose-wasm, which --jitless turns off).
func Exposed(r *js.Runtime) bool { return exposed(r) }

// MemoryObject is the main context's WebAssembly.Memory over mem, a memory of a module Go
// instantiated in a wazy runtime of its own: one object for mem, whose buffer follows its growth
// as an instance's memory's does.
func MemoryObject(r *js.Runtime, mem wa.Memory) (js.Value, error) {
	s, err := get(r)
	if err != nil {
		return js.Value{}, err
	}
	return s.main.memoryObject(mem, source{s.main.name("memory"), "memory"}, false)
}

// TrapError is what JS throws for err, the failure of a wasm call Go made: the RuntimeError of its
// trap, a RangeError for a stack overflow, as an export JS called would throw.
func TrapError(r *js.Runtime, err error) error {
	s, gerr := get(r)
	if gerr != nil {
		return gerr
	}
	return s.main.trapError(err)
}
