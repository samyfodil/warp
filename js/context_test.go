package js

import (
	"fmt"
	"strings"
	"testing"
)

// sandboxInterceptor forwards a context's global to a sandbox object, the way node's vm contexts do
// (src/node_contextify.cc): the sandbox first, then the context's own globals.
type sandboxInterceptor struct {
	r       *Runtime
	sandbox Value
	reflect map[string]Value
}

func (s *sandboxInterceptor) call(name string, args ...Value) (Value, error) {
	return s.reflect[name].Call(Value{}, args...)
}

func (s *sandboxInterceptor) Get(global, key Value) (Value, bool, error) {
	has, err := s.call("has", s.sandbox, key)
	if err != nil {
		return Value{}, false, err
	}
	if has.ToBoolean() {
		v, err := s.call("get", s.sandbox, key)
		if v.SameAs(s.sandbox) {
			v = global
		}
		return v, err == nil, err
	}
	return Value{}, false, nil
}

func (s *sandboxInterceptor) Set(global, key, v Value, contextual, throwOnError bool) (bool, error) {
	_, onGlobal, err := s.r.RealFlags(global, key)
	if err != nil {
		return false, err
	}
	has, err := s.call("has", s.sandbox, key)
	if err != nil {
		return false, err
	}
	if !onGlobal && !has.ToBoolean() && throwOnError && contextual && !v.IsFunction() {
		return false, nil
	}
	_, err = s.call("set", s.sandbox, key, v)
	return false, err
}

func (s *sandboxInterceptor) Query(global, key Value) (PropertyFlags, bool, error) {
	desc, err := s.call("getOwnPropertyDescriptor", s.sandbox, key)
	if err != nil || desc.IsUndefined() {
		return 0, false, err
	}
	var f PropertyFlags
	for name, bit := range map[string]PropertyFlags{"writable": Writable, "enumerable": Enumerable, "configurable": Configurable} {
		if v, err := desc.Get(name); err == nil && v.ToBoolean() {
			f |= bit
		}
	}
	return f, true, nil
}

func (s *sandboxInterceptor) Delete(global, key Value) (bool, bool, error) {
	ok, err := s.call("deleteProperty", s.sandbox, key)
	if err != nil {
		return false, false, err
	}
	if ok.ToBoolean() {
		return false, false, nil
	}
	return false, true, nil
}

func (s *sandboxInterceptor) Define(global, key, desc Value) (bool, error) {
	_, err := s.call("defineProperty", s.sandbox, key, desc)
	return false, err
}

func (s *sandboxInterceptor) Descriptor(global, key Value) (Value, bool, error) {
	d, err := s.call("getOwnPropertyDescriptor", s.sandbox, key)
	if err != nil || d.IsUndefined() {
		return Value{}, false, err
	}
	return d, true, nil
}

func (s *sandboxInterceptor) Keys(global Value) ([]Value, error) {
	keys, err := s.call("ownKeys", s.sandbox)
	if err != nil {
		return nil, err
	}
	return s.r.Iterate(keys)
}

func newSandboxContext(t *testing.T, r *Runtime, sandboxSrc string) (Value, Value) {
	t.Helper()
	sb := must(t)(r.RunString("(" + sandboxSrc + ")"))
	refl := map[string]Value{}
	reflect := must(t)(r.Get("Reflect"))
	for _, n := range []string{"has", "get", "set", "deleteProperty", "defineProperty", "getOwnPropertyDescriptor", "ownKeys"} {
		refl[n] = must(t)(reflect.Get(n))
	}
	g, err := r.NewContext(&sandboxInterceptor{r: r, sandbox: sb, reflect: refl})
	if err != nil {
		t.Fatal(err)
	}
	return g, sb
}

