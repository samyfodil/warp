//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// runKeyed runs p with the private symbols PS and PT as globals, under GC stress when stress is set.
func runKeyed(t *testing.T, p *bytecode.Artifact, native, stress bool) string {
	t.Helper()
	v := New(mem.New(1<<24, 1<<18), boolOpt(native)...)
	if err := v.LoadProgram(p); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"PS", "PT"} {
		sym, err := v.NewPrivateSymbol(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := v.DefineGlobal(name, sym); err != nil {
			t.Fatal(err)
		}
	}
	if stress {
		v.mem.SetGCStress(true)
		v.mem.SetSweepPoison(true)
	}
	r, err := v.Run()
	v.mem.SetGCStress(false)
	if err != nil {
		return "THROW: " + err.Error()
	}
	return v.ToString(value.Value(r))
}

// TestKeyedIndexKernels: keyed reads, writes and membership tests of a private symbol (an own hidden
// element, never the chain, an accessor or a proxy's trap) and of a public symbol give the bytecode
// tier's answers without handing off, and so does every case the kernels refuse: an object with
// more entries than the scan bound, a frozen or non-extensible object, a proxy, a function, a
// primitive. A refusal's handoffs are not bounded.
func TestKeyedIndexKernels(t *testing.T) {
	for _, c := range []struct {
		name, src      string
		get, set, hasn int
	}{
		{"private get set", `function g(o, k) { return o[k]; } function s(o, k, v) { o[k] = v; } var r = 0, o = {a: 1};
			for (var i = 0; i < 60; i++) { s(o, PS, i); s(o, PT, 2 * i); r += g(o, PS) + g(o, PT); } r + JSON.stringify(o) + Object.keys(o).length`, 0, 0, 0},
		{"private absent", `function g(o, k) { return o[k]; } var r = 0, o = {a: 1}, p = Object.create(o); for (var i = 0; i < 60; i++) r += g(o, PS) === undefined ? 1 : 0; o[PS] = 5; r + ":" + g(p, PS) + g(o, PS)`, 0, 0, 0},
		{"private fresh objects", `function s(o, k, v) { o[k] = v; } var r = 0; for (var i = 0; i < 60; i++) { var o = {}; s(o, PS, i); s(o, PS, i + 1); r += o[PS]; } r`, 0, 0, 0},
		{"private in", `function h(k, o) { return k in o; } var r = 0, o = {a: 1}, q = {}; o[PS] = 1; for (var i = 0; i < 60; i++) r += (h(PS, o) ? 1 : 0) + (h(PS, q) ? 10 : 0) + (h(PT, o) ? 100 : 0); r`, 0, 0, 0},
		{"private on a class instance", `class C { constructor() { this.x = 1; this[PS] = 7; } } function g(o, k) { return o[k]; } var r = 0; for (var i = 0; i < 60; i++) { var c = new C(); r += g(c, PS) + (PS in c ? 1 : 0) + Object.getOwnPropertySymbols(c).length; } r`, 0, 0, 0},
		{"private past the scan bound", `function g(o, k) { return o[k]; } function s(o, k, v) { o[k] = v; } var o = {}; for (var k = 0; k < 80; k++) o["p" + k] = k; var r = 0;
			for (var i = 0; i < 60; i++) { s(o, PS, i); r += g(o, PS) + (PS in o ? 1 : 0) + (g(o, PT) === undefined ? 1 : 0) + (PT in o ? 100 : 0); } r`, -1, -1, -1},
		{"private frozen", `function g(o, k) { return o[k]; } function s(o, k, v) { o[k] = v; } var o = Object.freeze({a: 1}), r = 0; for (var i = 0; i < 60; i++) { s(o, PS, i); r += g(o, PS); } r + JSON.stringify(o)`, -1, -1, -1},
		{"private on a proxy", `function g(o, k) { return o[k]; } function s(o, k, v) { o[k] = v; } var hits = 0, p = new Proxy({a: 1}, {get(t, k) { hits++; return 9; }, set(t, k, v) { hits++; return true; }, has(t, k) { hits++; return true; }}), r = 0;
			for (var i = 0; i < 60; i++) { s(p, PS, i); r += g(p, PS) + (PS in p ? 1 : 0); } r + ":" + hits`, -1, -1, -1},
		{"private on a function", `function g(o, k) { return o[k]; } function s(o, k, v) { o[k] = v; } function f() {} var r = 0; for (var i = 0; i < 60; i++) { s(f, PS, i); r += g(f, PS) + (PS in f ? 1 : 0); } r`, -1, -1, -1},
		{"private on primitives", `function g(o, k) { return o[k]; } function s(o, k, v) { o[k] = v; } var r = ""; for (var i = 0; i < 60; i++) { s(1, PS, i); s("x", PS, i); r = [g(1, PS), g("x", PS), g(true, PS)].join(); } try { null[PS] = 1; } catch (e) { r += e.constructor.name; } try { PS in 1; } catch (e) { r += e.constructor.name; } r`, -1, -1, -1},
		{"private value kinds", `function s(o, k, v) { o[k] = v; } function g(o, k) { return o[k]; } var o = {}, r = ""; for (var i = 0; i < 60; i++) { s(o, PS, i % 2 ? {n: i} : "s" + i); s(o, PT, [i]); r = typeof g(o, PS) + g(o, PT)[0]; } r`, 0, 0, 0},
		{"public symbol in", `var s = Symbol("s"), t = Symbol.iterator; function h(k, o) { return k in o; } var r = 0, o = {[s]: 1}, p = Object.create(o), a = []; for (var i = 0; i < 60; i++) r += (h(s, o) ? 1 : 0) + (h(s, p) ? 10 : 0) + (h(t, a) ? 100 : 0) + (h(t, o) ? 1000 : 0) + (h(Symbol.hasInstance, Object) ? 10000 : 0); r`, 0, 0, 0},
		{"public symbol in a hashed object", `var s = Symbol("s"), o = {}; for (var k = 0; k < 300; k++) o["p" + k] = k; o[s] = 1; function h(k, o) { return k in o; } var r = 0; for (var i = 0; i < 60; i++) r += (h(s, o) ? 1 : 0) + (h(Symbol.iterator, o) ? 10 : 0); r`, 0, -1, 0},
		{"public symbol in a proxy", `var s = Symbol("s"), n = 0, p = new Proxy({}, {has(t, k) { n++; return k === s; }}); function h(k, o) { return k in o; } var r = 0; for (var i = 0; i < 60; i++) r += (h(s, p) ? 1 : 0) + (h(Symbol.iterator, Object.create(p)) ? 10 : 0); r + ":" + n`, -1, -1, -1},
		{"symbol in a primitive", `var s = Symbol("s"); function h(k, o) { return k in o; } var r = ""; try { h(s, 1); } catch (e) { r = e.constructor.name; } r`, -1, -1, -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runKeyed(t, p, false, false)
			var n [3]int
			ZZBaselineStepHook = func(op bytecode.Op) {
				switch op {
				case bytecode.OpGetIndex:
					n[0]++
				case bytecode.OpSetIndex:
					n[1]++
				case bytecode.OpIn:
					n[2]++
				}
			}
			got := runKeyed(t, p, true, false)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			for i, max := range [3]int{c.get, c.set, c.hasn} {
				if max >= 0 && n[i] > max {
					t.Errorf("%s handoffs %d, want at most %d", [3]string{"GETINDEX", "SETINDEX", "IN"}[i], n[i], max)
				}
			}
			if stressed := runKeyed(t, p, true, true); stressed != want {
				t.Fatalf("native under GC stress %q, bytecode %q", stressed, want)
			}
		})
	}
}

