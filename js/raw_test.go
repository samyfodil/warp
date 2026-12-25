package js

import (
	"errors"
	"strconv"
	"testing"
)

// A raw host function reads its arguments where the engine holds them: the count, an argument
// passed back unchanged, undefined past the ones passed, a value kept past the call (made a Value)
// and returned by a later call, ToBoolean, the receiver, IsFunction, and a thrown error. The
// continuation-preserved data reads and writes as a Raw.
func TestRawFunction(t *testing.T) {
	r := newRT(t)
	var kept Value
	num := func(n int) Raw {
		v, err := r.ToValue(n)
		if err != nil {
			t.Fatal(err)
		}
		return v.Raw()
	}
	raw := must(t)(r.NewRawFunction("raw", func(c RawCall) (Raw, error) {
		mode, _ := c.Arg(0).Number()
		switch mode {
		case 0:
			return num(c.Len()), nil
		case 1:
			return c.Arg(1), nil
		case 2:
			return c.Arg(5), nil
		case 3:
			var err error
			kept, err = c.Value(c.Arg(1))
			return Raw{}, err
		case 4:
			return kept.Raw(), nil
		case 5:
			if c.ToBoolean(c.Arg(1)) {
				return num(1), nil
			}
			return num(0), nil
		case 6:
			return Raw{}, r.ThrowTypeError("raw no")
		case 7:
			return c.This(), nil
		default:
			if c.Arg(1).IsFunction() {
				return num(1), nil
			}
			return num(0), nil
		}
	}))
	setc := must(t)(r.NewRawFunction("setc", func(c RawCall) (Raw, error) {
		r.SetContinuationRaw(c.Arg(0))
		return Raw{}, nil
	}))
	getc := must(t)(r.NewRawFunction("getc", func(RawCall) (Raw, error) { return r.ContinuationRaw(), nil }))
	for name, f := range map[string]Value{"raw": raw, "setc": setc, "getc": getc} {
		if err := r.Set(name, f); err != nil {
			t.Fatal(err)
		}
	}
	got := must(t)(r.RunString(`const o = {}, out = [];
		out.push(raw(0, 1, 2), raw(1, o) === o, raw(2) === undefined);
		raw(3, o); out.push(raw(4) === o);
		out.push(raw(5, ""), raw(5, "x"));
		try { raw(6) } catch (e) { out.push(e instanceof TypeError, e.message) }
		const holder = { raw }; out.push(holder.raw(7) === holder);
		out.push(raw(8, () => 1), raw(8, 1));
		const ctx = { c: 1 }; setc(ctx); out.push(getc() === ctx);
		out.join("|")`)).String()
	if want := "3|true|true|true|0|1|true|raw no|true|1|0|true"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A fast function's variant answers the calls machine code makes, and its RawFunc the calls the
// variant declines and every call the bytecode tier makes: a call to construct, a panic in the
// variant, which throws, a call back into the Runtime from it, which is made, a collection churning
// in it, and a panic past such a call that made fast calls of its own.
func TestFastFunction(t *testing.T) {
	for _, interp := range []bool{false, true} {
		var opts []Option
		if interp {
			opts = append(opts, WithInterpreterOnly())
		}
		r, err := New(opts...)
		if err != nil {
			t.Fatal(err)
		}
		var fast, slow int
		var churn, nested Value
		add := must(t)(r.NewFastFunction("add", func(c FastCall) (Raw, bool) {
			x, okx := c.Arg(0).Number()
			y, oky := c.Arg(1).Number()
			if !okx || !oky || c.Len() != 2 {
				return Raw{}, false
			}
			fast++
			switch x {
			case -1:
				panic(r.ThrowTypeError("fast no"))
			case -2:
				n, err := r.Call(churn, Value{})
				if err != nil {
					t.Error(err)
					return Raw{}, false
				}
				return n.Raw(), true
			case -3:
				n, err := r.Call(nested, Value{})
				if err != nil {
					t.Error(err)
					return Raw{}, false
				}
				panic(r.ThrowTypeError("fast no %s", n.String()))
			}
			return NumberRaw(x + y), true
		}, func(c RawCall) (Raw, error) {
			slow++
			x, err := c.ToNumber(c.Arg(0))
			if err != nil {
				return Raw{}, err
			}
			y, err := c.ToNumber(c.Arg(1))
			return NumberRaw(x + y), err
		}))
		if err := r.Set("add", add); err != nil {
			t.Fatal(err)
		}
		churn = must(t)(r.RunString(`(function () { let a = []; for (let i = 0; i < 20000; i++) a.push({ i, s: "x" + i }); return a.length })`))
		nested = must(t)(r.RunString(`(function () { let s = 0; for (let i = 0; i < 50; i++) s = add(s, 1); return s })`))
		got := must(t)(r.RunString(`function sum() { let s = 0; for (let i = 0; i < 100; i++) s = add(s, i); return s }
			function more() {
				const out = [sum(), add("1", 2), add(1, 2, 3)];
				try { add(-1, 0) } catch (e) { out.push(e instanceof TypeError, e.message) }
				out.push(typeof new add(1, 2), add(-2, 0));
				const depth = () => new Error().stack.split("\n").length, d = depth();
				try { add(-3, 0) } catch (e) { out.push(e instanceof TypeError, e.message) }
				out.push(depth() === d, sum());
				return out.join("|")
			}
			more()`)).String()
		want := "4950|3|3|true|fast no|object|20000|true|fast no 50|true|4950"
		if interp {
			want = "4950|3|3|object|-2|true|4950"
		}
		if got != want {
			t.Errorf("interp %v: got  %s\nwant %s", interp, got, want)
		}
		if interp && fast != 0 || !interp && fast != 253 {
			t.Errorf("interp %v: %d calls the fast variant answered", interp, fast)
		}
		if wantSlow := map[bool]int{false: 3, true: 206}[interp]; slow != wantSlow {
			t.Errorf("interp %v: %d calls the RawFunc made, want %d", interp, slow, wantSlow)
		}
		r.Close()
	}
}

// A raw constructor's instance lives while its body runs: the construct that made it holds it only
// in Go, so a collection the body lets run (a call into JS that churns) must find it rooted.
func TestRawConstructorThisSurvivesCollection(t *testing.T) {
	r := newRT(t, WithMemoryLimit(8<<20))
	gcs := 0
	r.OnGC(func(start bool) {
		if start {
			gcs++
		}
	})
	tag, err := r.PropKey("tag")
	if err != nil {
		t.Fatal(err)
	}
	ctor := must(t)(r.NewRawConstructor("C", func(c RawCall) (Raw, error) {
		before := gcs
		if _, err := c.Call(c.Arg(0), Raw{}); err != nil {
			return Raw{}, err
		}
		if gcs == before {
			return Raw{}, errors.New("no collection ran")
		}
		made, err := c.String("made")
		if err != nil {
			return Raw{}, err
		}
		return Raw{}, c.Set(c.This(), tag, made)
	}))
	if err := r.Set("C", ctor); err != nil {
		t.Fatal(err)
	}
	got := must(t)(r.RunString(localChurn + `const out = [];
		for (let i = 0; i < 3; i++) { const o = new C(churn); out.push(o instanceof C, Object.keys(o).join(), o.tag) }
		out.join("|")`)).String()
	if want := "true|tag|made|true|tag|made|true|tag|made"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// DataProperty answers a data property found up the prototype chain, before and after a write, and
// declines with no code run where reading it would run some (an accessor, a proxy) or finds none;
// MapEntry reads a Map's entries, a subclass's too, and declines for any other object.
func TestDataPropertyAndMapEntry(t *testing.T) {
	r := newRT(t)
	k, err := r.PropKey("x")
	if err != nil {
		t.Fatal(err)
	}
	objs := must(t)(r.RunString(`globalThis.calls = 0;
const base = { x: 1 };
const mid = Object.create(Object.create(base));
const acc = Object.create({ get x() { calls++; return 2 } });
const prox = Object.create(new Proxy({}, { get() { calls++; return 3 } }));
const own = Object.defineProperty({}, "x", { get() { calls++; return 4 }, enumerable: true });
class M extends Map {}
globalThis.objs = [mid, acc, prox, own, {}, new Map([[base, 7]]), new M([[1, 8]]), base];
objs`))
	at := func(i int) Raw { return must(t)(objs.Get(string(rune('0' + i)))).Raw() }
	num := func(x Raw, ok bool) float64 {
		t.Helper()
		n, isNum := x.Number()
		if !ok || !isNum {
			t.Fatalf("got ok %v, a number %v", ok, isNum)
		}
		return n
	}
	for range 2 {
		if n := num(r.DataProperty(at(0), k)); n != 1 {
			t.Errorf("inherited x = %v", n)
		}
	}
	must(t)(r.RunString(`objs[7].x = 5`))
	if n := num(r.DataProperty(at(0), k)); n != 5 {
		t.Errorf("x after the write = %v", n)
	}
	for i := 1; i <= 4; i++ {
		if _, ok := r.DataProperty(at(i), k); ok {
			t.Errorf("object %d answered", i)
		}
	}
	must(t)(r.RunString(`Object.defineProperty(objs[7], "x", { get() { calls++; return 6 } })`))
	if _, ok := r.DataProperty(at(0), k); ok {
		t.Error("answered through a getter")
	}
	if n := num(must(t)(r.RunString(`calls`)).Raw(), true); n != 0 {
		t.Errorf("%v calls", n)
	}
	if n := num(r.MapEntry(at(5), at(7))); n != 7 {
		t.Errorf("map entry = %v", n)
	}
	if x, ok := r.MapEntry(at(5), at(0)); !ok || !x.IsUndefined() {
		t.Errorf("absent key: %v %v", x, ok)
	}
	if n := num(r.MapEntry(at(6), NumberRaw(1))); n != 8 {
		t.Errorf("subclass entry = %v", n)
	}
	if _, ok := r.MapEntry(at(7), at(0)); ok {
		t.Error("a plain object answered")
	}
}

// Getter is the getter of the accessor a read of the key would call, found up the chain as the read
// finds it and through the key's caches, with no getter run; it answers nothing for a data property,
// an absent one, a proxy on the way or a sloppy function's legacy caller (data to a read).
func TestGetter(t *testing.T) {
	r := newRT(t)
	k, err := r.PropKey("x")
	if err != nil {
		t.Fatal(err)
	}
	objs := must(t)(r.RunString(`globalThis.calls = 0;
globalThis.g1 = function () { calls++; return 1 };
globalThis.g2 = function () { calls++; return 2 };
const proto = Object.defineProperty({}, "x", { get: g1, configurable: true });
const deep = Object.create(Object.create(proto));
const own = Object.defineProperty({}, "x", { get: g2 });
const shadow = Object.defineProperty(Object.create(proto), "x", { value: 3 });
const prox = Object.create(new Proxy(proto, {}));
const setOnly = Object.defineProperty({}, "x", { set(v) {} });
const caller = (function sloppy() {});
globalThis.objs = [deep, own, shadow, prox, { x: 4 }, {}, setOnly, proto];
[...objs, caller]`))
	at := func(i int) Raw { return must(t)(objs.Get(strconv.Itoa(i))).Raw() }
	fn := func(name string) Raw { return must(t)(r.RunString(name)).Raw() }
	for range 2 {
		if g, ok := r.Getter(at(0), k); !ok || !g.SameObject(fn("g1")) {
			t.Errorf("inherited getter: %v %v", g, ok)
		}
	}
	if g, ok := r.Getter(at(1), k); !ok || !g.SameObject(fn("g2")) {
		t.Errorf("own getter: %v %v", g, ok)
	}
	for i := 2; i <= 5; i++ {
		if _, ok := r.Getter(at(i), k); ok {
			t.Errorf("object %d answered", i)
		}
	}
	if g, ok := r.Getter(at(6), k); !ok || !g.IsUndefined() {
		t.Errorf("a setter's accessor: %v %v", g, ok)
	}
	callerKey, err := r.PropKey("caller")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Getter(at(8), callerKey); ok {
		t.Error("a sloppy function's caller answered")
	}
	must(t)(r.RunString(`Object.defineProperty(objs[7], "x", { get: g2, configurable: true })`))
	if g, ok := r.Getter(at(0), k); !ok || !g.SameObject(fn("g2")) {
		t.Errorf("getter after the redefinition: %v %v", g, ok)
	}
	must(t)(r.RunString(`Object.defineProperty(objs[7], "x", { value: 5 })`))
	if _, ok := r.Getter(at(0), k); ok {
		t.Error("answered for a data property")
	}
	if n, _ := must(t)(r.RunString(`calls`)).Raw().Number(); n != 0 {
		t.Errorf("%v calls", n)
	}
}

// A fast constructor's variant answers its calls from machine code and its RawFunc its constructs,
// a job the variant queues runs with its argument as the RawFunc's does, the frames a raw body enters
// show in the stack traces of the calls it makes in them, and its end leaves the frames it did not,
// returning or throwing.
func TestFastConstructorJobsAndFrames(t *testing.T) {
	r := newRT(t)
	job := must(t)(r.RunString(`globalThis.seen = []; (function (x) { seen.push(x) })`))
	fast := 0
	mk := must(t)(r.NewFastConstructor("mk", func(c FastCall) (Raw, bool) {
		x, ok := c.Arg(0).Number()
		if !ok || !r.TryQueueJobWith(job, c.Arg(0)) {
			return Raw{}, false
		}
		fast++
		return NumberRaw(2 * x), true
	}, func(c RawCall) (Raw, error) {
		if !c.NewTarget().IsUndefined() {
			return Raw{}, nil
		}
		if err := r.QueueJobWith(job, c.Lend(c.Arg(0))); err != nil {
			return Raw{}, err
		}
		x, err := c.ToNumber(c.Arg(0))
		return NumberRaw(2 * x), err
	}))
	outer, inner := r.FrameSite("outer", "lib.js", 3, 4), r.FrameSite("inner", "lib.js", 5, 6)
	framed := must(t)(r.NewRawFunction("framed", func(c RawCall) (Raw, error) {
		c.EnterFrame(outer, Raw{})
		c.EnterFrame(inner, Raw{})
		res, err := c.Call(c.Arg(0), Raw{})
		if err != nil || c.ToBoolean(c.Arg(1)) {
			return res, err
		}
		c.LeaveFrame()
		c.LeaveFrame()
		return res, nil
	}))
	if err := r.Set("mk", mk); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("framed", framed); err != nil {
		t.Fatal(err)
	}
	got := must(t)(r.RunString(`function sum() { let s = 0; for (let i = 0; i < 100; i++) s += mk(i); return s }
		const out = [sum(), typeof new mk(1), typeof mk.prototype];
		const depth = () => new Error().stack.split("\n").length, d = depth();
		const st = () => { const s = new Error().stack, i = s.indexOf("at inner (lib.js:5:6)"); return i > 0 && i < s.indexOf("at outer (lib.js:3:4)") };
		out.push(framed(st, false), framed(st, true), depth() === d);
		try { framed(() => { throw new Error("x") }, false) } catch (e) { out.push(e.message) }
		out.push(depth() === d);
		out.join("|")`)).String()
	if want := "9900|object|object|true|true|true|x|true"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := must(t)(r.RunString(`seen.length + ":" + seen.every((x, i) => x === i)`)).String(); got != "100:true" {
		t.Errorf("jobs: %s", got)
	}
	if fast == 0 {
		t.Error("the fast variant answered no call")
	}
}

// Raw's kind predicates answer as V8's Value::IsNull, IsBoolean and IsTrue do, and Runtime.IsArray
// as Array.isArray does wherever it can answer without running or throwing: a proxy it leaves to
// the caller.
func TestRawKinds(t *testing.T) {
	r := newRT(t)
	type kinds struct{ null, boolean, isTrue, array, ok bool }
	cases := map[string]kinds{
		`null`:                           {null: true, ok: true},
		`undefined`:                      {ok: true},
		`true`:                           {boolean: true, isTrue: true, ok: true},
		`false`:                          {boolean: true, ok: true},
		`Object(true)`:                   {ok: true},
		`1`:                              {ok: true},
		`"true"`:                         {ok: true},
		`Symbol()`:                       {ok: true},
		`({})`:                           {ok: true},
		`(function () {})`:               {ok: true},
		`[]`:                             {array: true, ok: true},
		`Array.prototype`:                {array: true, ok: true},
		`new (class extends Array {})()`: {array: true, ok: true},
		`({ length: 0 })`:                {ok: true},
		`new Proxy([], {})`:              {},
		`new Proxy({}, {})`:              {},
		`(() => { const p = Proxy.revocable([], {}); p.revoke(); return p.proxy; })()`: {},
	}
	for src, want := range cases {
		x := must(t)(r.RunString(src)).Raw()
		is, ok := r.IsArray(x)
		if got := (kinds{x.IsNull(), x.IsBoolean(), x.IsTrue(), is, ok}); got != want {
			t.Errorf("%s: got %+v, want %+v", src, got, want)
		}
	}
	if x := (Raw{}); x.IsNull() || x.IsBoolean() || x.IsTrue() {
		t.Error("the zero Raw is undefined")
	}
	if is, ok := r.IsArray(Raw{}); is || !ok {
		t.Errorf("IsArray(Raw{}) = %v, %v", is, ok)
	}
}

// HasOwnProperty answers where hasOwnProperty runs no code, as it does, and leaves the rest (ok
// false) without running a getter or a trap.
func TestRawHasOwnProperty(t *testing.T) {
	r := newRT(t)
	must(t)(r.RunString(`var sym = Symbol("s"), touched = 0;
		var plain = { a: 1, [sym]: 2 };
		var acc = { get g() { touched++; return 1; } };
		var arr = [1, 2];
		function fn() {}
		class C { #p = 1; m() {} }
		var inst = new C();
		var proxy = new Proxy({ a: 1 }, { getOwnPropertyDescriptor() { touched++; } });
		var keyObj = { toString() { touched++; return "a"; } };`))
	type res struct{ has, ok bool }
	cases := []struct {
		o, key string
		want   res
	}{
		{"plain", `"a"`, res{true, true}},
		{"plain", `"b"`, res{false, true}},
		{"plain", `"toString"`, res{false, true}},
		{"plain", "sym", res{true, true}},
		{"plain", `Symbol("s")`, res{false, true}},
		{"acc", `"g"`, res{true, true}},
		{"arr", `"length"`, res{true, true}},
		{"arr", `"0"`, res{}},
		{"fn", `"name"`, res{true, true}},
		{"fn", `"prototype"`, res{true, true}},
		{"inst", `"m"`, res{false, true}},
		{"C.prototype", `"m"`, res{true, true}},
		{"proxy", `"a"`, res{}},
		{"plain", "1", res{}},
		{"plain", "keyObj", res{}},
		{"1", `"a"`, res{}},
		{`"ab"`, `"length"`, res{}},
		{"undefined", `"a"`, res{}},
	}
	for _, c := range cases {
		o := must(t)(r.RunString(c.o)).Raw()
		k := must(t)(r.RunString(c.key)).Raw()
		has, ok := r.HasOwnProperty(o, k)
		if got := (res{has, ok}); got != c.want {
			t.Errorf("%s, %s: got %+v, want %+v", c.o, c.key, got, c.want)
		}
		if !ok {
			continue
		}
		js := must(t)(r.RunString("Object.prototype.hasOwnProperty.call(" + c.o + ", " + c.key + ")")).ToBoolean()
		if js != has {
			t.Errorf("%s, %s: %v, JS says %v", c.o, c.key, has, js)
		}
	}
	if n, _ := must(t)(r.RunString("touched")).ToInteger(); n != 0 {
		t.Errorf("ran code %d times", n)
	}
}

func TestRawPropertyIsEnumerable(t *testing.T) {
	r := newRT(t)
	must(t)(r.RunString(`var sym = Symbol("s"), hidden = Symbol("h"), touched = 0;
		var plain = { a: 1, [sym]: 2 };
		Object.defineProperty(plain, "b", { value: 1, enumerable: false });
		Object.defineProperty(plain, hidden, { value: 1, enumerable: false });
		var acc = { get g() { touched++; return 1; } };
		var arr = [1, , 3];
		var sparse = []; sparse[1e6] = 1;
		var str = new String("ab");
		var ta = new Uint8Array(2);
		function fn() {}
		var proxy = new Proxy({ a: 1 }, { getOwnPropertyDescriptor() { touched++; } });`))
	type res struct{ is, ok bool }
	cases := []struct {
		o, key string
		want   res
	}{
		{"plain", `"a"`, res{true, true}},
		{"plain", `"b"`, res{false, true}},
		{"plain", `"c"`, res{false, true}},
		{"plain", `"toString"`, res{false, true}},
		{"plain", "sym", res{true, true}},
		{"plain", "hidden", res{false, true}},
		{"acc", `"g"`, res{true, true}},
		{"arr", `"0"`, res{true, true}},
		{"arr", `"1"`, res{false, true}},
		{"arr", `"length"`, res{false, true}},
		{"sparse", `"1000000"`, res{true, true}},
		{"str", `"0"`, res{true, true}},
		{"str", `"length"`, res{false, true}},
		{"ta", `"1"`, res{true, true}},
		{"ta", `"2"`, res{false, true}},
		{"ta", `"-0"`, res{false, true}},
		{"fn", `"name"`, res{false, true}},
		{"fn", `"prototype"`, res{false, true}},
		{"proxy", `"a"`, res{}},
		{"plain", "1", res{}},
		{"1", `"a"`, res{}},
	}
	for _, c := range cases {
		o := must(t)(r.RunString(c.o)).Raw()
		k := must(t)(r.RunString(c.key)).Raw()
		is, ok := r.PropertyIsEnumerable(o, k)
		if got := (res{is, ok}); got != c.want {
			t.Errorf("%s, %s: got %+v, want %+v", c.o, c.key, got, c.want)
		}
		if !ok {
			continue
		}
		js := must(t)(r.RunString("Object.prototype.propertyIsEnumerable.call(" + c.o + ", " + c.key + ")")).ToBoolean()
		if js != is {
			t.Errorf("%s, %s: %v, JS says %v", c.o, c.key, is, js)
		}
	}
	if n, _ := must(t)(r.RunString("touched")).ToInteger(); n != 0 {
		t.Errorf("ran code %d times", n)
	}
}

func TestRawObjectProtoToString(t *testing.T) {
	r := newRT(t)
	must(t)(r.RunString(`var touched = 0;
		var tagged = { [Symbol.toStringTag]: "T" };
		var numTag = { [Symbol.toStringTag]: 1 };
		var getterTag = { get [Symbol.toStringTag]() { touched++; return "G"; } };
		class Static { static get [Symbol.toStringTag]() { touched++; return "S"; } }
		var inherits = Object.create(tagged);
		var proxy = new Proxy({}, { get() { touched++; } });
		var behindProxy = Object.create(proxy);
		var args = (function () { return arguments; })(1);
		var err = new TypeError("x");
		class MyErr extends Error {}
		var noProto = Object.create(null);
		var fakeDate = Object.create(Date.prototype);
		var protoless = Object.setPrototypeOf([1], null);
		function* gen() {}`))
	cases := []struct {
		o  string
		ok bool
	}{
		{"({})", true}, {"[]", true}, {"protoless", true}, {"args", true}, {"(function () {})", true},
		{"(async () => {})", true}, {"gen", true}, {"gen()", true}, {"(class {})", true}, {"err", true},
		{"new MyErr()", true}, {"new Date(0)", true}, {"fakeDate", true}, {"/x/g", true},
		{"new Boolean(false)", true}, {"new Number(1)", true}, {"new String('s')", true},
		{"Object(Symbol())", true}, {"Object(1n)", true}, {"new Map()", true}, {"new Set()", true},
		{"new WeakMap()", true}, {"Promise.resolve()", true}, {"new ArrayBuffer(1)", true},
		{"new DataView(new ArrayBuffer(1))", true}, {"JSON", true}, {"Math", true}, {"globalThis", true},
		{"tagged", true}, {"numTag", true}, {"inherits", true}, {"noProto", true},
		{"new Uint8Array(1)", false}, {"getterTag", false}, {"Static", false}, {"proxy", false},
		{"behindProxy", false}, {"1", false}, {"'s'", false}, {"undefined", false},
	}
	for _, c := range cases {
		v := must(t)(r.RunString(c.o))
		s, ok := r.ObjectProtoToString(v.Raw())
		if ok != c.ok {
			t.Errorf("%s: ok %v, want %v", c.o, ok, c.ok)
		}
		if !ok {
			continue
		}
		must(t)(r.RunString("var v = " + c.o))
		if js := must(t)(r.RunString("Object.prototype.toString.call(v)")).String(); js != s {
			t.Errorf("%s: %q, JS says %q", c.o, s, js)
		}
	}
	if n, _ := must(t)(r.RunString("touched")).ToInteger(); n != 0 {
		t.Errorf("ran code %d times", n)
	}
}

func TestRawOwnData(t *testing.T) {
	r := newRT(t)
	must(t)(r.RunString(`var sym = Symbol("s"), touched = 0;
		var plain = Object.freeze({ a: 1, [sym]: "s", 3: "three" });
		var acc = { get g() { touched++; return 1; } };
		var child = Object.create(plain);
		var arr = [1];
		function fn() {}
		var str = new String("ab");
		var proxy = new Proxy({ a: 1 }, { get() { touched++; }, getOwnPropertyDescriptor() { touched++; } });
		var globalVar = 7;`))
	cases := []struct {
		o, key string
		want   string // the value's String, "" when ok is false
	}{
		{"plain", `"a"`, "1"},
		{"plain", "sym", "s"},
		{"plain", `"3"`, ""},
		{"plain", `"b"`, ""},
		{"acc", `"g"`, ""},
		{"child", `"a"`, ""},
		{"arr", `"0"`, ""},
		{"arr", `"length"`, ""},
		{"fn", `"name"`, "fn"},
		{"str", `"length"`, ""},
		{"proxy", `"a"`, ""},
		{"globalThis", `"globalVar"`, "7"},
		{"1", `"a"`, ""},
		{"plain", "1", ""},
	}
	for _, c := range cases {
		o := must(t)(r.RunString(c.o)).Raw()
		k := must(t)(r.RunString(c.key)).Raw()
		v, ok := r.OwnData(o, k)
		got := ""
		if ok {
			got = must(t)(r.Call(must(t)(r.Get("String")), Value{}, v)).String()
		}
		if got != c.want {
			t.Errorf("%s[%s]: got %q (ok %v), want %q", c.o, c.key, got, ok, c.want)
		}
	}
	if n, _ := must(t)(r.RunString("touched")).ToInteger(); n != 0 {
		t.Errorf("ran code %d times", n)
	}
}
