//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestInstanceofKernel: instanceof answers what the bytecode tier answers, in machine code for a
// function with the intrinsic Symbol.hasInstance (also one whose prototype is still lazy), handing off
// a bound or proxy constructor, a constructor of its own Symbol.hasInstance and a proxy on the chain.
func TestInstanceofKernel(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"class chain", `class A {} class B extends A {} class C {} function f(o, k) { return o instanceof k; }
			var b = new B(), r = 0; for (var i = 0; i < 50; i++) r += f(b, A) + f(b, B) * 2 + f(b, C) * 4 + f({}, A) * 8; r`, 0},
		{"builtins", `function f(o, k) { return o instanceof k; } var r = 0, e = new TypeError("x"), d = new Date(0);
			for (var i = 0; i < 50; i++) r += f(e, Error) + f(e, TypeError) * 2 + f(e, RangeError) * 4 + f([], Array) * 8 + f([], Object) * 16 + f(d, Date) * 32 + f(f, Function) * 64; r`, 0},
		{"primitives", `class A {} function f(o, k) { return o instanceof k; } var r = 0; for (var i = 0; i < 50; i++) r += f(1, A) + f("s", String) + f(null, Object) + f(undefined, A); r`, 0},
		{"many statics", `class A { static a1() {} static a2() {} static a3() {} static a4() {} static a5() {} static a6() {} static a7() {} static a8() {} static a9() {} static a10() {} }
			class B extends A {} function f(o, k) { return o instanceof k; } var b = new B(), r = 0; for (var i = 0; i < 50; i++) r += f(b, A) + f(b, B); r`, 0},
		{"function prototype made", `function K() {} var k = new K(); function f(o, c) { return o instanceof c; } var r = 0; for (var i = 0; i < 50; i++) r += f(k, K) + f({}, K); r`, 0},
		{"lazy prototype", `function f(o, c) { return o instanceof c; } var r = 0; for (var i = 0; i < 50; i++) { var K = function () {}; r += f({}, K) + f([], K) * 2 + f(1, K) * 4; } r`, 0},
		{"lazy prototype made after", `function f(o, c) { return o instanceof c; } var r = 0; for (var i = 0; i < 50; i++) { var K = function () {}; r += f({}, K); r += f(Object.create(K.prototype), K) * 2 + f(new K(), K) * 4; } r`, 0},
		{"lazy prototype proxy on chain", `var n = 0; var p = new Proxy({}, { getPrototypeOf(t) { n++; return null; } }); var o = Object.create(p);
			function f(o, c) { return o instanceof c; } var r = 0; for (var i = 0; i < 50; i++) { var K = function () {}; r += f(o, K); } r + ":" + n`, 50},
		{"assigned prototype", `function K() {} K.prototype = { x: 1 }; var k = Object.create(K.prototype); function f(o, c) { return o instanceof c; }
			var r = 0; for (var i = 0; i < 50; i++) r += f(k, K) + f({}, K) * 2; r`, 0},
		{"custom hasInstance", `class E { static [Symbol.hasInstance](x) { return x === 1; } } function f(o, k) { return o instanceof k; } var r = 0; for (var i = 0; i < 50; i++) r += f(i % 2, E); r`, 50},
		{"bound", `class A {} var BA = A.bind(null); function f(o, k) { return o instanceof k; } var a = new A(), r = 0; for (var i = 0; i < 50; i++) r += f(a, BA); r`, 50},
		{"proxy on chain", `class A {} var p = new Proxy(new A(), {}); var o = Object.create(p); function f(o, k) { return o instanceof k; } var r = 0; for (var i = 0; i < 50; i++) r += f(o, A); r`, 50},
		{"throws", `function f(o, k) { try { return o instanceof k; } catch (e) { return e.constructor.name; } } var r = ""; for (var i = 0; i < 10; i++) r += f({}, {}) + f({}, () => 1); r`, 40},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpInstanceof {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d INSTANCEOF handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
