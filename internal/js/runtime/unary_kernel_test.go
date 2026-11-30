//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestUnaryKernels: ~, a computed class key, a condition and a spread's plain-array length give what
// the bytecode tier gives, in machine code. A BigInt or a Number past the int64 range under ~, an object
// key, a BigInt condition and a holey array hand off.
func TestUnaryKernels(t *testing.T) {
	for _, c := range []struct {
		name, src string
		op        bytecode.Op
		handoffs  int
	}{
		{"bitnot numbers", `function f(x) { return ~x; } var r = [];
			for (var x of [0, -0, 1, -1, 7.9, -7.9, 2147483647, 2147483648, -2147483649, 4294967296 + 5, 9007199254740991, -1e18, NaN, Infinity, -Infinity])
				for (var i = 0; i < 3; i++) r.push(f(x)); r.join()`, bytecode.OpBitNot, 9}, // NaN and ±Infinity, three times each
		{"bitnot indexOf", `function has(a, v) { return ~a.indexOf(v) ? 1 : 0; } var r = 0, a = [1, 2, 3];
			for (var i = 0; i < 50; i++) r += has(a, i % 5); r`, bytecode.OpBitNot, 0},
		{"bitnot bigint", `function f(x) { return ~x; } var r = []; for (var i = 0; i < 5; i++) r.push(f(BigInt(i))); r.join()`, bytecode.OpBitNot, 5},
		{"bitnot huge", `function f(x) { return ~x; } var r = []; for (var i = 0; i < 5; i++) r.push(f(1e19 * (i + 1))); r.join()`, bytecode.OpBitNot, 5},
		{"computed keys", `var s = Symbol("s"); function mk(i) { return class { ["m" + i]() { return i; } [s]() { return -i; } [i]() { return i * 2; } }; }
			var r = 0; for (var i = 0; i < 20; i++) { var o = new (mk(i))(); r += o["m" + i]() + o[s]() + o[i](); } r`, bytecode.OpToPropertyKey, 0},
		{"object key", `var n = 0; var k = { toString() { n++; return "k"; } }; function mk() { return class { [k]() { return 1; } static [k] = 2; }; }
			var r = 0; for (var i = 0; i < 10; i++) { var C = mk(); r += new C().k() + C.k; } r * 100 + n`, bytecode.OpToPropertyKey, 20},
		{"conditions", `function t(x) { var n = 0; if (x) n += 1; if (!x) n += 2; while (x) { n += 4; break; } return x ? n : -n; }
			var vals = [true, false, 0, -0, 1, NaN, "", "a", undefined, null, {}, [], Symbol(), 0n, 1n, function () {}];
			var r = []; for (var i = 0; i < 3; i++) for (var v of vals) r.push(t(v)); r.join()`, bytecode.OpJumpIfFalse, 18}, // the BigInts, three tests of x a call
		{"spread plain", `function f(a, b, c) { return (a | 0) + (b | 0) + (c | 0); } var r = 0;
			for (var i = 0; i < 50; i++) { var a = i % 3 ? [i, 1] : [i]; r += f(...a) + f.apply(null, a); } r`, bytecode.OpArrayPlainLen, 0},
		{"spread holey", `function f(a, b) { return (a | 0) + (b | 0); } var r = 0;
			for (var i = 0; i < 10; i++) { var a = [, i]; r += f(...a); } r`, bytecode.OpArrayPlainLen, 10},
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
