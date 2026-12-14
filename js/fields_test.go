package js

import (
	"fmt"
	"testing"
)

// Fields reads and writes what GetInternalField and SetInternalField do, found once.
func TestFieldsHandle(t *testing.T) {
	r := newRT(t, WithMemoryLimit(8<<20))
	o := must(t)(r.NewObject())
	if o.Fields().Len() != 0 || must(t)(r.ToValue(1)).Fields().Len() != 0 {
		t.Fatal("fields on an object with none")
	}
	if err := o.SetInternalFieldCount(3); err != nil {
		t.Fatal(err)
	}
	f := o.Fields()
	if f.Len() != 3 || !f.Get(1).IsUndefined() || !f.Get(3).IsUndefined() {
		t.Fatalf("fresh fields: %d %v %v", f.Len(), f.Get(1), f.Get(3))
	}
	f.SetNumber(0, 7)
	f.SetNumber(3, 1)
	if n, ok := o.GetInternalFieldNumber(0); !ok || n != 7 {
		t.Fatalf("SetNumber reads back through GetInternalFieldNumber as %v, %v", n, ok)
	}
	if err := f.Set(1, must(t)(r.ToValue("s"))); err != nil {
		t.Fatal(err)
	}
	if err := f.Set(3, must(t)(r.ToValue("s"))); err == nil {
		t.Fatal("Set past the last field succeeded")
	}
	if v := must(t)(o.GetInternalField(1)); v.String() != "s" {
		t.Fatalf("field 1 = %v", v)
	}
	if err := o.SetInternalFieldNumber(2, 2.5); err != nil {
		t.Fatal(err)
	}
	if n, ok := f.Number(2); !ok || n != 2.5 {
		t.Fatalf("Number(2) = %v, %v", n, ok)
	}
	if _, ok := f.Number(1); ok {
		t.Fatal("a string field reads as a number")
	}
	// A field holding an object keeps it through a collection.
	if err := f.Set(1, must(t)(r.RunString(`({ kept: "yes" })`))); err != nil {
		t.Fatal(err)
	}
	collected := 0
	r.OnGC(func(start bool) {
		if !start {
			collected++
		}
	})
	if _, err := r.RunString(`for (let i = 0; i < 400000; i++) [i, { i }]`); err != nil {
		t.Fatal(err)
	}
	if collected == 0 {
		t.Fatal("no collection ran")
	}
	if v := must(t)(o.Fields().Get(1).Get("kept")); v.String() != "yes" {
		t.Fatalf("an object in a field after a collection: %v", v)
	}
}

// GetProp reads what Get reads: own and inherited data, getters with their receiver, proxies, and the
// names arrays and typed arrays answer themselves.
func TestGetProp(t *testing.T) {
	r := newRT(t, WithMemoryLimit(8<<20))
	v := must(t)(r.RunString(`({
		o: Object.assign(Object.create({ inherited: 1, get g() { return this.own + 1; } }), { own: 41 }),
		p: new Proxy({}, { get: (t, k, recv) => "trap " + String(k) }),
		a: Object.assign([1, 2, 3], { own: "a" }),
		u8: new Uint8Array(4),
	})`))
	get := func(o Value, name string) Value {
		k, err := r.PropKey(name)
		if err != nil {
			t.Fatal(err)
		}
		x, err := o.GetProp(k)
		if err != nil {
			t.Fatal(err)
		}
		want := must(t)(o.Get(name))
		if !x.StrictEquals(want) && !(x.IsNumber() && want.IsNumber() && x.String() == want.String()) {
			t.Fatalf("GetProp %q = %v, Get = %v", name, x, want)
		}
		return x
	}
	o := must(t)(v.Get("o"))
	if get(o, "own").String() != "41" || get(o, "inherited").String() != "1" || get(o, "g").String() != "42" {
		t.Fatal("plain object reads")
	}
	if !get(o, "missing").IsUndefined() {
		t.Fatal("a missing property")
	}
	if get(must(t)(v.Get("p")), "x").String() != "trap x" {
		t.Fatal("proxy trap")
	}
	a := must(t)(v.Get("a"))
	if get(a, "length").String() != "3" || get(a, "1").String() != "2" || get(a, "own").String() != "a" {
		t.Fatal("array reads")
	}
	u8 := must(t)(v.Get("u8"))
	if get(u8, "length").String() != "4" || get(u8, "2").String() != "0" || !get(u8, "-0").IsUndefined() {
		t.Fatal("typed array reads")
	}
	if !get(must(t)(r.ToValue(nil)), "x").IsUndefined() || get(must(t)(r.ToValue("abc")), "length").String() != "3" {
		t.Fatal("primitive reads")
	}
	k, err := r.PropKey("g")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.RunString(`for (let i = 0; i < 400000; i++) ({ g: i, ["k" + (i % 1000)]: i })`); err != nil {
		t.Fatal(err)
	}
	if x := must(t)(o.GetProp(k)); x.String() != "42" || k.Name() != "g" {
		t.Fatalf("a PropKey after a collection reads %v", x)
	}
}

