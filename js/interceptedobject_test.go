package js

import (
	"strings"
	"testing"
)

// mapInterceptor keeps string properties in a Go map, as node's process.env keeps the environment:
// node_env_var.cc's handlers (symbols read undefined, a store converts to a string, delete always
// succeeds, a define must be a plain writable/enumerable/configurable data descriptor).
type mapInterceptor struct {
	r    *Runtime
	vals map[string]string
	keys []string
}

func (m *mapInterceptor) Get(_, key Value) (Value, bool, error) {
	if key.IsSymbol() {
		return Value{}, true, nil
	}
	v, ok := m.vals[key.String()]
	if !ok {
		return Value{}, false, nil
	}
	out, err := m.r.ToValue(v)
	return out, true, err
}

func (m *mapInterceptor) Set(_, key, v Value, _, _ bool) (bool, error) {
	k, err := key.ToString()
	if err != nil {
		return false, err
	}
	s, err := v.ToString()
	if err != nil {
		return false, err
	}
	if _, ok := m.vals[k]; !ok {
		m.keys = append(m.keys, k)
	}
	m.vals[k] = s
	return true, nil
}

func (m *mapInterceptor) Query(_, key Value) (PropertyFlags, bool, error) {
	if key.IsSymbol() {
		return 0, false, nil
	}
	_, ok := m.vals[key.String()]
	return Writable | Enumerable | Configurable, ok, nil
}

func (m *mapInterceptor) Delete(_, key Value) (bool, bool, error) {
	if !key.IsSymbol() {
		k := key.String()
		delete(m.vals, k)
		for i, x := range m.keys {
			if x == k {
				m.keys = append(m.keys[:i:i], m.keys[i+1:]...)
				break
			}
		}
	}
	return true, true, nil
}

func (m *mapInterceptor) Define(holder, key, desc Value) (bool, error) {
	if key.IsSymbol() {
		return false, nil
	}
	v, err := desc.Get("value")
	if err != nil {
		return false, err
	}
	return m.Set(holder, key, v, false, false)
}

func (m *mapInterceptor) Descriptor(Value, Value) (Value, bool, error) { return Value{}, false, nil }

