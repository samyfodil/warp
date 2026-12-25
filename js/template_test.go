package js

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
)

func templateRT(t *testing.T, opts []Option, name string, fn Func) *Runtime {
	t.Helper()
	r := newRT(t, opts...)
	tmpl, err := r.NewFunctionTemplate(name, 0, fn)
	if err != nil {
		t.Fatal(err)
	}
	g, err := r.GlobalObject()
	if err != nil {
		t.Fatal(err)
	}
	make, err := r.NewScopedMethod("make", 1, func(c FunctionCall) (Value, error) { return tmpl.New(c.Argument(0)) })
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Set("make", make); err != nil {
		t.Fatal(err)
	}
	return r
}

// Each function of a template gets its own data, has the template's name and length, and is not a
// constructor; data must be an object.
func TestFunctionTemplate(t *testing.T) {
	r := templateRT(t, nil, "get", func(c FunctionCall) (Value, error) { return c.Data, nil })
	v, err := r.RunString(`
		const a = make({ n: 1 }), b = make([2]);
		const o = { k: 3 }; const c = make(o);
		let notCtor = false; try { new a() } catch (e) { notCtor = e instanceof TypeError }
		let bad = false; try { make(1) } catch (e) { bad = e instanceof TypeError }
		[a().n, b()[0], c() === o, a !== c, a.name, a.length, notCtor, bad].join(" ")`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "1 2 true true get 0 true true"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// A constructor template's function owns a prototype as a function expression does, made when it is
// first observed: [length, name, prototype] before what was added to it, writable only, its
// constructor the function; `new` and instanceof see it.
func TestConstructorTemplatePrototype(t *testing.T) {
	r := newRT(t)
	tmpl, err := r.NewConstructorTemplate("C", 1, func(c FunctionCall) (Value, error) {
		return Value{}, c.This.Set("d", c.Data)
	})
	if err != nil {
		t.Fatal(err)
	}
	make, err := r.NewScopedMethod("make", 1, func(c FunctionCall) (Value, error) { return tmpl.New(c.Argument(0)) })
	if err != nil {
		t.Fatal(err)
	}
	g, err := r.GlobalObject()
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Set("make", make); err != nil {
		t.Fatal(err)
	}
	v, err := r.RunString(`
		const a = make({ n: 1 });
		a.extra = 1;
		const keys = Reflect.ownKeys(a).join(",");
		const d = Object.getOwnPropertyDescriptor(a, "prototype");
		const desc = [d.writable, d.enumerable, d.configurable, typeof d.value].join(",");
		const ctor = a.prototype.constructor === a && Object.getPrototypeOf(a.prototype) === Object.prototype;
		const o = new a();
		const b = make({ n: 2 });
		const viaNew = new b();
		const bKeys = Reflect.ownKeys(b).join(",");
		const c = make({});
		const cHas = "prototype" in c && c.hasOwnProperty("prototype");
		[keys, desc, ctor, o.d.n, o instanceof a, Object.getPrototypeOf(viaNew) === b.prototype, bKeys, cHas].join(" ")`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "length,name,prototype,extra true,false,false,object true 1 true true length,name,prototype true"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// A constructor template's function with LegacyAccessors is V8's API function in full: its own
// arguments and caller, null and read-only, come between its name and its prototype, as node's
// FSReqCallback owns them.
func TestConstructorTemplateLegacyAccessors(t *testing.T) {
	r := newRT(t)
	tmpl, err := r.NewConstructorTemplate("", 0, func(FunctionCall) (Value, error) { return Value{}, nil })
	if err != nil {
		t.Fatal(err)
	}
	tmpl.LegacyAccessors()
	f, err := tmpl.New(Value{})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Set("f", f); err != nil {
		t.Fatal(err)
	}
	v, err := r.RunString(`"use strict";
		const d = (k) => JSON.stringify(Object.getOwnPropertyDescriptor(f, k));
		let threw = "no";
		try { f.caller = 1; } catch (e) { threw = e.constructor.name; }
		[Reflect.ownKeys(f).join(), d("arguments"), d("caller"), d("prototype"), f.prototype.constructor === f,
			new f() instanceof f, threw].join(" ")`)
	if err != nil {
		t.Fatal(err)
	}
	want := `length,name,arguments,caller,prototype {"value":null,"writable":false,"enumerable":false,"configurable":false}` +
		` {"value":null,"writable":false,"enumerable":false,"configurable":false} {"value":{},"writable":true,"enumerable":false,"configurable":false}` +
		` true true TypeError`
	if got := v.String(); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// A function's data does not keep the cycle it closes alive: emitter -> listener -> data -> emitter
// is garbage once unreachable, so churning through 150 MB of them fits an 8 MB arena.
func TestFunctionTemplateCycleCollected(t *testing.T) {
	r := templateRT(t, []Option{WithMemoryLimit(8 << 20)}, "listener", func(c FunctionCall) (Value, error) {
		return c.Data.Get("n")
	})
	v, err := r.RunString(`
		let sum = 0;
		for (let i = 0; i < 20000; i++) {
			const e = { n: 1, buf: new Array(1000).fill(i), listeners: [] };
			e.listeners.push(make(e));
			sum += e.listeners[0]();
		}
		sum`)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := v.ToNumber(); n != 20000 {
		t.Fatalf("sum %v, want 20000", n)
	}
}

// A function a template made calls the template's Go function after Go has dropped the template and
// the collector has freed the template's own function, as V8's do: the functions share its
// host-table entry. Freed with the template's function, the entry left an undetectable object's
// call handler without a Go function in generational mode, at its first minor collection.
//
// Ablate: drop keepHostID from NewHostInstance — the call fails, its host function gone.
func TestFunctionTemplateOutlivesTemplate(t *testing.T) {
	for _, gen := range []bool{false, true} {
		r := newRT(t, WithGenerational(gen), WithIncrementalMarking(false))
		data, err := r.RunString(`({ n: 7 })`)
		if err != nil {
			t.Fatal(err)
		}
		fn := func() Value {
			tmpl, err := r.NewFunctionTemplate("get", 0, func(c FunctionCall) (Value, error) { return c.Data.Get("n") })
			if err != nil {
				t.Fatal(err)
			}
			fn, err := tmpl.New(data)
			if err != nil {
				t.Fatal(err)
			}
			return fn
		}()
		if err := r.Set("fn", fn); err != nil {
			t.Fatal(err)
		}
		for range 3 {
			r.goGC()
			if _, err := r.RunString(`{ let s = 0; for (let i = 0; i < 100000; i++) s += ({ a: "x" + i }).a.length }`); err != nil {
				t.Fatal(err)
			}
			r.ReduceMemory()
		}
		v, err := r.RunString(`fn()`)
		if err != nil {
			t.Fatalf("gen %v: %v", gen, err)
		}
		if n, _ := v.ToNumber(); n != 7 {
			t.Fatalf("gen %v: fn() = %v, want 7", gen, v)
		}
	}
}

func BenchmarkFunctionTemplateNew(b *testing.B) {
	r, err := New()
	if err != nil {
		b.Fatal(err)
	}
	defer r.Close()
	tmpl, err := r.NewFunctionTemplate("l", 0, func(c FunctionCall) (Value, error) { return c.Data, nil })
	if err != nil {
		b.Fatal(err)
	}
	g, _ := r.GlobalObject()
	make, _ := r.NewScopedMethod("make", 1, func(c FunctionCall) (Value, error) { return tmpl.New(c.Argument(0)) })
	if err := g.Set("make", make); err != nil {
		b.Fatal(err)
	}
	fn, err := r.RunString(`(n) => { let s = 0; for (let i = 0; i < n; i++) { const o = {i}; s += make(o)().i; } return s; }`)
	if err != nil {
		b.Fatal(err)
	}
	n, _ := r.ToValue(b.N)
	b.ResetTimer()
	if _, err := fn.Call(Value{}, n); err != nil {
		b.Fatal(err)
	}
}

// A template's properties (Set) are each instance's own, in Set's order with integer keys first,
// holding Set's values or NewInstanceWith's, enumerable, configurable and writable, on the prototype
// asked for; each instance changes alone; the boilerplate outlives the collections between
// instances; a Set after an instance reaches the next; an instance of a template with hooks gets
// them too; a template of more than 31 properties, past the boilerplate's limit, makes instances
// that hold them all; and an object value, a name set twice, a count of values not the template's,
// or a prototype neither object nor null is an error.
func TestObjectTemplateSet(t *testing.T) {
	r, err := New(WithMemoryLimit(16 << 20))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	str := func(s string) Value { return must(t)(r.ToValue(s)) }
	sym := must(t)(r.NewSymbol("s")).Keep()
	names := []Value{str("a"), str("b"), str("1"), sym, str("length")}
	for i := range 12 {
		names = append(names, str(fmt.Sprintf("c%d", i)))
	}
	vals := func(base int) []Value {
		vs := make([]Value, len(names))
		for i := range vs {
			vs[i] = r.Number(float64(base + i))
		}
		return vs
	}
	tmpl := r.NewObjectTemplate()
	for i, n := range names {
		if err := tmpl.Set(n, vals(0)[i]); err != nil {
			t.Fatal(err)
		}
	}
	proto := must(t)(r.RunString(`({ inherited: 'yes' })`)).Keep()
	null := must(t)(r.ToValue(nil))
	check := must(t)(r.RunString(`(o, other, proto, sym) => {
		const d = Object.getOwnPropertyDescriptor(o, 'length');
		const before = [JSON.stringify(Reflect.ownKeys(o).map(String)), JSON.stringify(Object.values(o)), o[sym],
			d.writable && d.enumerable && d.configurable,
			Object.getPrototypeOf(o) === proto, Object.getPrototypeOf(o) === Object.prototype, o.inherited];
		for (let i = 0; i < 40; i++) o['k' + i] = i;
		delete o.b;
		o.b = 'again';
		o.a++;
		o[sym] = 'sym';
		return [...before, Object.keys(o).length, o.a, o.b, o.k39, o[1], o[sym], JSON.stringify(Object.values(other))].join(' ');
	}`)).Keep()
	churn := must(t)(r.RunString(`n => { let a; for (let i = 0; i < n; i++) a = [i, {i}]; return a.length }`)).Keep()
	collections := 0
	r.OnGC(func(start bool) {
		if start {
			collections++
		}
	})
	keys := `["1","a","b","length","c0","c1","c2","c3","c4","c5","c6","c7","c8","c9","c10","c11","Symbol(s)"]`
	values := func(base int) string {
		vs := []string{strconv.Itoa(base + 2), strconv.Itoa(base), strconv.Itoa(base + 1)}
		for i := 4; i < len(names); i++ {
			vs = append(vs, strconv.Itoa(base+i))
		}
		return "[" + strings.Join(vs, ",") + "]"
	}
	for _, c := range []struct {
		name  string
		proto Value
		want  string
	}{
		{"null", null, "true false false "},
		{"object", proto, "true true false yes"},
	} {
		o := must(t)(tmpl.NewInstanceWith(c.proto, vals(10)...))
		if _, err := r.Call(churn, Value{}, must(t)(r.ToValue(300000))); err != nil {
			t.Fatal(err)
		}
		other := must(t)(tmpl.NewInstance(c.proto))
		got := must(t)(check.Call(Value{}, o, other, proto, sym)).String()
		want := fmt.Sprintf("%s %s 13 %s 56 11 again 39 12 sym %s", keys, values(10), c.want, values(0))
		if got != want {
			t.Errorf("%s:\ngot  %s\nwant %s", c.name, got, want)
		}
	}
	if collections == 0 {
		t.Error("no collection between a template's instances")
	}

	hooked := r.NewObjectTemplate()
	hooked.MarkAsUndetectable()
	if err := hooked.Set(str("x"), r.Number(1)); err != nil {
		t.Fatal(err)
	}
	describe := must(t)(r.RunString(`o => [typeof o, o.x, JSON.stringify(Object.keys(o)), o.inherited].join(' ')`)).Keep()
	for _, c := range []struct {
		values []Value
		want   string
	}{{nil, "undefined 1 [\"x\"] yes"}, {[]Value{r.Number(7)}, "undefined 7 [\"x\"] yes"}} {
		var o Value
		if c.values == nil {
			o = must(t)(hooked.NewInstance(proto))
		} else {
			o = must(t)(hooked.NewInstanceWith(proto, c.values...))
		}
		if got := must(t)(describe.Call(Value{}, o)).String(); got != c.want {
			t.Errorf("hooked: got %s, want %s", got, c.want)
		}
	}

	grown := r.NewObjectTemplate()
	keysOf := must(t)(r.RunString(`o => JSON.stringify(o)`)).Keep()
	for i, want := range []string{`{"x":1}`, `{"x":1,"y":2}`} {
		if err := grown.Set(str([]string{"x", "y"}[i]), r.Number(float64(i+1))); err != nil {
			t.Fatal(err)
		}
		if got := must(t)(keysOf.Call(Value{}, must(t)(grown.NewInstance(proto)))).String(); got != want {
			t.Errorf("a Set after an instance: got %s, want %s", got, want)
		}
	}

	if err := r.NewObjectTemplate().Set(str("o"), proto); err == nil {
		t.Error("an object value: no error")
	}
	if err := tmpl.Set(str("a"), r.Number(1)); err == nil {
		t.Error("a name set twice: no error")
	}
	many := r.NewObjectTemplate()
	for i := range 40 {
		if err := many.Set(str(fmt.Sprintf("m%d", i)), r.Number(float64(i))); err != nil {
			t.Fatal(err)
		}
	}
	readMany := must(t)(r.RunString(`o => { o.extra = 1; return [Object.keys(o).length, Object.keys(o)[39], o.m35, o.extra, o.inherited].join(' ') }`))
	if got := must(t)(readMany.Call(Value{}, must(t)(many.NewInstance(proto)))).String(); got != "41 m39 35 1 yes" {
		t.Errorf("40 properties: got %s", got)
	}
	if _, err := tmpl.NewInstanceWith(proto, vals(0)[:2]...); err == nil {
		t.Error("2 values for a template of 17 properties: no error")
	}
	if _, err := tmpl.NewInstance(Value{}); err == nil {
		t.Error("an undefined prototype: no error")
	}
}

// Configure gives a receiver JavaScript made the template's properties as assignments would, past
// the hash index's 32 keys too, symbols among them, a name its chain holds as a writable data property
// among them, and an array index and "return" (names an append reports) in another; and leaves
// untouched, reporting false, a receiver with an own property, a non-extensible one, an array, and
// one whose chain holds a name as a setter or read-only.
func TestObjectTemplateConfigure(t *testing.T) {
	r := newRT(t)
	sym := must(t)(r.NewSymbol("s")).Keep()
	tmpl := r.NewObjectTemplate()
	var names []Value
	for i := range 40 {
		n := must(t)(r.ToValue(fmt.Sprintf("p%d", i)))
		if i == 20 {
			n = sym
		}
		names = append(names, n)
		if err := tmpl.Set(n, r.Number(0)); err != nil {
			t.Fatal(err)
		}
	}
	vals := make([]Value, len(names))
	for i := range vals {
		vals[i] = r.Number(float64(i))
	}
	fresh := must(t)(r.RunString(`globalThis.sym = null; function F() {} F.prototype.m = function () { return 'm' }; F.prototype.p3 = 'inherited'; new F()`))
	if err := must(t)(r.GlobalObject()).Set("sym", sym); err != nil {
		t.Fatal(err)
	}
	ok, err := tmpl.Configure(fresh, vals...)
	if err != nil || !ok {
		t.Fatalf("fresh: %v %v", ok, err)
	}
	read := must(t)(r.RunString(`o => { o.after = 1; o.p39++;
		const d = Object.getOwnPropertyDescriptor(o, 'p5');
		return [Object.keys(o).length, Object.keys(o).slice(0, 3).join(), Object.keys(o).at(-1), o.p0, o.p31, o.p39, o[sym],
			Object.getOwnPropertySymbols(o).length, d.writable && d.enumerable && d.configurable, o.m(), o.after,
			o instanceof F, Object.hasOwn(o, 'p3'), F.prototype.p3].join(' ') }`))
	if got, want := must(t)(read.Call(Value{}, fresh)).String(), "40 p0,p1,p2 after 0 31 40 20 1 true m 1 true true inherited"; got != want {
		t.Errorf("fresh: got %s, want %s", got, want)
	}
	for _, c := range []struct{ name, src string }{
		{"own property", `({ x: 1 })`},
		{"non-extensible", `Object.preventExtensions({})`},
		{"array", `[]`},
		{"setter on the chain", `globalThis.seen = []; Object.create({ set p7(v) { seen.push(v) } })`},
		{"read-only on the chain", `Object.create(Object.defineProperty({}, "p9", { value: 1 }))`},
	} {
		o := must(t)(r.RunString(c.src))
		before := must(t)(r.RunString(`o => JSON.stringify(Reflect.ownKeys(o).map(String))`))
		was := must(t)(before.Call(Value{}, o)).String()
		ok, err := tmpl.Configure(o, vals...)
		if err != nil || ok {
			t.Errorf("%s: %v %v", c.name, ok, err)
		}
		if now := must(t)(before.Call(Value{}, o)).String(); now != was {
			t.Errorf("%s: keys %s, were %s", c.name, now, was)
		}
	}
	if got := must(t)(r.RunString(`seen.length`)).String(); got != "0" {
		t.Errorf("a refused Configure called a setter: %s", got)
	}
	if _, err := tmpl.Configure(fresh, vals[:3]...); err == nil {
		t.Error("3 values for 40 properties: no error")
	}

	watched := r.NewObjectTemplate()
	for _, n := range []string{"z", "7", "return"} {
		if err := watched.Set(must(t)(r.ToValue(n)), r.Number(0)); err != nil {
			t.Fatal(err)
		}
	}
	o := must(t)(r.RunString(`({ __proto__: { inherited: 1 } }) `))
	if ok, err := watched.Configure(o, r.Number(1), r.Number(2), r.Number(3)); err != nil || !ok {
		t.Fatalf("an index and return: %v %v", ok, err)
	}
	keysOf := must(t)(r.RunString(`o => JSON.stringify(Object.entries(o))`))
	if got, want := must(t)(keysOf.Call(Value{}, o)).String(), `[["7",2],["z",1],["return",3]]`; got != want {
		t.Errorf("an index and return: got %s, want %s", got, want)
	}
}