// A PropKey's cache of where it found the name never answers for another object, a deleted or
// redefined property, a frozen one or a setter; SetProp is a strict-mode write.
// A PropKey remembers the last receiver that had no own property by it; the property appearing on
// that receiver in any way is seen at once, whether or not the receiver's entry count changed.
func TestPropKeyAbsentCache(t *testing.T) {
	r := newRT(t, WithMemoryLimit(8<<20))
	k, err := r.PropKey("x")
	if err != nil {
		t.Fatal(err)
	}
	v := must(t)(r.RunString(`globalThis.v = (() => {
		const proto = { x: "proto", set y(w) { this.got = w; } };
		const big = Object.create(proto);
		for (let i = 0; i < 40; i++) big["p" + i] = i;
		return { proto, small: Object.create(proto, { a: { value: 1, configurable: true, writable: true }, b: { value: 2 } }),
			other: Object.create(proto, { a: { value: 1 }, b: { value: 2 } }), big };
	})()`))
	read := func(name string) string { return must(t)(must(t)(v.Get(name)).GetProp(k)).String() }
	run := func(src string) {
		t.Helper()
		if _, err := r.RunString(src); err != nil {
			t.Fatal(err)
		}
	}
	for _, step := range []struct{ src, obj, want string }{
		{"", "small", "proto"},
		{"", "other", "proto"},
		{"", "small", "proto"},
		{`v.small.x = "own"`, "small", "own"},
		{`delete v.small.x`, "small", "proto"},
		{`delete v.small.a; v.small.x = "same count"`, "small", "same count"},
		{`delete v.small.x; v.small.a = 1`, "small", "proto"},
		{`Object.defineProperty(v.small, "x", { get() { return "defined"; }, configurable: true })`, "small", "defined"},
		{`delete v.small.x`, "small", "proto"},
		{"", "big", "proto"},
		{`delete v.big.p0; v.big.x = "tombstone"`, "big", "tombstone"},
		{`delete v.big.x; for (let i = 1; i < 30; i++) delete v.big["p" + i]`, "big", "proto"},
		{`v.big.x = "compacted"`, "big", "compacted"},
		{`v.proto.x = "proto 2"`, "other", "proto 2"},
		{`Object.setPrototypeOf(v.other, { x: "new proto" })`, "other", "new proto"},
	} {
		run(step.src)
		if got := read(step.obj); got != step.want {
			t.Fatalf("after %q: v.%s.x is %q, want %q", step.src, step.obj, got, step.want)
		}
	}
	ky, err := r.PropKey("y")
	if err != nil {
		t.Fatal(err)
	}
	small := must(t)(v.Get("small"))
	for i, want := range []string{"1 false", "2 false"} {
		if err := small.SetProp(ky, must(t)(r.ToValue(i+1))); err != nil {
			t.Fatal(err)
		}
		if got := must(t)(r.RunString(`v.small.got + " " + Object.hasOwn(v.small, "y")`)).String(); got != want {
			t.Fatalf("a write through the inherited setter: %s", got)
		}
	}
	run(`delete v.small.a; Object.defineProperty(v.small, "y", { value: 0, writable: true, enumerable: true, configurable: true })`)
	if err := small.SetProp(ky, must(t)(r.ToValue(3))); err != nil {
		t.Fatal(err)
	}
	if got := must(t)(r.RunString(`v.small.got + " " + v.small.y`)).String(); got != "2 3" {
		t.Fatalf("a write after the receiver gained the property at the same count: %s", got)
	}
}

