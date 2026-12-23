package builtin

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
)

// vm contexts (src/node_contextify.cc's ContextifyContext): a context is a fresh realm whose global
// object is intercepted the way node's global template intercepts it: reads, writes, definitions and
// deletions go to the contextified sandbox first, the context's own builtins after. The sandbox is a
// private value of the context's global; the sandbox (or, for a vanilla context, the global) holds
// the context's wrapper under contextify_context_private_symbol, which isContext tests.

var (
	ctxSandbox = js.NewPrivate("contextify.sandbox")
	ctxGlobal  = js.NewPrivate("contextify.global")
)

// contextifyContext is a context wrapper's Go data: the options makeContext took.
type contextifyContext struct {
	name, origin            string
	allowStrings, allowWasm bool
	ownMicrotaskQueue       bool
}

// vmState is the main realm's Reflect functions, which the interceptor works the sandbox with.
type vmState struct {
	has, get, set, deleteProperty, defineProperty, getOwnPropertyDescriptor, ownKeys, getPrototypeOf js.Value
	contextSym                                                                                       js.Value
}

type vmStateKey struct{}

func vmStateOf(r *js.Runtime) (*vmState, error) {
	if s, ok := r.Data(vmStateKey{}).(*vmState); ok {
		return s, nil
	}
	reflect, err := r.Get("Reflect")
	if err != nil {
		return nil, err
	}
	s := &vmState{}
	for _, f := range []struct {
		dst  *js.Value
		name string
	}{
		{&s.has, "has"}, {&s.get, "get"}, {&s.set, "set"}, {&s.deleteProperty, "deleteProperty"},
		{&s.defineProperty, "defineProperty"}, {&s.getOwnPropertyDescriptor, "getOwnPropertyDescriptor"},
		{&s.ownKeys, "ownKeys"}, {&s.getPrototypeOf, "getPrototypeOf"},
	} {
		if *f.dst, err = reflect.Get(f.name); err != nil {
			return nil, err
		}
	}
	if s.contextSym, err = PrivateSymbol(r, "contextify_context_private_symbol"); err != nil {
		return nil, err
	}
	r.SetData(vmStateKey{}, s)
	return s, nil
}

// contextInterceptor is node's named and indexed property callbacks.
type contextInterceptor struct {
	r *js.Runtime
	s *vmState
}

func (c *contextInterceptor) sandbox(global js.Value) js.Value {
	v, err := global.GetPrivate(ctxSandbox)
	if err != nil {
		return js.Value{}
	}
	return v
}

// Forward is the sandbox, which Get reads first (js.ForwardingInterceptor): the engine reads and caches
// the context's global variables itself.
func (c *contextInterceptor) Forward(global js.Value) js.Value { return c.sandbox(global) }

// realAttrs is GetRealNamedPropertyAttributes on an ordinary object: the attributes of key where the
// prototype chain first has it.
func (c *contextInterceptor) realAttrs(o, key js.Value) (js.PropertyFlags, bool, error) {
	for o.IsObject() {
		d, err := c.s.getOwnPropertyDescriptor.Call(js.Value{}, o, key)
		if err != nil {
			return 0, false, err
		}
		if !d.IsUndefined() {
			f, err := descFlags(d)
			return f, true, err
		}
		if o, err = c.s.getPrototypeOf.Call(js.Value{}, o); err != nil {
			return 0, false, err
		}
	}
	return 0, false, nil
}

func descFlags(d js.Value) (js.PropertyFlags, error) {
	var f js.PropertyFlags
	for _, p := range []struct {
		name string
		bit  js.PropertyFlags
	}{{"writable", js.Writable}, {"enumerable", js.Enumerable}, {"configurable", js.Configurable}} {
		name, bit := p.name, p.bit
		v, err := d.Get(name)
		if err != nil {
			return 0, err
		}
		if v.ToBoolean() {
			f |= bit
		}
	}
	if isAccessorDesc(d) {
		f |= js.Writable // READ_ONLY is a data property's attribute: an accessor is never read-only
	}
	return f, nil
}

func isAccessorDesc(d js.Value) bool {
	g, err1 := d.Get("get")
	s, err2 := d.Get("set")
	return err1 == nil && err2 == nil && (!g.IsUndefined() || !s.IsUndefined())
}

// Get is PropertyGetterCallback: the sandbox's property, else the global's real one.
func (c *contextInterceptor) Get(global, key js.Value) (js.Value, bool, error) {
	sb := c.sandbox(global)
	if !sb.IsObject() {
		return js.Value{}, false, nil
	}
	// The sandbox's property, else the global's: GetRealNamedProperty on each, as node's getter does
	// (a [[HasProperty]] and a [[Get]] with the object as receiver, proxy traps included).
	rv, found, err := c.r.RealGet(sb, key)
	if err != nil {
		return js.Value{}, false, err
	}
	if !found {
		if rv, found, err = c.r.RealGet(global, key); err != nil || !found {
			return js.Value{}, false, err
		}
	}
	if rv.SameAs(sb) {
		rv = global
	}
	return rv, true, nil
}

