package js

import (
	"runtime"

	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/value"
)

// PropertyFlags are a property's attributes, as an Interceptor's Query reports them.
type PropertyFlags uint8

const (
	Writable PropertyFlags = 1 << iota
	Enumerable
	Configurable
)

// Interceptor is an embedder's handlers on a context's global object (NewContext) or on an
// intercepted object (NewInterceptedObject): V8's named and indexed property handlers on an object
// template. Each reports whether it intercepted the operation; declining lets it go on against the
// object's own properties (for a context, its builtins and what scripts defined there). global is the
// context's global object or the intercepted object; key is a String or Symbol.
type Interceptor interface {
	// Get answers a read of key.
	Get(global, key Value) (v Value, intercepted bool, err error)
	// Set answers a write. contextual is a store to a variable (`x = v`, a declared global's
	// initialization) rather than to a property (`globalThis.x = v`); throwOnError is the store's
	// strictness.
	Set(global, key, v Value, contextual, throwOnError bool) (intercepted bool, err error)
	// Query reports whether key is present, and its attributes.
	Query(global, key Value) (flags PropertyFlags, intercepted bool, err error)
	// Delete answers a delete with its result.
	Delete(global, key Value) (deleted, intercepted bool, err error)
	// Define answers Object.defineProperty with a property descriptor object.
	Define(global, key, desc Value) (intercepted bool, err error)
	// Descriptor answers Object.getOwnPropertyDescriptor with a descriptor object.
	Descriptor(global, key Value) (desc Value, intercepted bool, err error)
	// Keys lists the keys the interceptor adds to the global object's own.
	Keys(global Value) ([]Value, error)
}

// ForwardingInterceptor is an Interceptor whose Get of a string key is declarative: the [[Get]] of the
// object Forward names when that object has the key, on itself or its prototype chain (the object the
// receiver), else RealGet on the global (declining when neither has it), a result that is the forward
// object reading as the global: node's contextify getter. The forward object is the same while the
// global lives (an undefined Value while there is none). The engine may then read the context's
// global variables from its own cache, without calling Get.
type ForwardingInterceptor interface {
	Interceptor
	Forward(global Value) Value
}

// NewContext makes a context: a fresh realm with its own builtins (V8's Context::New), its global
// object intercepted by ic, or an ordinary global object when ic is nil. It returns that global
// object, which names the context.
func (r *Runtime) NewContext(ic Interceptor) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	r.maybeCollect()
	var g value.Value
	var err error
	if ic == nil {
		g, err = r.vm.CreateRealm()
	} else if _, ok := ic.(ForwardingInterceptor); ok {
		g, err = r.vm.CreateInterceptedRealm(forwardingAdapter{&interceptorAdapter{r: r, ic: ic}})
	} else {
		g, err = r.vm.CreateInterceptedRealm(&interceptorAdapter{r: r, ic: ic})
	}
	if err != nil {
		return Value{}, r.convertErr(err)
	}
	return r.wrap(g)
}

// NewInterceptedObject makes an object whose properties named (string and symbol keys) and indexed
// (array-index keys) intercept, either nil to intercept none: V8's NewInstance of an object template
// with named and indexed property handlers. proto is its prototype, an object or null.
//
// As in V8, a setter runs only for a store whose receiver is the object itself (an object inheriting
// from it gets its own property, unless Query reports the key read-only); without a Descriptor answer,
// a key Query reports is a data property with Query's flags and Get's value; and the object cannot be
// made non-extensible, sealed or frozen.
func (r *Runtime) NewInterceptedObject(named, indexed Interceptor, proto Value) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	p, err := r.raw(proto)
	if err != nil {
		return Value{}, err
	}
	var n, i jsruntime.Interceptor
	if named != nil {
		n = &interceptorAdapter{r: r, ic: named}
	}
	if indexed != nil {
		i = &interceptorAdapter{r: r, ic: indexed}
	}
	o, err := r.vm.NewInterceptedObject(n, i, p)
	if err != nil {
		return Value{}, r.convertErr(err)
	}
	return r.wrap(o)
}