func TestContextInterceptsGlobal(t *testing.T) {
	r := newRT(t)
	g, sb := newSandboxContext(t, r, `{ pre: 1, a: 2, get g() { return "getter"; } }`)
	run := func(src string) string {
		t.Helper()
		v, err := r.RunScriptInContext(g, "ctx.js", src, Value{})
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		return v.String()
	}
	run(`var x = 1; function f() {} y = 2; globalThis.z = 3; this.w = 4; var pre; let l = 9; const c = 8;`)
	if err := r.Set("sb", sb); err != nil {
		t.Fatal(err)
	}
	got := must(t)(r.RunString(`["x","f","y","z","w","pre","l","c"].map(k => { const d = Object.getOwnPropertyDescriptor(sb, k); return k + ":" + (d ? (typeof d.value) + d.writable + d.enumerable + d.configurable : "-"); }).join(" ")`)).String()
	want := "x:numbertruetruetrue f:functiontruetruetrue y:numbertruetruetrue z:numbertruetruetrue w:numbertruetruetrue pre:numbertruetruetrue l:- c:-"
	if got != want {
		t.Errorf("sandbox after the script:\n got %s\nwant %s", got, want)
	}
	if got := run(`typeof a + typeof Array + typeof nope + g + (this === globalThis) + ("a" in this) + ("Array" in this) + l + c`); got != "numberfunctionundefinedgettertruetruetrue98" {
		t.Errorf("reads: %s", got)
	}
	if got := run(`delete a; typeof a`); got != "undefined" {
		t.Errorf("delete: %s", got)
	}
	if got := run(`"use strict"; try { undeclared = 1; "no throw" } catch (e) { e.constructor.name }`); got != "ReferenceError" {
		t.Errorf("strict undeclared store: %s", got)
	}
	if got := run(`Array === this.Array && [] instanceof Array && Object.getPrototypeOf([]) === Array.prototype`); got != "true" {
		t.Errorf("the context's own builtins: %s", got)
	}
	inner := must(t)(r.RunScriptInContext(g, "ctx.js", `[]`, Value{}))
	outerArray := must(t)(r.Get("Array"))
	if ok, err := r.InstanceOf(inner, outerArray); err != nil || ok {
		t.Errorf("an array made in the context is an instance of the outer Array: %v %v", ok, err)
	}
	if got := run(`Object.keys(this).join("|")`); !strings.Contains(got, "pre") || !strings.Contains(got, "g") {
		t.Errorf("keys: %s", got)
	}
	run(`var counter = 0; function inc() { counter++ }`)
	if _, err := r.RunString(`sb.inc(); sb.inc()`); err != nil {
		t.Fatal(err)
	}
	if got := run(`counter`); got != "2" {
		t.Errorf("a function defined in the context, called from outside: counter %s", got)
	}
	if _, err := r.RunString(`sb.counter = 10`); err != nil {
		t.Fatal(err)
	}
	if got := run(`counter`); got != "10" {
		t.Errorf("a sandbox write seen inside: %s", got)
	}
	if got := run(`typeof globalThis.pre + typeof window`); got != "numberundefined" {
		t.Errorf("globalThis reads: %s", got)
	}
}

// TestRealGetProxy: RealGet walks the chain as V8's GetRealNamedProperty does: a Proxy with a get trap
// answers every key by it, found even when it returns undefined, and no has trap runs; a Proxy without
// one answers by its target.
func TestRealGetProxy(t *testing.T) {
	r := newRT(t)
	objs := must(t)(r.RunString(`globalThis.log = [];
		const h = { has(t, k) { log.push("has " + k); return k in t; }, get(t, k, r) { log.push("get " + k); return t[k]; } };
		({ trapped: Object.create(new Proxy({ a: 1 }, h)), plain: new Proxy(Object.create({ b: 2 }), { has: h.has }) })`))
	for _, c := range []struct{ obj, key, want string }{
		{"trapped", "a", "1 true get a"},
		{"trapped", "nope", "undefined true get nope"},
		{"plain", "b", "2 true "},
		{"plain", "nope", "undefined false "},
	} {
		must(t)(r.RunString(`log.length = 0`))
		key := must(t)(r.ToValue(c.key))
		v, found, err := r.RealGet(objs.tGet(t, c.obj), key)
		if err != nil {
			t.Fatal(err)
		}
		got := fmt.Sprintf("%s %v %s", v.String(), found, must(t)(r.RunString(`log.join()`)).String())
		if got != c.want {
			t.Errorf("%s.%s: %q, want %q", c.obj, c.key, got, c.want)
		}
	}
}

// TestContextReadOnlyStore: a contextual store of a name the interceptor's query reports read-only,
// which its setter declines, stores nothing (V8's WriteToReadOnlyProperty): a TypeError in strict code,
// ignored in sloppy code, whatever the tier.
func TestContextReadOnlyStore(t *testing.T) {
	for _, opts := range [][]Option{nil, {WithInterpreterOnly()}} {
		r := newRT(t, opts...)
		g, sb := newSandboxContext(t, r, `Object.defineProperty({}, "ro", { value: 1, writable: false, configurable: true })`)
		v, err := r.RunScriptInContext(g, "ro.js", `
			var errs = 0;
			(function () { "use strict"; for (let i = 0; i < 100; i++) try { ro = i; } catch (e) { errs += e instanceof TypeError; } })();
			(function () { for (let i = 0; i < 100; i++) ro = i; })();
			errs + ":" + ro`, Value{})
		if err != nil {
			t.Fatal(err)
		}
		if got := v.String(); got != "100:1" {
			t.Errorf("stores: %s, want 100:1", got)
		}
		if err := r.Set("sb", sb); err != nil {
			t.Fatal(err)
		}
		if _, err := r.RunString(`delete sb.ro`); err != nil {
			t.Fatal(err)
		}
		if got := must(t)(r.RunScriptInContext(g, "ro.js", `typeof ro`, Value{})).String(); got != "undefined" {
			t.Errorf("after the sandbox's delete: typeof ro %s, want undefined (nothing stored on the global)", got)
		}
	}
}

