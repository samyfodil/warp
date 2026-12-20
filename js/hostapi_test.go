package js

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
)

func TestPrivate(t *testing.T) {
	r := newRT(t)
	a, b := NewPrivate("k"), NewPrivate("k")
	o := must(t)(r.NewObject())
	if o.HasPrivate(a) {
		t.Fatal("fresh object has a private value")
	}
	if err := o.SetPrivate(a, must(t)(r.ToValue("A"))); err != nil {
		t.Fatal(err)
	}
	if err := o.SetPrivate(b, must(t)(r.ToValue("B"))); err != nil {
		t.Fatal(err)
	}
	if got := must(t)(o.GetPrivate(a)).String(); got != "A" {
		t.Fatalf("a = %q", got)
	}
	if got := must(t)(o.GetPrivate(b)).String(); got != "B" {
		t.Fatalf("keys with one name share a value: b = %q", got)
	}
	if err := r.Set("o", o); err != nil {
		t.Fatal(err)
	}
	v := must(t)(r.RunString(`[Reflect.ownKeys(o).length, JSON.stringify(Object.getOwnPropertyDescriptors(o)),
		(() => { let seen = 0; Reflect.ownKeys(new Proxy(o, { ownKeys(t) { seen++; return Reflect.ownKeys(t); } })); return seen; })()].join()`))
	if v.String() != "0,{},1" {
		t.Fatalf("a private value shows: %s", v)
	}
	if err := must(t)(r.ToValue(1)).SetPrivate(a, o); err == nil {
		t.Fatal("SetPrivate on a primitive succeeded")
	}

	// A key is interned on its first use, as V8 makes a Private once per isolate: a read after that
	// allocates nothing. Ablate: intern the key on every call; each read builds its name, on the heap
	// for one longer than the 32 bytes Go concatenates on the stack.
	n := NewPrivate("a private key named past thirty-two bytes")
	if err := o.SetPrivate(n, must(t)(r.ToValue(7))); err != nil {
		t.Fatal(err)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		if f, err := must(t)(o.GetPrivate(n)).ToNumber(); err != nil || f != 7 || !o.HasPrivate(n) {
			t.Fatalf("count = %v, %v", f, err)
		}
	}); allocs != 0 {
		t.Fatalf("a private read allocates %v times", allocs)
	}
}

func TestPromiseResolverAndThen(t *testing.T) {
	r := newRT(t)
	if _, err := r.RunString(`Promise.prototype.then = function () { throw new Error("patched"); }`); err != nil {
		t.Fatal(err)
	}
	p := must(t)(r.NewPendingPromise())
	var got []string
	record := func(tag string) Value {
		return must(t)(r.NewFunction(tag, func(c FunctionCall) (Value, error) {
			got = append(got, tag+":"+c.Argument(0).String())
			return Value{}, nil
		}))
	}
	d, err := r.PromiseThen(p, record("ok"), record("err"))
	if err != nil {
		t.Fatal(err)
	}
	if st, _, ok, _ := r.PromiseState(d); !ok || st != PromisePending {
		t.Fatal("PromiseThen did not return a pending promise")
	}
	if err := r.ResolvePromise(p, must(t)(r.ToValue("x"))); err != nil {
		t.Fatal(err)
	}
	if err := r.RejectPromise(p, must(t)(r.ToValue("late"))); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "ok:x" {
		t.Fatalf("reactions %v, want [ok:x]", got)
	}
	q := must(t)(r.NewPendingPromise())
	recs := recordRejects(t, r)
	r.MarkPromiseHandled(q)
	if err := r.RejectPromise(q, must(t)(r.ToValue("no one listens"))); err != nil {
		t.Fatal(err)
	}
	if len(*recs) != 0 {
		t.Fatalf("a handled rejection was reported: %v", *recs)
	}
	if err := r.ResolvePromise(must(t)(r.NewObject()), Value{}); err == nil {
		t.Fatal("ResolvePromise on a non-promise succeeded")
	}
}

func TestBind(t *testing.T) {
	r := newRT(t)
	f := must(t)(r.NewFunction("f", func(c FunctionCall) (Value, error) {
		s := ""
		for _, a := range c.Arguments {
			s += a.String() + ";"
		}
		return r.ToValue(s)
	}))
	g := must(t)(r.Bind(f, 1, must(t)(r.ToValue("state"))))
	if got := must(t)(g.Call(Value{}, must(t)(r.ToValue("arg")))).String(); got != "state;arg;" {
		t.Fatalf("bound call: %q", got)
	}
	if err := r.Set("g", g); err != nil {
		t.Fatal(err)
	}
	if got := must(t)(r.RunString(`[g.length, JSON.stringify(g.name)].join()`)).String(); got != `1,""` {
		t.Fatalf("length/name: %s", got)
	}
}

func TestValueToString(t *testing.T) {
	r := newRT(t)
	o := must(t)(r.RunString(`({ toString() { return "custom"; }, valueOf() { return 42; } })`))
	if s, err := o.ToString(); err != nil || s != "custom" {
		t.Fatalf("ToString = %q, %v", s, err)
	}
	sym := must(t)(r.RunString(`Symbol("s")`))
	var ex *Exception
	if _, err := sym.ToString(); !errors.As(err, &ex) {
		t.Fatalf("ToString(symbol) = %v, want a TypeError throw", err)
	}
	thrower := must(t)(r.RunString(`({ toString() { throw new RangeError("no"); } })`))
	if _, err := thrower.ToString(); !errors.As(err, &ex) {
		t.Fatalf("a throwing toString: %v", err)
	}
}

