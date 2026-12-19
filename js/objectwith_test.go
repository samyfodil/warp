package js

import (
	"errors"
	"strings"
	"testing"
)

// NewObjectWith makes the object a literal of the keys makes: own enumerable, configurable, writable
// data properties in the order a script lists them (integer keys first), a key given twice holding
// its last value, "length" an ordinary property, of the prototype asked for.
func TestNewObjectWith(t *testing.T) {
	r := newRT(t)
	var keys []PropKey
	for _, n := range []string{"a", "b", "1", "length", "a", "-0"} {
		k, err := r.PropKey(n)
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, k)
	}
	vals := []Value{r.Number(1), r.Number(2), r.Number(3), r.Number(4), r.Number(5), r.Number(6)}
	proto := must(t)(r.RunString(`({ inherited: 'yes' })`)).Keep()
	null := must(t)(r.ToValue(nil))
	check := must(t)(r.RunString(`(o, proto) => {
		const d = Object.getOwnPropertyDescriptor(o, 'length');
		const before = [JSON.stringify(Object.keys(o)), JSON.stringify(Object.values(o)),
			d.writable && d.enumerable && d.configurable,
			Object.getPrototypeOf(o) === proto, Object.getPrototypeOf(o) === Object.prototype, o.inherited];
		for (let i = 0; i < 40; i++) o['k' + i] = i;
		delete o.b;
		o.b = 'again';
		o.a++;
		return [...before, Object.keys(o).length, o.a, o.b, o.k39, o[1], o['-0']].join(' ');
	}`)).Keep()
	for _, c := range []struct {
		name  string
		proto Value
		want  string
	}{
		{"default", Value{}, `["1","a","b","length","-0"] [3,5,2,4,6] true false true  45 6 again 39 3 6`},
		{"null", null, `["1","a","b","length","-0"] [3,5,2,4,6] true false false  45 6 again 39 3 6`},
		{"object", proto, `["1","a","b","length","-0"] [3,5,2,4,6] true true false yes 45 6 again 39 3 6`},
	} {
		o, err := r.NewObjectWith(c.proto, keys, vals)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		got := must(t)(check.Call(Value{}, o, proto))
		if got.String() != c.want {
			t.Errorf("%s:\ngot  %s\nwant %s", c.name, got.String(), c.want)
		}
	}
	if _, err := r.NewObjectWith(Value{}, keys, vals[:2]); err == nil {
		t.Error("keys and values of different lengths: no error")
	}
}

// A host reads and writes symbol-keyed properties as a script does: an inherited accessor runs, a
// read-only property refuses the write, a proxy traps, a property moved off the object is read where
// it went, two symbols of one description stay apart, and a private symbol's element stays private.
func TestSymbolKeyGetSet(t *testing.T) {
	r := newRT(t)
	priv, err := r.NewPrivateSymbol("priv")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Set("priv", priv); err != nil {
		t.Fatal(err)
	}
	env := must(t)(r.RunString(`({
		s: Symbol('s'), t: Symbol('s'), plain: {}, ro: {}, proto: null, child: null, px: null, log: [],
		init() {
			const { s, log } = this;
			Object.defineProperty(this.ro, s, { value: 1, writable: false });
			this.proto = { get [s]() { return 'got:' + this.tag }, set [s](v) { this.seen = v } };
			this.child = Object.create(this.proto);
			this.child.tag = 'child';
			this.px = new Proxy({}, {
				get(t, k) { log.push('get:' + String(k)); return 'trap' },
				set(t, k, v) { log.push('set:' + String(k) + '=' + v); return true },
			});
			return this;
		},
	}).init()`)).Keep()
	s, sym2 := env.tGet(t, "s").Keep(), env.tGet(t, "t").Keep()
	plain, ro, child, px := env.tGet(t, "plain").Keep(), env.tGet(t, "ro").Keep(), env.tGet(t, "child").Keep(), env.tGet(t, "px").Keep()

	for i := range 50 {
		if err := plain.SetKeyValue(s, r.Number(float64(i))); err != nil {
			t.Fatal(err)
		}
		if err := plain.SetKeyValue(sym2, r.Number(float64(-i))); err != nil {
			t.Fatal(err)
		}
		if n := plain.tGetKey(t, s).tInt(t); n != int64(i) {
			t.Fatalf("plain[s] = %d, want %d", n, i)
		}
	}
	if n := plain.tGetKey(t, sym2).tInt(t); n != -49 {
		t.Errorf("plain[t] = %d, want -49", n)
	}
	if err := ro.SetKeyValue(s, r.Number(2)); err == nil {
		t.Error("write of a read-only symbol property: no error")
	}
	if n := ro.tGetKey(t, s).tInt(t); n != 1 {
		t.Errorf("ro[s] = %d, want 1", n)
	}
	if got := child.tGetKey(t, s).String(); got != "got:child" {
		t.Errorf("child[s] = %q, want the getter's got:child", got)
	}
	if err := child.SetKeyValue(s, r.Number(7)); err != nil {
		t.Fatal(err)
	}
	if got := px.tGetKey(t, s).String(); got != "trap" {
		t.Errorf("px[s] = %q, want trap", got)
	}
	if err := px.SetKeyValue(s, r.Number(8)); err != nil {
		t.Fatal(err)
	}
	moved := must(t)(r.RunString(`(o, s) => { delete o[s]; Object.setPrototypeOf(o, { [s]: 'proto' }); }`))
	must(t)(moved.Call(Value{}, plain, s))
	if got := plain.tGetKey(t, s).String(); got != "proto" {
		t.Errorf("plain[s] after the move = %q, want proto", got)
	}
	if err := plain.SetKeyValue(priv, r.Number(9)); err != nil {
		t.Fatal(err)
	}
	if n := plain.tGetKey(t, priv).tInt(t); n != 9 {
		t.Errorf("plain[priv] = %d, want 9", n)
	}
	if err := px.SetKeyValue(priv, r.Number(10)); err == nil || !strings.Contains(err.Error(), "Cannot pass private property name to proxy trap") {
		t.Errorf("JS assignment of a private symbol to a proxy: %v", err)
	}
	if err := px.SetPrivateSymbol(priv, r.Number(10)); err != nil {
		t.Fatal(err)
	}
	if n := px.tGetKey(t, priv).tInt(t); n != 10 {
		t.Errorf("px[priv] = %d, want 10, untrapped", n)
	}
	if err := env.tGet(t, "proto").SetKeyValue(priv, r.Number(11)); err != nil {
		t.Fatal(err)
	}
	if v := child.tGetKey(t, priv); !v.IsUndefined() {
		t.Errorf("child[priv] = %v, want undefined: a private element is not inherited", v)
	}
	got := must(t)(must(t)(r.RunString(`(env) => [
		env.child.seen, Object.getOwnPropertySymbols(env.child).length, env.log.join(','),
		Object.getOwnPropertySymbols(env.plain).length, Reflect.ownKeys(env.plain).length,
	].join(' ')`)).Call(Value{}, env))
	if want := "7 0 get:Symbol(s),set:Symbol(s)=8 1 1"; got.String() != want {
		t.Errorf("got  %s\nwant %s", got.String(), want)
	}
}

