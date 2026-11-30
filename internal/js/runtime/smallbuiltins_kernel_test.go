//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestSmallNativeBuiltins: Map.prototype.delete, Set.prototype.add, Array.isArray, Math.clz32,
// String.prototype toLowerCase, startsWith, endsWith, includes and indexOf, Boolean and Object called as
// functions and Object.getPrototypeOf answer from their kernels what the bytecode tier answers, handing
// off what the kernels leave to the Go builtins.
func TestSmallNativeBuiltins(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"map delete", `var m = new Map(); for (var i = 0; i < 6; i++) m.set(i, i); function f(m, k) { return m.delete(k); }
			var r = 0; for (var i = 0; i < 50; i++) r += f(m, i % 8) ? 1 : 0; r + ":" + [...m.keys()].join() + ":" + m.size`, 4},
		{"set add", `var s = new Set(); function f(s, k) { return s.add(k) === s; } var r = 0; for (var i = 0; i < 50; i++) r += f(s, i % 3) ? 1 : 0; r + ":" + [...s].join() + s.size`, 2},
		{"isArray", `function f(x) { return Array.isArray(x); } var vs = [[], {}, "a", 1, null, new Uint8Array(1), Object.create(Array.prototype)];
			var r = ""; for (var i = 0; i < 50; i++) r += f(vs[i % vs.length]) ? 1 : 0; r`, 1}, // Object.create
		{"isArray proxy", `function f(x) { return Array.isArray(x); } var p = new Proxy([], {}); var r = 0; for (var i = 0; i < 50; i++) r += f(p); r`, 50},
		{"clz32", `function f(x) { return Math.clz32(x); } var vs = [0, 1, -1, 2.9, -0.5, 4294967296 + 7, 65535, undefined, 1e300];
			var r = ""; for (var i = 0; i < 50; i++) r += f(vs[i % vs.length]) + ","; r`, 6},
		{"toLowerCase", `function f(s) { return s.toLowerCase(); } var vs = ["abc", "content-type", "ABC", "x-Forwarded", "é"];
			var r = ""; for (var i = 0; i < 50; i++) r += f(vs[i % vs.length]); r`, 30},
		{"startsWith", `function f(s, p) { return s.startsWith(p); } var vs = [["/api/x", "/api"], ["/api", "/api/x"], ["héllo", "h"], ["abc", ""], ["abc", "b"]];
			var r = ""; for (var i = 0; i < 50; i++) r += f(vs[i % 5][0], vs[i % 5][1]) ? 1 : 0; r`, 0},
		{"endsWith", `function f(s, p) { return s.endsWith(p); } var vs = [["file.js", ".js"], ["js", "file.js"], ["añb", "b"], ["abc", ""], ["abc", "b"]];
			var r = ""; for (var i = 0; i < 50; i++) r += f(vs[i % 5][0], vs[i % 5][1]) ? 1 : 0; r`, 0},
		{"includes", `function f(s, p) { return s.includes(p); } var vs = [["text/html; charset", "html"], ["abc", "abcd"], ["héllo wörld", "llo"], ["abc", ""], ["aab", "ab"]];
			var r = ""; for (var i = 0; i < 50; i++) r += f(vs[i % 5][0], vs[i % 5][1]) ? 1 : 0; r`, 0},
		{"search handoffs", `function f(s, p) { return s.startsWith(p, 1) + s.includes("é") + s.endsWith(1); } var r = 0; for (var i = 0; i < 10; i++) r += f("a1é", "1"); r`, 30},
		{"indexOf", `function f(s, p) { return s.indexOf(p); } var vs = [["text/html; charset", "html"], ["abc", "abcd"], ["aab", "ab"], ["abc", ""], ["", ""], ["abc", "c"], ["xyz", "q"]];
			var r = ""; for (var i = 0; i < 49; i++) r += f(vs[i % 7][0], vs[i % 7][1]) + ","; r`, 0},
		{"indexOf handoffs", `function f(s, p) { return s.indexOf(p); } var r = ""; for (var i = 0; i < 10; i++) r += f("héllo", "llo") + f("abc", "é") + f("abcabc", "c", 3) + ","; r`, 30},
		{"clear", `var s = new Set(), m = new Map(); function f(x) { x.clear(); } var r = 0;
			for (var i = 0; i < 40; i++) { s.add(i); s.add("k" + i); m.set(i, i); m.set("k" + i, {}); f(s); f(m); s.add(i); r += s.size + m.size + s.has(i) + m.has(i); } r`, 60}, // an add that finds the data region full of the clears' tombstones compacts it
		{"clear iterators", `var s = new Set([1, 2, 3]), m = new Map([[1, "a"], [2, "b"]]); function f(x) { x.clear(); } var r = [];
			for (var i = 0; i < 20; i++) { var it = s.values(); r.push(it.next().value); f(s); s.add(i); s.add("k" + i); r.push(it.next().value, s.size, s.has(i), s.has(1));
				var mi = m.entries(); f(m); m.set(i, i); r.push(String(mi.next().value), m.size, m.get(i)); } r.join()`, 200}, // values, next, entries, String
		{"clear handoffs", `function f(x) { return x.clear(); } var r = []; for (var i = 0; i < 10; i++) { try { r.push(f({clear: Set.prototype.clear})); } catch (e) { r.push(e.name); }
			try { r.push(f(new Map()), Set.prototype.clear.call(new Map())); } catch (e) { r.push(e.name); } } r.join()`, 30},
		{"Boolean", `function f(x) { return Boolean(x); } var vs = [0, -0, NaN, 1, -2.5, "", "a", true, false, undefined, null, {}, [], f, Symbol("s"), Object("")];
			var r = ""; for (var i = 0; i < 64; i++) r += f(vs[i % vs.length]) ? 1 : 0; r + Boolean()`, 2}, // Object(""), and Boolean() with no argument
		{"Boolean handoffs", `function f(x) { return Boolean(x); } var r = 0; for (var i = 0; i < 10; i++) r += f(BigInt(i)) ? 1 : 0; r + typeof new Boolean(1)`, 21},
		{"getPrototypeOf", `class A {} class B extends A {} function F() {} var vs = [{}, [], Object.create(null), new B(), B, F, Object.create(F), Object.create(new Proxy({}, {})),
				function* () {}, async function () {}, F.bind(null), Object.create(F.bind(null))];
			function f(x) { return Object.getPrototypeOf(x); } var r = []; for (var i = 0; i < 48; i++) { var p = f(vs[i % vs.length]); r.push(p === null ? "null" : typeof p + (p === A.prototype || p === A)); } r.join()`, 11}, // six setup calls, a proxy prototype's four reads
		{"getPrototypeOf handoffs", `function f(x) { return Object.getPrototypeOf(x); } var vs = ["s", 1, new Proxy({}, {}), Object.create(new Proxy(function () {}, {}))];
			var r = []; for (var i = 0; i < 40; i++) r.push(typeof f(vs[i % 4])); r.join()`, 42},
		{"Object", `function f(x) { return Object(x); } var o = {}, g = function () {}; var r = 0; for (var i = 0; i < 50; i++) r += (f(o) === o) + (f(g) === g); r`, 0},
		{"Object handoffs", `function f(x) { return Object(x); } var r = []; for (var i = 0; i < 10; i++) r.push(typeof f(1), typeof f(null), typeof f(), typeof new Object(1)); r.join()`, 41},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpBuiltinFold || op == bytecode.OpCall {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d call handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}