// TestHostObjectsReleasedInOneCall: a host constructor called many times inside a single outer call
// (with every Value it made dropped) leaves no pins once the Go collector has run, and its objects
// and host data are reclaimed. The objects a minor collection found pinned are old: a full
// collection frees them.
func TestHostObjectsReleasedInOneCall(t *testing.T) {
	r := newRT(t)
	type data struct{ n int }
	key := NewPrivate("state")
	ctor := must(t)(r.NewConstructor("C", func(c FunctionCall) (Value, error) {
		state, err := r.NewObject()
		if err != nil {
			return Value{}, err
		}
		if err := c.This.SetPrivate(key, state); err != nil {
			return Value{}, err
		}
		p, err := r.NewPendingPromise()
		if err != nil {
			return Value{}, err
		}
		if err := r.ResolvePromise(p, state); err != nil {
			return Value{}, err
		}
		d, err := r.PromiseThen(p, Value{}, Value{})
		if err != nil {
			return Value{}, err
		}
		r.MarkPromiseHandled(d)
		return Value{}, r.SetHostData(c.This, &data{})
	}))
	if err := r.Set("C", ctor); err != nil {
		t.Fatal(err)
	}
	const n = 20000
	if _, err := r.RunString(`(async () => { for (let i = 0; i < 20000; i++) { new C(); if (i % 100 === 0) await null; } })()`); err != nil {
		t.Fatal(err)
	}
	r.goGC()
	r.sweepPins()
	if live := r.nextSlot - len(r.freeSlots); live > 200 {
		t.Fatalf("%d pins live after %d host constructions", live, n)
	}
	for i := 0; i < 3; i++ { // churn: the collections find the objects dead
		if _, err := r.RunString(`{ let s = 0; for (let i = 0; i < 200000; i++) s += ({ a: "x" + i }).a.length }`); err != nil {
			t.Fatal(err)
		}
		r.ReduceMemory()
	}
	if left := r.hostDataLive(); left > 100 {
		t.Fatalf("%d host data entries left of %d", left, n)
	}
}

// TestFinalizationRegistryManyCleanups: every one of many collected records gets its callback, and
// unregister cancels a record already collected whose cleanup has not run. A target a minor
// collection found live (in a register) is old, and only a full collection frees it.
func TestFinalizationRegistryManyCleanups(t *testing.T) {
	r := newRT(t)
	v := must(t)(r.RunString(`
		var calls = 0, keptToken = {};
		var reg = new FinalizationRegistry((held) => { calls++; if (held === "first") reg.unregister(keptToken); });
		reg.register({}, "first");
		reg.register({}, "canceled", keptToken);
		for (let i = 0; i < 50000; i++) reg.register({}, i);
		"ok"`))
	if v.String() != "ok" {
		t.Fatal(v)
	}
	for i := 0; i < 20 && must(t)(r.RunString(`calls`)).String() != "50001"; i++ {
		if _, err := r.RunString(`{ let s = 0; for (let i = 0; i < 200000; i++) s += ({ a: "x" + i }).a.length }`); err != nil {
			t.Fatal(err)
		}
		r.ReduceMemory()
	}
	got := must(t)(r.RunString(`calls`)).String()
	if got != "50001" {
		t.Fatalf("%s cleanups, want 50001: the canceled record must not run", got)
	}
}

// Has is the in operator: own and inherited keys, symbols, a proxy's has trap, and the TypeError on
// a primitive.
func TestHas(t *testing.T) {
	r := newRT(t)
	o := must(t)(r.RunString(`var s = Symbol("s"); var trapped = []; ({a: 1, [s]: 2, __proto__: new Proxy({}, {has(t, k) { trapped.push(String(k)); return k === "p"; }})})`))
	sym := must(t)(r.RunString(`s`))
	for _, c := range []struct {
		key  any
		want bool
	}{{"a", true}, {sym, true}, {"p", true}, {"q", false}} {
		got, err := o.Has(c.key)
		if err != nil || got != c.want {
			t.Errorf("Has(%v) = %v, %v", c.key, got, err)
		}
	}
	if got := must(t)(r.RunString(`trapped.join()`)).String(); got != "p,q" {
		t.Errorf("has trap saw %q", got)
	}
	_, err := must(t)(r.ToValue(1)).Has("name")
	if err == nil || !strings.Contains(err.Error(), "Cannot use 'in' operator to search for 'name' in 1") {
		t.Errorf("Has on a number: %v", err)
	}
}

