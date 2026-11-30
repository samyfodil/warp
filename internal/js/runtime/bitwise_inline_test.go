//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestBitwiseInMachineCode: & | ^ << >> >>> and ~ of Numbers run inline give what the bytecode tier
// gives at the edges of ToInt32 (fractions, -0, 2^31, 2^32 and past, the int64 range, NaN, Infinity)
// and of the shift counts, and those whose truncation fits an int64 need no kernel or handoff.
func TestBitwiseInMachineCode(t *testing.T) {
	p := compileProgram(t, `var xs = [0, -0, 1, -1, 1.9, -1.9, 5, 31, 32, 33, 2147483647, 2147483648, -2147483648, -2147483649,
			4294967295, 4294967296, 4294967301, 2 ** 53 + 2, -(2 ** 60), 2 ** 62 + 2 ** 40, 2 ** 63, -(2 ** 63), 2 ** 70 + 2 ** 33, NaN, Infinity, -Infinity, 0.5e-300];
		var out = [];
		function ops(a, b) { return [a & b, a | b, a ^ b, a << b, a >> b, a >>> b, ~a]; }
		for (const a of xs) for (const b of xs) out.push(ops(a, b).join());
		out.join("|")`)
	if got, want := runGetPropProgram(t, p, true), runGetPropProgram(t, p, false); got != want {
		t.Fatalf("native and bytecode differ:\nnative   %.300s\nbytecode %.300s", got, want)
	}
	p = compileProgram(t, `function run() { let h = 0; for (let i = 0; i < 300; i++) { h = (h ^ i) * 31 | 0; h = (h << 3) + (h >>> 7) - (h >> 2); h = ~h & 0x7fffffff; } return h; } run()`)
	want := runGetPropProgram(t, p, false)
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op >= bytecode.OpBitAnd && op <= bytecode.OpUShr || op == bytecode.OpBitNot {
			n++
		}
	}
	got := runGetPropProgram(t, p, true)
	ZZBaselineStepHook = nil
	if got != want || n != 0 {
		t.Fatalf("native %q, bytecode %q, %d handed off", got, want, n)
	}
}
