//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestTableKernels: Map get/has/set, Set has and WeakMap get/has/set from machine code answer what the
// bytecode tier answers, the kernels finishing the calls but a table's growth, a rope met unflattened,
// a key a WeakMap cannot hold and a this of another brand.
func TestTableKernels(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"numbers", `var m = new Map(); for (var i = 0; i < 8; i++) m.set(i * 1.5, i); function f(m, k) { return m.get(k); }
			var r = 0; for (var i = 0; i < 50; i++) r += (f(m, (i % 10) * 1.5) || 0) + (m.has(i) ? 1 : 0); r`, 8},
		{"zero and nan", `var m = new Map(); m.set(-0, "z"); m.set(NaN, "n"); function f(m, k) { return m.get(k); }
			var r = ""; for (var i = 0; i < 50; i++) r += f(m, 0) + f(m, -0) + f(m, 0 / 0) + f(m, Math.sqrt(-1)); r + [...m.keys()].map(k => Object.is(k, -0)).join()`, 4}, // the first set grows the table; sqrt, keys
		{"strings", `var m = new Map(); var ks = []; for (var i = 0; i < 6; i++) { ks.push("key" + i); m.set("key" + i, i); }
			function f(m, k) { return m.get(k); } var r = 0; for (var i = 0; i < 50; i++) r += f(m, "key" + (i % 7)) || 0; r`, 6},
		{"non-ascii strings", `var m = new Map([["héllo", 1], ["😀", 2]]); function f(m, k) { return m.get(k); }
			var r = 0; for (var i = 0; i < 50; i++) r += f(m, "hé" + "llo") + f(m, "😀"); r`, 0},
		{"objects and others", `var a = {}, b = [], s = Symbol("s"); var m = new Map([[a, 1], [b, 2], [s, 3], [true, 4], [null, 5], [undefined, 6]]);
			function f(m, k) { return m.get(k); } var r = 0; for (var i = 0; i < 50; i++) r += f(m, a) + f(m, b) + f(m, s) + f(m, true) + f(m, null) + f(m, undefined) + (f(m, {}) === undefined ? 1 : 0) + (m.has(false) ? 100 : 0); r`, 1}, // Symbol("s")
		{"set appends and order", `function f(m, k, v) { return m.set(k, v); } var m = new Map(); for (var i = 0; i < 50; i++) f(m, "k" + (i % 20), i);
			[...m].map(e => e.join(":")).join() + m.size`, 24}, // the growths
		{"delete then set", `var m = new Map(); for (var i = 0; i < 6; i++) m.set(i, i); m.delete(2); m.delete(4); function f(m, k) { return m.get(k); }
			var r = ""; for (var i = 0; i < 50; i++) r += f(m, i % 7); m.set(2, "two"); r + [...m.keys()].join() + m.size`, 5}, // the deletes, keys, a growth
		{"set has", `var s = new Set([1, "a", null]); function f(s, k) { return s.has(k); } var r = 0; for (var i = 0; i < 50; i++) r += f(s, 1) + f(s, "a") + f(s, null) + f(s, 2) * 10; r`, 0},
		{"weakmap", `var w = new WeakMap(); var ks = []; for (var i = 0; i < 6; i++) ks.push({i: i}); function g(w, k, v) { w.set(k, v); }
			for (var i = 0; i < 6; i++) g(w, ks[i], i); function f(w, k) { return w.get(k); } var r = 0;
			for (var i = 0; i < 50; i++) r += (f(w, ks[i % 6]) || 0) + (w.has(ks[i % 6]) ? 1 : 0) + (w.get("x") === undefined ? 1 : 0) + (w.has(1) ? 9 : 0); r`, 6},
		{"weakmap symbol key", `var w = new WeakMap(); function g(w, k) { w.set(k, 1); return w.get(k); } var r = 0; for (var i = 0; i < 5; i++) r += g(w, Symbol("q")); r`, 10}, // the symbol keys' sets, Symbol()
		{"weakmap bad key", `var w = new WeakMap(); function g(w, k) { try { w.set(k, 1); return 0; } catch (e) { return 1; } } var r = 0; for (var i = 0; i < 5; i++) r += g(w, i); r`, 5},
		{"brand", `var w = new WeakMap(); function g(m, k) { try { return Map.prototype.get.call(m, k); } catch (e) { return e.constructor.name; } } var r = ""; for (var i = 0; i < 5; i++) r += g(w, {}); r`, 5},
		{"rope key", `var m = new Map(); var k = "a".repeat(20) + "b".repeat(20); m.set("a".repeat(20) + "b".repeat(20), 7); function f(m, k) { return m.get(k); }
			var r = 0; for (var i = 0; i < 50; i++) r += f(m, k); r`, 6},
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