// RunScriptInContext is RunScriptWith with the context named by global current.
func (r *Runtime) RunScriptInContext(global Value, name, src string, hostDefined Value) (_ Value, err error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	g, err := r.raw(global)
	if err != nil {
		return Value{}, err
	}
	if !g.IsObjectLike() {
		return Value{}, r.ThrowTypeError("RunScriptInContext: not a context's global object")
	}
	hd, err := r.raw(hostDefined)
	if err != nil {
		return Value{}, err
	}
	defer r.endFault(r.armFault(), &err)
	r.enter()
	entry := r.enterJS()
	r.scripts = append(r.scripts, name)
	res, ok, err := r.vm.EvalInRealmHostDefined(g.Ref(), name, src, hd)
	r.leaveJS(entry)
	global.keepAlive()
	hostDefined.keepAlive()
	r.scripts = r.scripts[:len(r.scripts)-1]
	var out Value
	if err == nil && ok {
		out, err = r.wrap(res)
	}
	if err = r.leave(err); err != nil {
		return Value{}, err
	}
	if !ok {
		return Value{}, r.ThrowTypeError("RunScriptInContext: not a context's global object")
	}
	return out, nil
}

// InContext runs f with the context whose global object is global entered (V8's Context::Scope):
// the objects and functions f makes are that context's, built on its own builtins.
func (r *Runtime) InContext(global Value, f func() error) error {
	if r.faultErr != nil {
		return r.faultErr
	}
	g, err := r.raw(global)
	if err != nil {
		return err
	}
	if main, err := r.GlobalObject(); err == nil && main.v == g {
		return f()
	}
	if !g.IsObjectLike() {
		return r.ThrowTypeError("InContext: not a context's global object")
	}
	ok, err := r.vm.InRealm(g.Ref(), f)
	if err == nil && !ok {
		return r.ThrowTypeError("InContext: not a context's global object")
	}
	return err
}

// AllowCodeGenerationFromStrings is V8's Context::AllowCodeGenerationFromStrings for the context
// whose global object is global: while disallowed, eval of a string and the Function constructors
// throw an EvalError there.
func (r *Runtime) AllowCodeGenerationFromStrings(global Value, allow bool) error {
	if r.faultErr != nil {
		return r.faultErr
	}
	g, err := r.raw(global)
	if err != nil {
		return err
	}
	if !g.IsObjectLike() {
		return r.ThrowTypeError("AllowCodeGenerationFromStrings: not a context's global object")
	}
	r.vm.SetCodeGenerationFromStrings(g.Ref(), allow)
	return nil
}

// ModifyCodeGenerationFromStringsResult is V8's: whether code generation is allowed and, when it
// is, ModifiedSource, a string, to compile in place of the source asked about (a zero Value for
// none).
type ModifyCodeGenerationFromStringsResult struct {
	CodegenAllowed bool
	ModifiedSource Value
}

