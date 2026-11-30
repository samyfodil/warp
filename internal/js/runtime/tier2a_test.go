//go:build arm64 || amd64

package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// Programs whose functions Option A's second tier (compiler "a", docs/74 §3) compiles with the
// feedback their recording bodies gathered, at each function's second to sixth tick and later, give
// the interpreter's answers, with and without GC stress, and tier 2 installed code. The property
// reads' and writes' sites see receivers the feedback names, then ones it does not: another layout, a
// receiver that gains the name, a prototype swapped, a method turned into a getter or deleted, a
// primitive, a read-only or frozen property, a setter, a reference stored into an old object. The
// call sites see the callee they recorded, then others: missing and extra arguments, a sloppy
// callee's this, a builtin, recursion, a throw unwinding through directly entered frames, and a
// stack that runs out.
func TestTier2AMatchesInterpreter(t *testing.T) {
	rows := []struct{ name, src string }{
		{"own", `function f(o) { JSON.stringify(1); return o.x + o.y }
var fs = [f], s = 0, a = {x: 1, y: 2}, b = {y: 3, x: 4}, c = {z: 0, x: 5, y: 6}
for (var i = 0; i < 60; i++) s += fs[0](i < 20 ? a : i < 40 ? b : c); s`},
		{"proto", `class P { m() { return 1 } get g() { return 2 } } class Q extends P { n() { return 3 } }
function f(o) { JSON.stringify(1); return o.m() + o.n() + o.g }
var fs = [f], s = 0, q = new Q(), r = new Q()
for (var i = 0; i < 30; i++) s += fs[0](i < 10 ? q : r)
r.m = function () { return 100 }
for (var i = 0; i < 5; i++) s += fs[0](r) + fs[0](q)
Q.prototype.n = function () { return 1000 }
for (var i = 0; i < 5; i++) s += fs[0](q)
Object.defineProperty(Q.prototype, "n", {get() { return () => 7 }})
for (var i = 0; i < 5; i++) s += fs[0](q)
delete Q.prototype.n; Object.setPrototypeOf(q, {m() { return 9 }, n() { return 9 }, g: 9})
for (var i = 0; i < 5; i++) s += fs[0](q)
s`},
		{"shadow", `var proto = {k: 1}; function mk() { var o = Object.create(proto); o.a = 1; return o }
function f(o) { JSON.stringify(1); return o.k }
var fs = [f], s = 0, os = []
for (var i = 0; i < 12; i++) os.push(mk())
for (var i = 0; i < 12; i++) s += fs[0](os[i])
os[3].k = 50; os[4].b = 1; os[4].k = 60
for (var i = 0; i < 12; i++) s += fs[0](os[i])
for (var i = 0; i < 12; i++) s += os[i].zz === undefined ? fs[0](os[i]) : 0
proto.k = 7
for (var i = 0; i < 12; i++) s += fs[0](os[i])
s`},
		{"primitives", `function f(o) { JSON.stringify(1); return o.length + "" + o.x }
var fs = [f], r = "", vs = [{length: 1, x: 2}, "abc", [1, 2], {x: 3, length: 4}, 5]
for (var i = 0; i < 40; i++) r += fs[0](vs[i % 5]) + ","; r`},
		{"recursion", `function node(d) { return d ? {l: node(d - 1), r: node(d - 1), v: d} : {v: 0, l: null, r: null} }
function sum(t) { if (!t) return 0; if (t.v == 0) JSON.stringify(t.v); return t.v + sum(t.l) + sum(t.r) }
var fs = [sum], tr = node(8), s = 0
for (var i = 0; i < 4; i++) s += fs[0](tr); s`},
		{"getters", `var log = 0; var o = {get x() { log++; return 5 }, y: 1}
function f(o) { JSON.stringify(1); return o.x + o.y }
var fs = [f], s = 0
for (var i = 0; i < 20; i++) s += fs[0](i % 2 ? o : {x: 1, y: 2})
s + ":" + log`},
		{"namespace_like", `var base = Object.freeze({q: 4}); var o = Object.create(base)
function f(o) { JSON.stringify(1); return o.q }
var fs = [f], s = 0
for (var i = 0; i < 20; i++) s += fs[0](o)
Object.defineProperty(o, "q", {value: 10, enumerable: false})
for (var i = 0; i < 5; i++) s += fs[0](o)
s`},
		{"writes", `function f(o, v) { JSON.stringify(1); o.x = v; o.y = {v: v}; return o.x + o.y.v }
var fs = [f], s = 0, a = {x: 0, y: null}, b = {y: null, x: 0}, keep = []
for (var i = 0; i < 40; i++) { s += fs[0](i % 3 ? a : b, i); if (i % 7 == 0) keep.push({big: new Array(50).fill(i)}) }
Object.defineProperty(a, "x", {writable: false})
for (var i = 0; i < 5; i++) s += fs[0](a, 100)
Object.freeze(b)
for (var i = 0; i < 5; i++) s += fs[0](b, 200)
var c = {x: 1}; delete c.x; c.y = null; c.x = 5
for (var i = 0; i < 5; i++) s += fs[0](c, 300)
s + ":" + a.x + ":" + b.x + ":" + c.x + ":" + JSON.stringify(a.y)`},
		{"setter_and_proto", `var hits = 0; class P { set x(v) { hits += v } } var o = new P(); o.y = 0
function f(o, v) { JSON.stringify(1); o.x = v; o.y = v; return o.y }
var fs = [f], s = 0, plain = {x: 0, y: 0}
for (var i = 0; i < 30; i++) s += fs[0](i % 2 ? o : plain, i)
s + ":" + hits + ":" + plain.x + ":" + Object.keys(o)`},
		{"calls", `"use strict"; function add(a, b) { return a + b } function three(a, b, c) { return [a, b, c].length + (c === undefined ? 10 : 0) }
function who() { return this === undefined ? "u" : typeof this }
function f(n) { var s = 0, g = add, h = three, w = who; for (var i = 0; i < n; i++) { s += g(i, 1); s += h(i); s += h(i, i, i, i).length || 0; s += w().length; JSON.stringify(1) } return s + w() }
var fs = [f], r = ""; for (var k = 0; k < 6; k++) r += fs[0](k * 5) + ","; r`},
		{"sloppy_this", `var x = "g"; function m() { return this.x } function f(o) { var g = m, s = ""; for (var i = 0; i < 3; i++) { s += g(); s += g.call(o); JSON.stringify(1) } return s }
var fs = [f], r = ""; for (var k = 0; k < 8; k++) r += fs[0]({x: k}); r`},
		{"callee_swap", `function a() { return 1 } function b() { return 2 } function c(x) { return x * 3 }
function f(fn, v) { var s = 0; for (var i = 0; i < 5; i++) { s += fn(v); JSON.stringify(1) } return s }
var fs = [f], r = []; for (var k = 0; k < 12; k++) r.push(fs[0](k < 6 ? a : k < 9 ? b : k < 11 ? c : Math.abs, -k)); r.join()`},
		{"recursive_calls", `function fib(n) { if (n < 2) return n; var f = fib, r = f(n - 1); JSON.stringify(n); return r + f(n - 2) }
var fs = [fib]; fs[0](16) + fs[0](12)`},
		{"throw_through", `function thrower(i) { if (i % 4 == 3) throw new Error("e" + i); return i }
function mid(i) { var t = thrower, r = t(i % 4 == 3 ? 0 : i); JSON.stringify(1); return t(i) + r }
function f(n) { var s = 0, m = mid; for (var i = 0; i < n; i++) { try { s += m(i) } catch (e) { s += e.message.length } JSON.stringify(1) } return s }
var fs = [f]; fs[0](10) + fs[0](40)`},
		{"overflow", `function deep(n) { var d = deep; if (n == 0) return 0; var r = 1 + d(n - 1); JSON.stringify(1); return r }
var r; try { r = [deep][0](1e6) } catch (e) { r = e instanceof RangeError } r + ":" + [deep][0](50)`},
		{"small_cells", `function f(o) { JSON.stringify(1); return o.k }
function g(o, v) { JSON.stringify(1); o.k = v; return o.k }
var fs = [f, g], big = {a: 0, b: 0, c: 0, d: 0, e: 0, k: "hit"}, r = "", keep = []
for (var i = 0; i < 80; i++) r = fs[0](big) + fs[1](big, i)
r = ""
for (var i = 0; i < 40; i++) {
	var o = {x: 1, y: 2}, n = {p0: "k", p1: "k", p2: "k", p3: "k", p4: "k", p5: "k", p6: "k", p7: "k"}
	keep.push(n)
	r += fs[0](o) + ","
	r += fs[1](o, i) + ","
	r += Object.keys(o) + ";"
}
r + keep.length + JSON.stringify(keep[7])`},
		{"deleted_entries", `function f(o) { JSON.stringify(1); return o.k }
function g(o, v) { JSON.stringify(1); o.k = v; return Object.keys(o).join() + "=" + o.k }
var fs = [f, g], r = ""
for (var i = 0; i < 80; i++) r = fs[0]({a: 0, b: 0, c: 0, d: 0, e: 0, k: i}) + fs[1]({a: 0, b: 0, c: 0, d: 0, e: 0, k: 0}, i)
r = ""
for (var i = 0; i < 30; i++) {
	var o = {a: 0, b: 0, c: 0, d: 0, e: 0, k: "x"}
	delete o.k; r += fs[0](o) + ","
	delete o.a; r += fs[0](o) + "," + fs[1](o, i) + ","
	var n = {a: 0, b: 0, c: 0, d: 0, e: 0, k: "y"}; delete n.c; r += fs[0](n) + fs[1](n, i) + ";"
}
r`},
		{"proto_reused", `function f(o) { JSON.stringify(1); return o.k }
var fs = [f], r = "", hold = [], big = {a: 0, b: 0, c: 0, d: 0, e: 0, k: "big"}
for (var i = 0; i < 80; i++) r = fs[0](Object.create(big))
big = null
r = ""
for (var i = 0; i < 300; i++) {
	var p = {z: i, k: "s" + (i % 7)}
	hold.push({y: i})
	r += fs[0](Object.create(p))
}
r + hold.length`},
		{"two_ways", `class A { m() { return 1 } } class B { m() { return 2 } } class C { m() { return 3 } }
function f(o) { return o.m() } function g(o) { return o.v }
var fs = [f, g], s = 0, xs = [new A(), new B()], ys = [{v: 1, w: 0}, {w: 0, v: 2}, {u: 0, w: 0, v: 3}]
for (var i = 0; i < 400; i++) s += fs[0](xs[i % 2]) + fs[1](ys[i % 2])
for (var i = 0; i < 30; i++) { s += fs[0](i % 3 ? xs[i % 2] : new C()) + fs[1](ys[i % 3]); xs[1].m = i % 5 ? xs[1].m : () => 7 }
s`},
	}
	for _, tc := range rows {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(stress bool, opts ...Option) (string, *VM) {
				v := New(mem.New(1<<24, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatal(err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatal(err)
				}
				v.mem.SetGCStress(stress)
				got, err := v.Run()
				if err != nil {
					t.Fatal(err)
				}
				return v.ToString(got), v
			}
			want, _ := run(false)
			var installed uint64
			for _, th := range [][2]uint32{{2, 6}, {3, 20}, {5, 60}} {
				restore := SetTier2ForTest("a", th[0])
				tier2Forced.hot = th[1]
				for _, stress := range []bool{false, true} {
					got, v := run(stress, WithNative())
					if got != want {
						t.Fatalf("thresholds %v gc stress %v: got %q, want the interpreter's %q", th, stress, got, want)
					}
					s, _ := v.Tier2Stats()
					installed += s.Installed
				}
				restore()
			}
			if installed == 0 {
				t.Fatal("tier 2 installed no code")
			}
		})
	}
}