func (m *mapInterceptor) Keys(Value) ([]Value, error) {
	out := make([]Value, len(m.keys))
	for i, k := range m.keys {
		v, err := m.r.ToValue(k)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

// The expectations are node v23.11.1's for process.env, an object template instance with these
// named handlers.
func TestInterceptedObject(t *testing.T) {
	r := newRT(t)
	m := &mapInterceptor{r: r, vals: map[string]string{"A": "a"}, keys: []string{"A"}}
	proto := must(t)(r.RunString(`({ inherited: 1 })`))
	o, err := r.NewInterceptedObject(m, nil, proto)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Set("env", o); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, _ := r.ProxyParts(o); ok {
		t.Fatal("an intercepted object reports itself a Proxy")
	}
	for _, c := range []struct{ src, want string }{
		{`env.B = 1; typeof env.B + " " + env.B`, "string 1"},
		{`env.C = undefined; env.C`, "undefined"},
		{`JSON.stringify(Object.getOwnPropertyDescriptor(env, "B"))`, `{"value":"1","writable":true,"enumerable":true,"configurable":true}`},
		{`String(Object.getOwnPropertyDescriptor(env, "nope"))`, "undefined"},
		{`const s = Symbol("s"); String(env[s]) + " " + (s in env)`, "undefined false"},
		{`try { env[Symbol()] = 1 } catch (e) { e.message }`, "Cannot convert a Symbol value to a string"},
		{`[delete env.nope, delete env.B, "B" in env, env.B].join()`, "true,true,false,"},
		{`env.inherited + " " + Object.getPrototypeOf(env).inherited`, "1 1"},
		{`env[5] = "five"; Object.keys(env).join()`, "5,A,C"},
		{`JSON.stringify(Object.getOwnPropertyDescriptor(env, "5"))`, `{"value":"five","writable":true,"enumerable":true,"configurable":true}`},
		{`const o = Object.create(env); o.A = "own"; env.A + " " + Object.hasOwn(o, "A")`, "a true"},
		{`const o2 = Object.create(env); o2.A + " " + ("A" in o2)`, "a true"},
		{`Reflect.set(env, "R", "r", {}) + " " + String(env.R)`, "true undefined"},
		{`Object.defineProperty(env, "D", { value: 3, writable: true, enumerable: true, configurable: true }); env.D`, "3"},
		{`[Object.isExtensible(env), Reflect.preventExtensions(env), Object.isFrozen(env), Object.isSealed(env)].join()`, "true,false,false,false"},
		{`["preventExtensions", "freeze", "seal"].map(f => { try { Object[f](env); return "ok" } catch (e) { return e.message } }).join("|")`, "Cannot prevent extensions|Cannot freeze|Cannot seal"},
		{`const ks = []; for (const k in env) ks.push(k); ks.join()`, "5,A,C,D,inherited"},
		{`JSON.stringify({...env})`, `{"5":"five","A":"a","C":"undefined","D":"3"}`},
		{`Object.prototype.toString.call(env)`, "[object Object]"},
	} {
		v, err := r.RunString(c.src)
		if err != nil {
			t.Fatalf("%s: %v", c.src, err)
		}
		if got := v.String(); got != c.want {
			t.Errorf("%s = %q, want %q", c.src, got, c.want)
		}
	}
	if got := strings.Join(m.keys, ","); got != "A,C,D" {
		t.Errorf("the map holds %s, want A,C,D (an index key is the object's own, not the named handler's)", got)
	}
}

// An intercepted object or a proxy in the global object's prototype chain answers for the names global
// code resolves, as an ordinary object there does: HasBinding is the global object's [[HasProperty]],
// which reaches the interceptor or the has trap, and the objects past them.
func TestInterceptedObjectInGlobalChain(t *testing.T) {
	for _, tier := range undetectableTiers {
		t.Run(tier.name, func(t *testing.T) {
			r := newRT(t, tier.opts...)
			m := &mapInterceptor{r: r, vals: map[string]string{"A": "a"}, keys: []string{"A"}}
			proto := must(t)(r.RunString(`({ inherited: 1 })`))
			o, err := r.NewInterceptedObject(m, nil, proto)
			if err != nil {
				t.Fatal(err)
			}
			chain := must(t)(r.RunString(`o => { Object.setPrototypeOf(globalThis, Object.create(o)); }`))
			if _, err := chain.Call(Value{}, o); err != nil {
				t.Fatal(err)
			}
			for _, c := range []struct{ src, want string }{
				{`[typeof A, A, typeof inherited, inherited, typeof hasOwnProperty, typeof nowhere].join()`, "string,a,number,1,function,undefined"},
				{`(function () { return A + inherited; })()`, "a1"},
				{`try { nowhere } catch (e) { e.name }`, "ReferenceError"},
				{`(() => { "use strict"; A = "own"; return A + " " + Object.hasOwn(globalThis, "A") + " " + m(); })()`, "own true a"},
				{`(() => { "use strict"; try { nowhere = 1 } catch (e) { return e.name } })()`, "ReferenceError"},
				{`B = "b"; Object.hasOwn(globalThis, "B") + " " + B`, "true b"},
			} {
				if err := r.Set("m", func(FunctionCall) (Value, error) { return r.ToValue(m.vals["A"]) }); err != nil {
					t.Fatal(err)
				}
				v, err := r.RunString(c.src)
				if err != nil {
					t.Fatalf("%s: %v", c.src, err)
				}
				if got := v.String(); got != c.want {
					t.Errorf("%s = %q, want %q", c.src, got, c.want)
				}
			}
			r2 := newRT(t, tier.opts...)
			for _, c := range []struct{ src, want string }{
				{`const has = [], get = [];
Object.setPrototypeOf(globalThis, new Proxy(Object.create(Object.prototype, { past: { value: 2 } }), {
	has(t, k) { has.push(k); return k === "trapped" || Reflect.has(t, k); },
	get(t, k, rcv) { get.push(k); return k === "trapped" ? 3 : Reflect.get(t, k, rcv); },
}));
[typeof trapped, trapped, typeof past, typeof hasOwnProperty, typeof nowhere].join()`, "number,3,number,function,undefined"},
				{`[has.includes("trapped"), get.includes("trapped"), has.includes("nowhere"), get.includes("nowhere")].join()`, "true,true,true,false"},
				{`try { nowhere } catch (e) { e.name }`, "ReferenceError"},
			} {
				v, err := r2.RunString(c.src)
				if err != nil {
					t.Fatalf("%s: %v", c.src, err)
				}
				if got := v.String(); got != c.want {
					t.Errorf("%s = %q, want %q", c.src, got, c.want)
				}
			}
		})
	}
}

// Messages that describe an object without running JS (V8's NoSideEffectsToString) find its
// constructor past an intercepted object in its prototype chain, whose interceptor V8's
// GetDataProperty skips, but not past a proxy. The expectations are node v23.11.1's, with a plain
// object where it has an object template instance.
func TestInterceptedObjectInMessages(t *testing.T) {
	r := newRT(t)
	m := &mapInterceptor{r: r, vals: map[string]string{"toString": "x"}, keys: []string{"toString"}}
	o, err := r.NewInterceptedObject(m, nil, must(t)(r.RunString(`Object.prototype`)))
	if err != nil {
		t.Fatal(err)
	}
	f := must(t)(r.RunString(`o => {
	class C {}; Object.setPrototypeOf(C.prototype, o); Object.defineProperty(C.prototype, "g", { get() {} });
	class D {}; Object.setPrototypeOf(D.prototype, new Proxy({}, {})); Object.defineProperty(D.prototype, "g", { get() {} });
	const r = [];
	for (const x of [new C(), new D()]) { try { (function () { "use strict"; x.g = 1; })(); } catch (e) { r.push(e.message); } }
	return r.join(" | ");
}`))
	v, err := f.Call(Value{}, o)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "Cannot set property g of #<C> which has only a getter | Cannot set property g of [object Object] which has only a getter"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// An indexed interceptor answers the array-index keys, listed after the object's own indices; the
// named interceptor's keys come after all the object's own keys, as V8's KeyAccumulator collects them.
func TestInterceptedObjectIndexed(t *testing.T) {
	r := newRT(t)
	named := &mapInterceptor{r: r, vals: map[string]string{"n": "N"}, keys: []string{"n"}}
	indexed := &mapInterceptor{r: r, vals: map[string]string{"7": "seven"}, keys: []string{"7"}}
	o, err := r.NewInterceptedObject(named, indexed, must(t)(r.RunString("null")))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Set("o", o); err != nil {
		t.Fatal(err)
	}
	v := must(t)(r.RunString(`Object.defineProperty(o, Symbol.for("s"), { value: 1, enumerable: true });
		o[3] = "x"; o.n2 = "y";
		[o[7], o[3], o.n, Object.getPrototypeOf(o), Reflect.ownKeys(o).map(String).join()].join("|")`))
	if got, want := v.String(), "seven|x|N||7,3,Symbol(s),n,n2"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// V8's messages for a [[PreventExtensions]] that returned false on a proxy.
func TestPreventExtensionsFalsish(t *testing.T) {
	r := newRT(t)
	v := must(t)(r.RunString(`const p = new Proxy({}, { preventExtensions() { return false } });
		["preventExtensions", "freeze", "seal"].map(f => { try { Object[f](p) } catch (e) { return e.message } }).join("|")`))
	const m = "'preventExtensions' on proxy: trap returned falsish"
	if got, want := v.String(), m+"|"+m+"|"+m; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A constructor without a call handler is V8's FunctionTemplate::New(isolate) instantiated (node's
// process and process.env constructors): it owns arguments and caller, and a plain call returns the
// global object.
func TestConstructorWithoutHandler(t *testing.T) {
	r := newRT(t)
	c, err := r.NewConstructor("process", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Set("C", c); err != nil {
		t.Fatal(err)
	}
	v := must(t)(r.RunString(`[Object.getOwnPropertyNames(C).join(), JSON.stringify(Object.getOwnPropertyDescriptor(C, "caller")),
		String(C), C.length, Object.getPrototypeOf(new C()) === C.prototype, C() === globalThis].join("|")`))
	want := `length,name,arguments,caller,prototype|{"value":null,"writable":false,"enumerable":false,"configurable":false}|function process() { [native code] }|0|true|true`
	if got := v.String(); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// An API constructor is a FunctionTemplate's function with a call handler (node's MessagePort, TCP):
// it owns arguments and caller as one without a handler does, and its handler sees new.target; a
// plain constructor is shaped as a strict function declaration, without them.
func TestAPIConstructor(t *testing.T) {
	r := newRT(t)
	handler := func(c FunctionCall) (Value, error) {
		if c.NewTarget.IsUndefined() {
			return r.ToValue("called")
		}
		return Value{}, c.This.Set("target", c.NewTarget)
	}
	for _, mk := range []func(string, Func) (Value, error){r.NewAPIConstructor, r.NewScopedAPIConstructor} {
		c, err := mk("Port", handler)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Set("C", c); err != nil {
			t.Fatal(err)
		}
		v := must(t)(r.RunString(`[Object.getOwnPropertyNames(C).join(), JSON.stringify(Object.getOwnPropertyDescriptor(C, "arguments")),
			new C().target === C, C(), class D extends C {}, Object.getPrototypeOf(new (class extends C {})()) !== C.prototype].join("|")`))
		want := `length,name,arguments,caller,prototype|{"value":null,"writable":false,"enumerable":false,"configurable":false}|true|called|class D extends C {}|true`
		if got := v.String(); got != want {
			t.Errorf("got %q\nwant %q", got, want)
		}
	}
	c, err := r.NewConstructor("Plain", handler)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Set("P", c); err != nil {
		t.Fatal(err)
	}
	if got := must(t)(r.RunString(`Object.getOwnPropertyNames(P).join()`)).String(); got != "length,name,prototype" {
		t.Errorf("plain constructor's keys %q", got)
	}
}

// keptInterceptor answers every read with one value it keeps.
type keptInterceptor struct {
	mapInterceptor
	v Value
}

func (k *keptInterceptor) Get(_, _ Value) (Value, bool, error) { return k.v, true, nil }

// An interceptor call hands the embedder its object and key as locals of the call, not pins: a read
// of an intercepted property allocates nothing in Go.
func TestInterceptorCallsAllocateNothing(t *testing.T) {
	r := newRT(t)
	ic := &keptInterceptor{mapInterceptor: mapInterceptor{r: r, vals: map[string]string{}}, v: must(t)(r.RunString(`({ v: 1 })`))}
	o, err := r.NewInterceptedObject(ic, nil, must(t)(r.RunString(`({})`)))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Set("env", o); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RunString(`function run(n) { let s = 0; for (let i = 0; i < n; i++) s += env.A.v; return s; }`); err != nil {
		t.Fatal(err)
	}
	fewer, err := Compile("few.js", "run(100)")
	if err != nil {
		t.Fatal(err)
	}
	more, err := Compile("more.js", "run(1100)")
	if err != nil {
		t.Fatal(err)
	}
	run := func(p *Program) func() {
		return func() {
			if _, err := r.RunProgram(p); err != nil {
				t.Fatal(err)
			}
		}
	}
	run(more)()
	if n := (testing.AllocsPerRun(20, run(more)) - testing.AllocsPerRun(20, run(fewer))) / 1000; n > 0.01 {
		t.Fatalf("an interceptor read allocates %.2f objects", n)
	}
}