// NewArrayLength is new Array(n) for a number n: length n with no elements, a RangeError for a
// length no array has.
func TestNewArrayLength(t *testing.T) {
	r := newRT(t)
	check := must(t)(r.RunString(`(a) => { a[1] = 'x'; return [Array.isArray(a), a.length, 0 in a, 1 in a, JSON.stringify(Object.keys(a))].join(' '); }`)).Keep()
	for _, c := range []struct {
		n    float64
		want string
	}{{0, "true 2 false true [\"1\"]"}, {3, "true 3 false true [\"1\"]"}, {100000, "true 100000 false true [\"1\"]"}} {
		a, err := r.NewArrayLength(c.n)
		if err != nil {
			t.Fatalf("%v: %v", c.n, err)
		}
		if got := must(t)(check.Call(Value{}, a)).String(); got != c.want {
			t.Errorf("%v: got %s, want %s", c.n, got, c.want)
		}
	}
	for _, n := range []float64{-1, 2.5, 1 << 32} {
		_, err := r.NewArrayLength(n)
		var ex *Exception
		if !errors.As(err, &ex) || !strings.Contains(ex.Error(), "RangeError: Invalid array length") {
			t.Errorf("%v: err %v, want RangeError: Invalid array length", n, err)
		}
	}
}

// A host's read of a typed array's length, byteLength, byteOffset or buffer answers as [[Get]]
// does: the intrinsic getter until an own property, a subclass prototype's, a replaced
// %TypedArray%.prototype getter or a proxy says otherwise.
func TestTypedArrayGetterReads(t *testing.T) {
	r := newRT(t)
	setup := must(t)(r.RunString(`(() => {
		class S extends Uint8Array {}
		return [new Uint8Array(new ArrayBuffer(8), 2, 4), new S(3), S];
	})()`))
	u, s, sub := must(t)(setup.GetIndex(0)).Keep(), must(t)(setup.GetIndex(1)).Keep(), must(t)(setup.GetIndex(2)).Keep()
	lengthKey, err := r.PropKey("length")
	if err != nil {
		t.Fatal(err)
	}
	lengthStr := must(t)(r.ToValue("length"))
	read := func(v Value) string {
		var out []string
		for _, name := range []string{"length", "byteLength", "byteOffset"} {
			out = append(out, must(t)(v.Get(name)).String())
		}
		out = append(out, must(t)(v.GetProp(lengthKey)).String(), must(t)(v.GetKey(lengthStr)).String())
		return strings.Join(out, ",")
	}
	steps := []struct{ script, want string }{
		{``, "4,4,2,4,4 3,3,0,3,3"},
		{`Object.defineProperty(u, 'length', { value: 9 })`, "9,4,2,9,9 3,3,0,3,3"},
		{`Object.defineProperty(S.prototype, 'byteLength', { get() { return 'sub' } })`, "9,4,2,9,9 3,sub,0,3,3"},
		{`Object.defineProperty(Object.getPrototypeOf(Uint8Array.prototype), 'byteOffset', { get() { return 'ta' } })`, "9,4,ta,9,9 3,sub,ta,3,3"},
	}
	for i, st := range steps {
		if st.script != "" {
			f := must(t)(r.RunString(`(u, s, S) => { ` + st.script + ` }`))
			must(t)(f.Call(Value{}, u, s, sub))
		}
		if got := read(u) + " " + read(s); got != st.want {
			t.Errorf("step %d: got %s, want %s", i, got, st.want)
		}
	}
	px := must(t)(must(t)(r.RunString(`(s) => new Proxy(s, { get(o, k) { return k === 'length' ? 'trap' : Reflect.get(o, k) } })`)).Call(Value{}, s))
	if got := must(t)(px.Get("length")).String() + must(t)(px.GetProp(lengthKey)).String(); got != "traptrap" {
		t.Errorf("proxy: got %s, want traptrap", got)
	}
}