// TestTier2ATierDiff runs the tier differential programs (testdata/tierdiff) with compiler "a" taking
// each function at its sixth tick, after recording from its second, with and without GC stress: they
// print what the bytecode tier prints.
func TestTier2ATierDiff(t *testing.T) {
	files, err := filepath.Glob("testdata/tierdiff/*.js")
	if err != nil || len(files) == 0 {
		t.Fatalf("no tierdiff programs: %v", err)
	}
	knob := func() func() {
		restore := SetTier2ForTest("a", 2)
		tier2Forced.hot = 6
		return restore
	}
	for _, f := range files {
		t.Run(strings.TrimSuffix(filepath.Base(f), ".js"), func(t *testing.T) {
			src, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			art := compileProgram(t, tierDiffPrelude+string(src))
			ref := runTierLeg(t, art, tierLeg{name: "bytecode"})
			for _, leg := range []tierLeg{{name: "a", opts: []Option{WithNative()}, knob: knob},
				{name: "a-gcstress", opts: []Option{WithNative()}, knob: knob, stress: true}} {
				if leg.stress && !strings.Contains(string(src), "tierdiff: gcstress") {
					continue
				}
				if got := runTierLeg(t, art, leg); got != ref {
					t.Errorf("%s vs bytecode: %s", leg.name, lineDiff(ref, got))
				}
			}
		})
	}
}