// A function's and an array's own named properties are their entries alone: GetProp reads them,
// and the prototype methods past them, through the PropKey's caches as a plain object's.
func TestPropKeyFunctionArrayCache(t *testing.T) {
	r := newRT(t, WithMemoryLimit(8<<20))
	k, err := r.PropKey("m")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.RunString(`globalThis.v = {
		f: function f() {}, g: () => 1, a: [1, 2], b: Object.assign([], { m: "own b" }),
	}; Function.prototype.m = "fn proto"; Array.prototype.m = "arr proto"`); err != nil {
		t.Fatal(err)
	}
	v := must(t)(r.Get("v"))
	for _, step := range []struct{ src, obj, want string }{
		{"", "f", "fn proto"},
		{"", "g", "fn proto"},
		{"", "a", "arr proto"},
		{"", "b", "own b"},
		{"", "a", "arr proto"},
		{`v.f.m = "own f"`, "f", "own f"},
		{"", "g", "fn proto"},
		{`delete v.f.m`, "f", "fn proto"},
		{`v.a.m = "own a"`, "a", "own a"},
		{`delete v.a.m; v.a.push(3)`, "a", "arr proto"},
		{`Object.defineProperty(v.a, "m", { get() { return "getter " + this.length; }, configurable: true })`, "a", "getter 3"},
		{`delete v.a.m; Array.prototype.m = "arr proto 2"`, "a", "arr proto 2"},
		{`Object.setPrototypeOf(v.g, { m: "new proto" })`, "g", "new proto"},
		{`Object.defineProperty(v.f, "m", { value: "defined", configurable: true })`, "f", "defined"},
		{`delete Function.prototype.m; delete v.f.m`, "f", "undefined"},
	} {
		if _, err := r.RunString(step.src); err != nil {
			t.Fatal(err)
		}
		if got := must(t)(must(t)(v.Get(step.obj)).GetProp(k)).String(); got != step.want {
			t.Fatalf("after %q: v.%s.m is %q, want %q", step.src, step.obj, got, step.want)
		}
	}
	kp, err := r.PropKey("push")
	if err != nil {
		t.Fatal(err)
	}
	a := must(t)(v.Get("a"))
	push := must(t)(a.GetProp(kp))
	if _, err := push.Call(a, must(t)(r.ToValue(4))); err != nil {
		t.Fatal(err)
	}
	if got := must(t)(r.RunString(`v.a.join()`)).String(); got != "1,2,3,4" {
		t.Fatalf("push read by GetProp and called: %s", got)
	}
}

func TestPropKeyCache(t *testing.T) {
	r := newRT(t, WithMemoryLimit(8<<20))
	k, err := r.PropKey("x")
	if err != nil {
		t.Fatal(err)
	}
	v := must(t)(r.RunString(`({
		a: { x: 1, y: 2 },
		b: { y: 3, x: 4 },
		c: { y: 5 },
		frozen: Object.freeze({ x: 6 }),
		setter: { log: [], set x(v) { this.log.push(v); }, get x() { return "getter"; } },
		inherited: Object.create({ x: 7 }),
		big: (() => { const o = {}; for (let i = 0; i < 9; i++) o["p" + i] = i; o.x = 16; return o; })(),
		inheritedSetter: Object.create({ set x(v) { this.got = v; } }),
		inheritedFrozen: Object.create(Object.freeze({ x: 18 })),
	})`))
	obj := func(name string) Value { return must(t)(v.Get(name)) }
	read := func(o Value) string { return must(t)(o.GetProp(k)).String() }
	a, b, c := obj("a"), obj("b"), obj("c")
	for range 3 {
		if read(a) != "1" || read(b) != "4" || read(a) != "1" || read(c) != "undefined" {
			t.Fatal("reads across layouts")
		}
	}
	if err := a.SetProp(k, must(t)(r.ToValue(10))); err != nil || read(a) != "10" || read(b) != "4" {
		t.Fatalf("SetProp own: %v %s %s", err, read(a), read(b))
	}
	if err := c.SetProp(k, must(t)(r.ToValue(11))); err != nil || read(c) != "11" || must(t)(c.Get("x")).String() != "11" {
		t.Fatal("SetProp adds a property")
	}
	if _, err := r.RunString(`0`); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("v", v); err != nil {
		t.Fatal(err)
	}
	read(b)
	if _, err := r.RunString(`delete v.b.x; v.b.z = 1; v.b.x = 12;`); err != nil {
		t.Fatal(err)
	}
	if read(b) != "12" {
		t.Fatalf("after delete and re-add: %s", read(b))
	}
	if _, err := r.RunString(`Object.defineProperty(v.b, "x", { get() { return "redefined"; } })`); err != nil {
		t.Fatal(err)
	}
	if read(b) != "redefined" {
		t.Fatalf("after redefinition as an accessor: %s", read(b))
	}
	frozen := obj("frozen")
	if read(frozen) != "6" {
		t.Fatal("frozen read")
	}
	if err := frozen.SetProp(k, must(t)(r.ToValue(13))); err == nil || read(frozen) != "6" {
		t.Fatalf("a strict write to a frozen property: %v %s", err, read(frozen))
	}
	setter := obj("setter")
	if err := setter.SetProp(k, must(t)(r.ToValue(14))); err != nil || read(setter) != "getter" {
		t.Fatal("setter")
	}
	if got := must(t)(r.RunString(`v.setter.log.join()`)).String(); got != "14" {
		t.Fatalf("setter log %q", got)
	}
	inh := obj("inherited")
	if read(inh) != "7" {
		t.Fatal("inherited read")
	}
	if err := inh.SetProp(k, must(t)(r.ToValue(15))); err != nil || read(inh) != "15" {
		t.Fatal("a write shadowing an inherited property")
	}
	if got := must(t)(r.RunString(`Object.getPrototypeOf(v.inherited).x`)).String(); got != "7" {
		t.Fatalf("the prototype's x became %s", got)
	}
	big := obj("big")
	for _, n := range []int{17, 19} {
		if err := big.SetProp(k, must(t)(r.ToValue(n))); err != nil || read(big) != fmt.Sprint(n) {
			t.Fatalf("a write to a property past the direct entries: %v %s", err, read(big))
		}
	}
	if got := must(t)(r.RunString(`Object.keys(v.big).join() + " " + v.big.p8`)).String(); got != "p0,p1,p2,p3,p4,p5,p6,p7,p8,x 8" {
		t.Fatalf("after writes past the direct entries: %s", got)
	}
	is := obj("inheritedSetter")
	if err := is.SetProp(k, must(t)(r.ToValue(20))); err != nil {
		t.Fatal(err)
	}
	if got := must(t)(r.RunString(`Object.hasOwn(v.inheritedSetter, "x") + " " + v.inheritedSetter.got`)).String(); got != "false 20" {
		t.Fatalf("an inherited setter: %s", got)
	}
	ifr := obj("inheritedFrozen")
	if err := ifr.SetProp(k, must(t)(r.ToValue(21))); err == nil || read(ifr) != "18" {
		t.Fatalf("a strict write over an inherited read-only property: %v %s", err, read(ifr))
	}
}