// A host function owns length and then name, as V8's do; NewMethod's is no constructor.
func TestNewMethod(t *testing.T) {
	r := newRT(t)
	ret := func(c FunctionCall) (Value, error) { return r.ToValue("called") }
	if err := r.Set("f", must(t)(r.NewFunction("f", ret))); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("m", must(t)(r.NewMethod("m", 2, ret))); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("anon", must(t)(r.NewMethod("", 0, ret))); err != nil {
		t.Fatal(err)
	}
	got := must(t)(r.RunString(`[Object.getOwnPropertyNames(f), f.length, typeof new f(),
		Object.getOwnPropertyNames(m), m.length, m.name, m(), 'prototype' in m,
		(() => { try { new m(); return "constructed"; } catch (e) { return e.constructor.name; } })(),
		JSON.stringify(Object.getOwnPropertyDescriptor(m, "length")), Object.getOwnPropertyNames(anon), JSON.stringify(anon.name)].join(" ")`)).String()
	want := `length,name 0 object length,name 2 m called false TypeError {"value":2,"writable":false,"enumerable":false,"configurable":true} length,name ""`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// IsArrayBufferView is ArrayBuffer.isView, as it was when the runtime was made.
func TestIsArrayBufferView(t *testing.T) {
	r := newRT(t)
	vals := must(t)(r.RunString(`ArrayBuffer.isView = () => true; [new Uint8Array(1), new DataView(new ArrayBuffer(1)), new ArrayBuffer(1), [], 1, null]`))
	var got []bool
	for i := 0; i < 6; i++ {
		got = append(got, must(t)(vals.Get(strconv.Itoa(i))).IsArrayBufferView())
	}
	if fmt.Sprint(got) != "[true true false false false false]" {
		t.Fatalf("got %v", got)
	}
}

// Bytes covers a DataView as it does a typed array: the bytes it views, aliased, and nothing once its
// buffer is detached.
func TestBytesDataView(t *testing.T) {
	r := newRT(t)
	dv := must(t)(r.RunString(`var ab = new ArrayBuffer(8); new Uint8Array(ab).set([1, 2, 3, 4, 5, 6, 7, 8]); new DataView(ab, 2, 3)`))
	b, ok := r.Bytes(dv)
	if !ok || fmt.Sprint(b) != "[3 4 5]" {
		t.Fatalf("got %v %v", b, ok)
	}
	b[0] = 9
	if got := must(t)(r.RunString(`new Uint8Array(ab)[2]`)).String(); got != "9" {
		t.Fatalf("write through the view: %s", got)
	}
	tracking := must(t)(r.RunString(`var rab = new ArrayBuffer(4, {maxByteLength: 8}); var t = new DataView(rab, 1); rab.resize(6); t`))
	if b, ok := r.Bytes(tracking); !ok || len(b) != 5 {
		t.Fatalf("length-tracking view: %v %v", b, ok)
	}
	must(t)(r.RunString(`ab.transfer()`))
	if _, ok := r.Bytes(dv); ok {
		t.Fatal("a view of a detached buffer has bytes")
	}
}

// A Value Go keeps from a host call stays pinned through collections while the Values made beside it
// in the same pin batch are released: stored objects keep their contents across thousands of calls
// that churn the arena, and the dropped ones do not fill it.
func TestPinBatchesKeepStoredValues(t *testing.T) {
	r := newRT(t, WithMemoryLimit(64<<20))
	var kept []Value
	if err := r.Set("make", Func(func(c FunctionCall) (Value, error) {
		n, _ := c.Argument(0).ToInteger()
		for i := 0; i < 40; i++ {
			o, err := r.NewObject()
			if err != nil {
				return Value{}, err
			}
			if err := o.Set("tag", fmt.Sprintf("%d-%d", n, i)); err != nil {
				return Value{}, err
			}
			if i == 13 && n%5 == 0 {
				kept = append(kept, o)
			}
		}
		return Value{}, nil
	})); err != nil {
		t.Fatal(err)
	}
	for round := 0; round < 4; round++ {
		if _, err := r.RunString(`for (let i = 0; i < 3000; i++) { make(i); ({ pad: "x".repeat(64) + i }); }`); err != nil {
			t.Fatal(err)
		}
		r.goGC()
		if _, err := r.RunString(`{ let s = 0; for (let i = 0; i < 100000; i++) s += ({ a: "y" + i }).a.length }`); err != nil {
			t.Fatal(err)
		}
	}
	for i, o := range kept {
		tag, err := o.Get("tag")
		if err != nil {
			t.Fatal(err)
		}
		if want := fmt.Sprintf("%d-13", (i%600)*5); tag.String() != want {
			t.Fatalf("kept[%d].tag = %q, want %q", i, tag.String(), want)
		}
	}
	if len(kept) != 4*600 {
		t.Fatalf("kept %d", len(kept))
	}
}

// TestKeptValueDoesNotKeepBatchMates: host data that keeps a Value made beside its object, in the same
// pin batch, does not keep the object alive: the object is collected, its host data released, and with
// it the kept Value. A batch kept by one Value holding the rest would make each such object a cycle
// through Go that no collection breaks. The pins made the objects old: a full collection frees them.
//
// Ablate: never split in sweepBatch — every object and its host data stay.
func TestKeptValueDoesNotKeepBatchMates(t *testing.T) {
	r := newRT(t)
	type data struct{ kept Value }
	ctor := must(t)(r.NewConstructor("C", func(c FunctionCall) (Value, error) {
		o, err := r.NewObject()
		if err != nil {
			return Value{}, err
		}
		return Value{}, r.SetHostData(c.This, &data{o})
	}))
	if err := r.Set("C", ctor); err != nil {
		t.Fatal(err)
	}
	const n = 5000
	if _, err := r.RunString(`for (let i = 0; i < 5000; i++) new C()`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 6; i++ {
		r.goGC()
		if _, err := r.RunString(`{ let s = 0; for (let i = 0; i < 200000; i++) s += ({ a: "x" + i }).a.length }`); err != nil {
			t.Fatal(err)
		}
		r.ReduceMemory()
	}
	if left := r.hostDataLive(); left > n/10 {
		t.Fatalf("%d host data entries left of %d", left, n)
	}
	if live := r.nextSlot - len(r.freeSlots); live > n/10 {
		t.Fatalf("%d pins live of %d objects' kept Values", live, n)
	}
}

// QueryObjects lists what it finds in heap order, as V8's walk of its heap does, not in the order
// roots happen to reach the objects.
func TestQueryObjectsHeapOrder(t *testing.T) {
	r := newRT(t)
	if _, err := r.RunString(`var held = {}; class T { constructor(n) { this.n = n; } } var made = [new T(1), new T(2), new T(3)]; held.c = made[2]; held.b = made[1]; held.a = made[0]; made = null;`); err != nil {
		t.Fatal(err)
	}
	proto := must(t)(r.RunString(`T.prototype`))
	found, err := r.QueryObjects(proto)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, o := range found {
		got = append(got, must(t)(o.Get("n")).String())
	}
	if fmt.Sprint(got) != "[1 2 3]" {
		t.Fatalf("got %v", got)
	}
}

func TestSetIntegrityLevel(t *testing.T) {
	r := newRT(t)
	frozen := must(t)(r.RunString(`({ a: 1, get g() { return 2; } })`))
	sealed := must(t)(r.RunString(`({ a: 1 })`))
	if err := frozen.SetIntegrityLevel(true); err != nil {
		t.Fatal(err)
	}
	if err := sealed.SetIntegrityLevel(false); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("f", frozen); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("s", sealed); err != nil {
		t.Fatal(err)
	}
	v := must(t)(r.RunString(`[Object.isFrozen(f), Object.isSealed(s), Object.isFrozen(s), (s.a = 3, s.a)].join()`))
	if v.String() != "true,true,false,3" {
		t.Fatalf("got %s", v)
	}
	n := must(t)(r.ToValue(5))
	if err := n.SetIntegrityLevel(true); err != nil {
		t.Fatalf("a primitive: %v", err)
	}
	ns := must(t)(r.RunString(`new Proxy({}, { preventExtensions() { throw new RangeError("no"); } })`))
	if err := ns.SetIntegrityLevel(true); err == nil || !strings.Contains(err.Error(), "RangeError: no") {
		t.Fatalf("a throwing trap: %v", err)
	}
}

// Neither the embedding's own state nor an object's host data shows to a script: no key on
// globalThis, none on a host object, and a frozen object still takes host data.
func TestEmbeddingStateInvisible(t *testing.T) {
	r := newRT(t)
	o := must(t)(r.NewObject())
	if err := r.SetHostData(o, 7); err != nil {
		t.Fatal(err)
	}
	frozen := must(t)(r.RunString(`Object.freeze({ a: 1 })`))
	if err := r.SetHostData(frozen, 8); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("o", o); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("f", frozen); err != nil {
		t.Fatal(err)
	}
	got := must(t)(r.RunString(`[Reflect.ownKeys(o).length, Reflect.ownKeys(f).map(String).join(),
		Object.getOwnPropertySymbols(globalThis).map(String).join()].join("|")`)).String()
	if got != "0|a|" {
		t.Errorf("got %s", got)
	}
	if d, ok := r.HostData(o); !ok || d != 7 {
		t.Errorf("host data %v %v", d, ok)
	}
	if d, ok := r.HostData(frozen); !ok || d != 8 {
		t.Errorf("frozen host data %v %v", d, ok)
	}
}

// The Value property operations are the script operations they name, with V8's errors: a strict
// write, the in operator, a strict delete, a define, and the prototype calls (node 23.11 gives each
// message), and a proxy's traps run.
func TestValuePropertyOperations(t *testing.T) {
	r := newRT(t)
	msg := func(err error) string {
		var ex *Exception
		if !errors.As(err, &ex) {
			return fmt.Sprint(err)
		}
		m := must(t)(ex.Value().Get("message")).String()
		return must(t)(ex.Value().Get("name")).String() + ": " + m
	}
	frozen := must(t)(r.RunString(`Object.freeze({ a: 1 })`))
	a := must(t)(r.ToValue("a"))
	if got := msg(frozen.SetKey(a, 2)); got != "TypeError: Cannot assign to read only property 'a' of object '#<Object>'" {
		t.Errorf("frozen write: %s", got)
	}
	str := must(t)(r.ToValue("abc"))
	if got := msg(str.SetKey(must(t)(r.ToValue("x")), 1)); got != "TypeError: Cannot create property 'x' on string 'abc'" {
		t.Errorf("primitive write: %s", got)
	}
	five := must(t)(r.ToValue(5))
	if _, err := five.Has("x"); msg(err) != "TypeError: Cannot use 'in' operator to search for 'x' in 5" {
		t.Errorf("in on a primitive: %s", msg(err))
	}
	if got := msg(frozen.Delete("a")); got != "TypeError: Cannot delete property 'a' of #<Object>" {
		t.Errorf("strict delete: %s", got)
	}
	if got := msg(frozen.DefineDataProperty("b", five, true, true, true)); got != "TypeError: Cannot define property b, object is not extensible" {
		t.Errorf("define: %s", got)
	}
	if p := must(t)(five.Prototype()); !p.SameAs(must(t)(r.RunString(`Number.prototype`))) {
		t.Error("a primitive's prototype is not its wrapper's")
	}
	if got := msg(must(t)(r.RunString(`Object.preventExtensions({})`)).SetPrototype(must(t)(r.NewObject()))); got != "TypeError: #<Object> is not extensible" {
		t.Errorf("setPrototypeOf: %s", got)
	}
	px := must(t)(r.RunString(`globalThis.log = []; new Proxy({}, { get(t, k) { log.push("get " + String(k)); return 1; },
		has(t, k) { log.push("has " + String(k)); return true; }, set(t, k, v) { log.push("set " + String(k)); return true; },
		deleteProperty(t, k) { log.push("delete " + String(k)); return true; }, ownKeys() { log.push("ownKeys"); return []; } })`))
	sym := must(t)(r.RunString(`Symbol("s")`))
	must(t)(px.GetKey(sym))
	if _, err := px.Has("h"); err != nil {
		t.Fatal(err)
	}
	if err := px.SetKey(a, 1); err != nil {
		t.Fatal(err)
	}
	if err := px.Delete("d"); err != nil {
		t.Fatal(err)
	}
	if _, err := px.Keys(); err != nil {
		t.Fatal(err)
	}
	if got := must(t)(r.RunString(`log.join()`)).String(); got != "get Symbol(s),has h,set a,delete d,ownKeys" {
		t.Errorf("traps: %s", got)
	}
	ho := must(t)(r.NewHostObject(Value{}, 1))
	if p := must(t)(ho.Prototype()); !p.SameAs(must(t)(r.RunString(`Object.prototype`))) {
		t.Error("a host object with no prototype given does not inherit from Object.prototype")
	}
}

// IsNativeError, BoxedPrimitive, FunctionKind and IsSharedArrayBuffer answer by the internal slot, as
// V8's Value::IsX do, not by prototype or Symbol.toStringTag.
func TestValueKindPredicates(t *testing.T) {
	r := newRT(t)
	get := func(src string) Value { return must(t)(r.RunString(src)) }
	for src, want := range map[string]bool{`new TypeError("x")`: true, `Object.create(Error.prototype)`: false,
		`({ [Symbol.toStringTag]: "Error" })`: false, `class E extends Error {}; new E()`: true} {
		if got := r.IsNativeError(get(src)); got != want {
			t.Errorf("IsNativeError(%s) = %v", src, got)
		}
	}
	for src, want := range map[string]string{`new Number(1)`: "number", `Object(1n)`: "bigint", `Object(Symbol())`: "symbol",
		`new String("s")`: "string", `new Boolean(false)`: "boolean", `({ valueOf() { return 1 } })`: "", `1`: ""} {
		p, ok, err := r.BoxedPrimitive(get(src))
		if err != nil {
			t.Fatal(err)
		}
		if got := map[bool]string{true: p.TypeOf()}[ok]; got != want {
			t.Errorf("BoxedPrimitive(%s) = %q", src, got)
		}
	}
	for src, want := range map[string][2]bool{`(function* () {})`: {true, false}, `(async function () {})`: {false, true},
		`(async function* () {})`: {true, true}, `(function* () {}).bind(null)`: {false, false}, `(() => {})`: {false, false},
		`Object.setPrototypeOf(function () {}, Object.getPrototypeOf(function* () {}))`: {false, false}} {
		if g, a := r.FunctionKind(get(src)); g != want[0] || a != want[1] {
			t.Errorf("FunctionKind(%s) = %v %v", src, g, a)
		}
	}
	if !r.IsSharedArrayBuffer(get(`new SharedArrayBuffer(1)`)) || r.IsSharedArrayBuffer(get(`new ArrayBuffer(1)`)) {
		t.Error("IsSharedArrayBuffer")
	}
	for src, want := range map[string]string{`new Uint8Array(1)`: "Uint8Array", `new BigInt64Array(1)`: "BigInt64Array",
		`class U extends Float32Array {}; new U(1)`: "Float32Array", `new DataView(new ArrayBuffer(1))`: "",
		`({ [Symbol.toStringTag]: "Uint8Array" })`: ""} {
		if got := r.TypedArrayName(get(src)); got != want {
			t.Errorf("TypedArrayName(%s) = %q", src, got)
		}
	}
}

// A lazy data property is a data property to every script: its getter runs once, on the first read,
// reflection included; a write before then replaces it; another receiver's write makes its own.
func TestSetLazyDataProperty(t *testing.T) {
	r := newRT(t)
	o := must(t)(r.NewObject())
	calls := 0
	lazy := func(name string, enumerable bool) {
		if err := o.SetLazyDataProperty(name, func() (Value, error) { calls++; return r.ToValue(name + "!") }, enumerable); err != nil {
			t.Fatal(err)
		}
	}
	lazy("a", false)
	lazy("b", true)
	lazy("c", true)
	if err := o.SetLazyDataProperty("boom", func() (Value, error) { return Value{}, r.ThrowTypeError("no") }, true); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("o", o); err != nil {
		t.Fatal(err)
	}
	got := must(t)(r.RunString(`const d = Object.getOwnPropertyDescriptor(o, "a");
		const out = [JSON.stringify(d), Object.keys(o).join(), o.__lookupGetter__("b") === undefined];
		o.c = 3;
		const child = Object.create(o); child.b = "mine";
		out.push(o.c, o.b, child.b, Object.getOwnPropertyDescriptor(child, "b").enumerable, o.a);
		try { o.boom } catch (e) { out.push(e.message) }
		out.join("|")`)).String()
	if want := `{"value":"a!","writable":true,"enumerable":false,"configurable":true}|b,c,boom|true|3|b!|mine|true|a!|no`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if calls != 2 {
		t.Errorf("getters ran %d times, want 2 (a once, b once; c was written first)", calls)
	}
}

// A native data property (node's process.ppid, debugPort, title) is a data property to every script
// whose getter runs on every read and whose setter takes every write to the holder; without a setter
// a write makes it an ordinary data property; another receiver's write makes its own; a redefinition
// makes it an ordinary data property, writable as it reported.
func TestSetNativeDataProperty(t *testing.T) {
	r := newRT(t)
	o := must(t)(r.NewObject())
	n, port := 0, 9229
	if err := o.SetNativeDataProperty("count", func() (Value, error) { n++; return r.ToValue(n) }, nil, true); err != nil {
		t.Fatal(err)
	}
	set := func(v Value) error {
		p, err := v.ToInteger()
		port = int(p)
		return err
	}
	if err := o.SetNativeDataProperty("port", func() (Value, error) { return r.ToValue(port) }, set, true); err != nil {
		t.Fatal(err)
	}
	if err := o.SetNativeDataProperty("ro", func() (Value, error) { return r.ToValue("x") }, nil, false); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("o", o); err != nil {
		t.Fatal(err)
	}
	got := must(t)(r.RunString(`"use strict";
		const out = [o.count, o.count, JSON.stringify(Object.getOwnPropertyDescriptor(o, "port")), Object.keys(o).join(), o.__lookupGetter__("count") === undefined];
		o.port = "1234";
		const child = Object.create(o); child.port = 1;
		out.push(o.ro, o.port, child.port, Object.hasOwn(child, "port"));
		Object.defineProperty(o, "ro", { value: 7 });
		out.push(JSON.stringify(Object.getOwnPropertyDescriptor(o, "ro")));
		o.count = "plain"; out.push(o.count, o.count);
		out.join("|")`)).String()
	want := `1|2|{"value":9229,"writable":true,"enumerable":true,"configurable":true}|count,port|true|x|1234|1|true|{"value":7,"writable":true,"enumerable":false,"configurable":true}|plain|plain`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if port != 1234 {
		t.Errorf("the setter saw %d, want 1234", port)
	}
}

// A define of a native data property's attributes alone keeps it native, as V8 keeps an AccessorInfo
// (node's process.debugPort): its setter still takes the writes it allows. Read-only, a write to it or
// through an object inheriting it fails; non-configurable, it is redefined as a data property is.
// Freezing its holder makes it read-only, its getter still running on every read.
func TestNativeDataPropertyAttributes(t *testing.T) {
	r := newRT(t)
	o := must(t)(r.NewObject())
	port, n := 9229, 0
	set := func(v Value) error {
		p, err := v.ToInteger()
		if err != nil {
			return err
		}
		if p > 65535 {
			e := must(t)(r.NewError("RangeError", "out of range"))
			return r.Throw(e)
		}
		port = int(p)
		return nil
	}
	if err := o.SetNativeDataProperty("port", func() (Value, error) { return r.ToValue(port) }, set, true); err != nil {
		t.Fatal(err)
	}
	f := must(t)(r.NewObject())
	if err := f.SetNativeDataProperty("count", func() (Value, error) { n++; return r.ToValue(n) }, nil, true); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("o", o); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("f", f); err != nil {
		t.Fatal(err)
	}
	got := must(t)(r.RunString(`"use strict";
		const out = [], d = (o, k) => JSON.stringify(Object.getOwnPropertyDescriptor(o, k));
		const tryit = (fn) => { try { fn(); return "ok"; } catch (e) { return e.constructor.name + ": " + e.message; } };
		Object.defineProperty(o, "port", { enumerable: false });
		out.push(d(o, "port"), tryit(() => { o.port = 70000; }), o.port);
		Object.defineProperty(o, "port", { writable: false });
		out.push(d(o, "port"), tryit(() => { o.port = 4000; }), o.port);
		Object.defineProperty(o, "port", { writable: true });
		out.push(d(o, "port"), tryit(() => { o.port = 70000; }), tryit(() => { o.port = 4001; }), o.port);
		const child = Object.create(o);
		Object.defineProperty(o, "port", { writable: false, configurable: false });
		out.push(d(o, "port"), tryit(() => { child.port = 1; }), Object.hasOwn(child, "port"));
		out.push(tryit(() => Object.defineProperty(o, "port", { writable: true })), tryit(() => Object.defineProperty(o, "port", { enumerable: true })),
			tryit(() => Object.defineProperty(o, "port", { writable: false })));
		out.push(tryit(() => Object.defineProperty(o, "port", { value: 4001 })), tryit(() => Object.defineProperty(o, "port", { value: 5 })));
		Object.freeze(f);
		out.push(Object.isFrozen(f), d(f, "count"), f.count, f.count, tryit(() => { f.count = 0; }), tryit(() => { delete f.count; }), f.count);
		out.join("\n")`)).String()
	want := `{"value":9229,"writable":true,"enumerable":false,"configurable":true}
RangeError: out of range
9229
{"value":9229,"writable":false,"enumerable":false,"configurable":true}
TypeError: Cannot assign to read only property 'port' of object '#<Object>'
9229
{"value":9229,"writable":true,"enumerable":false,"configurable":true}
RangeError: out of range
ok
4001
{"value":4001,"writable":false,"enumerable":false,"configurable":false}
TypeError: Cannot assign to read only property 'port' of object '#<Object>'
false
TypeError: Cannot redefine property: port
TypeError: Cannot redefine property: port
ok
ok
TypeError: Cannot redefine property: port
true
{"value":1,"writable":false,"enumerable":true,"configurable":false}
2
3
TypeError: Cannot assign to read only property 'count' of object '#<Object>'
TypeError: Cannot delete property 'count' of #<Object>
4`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A lazy or native data property's callbacks run inside the operation that reads or writes the
// property: what they call in JS leaves the jobs the script queued before it for after the script, as
// a host function's calls do.
func TestDataPropertyCallbackJobs(t *testing.T) {
	r := newRT(t)
	o := must(t)(r.NewObject())
	inc := must(t)(r.RunString(`(x => x + 1)`))
	call := func() (Value, error) { return inc.Call(Value{}, must(t)(r.ToValue(1))) }
	if err := o.SetLazyDataProperty("lazy", call, true); err != nil {
		t.Fatal(err)
	}
	set := func(v Value) error {
		_, err := inc.Call(Value{}, v)
		return err
	}
	if err := o.SetNativeDataProperty("native", call, set, true); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("o", o); err != nil {
		t.Fatal(err)
	}
	must(t)(r.RunString(`globalThis.out = [];
		Promise.resolve().then(() => out.push("job 1"));
		out.push(o.lazy);
		Promise.resolve().then(() => out.push("job 2"));
		out.push(o.native);
		o.native = 5;
		out.push("end");`))
	if got, want := must(t)(r.RunString(`out.join()`)).String(), "2,2,end,job 1,job 2"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// OwnPropertyNames filters own keys by V8's PropertyFilter bits, skips indices on request, and asks a
// proxy's traps.
func TestOwnPropertyNames(t *testing.T) {
	r := newRT(t)
	o := must(t)(r.RunString(`const s = Symbol("s"); const o = [1, 2]; o.w = 1; o[s] = 2;
		Object.defineProperty(o, "ro", { value: 1, enumerable: true }); Object.defineProperty(o, "hidden", { value: 1, writable: true, configurable: true });
		Object.defineProperty(o, "acc", { get() {}, enumerable: true }); o["4294967295"] = 3; o`))
	names := func(v Value, f PropertyFilter, skip bool) string {
		ks, err := v.OwnPropertyNames(f, skip)
		if err != nil {
			t.Fatal(err)
		}
		var b []string
		for _, k := range ks {
			b = append(b, must(t)(r.Call(must(t)(r.Get("String")), Value{}, k)).String())
		}
		return strings.Join(b, ",")
	}
	for _, c := range []struct {
		f    PropertyFilter
		skip bool
		want string
	}{
		{0, false, "0,1,length,w,ro,hidden,acc,4294967295,Symbol(s)"},
		{0, true, "length,w,ro,hidden,acc,4294967295,Symbol(s)"},
		{OnlyEnumerable, true, "w,ro,acc,4294967295,Symbol(s)"},
		{OnlyWritable | SkipSymbols, true, "length,w,hidden,acc,4294967295"},
		{OnlyConfigurable | SkipStrings, true, "Symbol(s)"},
	} {
		if got := names(o, c.f, c.skip); got != c.want {
			t.Errorf("filter %d skip %v: got %s, want %s", c.f, c.skip, got, c.want)
		}
	}
	// An ordinary object answers from its entries' attributes: the same keys, its symbols after its
	// strings whatever order they came in.
	p := must(t)(r.RunString(`const p = { w: 1 }; p[s] = 2; p[5] = 0;
		Object.defineProperty(p, "ro", { value: 1, enumerable: true }); Object.defineProperty(p, "hidden", { value: 1, writable: true, configurable: true });
		Object.defineProperty(p, "acc", { get() {}, enumerable: true }); p["4294967295"] = 3; p`))
	for _, c := range []struct {
		f    PropertyFilter
		skip bool
		want string
	}{
		{0, false, "5,w,ro,hidden,acc,4294967295,Symbol(s)"},
		{0, true, "w,ro,hidden,acc,4294967295,Symbol(s)"},
		{OnlyEnumerable, true, "w,ro,acc,4294967295,Symbol(s)"},
		{OnlyEnumerable | SkipSymbols, true, "w,ro,acc,4294967295"},
		{OnlyWritable | SkipSymbols, true, "w,hidden,acc,4294967295"},
		{OnlyConfigurable | SkipStrings, true, "Symbol(s)"},
	} {
		if got := names(p, c.f, c.skip); got != c.want {
			t.Errorf("ordinary: filter %d skip %v: got %s, want %s", c.f, c.skip, got, c.want)
		}
	}
	px := must(t)(r.RunString(`globalThis.log = []; new Proxy({ a: 1, b: 2 }, { ownKeys(t) { log.push("ownKeys"); return Reflect.ownKeys(t) },
		getOwnPropertyDescriptor(t, k) { log.push("gopd " + k); return Reflect.getOwnPropertyDescriptor(t, k) } })`))
	if got := names(px, OnlyEnumerable, true); got != "a,b" {
		t.Errorf("proxy: %s", got)
	}
	if got := must(t)(r.RunString(`log.join()`)).String(); got != "ownKeys,gopd a,gopd b" {
		t.Errorf("traps: %s", got)
	}
}

// An object whose internal cell adds no own property (a Date, a Map, a boxed number) answers from its
// entries; a String wrapper keeps its indices and length; a frozen array's length is not writable.
func TestOwnPropertyNamesInternal(t *testing.T) {
	r := newRT(t)
	must(t)(r.RunString(`var withKeys = (o) => { o.b = 1; o[3] = 2; Object.defineProperty(o, "h", { value: 1 }); o[Symbol.for("s")] = 3; return o; }`))
	for _, c := range []struct {
		src  string
		f    PropertyFilter
		skip bool
		want string
	}{
		{"withKeys(new Date(0))", 0, false, "3,b,h,Symbol(s)"},
		{"withKeys(new Date(0))", OnlyEnumerable, true, "b,Symbol(s)"},
		{"withKeys(new Map())", OnlyEnumerable | SkipSymbols, true, "b"},
		{"withKeys(/x/g)", 0, true, "lastIndex,b,h,Symbol(s)"},
		{"withKeys(new Number(1))", OnlyEnumerable, false, "3,b,Symbol(s)"},
		{"withKeys(new String('ab'))", 0, false, "0,1,3,length,b,h,Symbol(s)"},
		{"withKeys(new String('ab'))", OnlyEnumerable, true, "b,Symbol(s)"},
		{"Object.freeze(withKeys([1]))", OnlyWritable, true, ""},
		{"withKeys([1])", OnlyWritable | SkipSymbols, true, "length,b"},
		{"withKeys(function f() {})", OnlyEnumerable, true, "b,Symbol(s)"},
	} {
		ks, err := must(t)(r.RunString(c.src)).OwnPropertyNames(c.f, c.skip)
		if err != nil {
			t.Fatal(err)
		}
		var b []string
		for _, k := range ks {
			b = append(b, must(t)(r.Call(must(t)(r.Get("String")), Value{}, k)).String())
		}
		if got := strings.Join(b, ","); got != c.want {
			t.Errorf("%s filter %d skip %v: got %s, want %s", c.src, c.f, c.skip, got, c.want)
		}
	}
}

// WithData's value is there before the runtime runs anything.
func TestWithData(t *testing.T) {
	type key struct{}
	r := newRT(t, WithData(key{}, "set"))
	if got, _ := r.Data(key{}).(string); got != "set" {
		t.Errorf("Data = %q, want set", got)
	}
}

// TestReact: React calls the handler for the outcome with its arguments and then the settled value,
// drops what a handler throws without reporting a rejection, refuses a non-promise, and under promise
// hooks shows the hooks what Bind and PromiseThen would.
func TestReact(t *testing.T) {
	r := newRT(t)
	var got []string
	rec := func(tag string) Value {
		return must(t)(r.NewFunction(tag, func(c FunctionCall) (Value, error) {
			s := tag
			for _, a := range c.Arguments {
				s += ":" + a.String()
			}
			got = append(got, s)
			return Value{}, nil
		}))
	}
	throw := must(t)(r.NewFunction("throw", func(FunctionCall) (Value, error) {
		return Value{}, r.ThrowTypeError("handler threw")
	}))
	recs := recordRejects(t, r)
	p, q, e := must(t)(r.NewPendingPromise()), must(t)(r.NewPendingPromise()), must(t)(r.NewPendingPromise())
	if err := r.React(p, rec("ok"), rec("err"), must(t)(r.ToValue("s1")), must(t)(r.ToValue(2))); err != nil {
		t.Fatal(err)
	}
	if err := r.React(q, Value{}, rec("rej"), must(t)(r.ToValue("s"))); err != nil {
		t.Fatal(err)
	}
	if err := r.React(e, throw, throw); err != nil {
		t.Fatal(err)
	}
	if err := r.ResolvePromise(p, must(t)(r.ToValue("x"))); err != nil {
		t.Fatal(err)
	}
	if err := r.RejectPromise(q, must(t)(r.ToValue("why"))); err != nil {
		t.Fatal(err)
	}
	if err := r.ResolvePromise(e, must(t)(r.ToValue("y"))); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "ok:s1:2:x,rej:s:why" {
		t.Fatalf("reactions %v", got)
	}
	if len(*recs) != 0 {
		t.Fatalf("rejections reported: %v", *recs)
	}
	if err := r.React(must(t)(r.NewObject()), rec("no"), Value{}); err == nil {
		t.Fatal("React on a non-promise succeeded")
	}

	hooked := func(react func(p, h Value) error) string {
		if _, err := r.RunString(`var seen = [], D;
			function hook(name) { return function (pr, parent) {
				if (name == "init" && parent === P) D = pr;
				if (pr === D) seen.push(name); }; }`); err != nil {
			t.Fatal(err)
		}
		pr := must(t)(r.NewPendingPromise())
		if err := r.Set("P", pr); err != nil {
			t.Fatal(err)
		}
		hook := func(name string) Value { return must(t)(r.RunString(`hook("` + name + `")`)) }
		if err := r.SetPromiseHooks(hook("init"), hook("before"), hook("after"), hook("resolve")); err != nil {
			t.Fatal(err)
		}
		if err := react(pr, rec("hooked")); err != nil {
			t.Fatal(err)
		}
		if err := r.ResolvePromise(pr, must(t)(r.ToValue("v"))); err != nil {
			t.Fatal(err)
		}
		if err := r.SetPromiseHooks(Value{}, Value{}, Value{}, Value{}); err != nil {
			t.Fatal(err)
		}
		return must(t)(r.RunString(`seen.join()`)).String()
	}
	want := hooked(func(p, h Value) error {
		b, err := r.Bind(h, 1, must(t)(r.ToValue("a")))
		if err != nil {
			return err
		}
		d, err := r.PromiseThen(p, b, Value{})
		r.MarkPromiseHandled(d)
		return err
	})
	if got := hooked(func(p, h Value) error { return r.React(p, h, Value{}, must(t)(r.ToValue("a"))) }); got != want || want == "" {
		t.Fatalf("hooks saw %q under React, %q under Bind and PromiseThen", got, want)
	}
}

// TestBindNested: a bound call made while another bound call's function runs leaves the outer call's
// arguments, which a raw function reads where the engine holds them, as they were.
func TestBindNested(t *testing.T) {
	r := newRT(t)
	join := func(c RawCall) string {
		s := ""
		for i := range c.Len() {
			s += must(t)(c.Value(c.Arg(i))).String() + ";"
		}
		return s
	}
	var inner Value
	outer := must(t)(r.NewRawFunction("outer", func(c RawCall) (Raw, error) {
		before := join(c)
		res, err := inner.Call(Value{}, must(t)(r.ToValue("z")))
		if err != nil {
			return Raw{}, err
		}
		v, err := r.ToValue(before + "|" + res.String() + "|" + join(c))
		return v.Raw(), err
	}))
	in := must(t)(r.NewRawFunction("in", func(c RawCall) (Raw, error) {
		v, err := r.ToValue(join(c))
		return v.Raw(), err
	}))
	inner = must(t)(r.Bind(in, 1, must(t)(r.ToValue("p")), must(t)(r.ToValue("q"))))
	g := must(t)(r.Bind(outer, 1, must(t)(r.ToValue("a")), must(t)(r.ToValue("b"))))
	if got := must(t)(g.Call(Value{}, must(t)(r.ToValue("x")))).String(); got != "a;b;x;|p;q;z;|a;b;x;" {
		t.Fatalf("nested bound calls: %q", got)
	}
}

// CopyDataProperties copies what { ...source } copies, from every kind of source: own enumerable
// string and symbol keys in order, getters read, an own __proto__ kept as a key, a string's
// characters, holes skipped, a proxy's traps, nothing from a primitive or a nullish value. No
// setter on the target's prototypes runs.
func TestCopyDataProperties(t *testing.T) {
	r := newRT(t, WithMemoryLimit(8<<20))
	v := must(t)(r.RunString(`({
		sources: [
			Object.defineProperties({ a: 1, ["__proto__"]: 2, [Symbol.for("s")]: 3, 7: "seven" }, {
				hidden: { value: 4, enumerable: false },
				g: { get() { return "got"; }, enumerable: true },
			}),
			"hi", null, undefined, 42,
			new Proxy({ p: 1, q: 2 }, { ownKeys: () => ["q", "p"], get: (t, k) => "trap " + String(k) }),
			[5, , 6],
			{ a: 1, b: { c: 2 }, ["__proto__"]: 3, d: "x" },
			Object.defineProperty({ x: 1, y: 2 }, "z", { value: 3, enumerable: false }),
			new (class { #p = 1; q = 2; r = 3; })(),
			Object.fromEntries(Array.from({ length: 40 }, (_, i) => ["k" + i, i])),
			Object.freeze({ f: 1, g: 2 }),
			{ m: 1, 3: "three", n: 2 },
		],
		spread: (s) => ({ ...s }),
		guarded: () => Object.create({ set a(v) { throw new Error("a setter ran"); } }),
		shape: (o) => Reflect.ownKeys(o).map((k) => {
			const d = Object.getOwnPropertyDescriptor(o, k);
			return String(k) + "=" + String(d.value) + (d.writable && d.enumerable && d.configurable ? "" : "!");
		}).join(),
	})`))
	sources, spread := must(t)(v.Get("sources")), must(t)(v.Get("spread"))
	guarded, shape := must(t)(v.Get("guarded")), must(t)(v.Get("shape"))
	n, err := sources.Length()
	if err != nil {
		t.Fatal(err)
	}
	for i := range n {
		src := must(t)(sources.GetIndex(i))
		target := must(t)(guarded.Call(Value{}))
		if err := target.CopyDataProperties(src); err != nil {
			t.Fatalf("source %d: %v", i, err)
		}
		got := must(t)(shape.Call(Value{}, target)).String()
		want := must(t)(shape.Call(Value{}, must(t)(spread.Call(Value{}, src)))).String()
		if got != want {
			t.Fatalf("source %d: copied %q, spread %q", i, got, want)
		}
	}
	if err := must(t)(r.ToValue(1)).CopyDataProperties(must(t)(sources.GetIndex(0))); err == nil {
		t.Fatal("a primitive target")
	}
	// A target that has some of the keys gets their values and full attributes; a frozen one gets
	// nothing, and the copy does not throw.
	have := must(t)(r.RunString(`Object.defineProperty({ a: 0 }, "b", { value: 0, configurable: true })`))
	frozen := must(t)(r.RunString(`Object.freeze({ z: 0 })`))
	src := must(t)(r.RunString(`({ a: 1, b: 2, c: 3 })`))
	for _, target := range []Value{have, frozen} {
		if err := target.CopyDataProperties(src); err != nil {
			t.Fatal(err)
		}
	}
	if got := must(t)(shape.Call(Value{}, have)).String(); got != "a=1,b=2,c=3" {
		t.Fatalf("a target with keys: %q", got)
	}
	if got := must(t)(shape.Call(Value{}, frozen)).String(); got != "z=0!" {
		t.Fatalf("a frozen target: %q", got)
	}
}