// TestKeyedIndexNames: a string key that is not an interned cell (one built by concatenation, or a
// rope an earlier access flattened) takes the interned cell the intern table holds for its bytes, so
// reads, writes and tests of an existing property run in machine code; a name no object has, a rope
// not yet flattened and a canonical numeric string hand off and give the bytecode tier's answers.
func TestKeyedIndexNames(t *testing.T) {
	for _, c := range []struct {
		name, src      string
		get, set, hasn int
	}{
		{"write by built name", `var o = {n0: 0, n1: 0, n2: 0, n3: 0}; function s(o, k, v) { o[k] = v; } for (var i = 0; i < 60; i++) s(o, "n" + (i % 4), i); JSON.stringify(o)`, 0, 0, 0},
		{"read by built name", `var o = {n0: 5, n1: 6, n2: 7, n3: 8}; function g(o, k) { return o[k]; } var r = 0; for (var i = 0; i < 60; i++) r += g(o, "n" + (i % 4)); r`, 0, 0, 0},
		{"in by built name", `var o = {n0: 5, n1: 6}, p = Object.create(o); function h(k, o) { return k in o; } var r = 0; for (var i = 0; i < 60; i++) r += (h("n" + (i % 2), o) ? 1 : 0) + (h("n" + (i % 2), p) ? 10 : 0); r`, 0, 0, 0},
		{"write on a prototype chain", `var P = {set n1(v) { this.hit = v; }}, o = Object.create(P); o.n0 = 1; function s(o, k, v) { o[k] = v; } for (var i = 0; i < 60; i++) s(o, "n" + (i % 2), i); JSON.stringify(o) + o.hit`, 0, -1, 0},
		{"new built names", `var o = {}; function s(o, k, v) { o[k] = v; } function g(o, k) { return o[k]; } var r = 0; for (var i = 0; i < 60; i++) { s(o, "fresh" + i, i); r += g(o, "fresh" + i) + (("fresh" + i) in o ? 1 : 0) + (("absent" + i) in o ? 100 : 0); } r + ":" + Object.keys(o).length`, -1, -1, -1},
		{"rope twice", `var o = {}, r = 0; for (var i = 0; i < 40; i++) { var k = "abcdefghijklmnopqrstuvwxyz0123456789" + i; o[k] = i; r += o[k] + (k in o ? 1 : 0); } r + ":" + Object.keys(o).length`, 0, 40, 0},
		{"rope read after a literal", `var o = {abcdefghijklmnopqrstuvwxyz0123456789x: 3}; var r = 0; for (var i = 0; i < 40; i++) { var k = "abcdefghijklmnopqrstuvwxyz0123456789" + "x"; r += o[k] + (k in o ? 1 : 0); o[k] = i; } r + JSON.stringify(o)`, 0, 0, 0},
		{"numeric strings", `var o = {"1": 1, "x": 2}; function s(o, k, v) { o[k] = v; } function g(o, k) { return o[k]; } var r = 0; for (var i = 0; i < 40; i++) { s(o, "" + (i % 2), i); r += g(o, "" + (i % 2)) + (("" + (i % 2)) in o ? 1 : 0) + (("-" + i) in o ? 1000 : 0); } r + JSON.stringify(o)`, -1, -1, -1},
		{"built name on a proxy", `var n = 0, p = new Proxy({n0: 1}, {get(t, k) { n++; return 7; }, set(t, k, v) { n++; return true; }, has(t, k) { n++; return true; }}); function s(o, k, v) { o[k] = v; } var r = 0; for (var i = 0; i < 30; i++) { s(p, "n" + (i % 2), i); r += p["n0"] + (("n" + i) in p ? 1 : 0); } r + ":" + n`, -1, -1, -1},
		{"built name past an accessor", `var o = {get n0() { return 4; }, n1: 1}; function s(o, k, v) { o[k] = v; } function g(o, k) { return o[k]; } var r = 0; for (var i = 0; i < 40; i++) { s(o, "n" + (i % 2), i); r += g(o, "n" + (i % 2)); } r`, -1, -1, -1},
		{"built name on a frozen object", `var o = Object.freeze({n0: 1}); function s(o, k, v) { o[k] = v; } for (var i = 0; i < 40; i++) s(o, "n" + 0, i); JSON.stringify(o)`, -1, -1, -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runKeyed(t, p, false, false)
			var n [3]int
			ZZBaselineStepHook = func(op bytecode.Op) {
				switch op {
				case bytecode.OpGetIndex:
					n[0]++
				case bytecode.OpSetIndex:
					n[1]++
				case bytecode.OpIn:
					n[2]++
				}
			}
			got := runKeyed(t, p, true, false)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			for i, max := range [3]int{c.get, c.set, c.hasn} {
				if max >= 0 && n[i] > max {
					t.Errorf("%s handoffs %d, want at most %d", [3]string{"GETINDEX", "SETINDEX", "IN"}[i], n[i], max)
				}
			}
			if stressed := runKeyed(t, p, true, true); stressed != want {
				t.Fatalf("native under GC stress %q, bytecode %q", stressed, want)
			}
		})
	}
}