// Set is PropertySetterCallback.
func (c *contextInterceptor) Set(global, key, v js.Value, contextual, throwOnError bool) (bool, error) {
	sb := c.sandbox(global)
	if !sb.IsObject() {
		return false, nil
	}
	gFlags, onGlobal, err := c.r.RealFlags(global, key)
	if err != nil {
		return false, err
	}
	readOnly := onGlobal && gFlags&js.Writable == 0
	sFlags, onSandbox, err := c.realAttrs(sb, key)
	if err != nil {
		return false, err
	}
	readOnly = readOnly || onSandbox && sFlags&js.Writable == 0
	if readOnly {
		return false, nil
	}
	declared := onGlobal || onSandbox
	if !declared && throwOnError && contextual && !v.IsFunction() {
		return false, nil
	}
	if !declared && key.IsSymbol() {
		return false, nil
	}
	if _, err := c.s.set.Call(js.Value{}, sb, key, v); err != nil {
		return false, err
	}
	if onSandbox {
		d, err := c.s.getOwnPropertyDescriptor.Call(js.Value{}, sb, key)
		if err != nil {
			return false, err
		}
		if !d.IsUndefined() && isAccessorDesc(d) {
			return true, nil
		}
	}
	return false, nil
}

// Query is PropertyQueryCallback: the sandbox's attributes, else the global's real ones.
func (c *contextInterceptor) Query(global, key js.Value) (js.PropertyFlags, bool, error) {
	sb := c.sandbox(global)
	if !sb.IsObject() {
		return 0, false, nil
	}
	if f, ok, err := c.realAttrs(sb, key); err != nil || ok {
		return f, ok, err
	}
	return c.r.RealFlags(global, key)
}

// Delete is PropertyDeleterCallback: a failed delete on the sandbox keeps the global's too.
func (c *contextInterceptor) Delete(global, key js.Value) (bool, bool, error) {
	sb := c.sandbox(global)
	if !sb.IsObject() {
		return false, false, nil
	}
	ok, err := c.s.deleteProperty.Call(js.Value{}, sb, key)
	if err != nil {
		return false, false, err
	}
	if ok.ToBoolean() {
		return false, false, nil
	}
	return false, true, nil
}

// Define is PropertyDefinerCallback: the definition mirrored onto the sandbox, then made on the
// global too.
func (c *contextInterceptor) Define(global, key, desc js.Value) (bool, error) {
	r := c.r
	sb := c.sandbox(global)
	if !sb.IsObject() {
		return false, nil
	}
	gFlags, declared, err := r.RealFlags(global, key)
	if err != nil {
		return false, err
	}
	if declared && gFlags&js.Writable == 0 && gFlags&js.Configurable == 0 {
		return false, nil
	}
	forSandbox, err := r.NewObject()
	if err != nil {
		return false, err
	}
	copyIf := func(name string) error {
		key, err := r.ToValue(name)
		if err != nil {
			return err
		}
		has, err := c.s.has.Call(js.Value{}, desc, key)
		if err != nil || !has.ToBoolean() {
			return err
		}
		v, err := desc.Get(name)
		if err != nil {
			return err
		}
		return forSandbox.Set(name, v)
	}
	if isAccessorDesc(desc) {
		for _, n := range []string{"get", "set"} {
			v, err := desc.Get(n)
			if err != nil {
				return false, err
			}
			if err := forSandbox.Set(n, v); err != nil {
				return false, err
			}
		}
	} else {
		v, err := desc.Get("value")
		if err != nil {
			return false, err
		}
		if err := forSandbox.Set("value", v); err != nil {
			return false, err
		}
		if err := copyIf("writable"); err != nil {
			return false, err
		}
	}
	for _, n := range []string{"enumerable", "configurable"} {
		if err := copyIf(n); err != nil {
			return false, err
		}
	}
	if _, err := c.s.defineProperty.Call(js.Value{}, sb, key, forSandbox); err != nil {
		return false, err
	}
	return false, nil
}

// Descriptor is PropertyDescriptorCallback: the sandbox's own property's.
func (c *contextInterceptor) Descriptor(global, key js.Value) (js.Value, bool, error) {
	sb := c.sandbox(global)
	if !sb.IsObject() {
		return js.Value{}, false, nil
	}
	d, err := c.s.getOwnPropertyDescriptor.Call(js.Value{}, sb, key)
	if err != nil || d.IsUndefined() {
		return js.Value{}, false, err
	}
	return d, true, nil
}

// Keys is the named and indexed enumerators together: the sandbox's own keys.
func (c *contextInterceptor) Keys(global js.Value) ([]js.Value, error) {
	sb := c.sandbox(global)
	if !sb.IsObject() {
		return nil, nil
	}
	keys, err := c.s.ownKeys.Call(js.Value{}, sb)
	if err != nil {
		return nil, err
	}
	all, err := c.r.Iterate(keys)
	if err != nil {
		return nil, err
	}
	return all, nil
}