// SetModifyCodeGenerationFromStringsCallback is V8's
// Isolate::SetModifyCodeGenerationFromStringsCallback: fn is asked about source, an eval's argument
// or the source a Function constructor built, whenever context, the global object of the context
// it would compile in, disallows code generation from strings (AllowCodeGenerationFromStrings) or
// source is no string. isCodeLike is whether source is a code-like object (ObjectTemplate.SetCodeLike;
// for a Function constructor, whether all its arguments are). An allowed result's ModifiedSource
// compiles in source's place; an allowed result without one compiles source when it is a string and
// otherwise leaves an eval's argument unchanged, as eval of a non-string does; a disallowed one
// throws an EvalError, as fn's error is thrown. nil removes fn.
func (r *Runtime) SetModifyCodeGenerationFromStringsCallback(fn func(context, source Value, isCodeLike bool) (ModifyCodeGenerationFromStringsResult, error)) {
	if fn == nil {
		r.vm.SetModifyCodeGenHook(nil)
		return
	}
	r.vm.SetModifyCodeGenHook(func(source value.Value, codeLike bool) (jsruntime.CodeGenVerdict, error) {
		g, err := r.wrap(r.vm.GlobalThis())
		if err != nil {
			return jsruntime.CodeGenVerdict{}, err
		}
		s, err := r.wrap(source)
		if err != nil {
			return jsruntime.CodeGenVerdict{}, err
		}
		var res ModifyCodeGenerationFromStringsResult
		r.asHostCode(func() { res, err = fn(g, s, codeLike) })
		if err != nil {
			return jsruntime.CodeGenVerdict{}, r.hostErr(r.hostThrow(err))
		}
		v := jsruntime.CodeGenVerdict{Allowed: res.CodegenAllowed}
		if v.Allowed && res.ModifiedSource.IsString() {
			v.Has, v.Source = true, res.ModifiedSource.String()
		}
		return v, nil
	})
}

// RealGet reads key from a context's global object skipping its interceptor (and through its
// prototype chain): V8's GetRealNamedProperty. found is false when absent.
func (r *Runtime) RealGet(global, key Value) (v Value, found bool, err error) {
	if r.faultErr != nil {
		return Value{}, false, r.faultErr
	}
	g, err := r.raw(global)
	if err != nil {
		return Value{}, false, err
	}
	k, err := r.raw(key)
	if err != nil {
		return Value{}, false, err
	}
	res, found, err := r.vm.RealGet(g, k)
	if err != nil {
		return Value{}, false, r.convertErr(err)
	}
	v, err = r.wrap(res)
	return v, found, err
}

// RealFlags is key's attributes on a context's global object (or its prototype chain), skipping its
// interceptor: V8's GetRealNamedPropertyAttributes.
func (r *Runtime) RealFlags(global, key Value) (PropertyFlags, bool, error) {
	if r.faultErr != nil {
		return 0, false, r.faultErr
	}
	g, err := r.raw(global)
	if err != nil {
		return 0, false, err
	}
	k, err := r.raw(key)
	if err != nil {
		return 0, false, err
	}
	f, found, err := r.vm.RealOwnFlags(g, k)
	if err != nil {
		return 0, false, r.convertErr(err)
	}
	return fromPropFlags(f), found, nil
}

func fromPropFlags(f uint32) PropertyFlags {
	var p PropertyFlags
	if f&value.PropWritable != 0 {
		p |= Writable
	}
	if f&value.PropEnumerable != 0 {
		p |= Enumerable
	}
	if f&value.PropConfigurable != 0 {
		p |= Configurable
	}
	return p
}

func toPropFlags(p PropertyFlags) uint32 {
	var f uint32
	if p&Writable != 0 {
		f |= value.PropWritable
	}
	if p&Enumerable != 0 {
		f |= value.PropEnumerable
	}
	if p&Configurable != 0 {
		f |= value.PropConfigurable
	}
	return f
}

// interceptorAdapter carries the engine's interceptor calls to the embedder's, converting values;
// an embedder's throw becomes the engine's.
type interceptorAdapter struct {
	r  *Runtime
	ic Interceptor
}

var _ jsruntime.Interceptor = (*interceptorAdapter)(nil)

// enter runs an interceptor call as a scoped host call (V8's PropertyCallbackInfo): the Values the
// embedder is handed and those it makes are locals that end with the call, and JS it calls drains no
// jobs on its way out.
func (a *interceptorAdapter) enter() icScope {
	r := a.r
	s := icScope{r.depth, len(r.bodies), r.vm.HostLocalCount()}
	r.depth++
	r.bodies = append(r.bodies, scopedBody)
	return s
}

// An icScope is what an interceptor call's end (end, leave) restores.
type icScope struct{ depth, frames, locals int }

func (a *interceptorAdapter) end(s icScope) {
	r := a.r
	r.vm.TruncateHostLocals(s.locals)
	r.bodies = r.bodies[:s.frames]
	r.depth = s.depth
}