// GetIndex reads what GetKey reads; Length and a Push of several values are the array methods'.
func TestGetIndexPushMany(t *testing.T) {
	r := newRT(t, WithMemoryLimit(8<<20))
	v := must(t)(r.RunString(`({
		dense: [1, "two", { three: 3 }],
		holey: [1, , 3],
		inherited: (() => { const a = [0, , 2]; Object.setPrototypeOf(a, Object.assign(Object.create(Array.prototype), { 1: "proto" })); return a; })(),
		getter: Object.defineProperty([0, 1], 1, { get() { return "got"; } }),
		obj: { 0: "zero", length: 1 },
		str: "abc",
	})`))
	for _, name := range []string{"dense", "holey", "inherited", "getter", "obj", "str"} {
		o := must(t)(v.Get(name))
		for i := int64(-1); i < 4; i++ {
			got := must(t)(o.GetIndex(i))
			want := must(t)(o.GetKey(r.Number(float64(i))))
			if got.String() != want.String() || got.TypeOf() != want.TypeOf() {
				t.Fatalf("%s[%d] = %v, GetKey %v", name, i, got, want)
			}
		}
	}
	if x := must(t)(must(t)(r.ToValue(nil)).GetIndex(0)); !x.IsUndefined() {
		t.Fatal("null[0]")
	}
	a := must(t)(r.NewArray())
	if err := a.Push(r.Number(1), must(t)(r.ToValue("b")), r.Number(3)); err != nil {
		t.Fatal(err)
	}
	if err := a.Push(); err != nil {
		t.Fatal(err)
	}
	if n, err := a.Length(); err != nil || n != 3 || must(t)(a.GetIndex(1)).String() != "b" {
		t.Fatalf("push of three: %d %v", n, err)
	}
	if n, err := must(t)(v.Get("obj")).Length(); err != nil || n != 1 {
		t.Fatalf("an array-like's length: %d %v", n, err)
	}
	frozen := must(t)(r.RunString(`Object.freeze([1])`))
	if err := frozen.Push(r.Number(2), r.Number(3)); err == nil {
		t.Fatal("a push onto a frozen array succeeded")
	}
	if n, _ := frozen.Length(); n != 1 {
		t.Fatalf("the frozen array grew to %d", n)
	}
}