// makeContext is ContextifyContext::MakeContext(sandbox | DONT_CONTEXTIFY, name, origin, strings,
// wasm, ownMicrotaskQueue, hostDefinedOptionId): the contextified sandbox, or a vanilla context's
// global.
func makeContext(r *js.Runtime, call js.FunctionCall) (js.Value, error) {
	s, err := vmStateOf(r)
	if err != nil {
		return js.Value{}, err
	}
	sandbox := call.Argument(0)
	vanilla := !sandbox.IsObject()
	if !vanilla {
		if v, err := sandbox.GetKey(s.contextSym); err != nil {
			return js.Value{}, err
		} else if !v.IsUndefined() {
			return js.Value{}, nerrors.Throw(r.NewError("TypeError", "the object is already contextified"))
		}
	}
	cc := &contextifyContext{
		name:              call.Argument(1).String(),
		allowStrings:      call.Argument(3).ToBoolean(),
		allowWasm:         call.Argument(4).ToBoolean(),
		ownMicrotaskQueue: call.Argument(5).ToBoolean(),
	}
	if o := call.Argument(2); o.IsString() {
		cc.origin = o.String()
	}
	var ic js.Interceptor
	if !vanilla {
		ic = &contextInterceptor{r: r, s: s}
	}
	global, err := r.NewContext(ic)
	if err != nil {
		return js.Value{}, err
	}
	if err := contextCodeGeneration(r, global, cc.allowStrings); err != nil {
		return js.Value{}, err
	}
	if err := disableProto(r, global); err != nil {
		return js.Value{}, err
	}
	for _, f := range contextInits {
		if err := f(r, global, ContextOptions{AllowWasm: cc.allowWasm}); err != nil {
			return js.Value{}, err
		}
	}
	hostDefinedSym, err := PrivateSymbol(r, "host_defined_option_symbol")
	if err != nil {
		return js.Value{}, err
	}
	id := call.Argument(6)
	// While the global has no sandbox the interceptor declines everything (node's "still
	// initializing"), so these land on the context's own global.
	if !vanilla {
		name, err := constructorName(sandbox)
		if err != nil {
			return js.Value{}, err
		}
		if name != "Object" {
			tag, err := r.Symbol("toStringTag")
			if err != nil {
				return js.Value{}, err
			}
			nameV, err := r.ToValue(name)
			if err != nil {
				return js.Value{}, err
			}
			if err := global.DefineDataProperty(tag, nameV, false, false, true); err != nil {
				return js.Value{}, err
			}
		}
	}
	// The context's global carries the id for import() in its code; so does the sandbox.
	if err := setHidden(global, hostDefinedSym, id); err != nil {
		return js.Value{}, err
	}
	target := global
	if !vanilla {
		target = sandbox
		if err := global.SetPrivate(ctxSandbox, sandbox); err != nil {
			return js.Value{}, err
		}
	}
	wrapper, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := r.SetHostData(wrapper, cc); err != nil {
		return js.Value{}, err
	}
	if err := wrapper.SetPrivate(ctxGlobal, global); err != nil {
		return js.Value{}, err
	}
	if err := setHidden(target, s.contextSym, wrapper); err != nil {
		return js.Value{}, err
	}
	if !vanilla {
		if err := setHidden(sandbox, hostDefinedSym, id); err != nil {
			return js.Value{}, err
		}
	}
	return target, nil
}

// setHidden sets o's element of a private symbol key, which no reflection lists.
func setHidden(o, key, v js.Value) error { return o.SetPrivateSymbol(key, v) }

// contextGlobal is the global of the context a contextified object (a sandbox, or a vanilla
// context's global) names.
func contextGlobal(r *js.Runtime, o js.Value) (js.Value, error) {
	s, err := vmStateOf(r)
	if err != nil {
		return js.Value{}, err
	}
	w, err := o.GetKey(s.contextSym)
	if err != nil {
		return js.Value{}, err
	}
	if !w.IsObject() {
		return js.Value{}, nerrors.Throw(r.NewError("TypeError", "not a contextified object"))
	}
	return w.GetPrivate(ctxGlobal)
}

// ContextOptions are the options of a context vm makes that a Go module honours.
type ContextOptions struct {
	AllowWasm bool // codeGeneration.wasm
}

var contextInits []func(r *js.Runtime, global js.Value, opts ContextOptions) error

// OnNewContext has f give each context vm makes what V8 builds into every context but warp builds
// in Go modules (WebAssembly), as the context is made.
func OnNewContext(f func(r *js.Runtime, global js.Value, opts ContextOptions) error) {
	contextInits = append(contextInits, f)
}

// IsContextified is ContextifyContext::ContextFromContextifiedSandbox's answer: o names a context
// vm made.
func IsContextified(r *js.Runtime, o js.Value) bool {
	s, err := vmStateOf(r)
	if err != nil {
		return false
	}
	w, err := o.GetKey(s.contextSym)
	return err == nil && w.IsObject()
}

// constructorName is V8's GetConstructorName for an ordinary object: its constructor's name.
func constructorName(o js.Value) (string, error) {
	ctor, err := o.Get("constructor")
	if err != nil {
		return "", err
	}
	if ctor.IsFunction() {
		n, err := ctor.Get("name")
		if err != nil {
			return "", err
		}
		if n.IsString() && !n.EqualsString("") {
			return n.String(), nil
		}
	}
	return "Object", nil
}
