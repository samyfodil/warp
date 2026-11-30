//go:build arm64 || amd64

package runtime

import (
	"regexp"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestTruthinessInMachineCode: conditions and ! over every kind answer in machine code what the
// bytecode tier answers: undefined, null, objects, functions, ±0, NaN and other Numbers inline,
// strings, BigInts and symbols through the kernel; `!0` and `!1` are constants. Inline kinds never
// leave machine code.
func TestTruthinessInMachineCode(t *testing.T) {
	p := compileProgram(t, `var vals = [undefined, null, {}, [], function () {}, 0, -0, NaN, 1, -2.5, Infinity, "", "a", 0n, 1n, Symbol(), true, false];
		function c(x) { if (x) return 1; return 0; } function w(x) { let n = 0; while (!x && n < 2) n++; return n; }
		function nt(x) { return !x; } function nn(x) { return !!x; }
		var out = vals.map(x => c(x) + "" + w(x) + nt(x) + nn(x)).join() + "|" + [!0, !1, !"", !"x", !null, !!0, !!1].join(); out`)
	if got, want := runGetPropProgram(t, p, true), runGetPropProgram(t, p, false); got != want {
		t.Fatalf("native %q\nbytecode %q", got, want)
	}
	if dis := bytecode.Disassemble(compileProgram(t, `function f() { return [!0, !1, !!"x"]; }`)); regexp.MustCompile(`\bNOT\b`).MatchString(dis) {
		t.Fatalf("! over a literal not folded:\n%s", dis)
	}
	p = compileProgram(t, `var vals = [undefined, null, {}, function () {}, 0, -0, NaN, 3], s = 0;
		function f(x) { if (x) s++; if (!x) s += 2; while (x && s % 7 == 0) s++; } for (let i = 0; i < 10; i++) for (const v of vals) f(v); s`)
	want := runGetPropProgram(t, p, false)
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpJumpIfTrue || op == bytecode.OpJumpIfFalse || op == bytecode.OpNot {
			n++
		}
	}
	got := runGetPropProgram(t, p, true)
	ZZBaselineStepHook = nil
	if got != want || n != 0 {
		t.Fatalf("native %q, bytecode %q, %d truth tests handed off", got, want, n)
	}
}