// leave is end for a call that returns an error, err, and v when it answers a value. A panic out of
// the embedder's interceptor ends the call as one out of a host function's body does (localHostFunc):
// the error is fromPanic's, made while the call's locals, which a thrown Value may be, are live.
func (a *interceptorAdapter) leave(s icScope, v *value.Value, err *error) {
	if p := recover(); p != nil {
		*err = a.r.fromPanic(p)
		if v != nil {
			*v = value.Undefined
		}
	}
	a.end(s)
}

// forwardingAdapter is the adapter of a ForwardingInterceptor.
type forwardingAdapter struct{ *interceptorAdapter }

var _ jsruntime.ForwardingInterceptor = forwardingAdapter{}

func (a forwardingAdapter) Forward(global value.Value) (v value.Value) {
	// The engine takes no error from Forward: after a panic, as after a Value of another Runtime's, there
	// is no forward object.
	var err error
	defer a.leave(a.enter(), &v, &err)
	if v, err = a.r.raw(a.ic.(ForwardingInterceptor).Forward(a.r.scoped(global))); err != nil {
		return value.Undefined
	}
	return v
}

func (a *interceptorAdapter) two(global, key value.Value) (Value, Value) {
	return a.r.scoped(global), a.r.scoped(key)
}

func (a *interceptorAdapter) Get(global, key value.Value) (res value.Value, hit bool, err error) {
	defer a.leave(a.enter(), &res, &err)
	g, k := a.two(global, key)
	v, hit, err := a.ic.Get(g, k)
	if err != nil || !hit {
		return value.Undefined, false, a.failIf(err)
	}
	raw, err := a.r.raw(v)
	return raw, true, err
}

func (a *interceptorAdapter) Set(global, key, v value.Value, contextual, throwOnError bool) (_ bool, err error) {
	defer a.leave(a.enter(), nil, &err)
	g, k := a.two(global, key)
	val, err := a.r.wrap(v)
	if err != nil {
		return false, err
	}
	hit, err := a.ic.Set(g, k, val, contextual, throwOnError)
	return hit, a.failIf(err)
}

func (a *interceptorAdapter) Query(global, key value.Value) (_ uint32, _ bool, err error) {
	defer a.leave(a.enter(), nil, &err)
	g, k := a.two(global, key)
	f, hit, err := a.ic.Query(g, k)
	return toPropFlags(f), hit, a.failIf(err)
}

func (a *interceptorAdapter) Delete(global, key value.Value) (_, _ bool, err error) {
	defer a.leave(a.enter(), nil, &err)
	g, k := a.two(global, key)
	deleted, hit, err := a.ic.Delete(g, k)
	return deleted, hit, a.failIf(err)
}

func (a *interceptorAdapter) Define(global, key, desc value.Value) (_ bool, err error) {
	defer a.leave(a.enter(), nil, &err)
	g, k := a.two(global, key)
	d, err := a.r.wrap(desc)
	if err != nil {
		return false, err
	}
	hit, err := a.ic.Define(g, k, d)
	return hit, a.failIf(err)
}

func (a *interceptorAdapter) Descriptor(global, key value.Value) (res value.Value, hit bool, err error) {
	defer a.leave(a.enter(), &res, &err)
	g, k := a.two(global, key)
	d, hit, err := a.ic.Descriptor(g, k)
	if err != nil || !hit {
		return value.Undefined, false, a.failIf(err)
	}
	raw, err := a.r.raw(d)
	return raw, true, err
}

func (a *interceptorAdapter) Keys(global value.Value) (_ []value.Value, err error) {
	defer a.leave(a.enter(), nil, &err)
	keys, err := a.ic.Keys(a.r.scoped(global))
	if err != nil {
		return nil, a.failIf(err)
	}
	return a.r.rawSlice(keys)
}

func (a *interceptorAdapter) failIf(err error) error {
	if err == nil {
		return nil
	}
	return a.r.toThrow(err)
}

