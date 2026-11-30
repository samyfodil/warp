//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestArrayGuardKernels: the for-of fast path's entry guard and the inlined array methods' guard answer
// as the bytecode tier does, in machine code: yes for a plain array of the realm's Array.prototype, no
// for a subclass, a patched @@iterator or next, a reachable return, or a replaced method. An array with
// own properties, map (whose species the bytecode tier proves) and a replaced method hand off.
func TestArrayGuardKernels(t *testing.T) {
	for _, c := range []struct {
		name, src string
		op        bytecode.Op
		handoffs  int
	}{
		{"for-of plain", `function f(a) { var s = 0; for (var x of a) s += x; return s; } var r = 0;
			for (var i = 0; i < 50; i++) r += f([i, 1, 2]) + f([]); r`, bytecode.OpForOfFastGuard, 0},
		{"spread and apply", `function g(a, b) { return (a | 0) + (b | 0); } var r = 0;
			for (var i = 0; i < 50; i++) { var a = [i, 2]; r += g(...a) + g.apply(null, a); } r`, bytecode.OpForOfFastGuard, 0},
		{"own property", `function f(a) { var s = 0; for (var x of a) s += x; return s; } var r = 0;
			for (var i = 0; i < 10; i++) { var a = [i, 1]; a.tag = i; r += f(a); } r`, bytecode.OpForOfFastGuard, 10},
		{"subclass", `class A extends Array {} function f(a) { var s = 0; for (var x of a) s += x; return s; } var r = 0;
			for (var i = 0; i < 10; i++) r += f(A.of(i, 1)); r`, bytecode.OpForOfFastGuard, 0},
		{"patched iterator", `function f(a) { var s = 0; for (var x of a) s += x; return s; } var r = f([1, 2]);
			var orig = Array.prototype[Symbol.iterator]; Array.prototype[Symbol.iterator] = function* () { yield 10; };
			for (var i = 0; i < 10; i++) r += f([i, 1]); Array.prototype[Symbol.iterator] = orig; r + f([5])`, bytecode.OpForOfFastGuard, 0},
		{"iterator return", `var closed = 0; Object.getPrototypeOf([][Symbol.iterator]()).return = function () { closed++; return {}; };
			function f(a) { for (var x of a) if (x > 0) break; } for (var i = 0; i < 10; i++) f([0, i + 1, 2]); closed`, bytecode.OpForOfFastGuard, 0},
		{"forEach and reduce", `function f(a) { var s = 0; a.forEach(function (x) { s += x; }); return s + a.reduce(function (p, x) { return p + x; }, 0); }
			var r = 0; for (var i = 0; i < 50; i++) r += f([i, 1, 2]); r`, bytecode.OpArrayMethodGuard, 0},
		{"replaced forEach", `function f(a) { var s = 0; a.forEach(function (x) { s += x; }); return s; } var r = f([1, 2]);
			Array.prototype.forEach = function (cb) { cb(100); }; for (var i = 0; i < 10; i++) r += f([i, 1]); r`, bytecode.OpArrayMethodGuard, 10},
		{"forEach own property", `function f(a) { var s = 0; a.forEach(function (x) { s += x; }); return s; } var r = 0;
			for (var i = 0; i < 10; i++) { var a = [i]; a.forEach = 1 === 2 ? null : a.forEach; r += f(a); } r`, bytecode.OpArrayMethodGuard, 10},
		{"map", `function f(a) { return a.map(function (x) { return x * 2; }).join(); } var r = "";
			for (var i = 0; i < 10; i++) r += f([i, 1]); r`, bytecode.OpArrayMethodGuard, 10},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == c.op {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d %s handoffs, want at most %d", n, c.op, c.handoffs)
			}
		})
	}
}
