//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestGetPropNamesSummary: a read that misses a key on a plain receiver of fewer than ObjNamesMax
// entries takes a summary of its names, and later reads of keys it lacks skip its entries; an append,
// a delete followed by an append that brings the count back, names sharing a bit, an extension cell,
// a literal's larger cell, `in`, hasOwnProperty and computed keys read what the bytecode tier reads.
func TestGetPropNamesSummary(t *testing.T) {
	for _, c := range []struct{ name, src string }{
		{"prototype method", `class A { m() { return 2; } } class B extends A { constructor() { super(); this.a = 1; this.b = 2; } }
			function f(o) { return o.m; } var b = new B(), r = 0; for (var i = 0; i < 60; i++) r += f(b).call(b); r`},
		{"receiver gains it", `class A { m() { return 2; } } function f(o) { return o.m; }
			var o = new A(), r = 0; o.x = 1; for (var i = 0; i < 60; i++) { if (i == 30) o.m = function () { return 5; }; r += f(o).call(o); } r`},
		{"delete then append to the same count", `var p = {m: 1}; function f(o) { return o.m; }
			var o = Object.create(p), r = 0; o.a = 1; o.b = 2; o.c = 3;
			for (var i = 0; i < 60; i++) { if (i == 30) { delete o.b; o.m = 7; } r += f(o); } r`},
		{"delete the last then append", `var p = {m: 1}; function f(o) { return o.m; }
			var o = Object.create(p), r = 0; o.a = 1; o.b = 2;
			for (var i = 0; i < 60; i++) { if (i == 30) { delete o.b; o.m = 7; } r += f(o); } r`},
		{"delete the first then append", `var p = {m: 1}; function f(o) { return o.m; }
			var o = Object.create(p), r = 0; o.a = 1; o.b = 2; o.c = 3;
			for (var i = 0; i < 60; i++) { if (i == 30) { delete o.a; o.m = 7; } r += f(o); } r`},
		{"names sharing bits", `var p = {}; for (var k = 0; k < 40; k++) p["q" + k] = k; function f(o, k) { return o[k]; }
			var o = Object.create(p), r = 0; for (var k = 0; k < 12; k++) o["q" + k] = 100 + k;
			for (var i = 0; i < 60; i++) for (var k = 0; k < 40; k++) r += f(o, "q" + k); r`},
		{"extension cell", `class A { m() { return 2; } } function f(o) { return o.m; } var o = new A(), r = 0;
			for (var k = 0; k < 14; k++) o["p" + k] = k;
			for (var i = 0; i < 60; i++) { if (i == 30) { delete o.p3; o.m = function () { return 9; }; } r += f(o).call(o); } r`},
		{"at the limit", `class A { m() { return 2; } } function f(o) { return o.m; } var o = new A(), r = 0;
			for (var k = 0; k < 15; k++) o["p" + k] = k;
			for (var i = 0; i < 60; i++) { if (i == 20) o.p15 = 1; if (i == 40) { delete o.p0; o.m = function () { return 9; }; } r += f(o).call(o); } r`},
		{"a literal's larger cell", `var p = {m: 1}; function f(o) { return o.m; }
			var o = {__proto__: p, a0: 0, a1: 1, a2: 2, a3: 3, a4: 4, a5: 5, a6: 6, a7: 7, a8: 8, a9: 9, a10: 10}, r = 0;
			for (var i = 0; i < 60; i++) { if (i == 30) { delete o.a9; o.m = 7; } r += f(o); } r`},
		{"in and hasOwnProperty", `var p = {m: 1}; var o = Object.create(p), r = 0; o.a = 1; o.b = 2;
			function f(o) { return ("m" in o ? 1 : 0) + (o.hasOwnProperty("m") ? 10 : 0) + o.m; }
			for (var i = 0; i < 60; i++) { if (i == 30) { delete o.a; o.m = 5; } r += f(o); } r`},
		{"computed keys", `var p = {m: 1, n: 2}; function f(o, k) { return o[k]; } var o = Object.create(p), r = 0; o.a = 1;
			for (var i = 0; i < 60; i++) { if (i == 30) { delete o.a; o.n = 50; } r += f(o, "m") + f(o, "n") + (f(o, "zz") === undefined ? 1 : 0); } r`},
		{"the prototype's method becomes a getter", `class A { m() { return 2; } } function f(o) { return o.m; } var o = new A(), r = 0; o.a = 1;
			for (var i = 0; i < 60; i++) { if (i == 30) Object.defineProperty(A.prototype, "m", {get() { return function () { return 7; }; }}); r += f(o).call(o); } r`},
		{"the prototype's method deleted", `class A { m() { return 2; } } function f(o) { return o.m; } var o = new A(), r = 0; o.a = 1;
			for (var i = 0; i < 60; i++) { if (i == 30) delete A.prototype.m; r += f(o) === undefined ? 100 : f(o).call(o); } r`},
		{"the prototype swapped", `class A { m() { return 2; } } class B { m() { return 3; } } function f(o) { return o.m; }
			var o = new A(), r = 0; o.a = 1; for (var i = 0; i < 60; i++) { if (i == 30) Object.setPrototypeOf(o, B.prototype); r += f(o).call(o); } r`},
		{"two classes, then a third", `class A { m() { return 2; } } class B { m() { return 3; } } class C { m() { return 5; } } function f(o) { return o.m; }
			var a = new A(), b = new B(), c = new C(), r = 0; a.x = 1; b.y = 2; c.z = 3;
			for (var i = 0; i < 90; i++) { var o = i < 60 ? (i & 1 ? a : b) : (i % 3 == 0 ? a : i % 3 == 1 ? b : c); r += f(o).call(o); } r`},
		{"a prototype past its direct block", `var p = {}; for (var k = 0; k < 20; k++) p["m" + k] = k; function f(o) { return o.m17; }
			var o = Object.create(p), r = 0; o.a = 1; for (var i = 0; i < 60; i++) { if (i == 30) p.m17 = 50; r += f(o); } r`},
		{"a prototype's name in a hidden entry", `var p = {m: 1}; function f(o) { return o.m; } var o = Object.create(p), r = 0; o.a = 1;
			for (var i = 0; i < 60; i++) { if (i == 30) { delete p.m; p.n = 2; p.m = 9; } r += f(o); } r`},
		{"symbol keys", `var s = Symbol("s"), p = {[s]: 1}; function f(o) { return o[s]; } var o = Object.create(p), r = 0; o.a = 1;
			for (var i = 0; i < 60; i++) { if (i == 30) { delete o.a; o[s] = 4; } r += f(o); } r`},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			got := runGetPropProgram(t, p, true)
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
		})
	}
}