// ScriptOrigin is V8's ScriptOrigin: the resource name a script's stack frames report (and
// CurrentScript while it runs), where its first character sits in that resource (0-based line and
// column offsets), and the host-defined value the import() hook (SetDynamicImport) is told for an
// import() in its code, as ImportReferrer.HostDefined.
type ScriptOrigin struct {
	Name                     string
	LineOffset, ColumnOffset int
	HostDefined              Value
	// CompileCache keeps the unit of a named script or of CompileFunction and reads it back: the
	// runtime's (WithCompileCache) when nil.
	CompileCache *CompileCache
	// EagerCompile compiles as V8's ScriptCompiler::kEagerCompile does, which compiles every function
	// at once: a stack frame of a function shows no name V8's inferrer would give it (`o.f = function
	// () {}` shows as "o.f" without it, the way node's own modules, compiled eagerly, never do).
	EagerCompile bool
}

// RunScriptFrom runs src as a global Script from origin, in the context named by global, or in the
// current one when global is the zero Value.
func (r *Runtime) RunScriptFrom(global Value, src string, origin ScriptOrigin) (Value, error) {
	return r.compileIn(global, origin, "RunScriptFrom", func(g uint32, o jsruntime.ScriptOrigin) (value.Value, bool, error) {
		return r.vm.RunScript(g, src, o)
	})
}

// CompileFunction compiles src from origin as the body of a function of params, as V8's
// ScriptCompiler::CompileFunction does, in the context named by global, or in the current one when
// global is the zero Value. Each of exts is a context extension, an object whose properties the body
// sees as variables, the later ones shadowing the earlier. The function's source text is
// "function (params) {\nsrc\n}", and its frames and errors point into src as origin places it.
func (r *Runtime) CompileFunction(global Value, src string, origin ScriptOrigin, params []string, exts []Value) (Value, error) {
	raw := make([]value.Value, len(exts))
	for i, e := range exts {
		v, err := r.raw(e)
		if err != nil {
			return Value{}, err
		}
		raw[i] = v
	}
	fn, err := r.compileIn(global, origin, "CompileFunction", func(g uint32, o jsruntime.ScriptOrigin) (value.Value, bool, error) {
		return r.vm.CompileFunction(g, src, o, params, raw)
	})
	runtime.KeepAlive(exts)
	return fn, err
}

func (r *Runtime) compileIn(global Value, origin ScriptOrigin, what string, run func(uint32, jsruntime.ScriptOrigin) (value.Value, bool, error)) (_ Value, err error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	var g uint32
	if global.r != nil {
		gv, err := r.raw(global)
		if err != nil {
			return Value{}, err
		}
		if !gv.IsObjectLike() {
			return Value{}, r.ThrowTypeError("%s: not a context's global object", what)
		}
		g = gv.Ref()
	}
	o := jsruntime.ScriptOrigin{Name: origin.Name, LineOffset: origin.LineOffset, ColumnOffset: origin.ColumnOffset,
		EagerCompile: origin.EagerCompile}
	if origin.CompileCache != nil {
		o.Store = origin.CompileCache.d
	}
	if origin.HostDefined.r != nil {
		if o.HostDefined, err = r.raw(origin.HostDefined); err != nil {
			return Value{}, err
		}
	}
	defer r.endFault(r.armFault(), &err)
	r.enter()
	entry := r.enterJS()
	r.scripts = append(r.scripts, origin.Name)
	res, ok, err := run(g, o)
	r.leaveJS(entry)
	global.keepAlive()
	origin.HostDefined.keepAlive()
	r.scripts = r.scripts[:len(r.scripts)-1]
	var out Value
	if err == nil && ok {
		out, err = r.wrap(res)
	}
	if err = r.leave(err); err != nil {
		return Value{}, err
	}
	if !ok {
		return Value{}, r.ThrowTypeError("%s: not a context's global object", what)
	}
	return out, nil
}