// TestDeleteIndexKernel: delete o[k] of an own configurable property of a plain object, by an interned
// name, a built name or a public symbol, runs in machine code and leaves what the bytecode tier leaves:
// the survivors in order, the shape and the inline caches of readers and writers, a property of the
// prototype showing through, an absent property deleted vacuously. A non-configurable, frozen, sealed,
// array, function, proxy, private-symbol, numeric-key, many-property or primitive case hands off.
func TestDeleteIndexKernel(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"last entry", `function d(o, k) { return delete o[k]; } function m(i) { return {a: i, b: 2, c: 3}; } var r = ""; for (var i = 0; i < 60; i++) { var o = m(i); r = d(o, "c") + JSON.stringify(o) + (o.c === undefined) + o.a; o.c = 9; r += JSON.stringify(o); } r`, 0},
		{"middle and first", `function d(o, k) { return delete o[k]; } function m(i) { return {a: i, b: 2, c: 3, d: 4}; } var r = ""; for (var i = 0; i < 60; i++) { var o = m(i); d(o, "b"); d(o, "a"); r = JSON.stringify(o) + Object.keys(o).join() + o.d + o.c; o.a = 1; r += JSON.stringify(o); } r`, 0},
		{"readers and writers after", `function d(o, k) { return delete o[k]; } function rd(o) { return o.c; } function wr(o, v) { o.c = v; } var r = 0; for (var i = 0; i < 60; i++) { var o = {a: 1, b: 2, c: 3}; r += rd(o); d(o, "a"); r += rd(o); wr(o, 5); r += rd(o); d(o, "c"); r += rd(o) === undefined ? 1 : 0; wr(o, 7); r += rd(o) + Object.keys(o).length; } r`, 0},
		{"one shape, many deletes", `function d(o, k) { return delete o[k]; } var ks = ["a", "b", "c"], r = 0; for (var i = 0; i < 90; i++) { var o = {a: 1, b: 2, c: 3}; d(o, ks[i % 3]); r += Object.keys(o).join("") === ["bc", "ac", "ab"][i % 3] ? 1 : 0; } r`, 0},
		{"absent", `function d(o, k) { return delete o[k]; } var r = 0; for (var i = 0; i < 60; i++) { var o = {a: 1}; r += d(o, "zz") + d(o, "a") + d(o, "a") + Object.keys(o).length; } r`, 0},
		{"on the prototype", `var P = {x: 1}; function d(o, k) { return delete o[k]; } var r = 0; for (var i = 0; i < 60; i++) { var o = Object.create(P); o.x = 5; r += o.x; d(o, "x"); r += o.x; r += d(o, "x") ? 10 : 0; } r + ":" + P.x`, 0},
		{"built name", `function d(o, k) { return delete o[k]; } var r = ""; for (var i = 0; i < 60; i++) { var o = {n0: 1, n1: 2, n2: 3}; d(o, "n" + (i % 3)); r = JSON.stringify(o); } r`, 0},
		{"symbol", `var s = Symbol("s"), t = Symbol("t"); function d(o, k) { return delete o[k]; } var r = 0; for (var i = 0; i < 60; i++) { var o = {a: 1, [s]: 2, [t]: 3}; d(o, s); r += (s in o ? 1 : 0) + (t in o ? 10 : 0) + o[t]; } r`, 0},
		{"survivors keep their values", `function d(o, k) { return delete o[k]; } var r = 0; for (var i = 0; i < 60; i++) { var o = {a: {v: i}, b: [i], c: "s" + i, d: i * 2}; d(o, "a"); r += o.b[0] + o.c.length + o.d; d(o, "c"); r += o.b[0] + o.d + Object.keys(o).length; } r`, 0},
		{"non-configurable", `function d(o, k) { return delete o[k]; } var r = ""; for (var i = 0; i < 40; i++) { var o = {a: 1}; Object.defineProperty(o, "b", {value: 2, configurable: false}); r = d(o, "b") + ":" + d(o, "a") + JSON.stringify(Object.getOwnPropertyNames(o)); } r`, -1},
		{"strict non-configurable", `"use strict"; function d(o, k) { return delete o[k]; } var r = ""; for (var i = 0; i < 40; i++) { var o = {a: 1}; Object.defineProperty(o, "b", {value: 2}); try { d(o, "b"); r = "no"; } catch (e) { r = e.constructor.name; } } r`, -1},
		{"frozen and sealed", `function d(o, k) { return delete o[k]; } var r = ""; for (var i = 0; i < 40; i++) { var f = Object.freeze({a: 1}), s = Object.seal({a: 1}), n = Object.preventExtensions({a: 1}); r = d(f, "a") + "" + d(s, "a") + d(n, "a") + JSON.stringify([f, s, n]); } r`, -1},
		{"array function proxy", `function d(o, k) { return delete o[k]; } var r = ""; for (var i = 0; i < 40; i++) { var a = [1, 2, 3]; a.x = 1; function f() {} f.y = 2; var n = 0, p = new Proxy({a: 1}, {deleteProperty(t, k) { n++; return true; }}); r = d(a, "x") + d(a, 1) + d(a, "length") + JSON.stringify(a) + d(f, "y") + d(f, "name") + d(p, "a") + n; } r`, -1},
		{"private symbol and primitives", `function d(o, k) { return delete o[k]; } var r = ""; for (var i = 0; i < 40; i++) { var o = {}; o[PS] = 1; r = d(o, PS) + "" + (PS in o) + d(1, "a") + d("ab", "length") + d("ab", 0) + d(true, "x"); } try { d(null, "a"); } catch (e) { r += e.constructor.name; } r`, -1},
		{"numeric keys", `function d(o, k) { return delete o[k]; } var r = ""; for (var i = 0; i < 40; i++) { var o = {1: "a", x: 2, "-1": 3}; r = d(o, 1) + d(o, "1") + d(o, "-1") + JSON.stringify(o); } r`, -1},
		{"many properties", `function d(o, k) { return delete o[k]; } var r = 0; for (var i = 0; i < 40; i++) { var o = {}; for (var j = 0; j < 40; j++) o["p" + j] = j; d(o, "p3"); d(o, "p39"); d(o, "p20"); r += Object.keys(o).length + o.p21 + (o.p20 === undefined ? 1 : 0); } r`, -1},
		{"global object", `var gx = 1; function d(o, k) { return delete o[k]; } var r = ""; for (var i = 0; i < 20; i++) { globalThis.gy = i; r = d(globalThis, "gy") + ":" + typeof gy + d(globalThis, "gx") + (typeof gx); } r`, -1},
		{"class instance and prototype", `class C { constructor() { this.a = 1; this.b = 2; } m() { return 3; } } function d(o, k) { return delete o[k]; } var r = 0; for (var i = 0; i < 60; i++) { var c = new C(); d(c, "a"); r += c.b + c.m() + (c.a === undefined ? 1 : 0); d(c, "m"); } r + ":" + typeof C.prototype.m + d(C.prototype, "m") + typeof new C().m`, -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runKeyed(t, p, false, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpDeleteIndex {
					n++
				}
			}
			got := runKeyed(t, p, true, false)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if c.handoffs >= 0 && n > c.handoffs {
				t.Errorf("%d DELETEINDEX handoffs, want at most %d", n, c.handoffs)
			}
			if stressed := runKeyed(t, p, true, true); stressed != want {
				t.Fatalf("native under GC stress %q, bytecode %q", stressed, want)
			}
		})
	}
}