// TestGetPropNamesSummaryTaken: machine code reading a prototype's method off a plain receiver leaves
// the receiver's summary of its names, taken at its count.
func TestGetPropNamesSummaryTaken(t *testing.T) {
	p := compileProgram(t, `class A { m() { return 2; } } function f(o) { return o.m; }
		var o = new A(); o.a = 1; o.b = 2; o.c = 3; for (var i = 0; i < 60; i++) f(o); o`)
	v := New(mem.New(1<<24, 1<<18), boolOpt(true)...)
	if err := v.LoadProgram(p); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	r, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	o := value.Value(r).Ref()
	f := v.readU32(o, value.ObjFlagsOff)
	if got := f >> value.ObjNamesShift & (value.ObjNamesMax - 1); got != 3 {
		t.Fatalf("summary taken at count %d (flags %#x), want 3", got, f)
	}
	for _, name := range []string{"a", "b", "c"} {
		k, err := v.internPropKey(name)
		if err != nil {
			t.Fatal(err)
		}
		if f&value.ObjNamesBit(k) == 0 {
			t.Fatalf("summary %#x lacks %q", f, name)
		}
	}
}

// TestNamesSummaryAppends: writes and definitions on objects being built, which a names summary taken
// by a read may cover, read what the bytecode tier reads: reassigned keys, a literal's duplicate keys, a
// constructor's, a delete and the key again, keys past the summary's names, and objects Go builds.
func TestNamesSummaryAppends(t *testing.T) {
	for _, c := range []struct{ name, src string }{
		{"reassigned", `function f(i) { var o = {}; o.a = i; o.b = 2; o.a = 3; o.c = 4; o.b = i; return o; }
			var r = ""; for (var i = 0; i < 60; i++) { var o = f(i); r = Object.keys(o).join() + JSON.stringify(o); } r`},
		{"literal duplicates", `function f(i) { return {a: 1, b: i, a: 3, c: 4, b: 5, d: i}; }
			var r = ""; for (var i = 0; i < 60; i++) r = JSON.stringify(f(i)) + Object.keys(f(i)).length; r`},
		{"constructor", `class P { constructor(i) { this.x = i; this.y = 2; this.x = 3; this.z = i; this.y = 4; } m() { return this.x + this.y + this.z; } }
			var r = 0, k; for (var i = 0; i < 60; i++) { var p = new P(i); r += p.m(); k = Object.keys(p).join(); } r + k`},
		{"delete and again", `function f(i) { var o = {}; o.a = 1; o.b = 2; delete o.a; o.a = i; o.b = 4; o.c = 5; delete o.c; o.c = 6; return o; }
			var r = ""; for (var i = 0; i < 60; i++) r = JSON.stringify(f(i)); r`},
		{"past the names", `function f(i) { var o = {}; for (var k = 0; k < 15; k++) o["k" + k] = k; for (var k = 0; k < 20; k++) o["k" + (k % 15)] = i + k; o.last = 1; o.k3 = 9; return o; }
			var r = ""; for (var i = 0; i < 40; i++) { var o = f(i); r = Object.keys(o).length + JSON.stringify(o); } r`},
		{"Go's objects", `function f(i) { var o = JSON.parse('{"a":1,"b":2}'); o.a = i; o.c = 3; o.b = 4; var m = /(x)(y)?/.exec("x"); m.index = i; m.input = "z"; m.q = 1;
			var s = Object.assign({}, o); s.a = 9; s.d = 1; return Object.keys(o).join() + Object.keys(m).join() + JSON.stringify(s); }
			var r = ""; for (var i = 0; i < 60; i++) r = f(i); r`},
		{"a prototype's method after appends", `class A { m() { return 2; } } class B extends A { constructor(i) { super(); this.a = i; this.b = 1; } }
			function g(o) { return o.m; } var r = 0; for (var i = 0; i < 60; i++) { var b = new B(i); if (i == 30) b.m = function () { return 7; }; r += g(b).call(b); } r`},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			got := runGetPropProgram(t, p, true)
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
		})
	}
}