// TestNativeContinuationData: the continuation-preserved data's getter, setter and exchange,
// functions an embedder makes, run as kernels and agree with the Go builtins.
func TestNativeContinuationData(t *testing.T) {
	const src = `function f(i) { setC({i: i}); return getC().i; }
	function g(i) { setC(i); var p = xchC(i + 1); return p * 1000 + getC(); }
	var r = 0, s = 0; for (var i = 0; i < 50; i++) { r += f(i); s += g(i); }
	setC(); var none = xchC(7); var empty = xchC(); setC(); r + ":" + s + ":" + getC() + ":" + none + ":" + empty`
	p := compileProgram(t, src)
	run := func(native bool) string {
		v := New(mem.New(1<<24, 1<<18), boolOpt(native)...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		for _, d := range []struct {
			name string
			set  bool
		}{{"getC", false}, {"setC", true}} {
			fn, err := v.NewContinuationFunction(d.set)
			if err != nil {
				t.Fatal(err)
			}
			if err := v.DefineGlobal(d.name, fn); err != nil {
				t.Fatal(err)
			}
		}
		fn, err := v.NewContinuationExchange()
		if err != nil {
			t.Fatal(err)
		}
		if err := v.DefineGlobal("xchC", fn); err != nil {
			t.Fatal(err)
		}
		r, err := v.Run()
		if err != nil {
			return "THROW: " + err.Error()
		}
		return v.ToString(value.Value(r))
	}
	want := run(false)
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpCall {
			n++
		}
	}
	got := run(true)
	ZZBaselineStepHook = nil
	if got != want || want != "1225:1226275:undefined:undefined:7" {
		t.Fatalf("native %q, bytecode %q", got, want)
	}
	if n > 0 {
		t.Fatalf("%d call handoffs", n)
	}
}
