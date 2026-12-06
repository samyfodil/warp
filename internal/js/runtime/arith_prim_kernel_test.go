//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestArithPrimitiveOperands: + - * /, ++ and -- take a Boolean, undefined or null as its Number, and
// the bitwise operators as ToInt32 of it, in machine code; == and != of two operands of one type
// compare there as === does. Each case agrees with the bytecode tier, and the first ones hand none of
// these operators off. A string +, == of two types, of ropes or of BigInts may hand off, and agree.
func TestArithPrimitiveOperands(t *testing.T) {
	ops := map[bytecode.Op]bool{bytecode.OpAdd: true, bytecode.OpSub: true, bytecode.OpMul: true, bytecode.OpDiv: true,
		bytecode.OpInc: true, bytecode.OpBitAnd: true, bytecode.OpBitOr: true, bytecode.OpBitXor: true,
		bytecode.OpShl: true, bytecode.OpShr: true, bytecode.OpUShr: true, bytecode.OpBitNot: true, bytecode.OpEq: true,
		bytecode.OpNeq: true}
	for _, c := range []struct {
		name, src string
		checked   bool
	}{
		{"arith", `function f(x, y) { return [x * y, y * x, x + y, y - x, x / y, y / 2] }
			var vs = [true, false, null, undefined, 3, -0.5], r = [];
			for (var i = 0; i < 300; i++) r.push(f(vs[i % 6], vs[(i * 5 + 1) % 6]).join()); r.join("|")`, true},
		{"inc dec", `function f(x) { var a = x, b = x; a++; b--; return [a, b] }
			var vs = [true, false, null, undefined, 7], r = []; for (var i = 0; i < 300; i++) r.push(f(vs[i % 5]).join()); r.join("|")`, true},
		{"bitwise", `function f(x, y) { return [x & y, x | y, x ^ y, x << y, x >> y, x >>> y, ~x] }
			var vs = [true, false, null, undefined, 5, -1, 2147483648, 1.5], r = [];
			for (var i = 0; i < 300; i++) r.push(f(vs[i % 8], vs[(i * 3 + 1) % 8]).join()); r.join("|")`, true},
		{"equality", `function f(x, y) { return [x == y, x != y] } var o = {}, p = {};
			var ps = [[1, 1], [1, 2], [NaN, NaN], [0, -0], ["a", "a"], ["a", "b"], [o, o], [o, p],
				[null, null], [undefined, undefined], [true, true], [true, false]], r = [];
			for (var i = 0; i < 300; i++) { var q = ps[i % ps.length]; r.push(f(q[0], q[1]).join()) } r.join("|")`, true},
		{"mixed", `function f(x, y) { return [x == y, x != y, x + y, y + x] } var o = {toString() { return "o" }};
			var ps = [[1, "1"], [null, undefined], [0, false], ["", 0], [o, "o"], ["a", true], [undefined, 0], [null, 0],
				["ab", "a" + "b"], [10n, 10n], [1n, 2n]], r = [];
			for (var i = 0; i < 300; i++) { var q = ps[i % ps.length]; r.push(f(q[0], q[1]).join()) } r.join("|")`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if ops[op] {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if c.checked && n != 0 {
				t.Fatalf("%d handoffs of an operator", n)
			}
		})
	}
}