// TestContextGlobalsInHotCode: a lowered loop reading and writing a context's globals goes through
// the interceptor at every access.
func TestContextGlobalsInHotCode(t *testing.T) {
	for _, opts := range [][]Option{nil, {WithInterpreterOnly()}} {
		r := newRT(t, opts...)
		g, sb := newSandboxContext(t, r, `{ a: 3 }`)
		v, err := r.RunScriptInContext(g, "hot.js", `
			var total = 0;
			function step(i) { total += a; if (i === 10000) a = 4; last = i; }
			for (let i = 0; i < 20000; i++) step(i);
			total`, Value{})
		if err != nil {
			t.Fatal(err)
		}
		if got, want := v.String(), "69999"; got != want {
			t.Errorf("total %s, want %s", got, want)
		}
		if got := sb.tGet(t, "total").String(); got != "69999" {
			t.Errorf("sandbox total %s", got)
		}
		if got := sb.tGet(t, "last").String(); got != "19999" {
			t.Errorf("sandbox last %s", got)
		}
		if got := sb.tGet(t, "a").String(); got != "4" {
			t.Errorf("sandbox a %s", got)
		}
	}
}

// TestContextAsyncResumesInItsRealm: an async function, a generator and an async generator of a
// context resume in the context's realm, whatever realm the promise job that resumes them runs in.
func TestContextAsyncResumesInItsRealm(t *testing.T) {
	r := newRT(t)
	g, _ := newSandboxContext(t, r, `{ marker: "ctx", out: [] }`)
	if _, err := r.RunScriptInContext(g, "async.js", `
		async function f() { await null; out.push(typeof marker + ":" + (Array === globalThis.Array)); }
		async function* ag() { await 0; yield typeof marker; }
		function* gen() { yield typeof marker; }
		f(); ag().next().then((v) => out.push("ag:" + v.value));
		globalThis.it = gen();`, Value{}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if _, err := r.RunString(`0`); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.RunString(`var marker = "main"`); err != nil {
		t.Fatal(err)
	}
	got := must(t)(r.RunScriptInContext(g, "read.js", `out.join(" ") + " gen:" + it.next().value`, Value{})).String()
	if got != "string:true ag:string gen:string" {
		t.Errorf("got %q", got)
	}
}

// TestContextCodeGenerationFromStrings: a context that disallows code generation from strings
// refuses eval of a string (direct, indirect) and the Function constructors with V8's EvalError,
// still returns a non-string eval argument, and leaves the main context alone; allowing restores it.
func TestContextCodeGenerationFromStrings(t *testing.T) {
	r := newRT(t)
	g := must(t)(r.NewContext(nil))
	if err := r.AllowCodeGenerationFromStrings(g, false); err != nil {
		t.Fatal(err)
	}
	run := func(src string) string {
		v, err := r.RunScriptInContext(g, "t.js", src, Value{})
		if err != nil {
			return err.Error()
		}
		return v.String()
	}
	const refused = "EvalError: Code generation from strings disallowed for this context"
	for _, src := range []string{`eval("1")`, `(0, eval)("1")`, `new Function("return 1")`, `Function("return 1")`,
		`(function*(){}).constructor("yield 1")`, `(async function(){}).constructor("return 1")`} {
		if got := run(src); !strings.HasPrefix(got, refused) {
			t.Errorf("%s: %s", src, got)
		}
	}
	if got := run(`eval(5) + 1`); got != "6" {
		t.Errorf("non-string eval: %s", got)
	}
	if got := must(t)(r.RunString(`eval("2 + 2")`)).String(); got != "4" {
		t.Errorf("main context: %s", got)
	}
	if err := r.AllowCodeGenerationFromStrings(g, true); err != nil {
		t.Fatal(err)
	}
	if got := run(`eval("3") + new Function("return 4")()`); got != "7" {
		t.Errorf("allowed again: %s", got)
	}
}
