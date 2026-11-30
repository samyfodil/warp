//go:build arm64 || amd64

package runtime

import (
	"regexp"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestStrictEqualityInMachineCode: === and !== as values, as fused conditions and as switch case tests
// answer in machine code what the bytecode tier answers, over every pairing of a set that holds each
// kind: Numbers (NaN, ±0), Booleans, undefined, null, objects, functions, symbols, strings (flat,
// concatenated, interned or not), BigInts. A pairing of identity kinds or Numbers never calls the
// kernel's way out, the bytecode tier.
func TestStrictEqualityInMachineCode(t *testing.T) {
	const prelude = `var o = {}, f = function () {}, s = Symbol("s"), str = "ab", cat = ["a", "b"].join(""), rope = "x".repeat(40) + "y";
		var vals = [0, -0, 1, 1.5, NaN, Infinity, true, false, undefined, null, o, {}, f, s, Symbol("s"), str, cat, "ab", "abc", rope, "x".repeat(40) + "y", 10n, 10n, 11n, "0", "1", "true"];`
	for _, c := range []struct{ name, src string }{
		{"values", `function eq(a, b) { return a === b; } function ne(a, b) { return a !== b; }
			var out = ""; for (const a of vals) for (const b of vals) out += (eq(a, b) ? 1 : 0) + "" + (ne(a, b) ? 1 : 0); out`},
		{"conditions", `function eq(a, b) { if (a === b) return 1; return 0; } function ne(a, b) { if (a !== b) return 1; return 0; }
			function loop(a, b) { let n = 0; while (a !== b && n < 2) n++; return n; }
			var out = ""; for (const a of vals) for (const b of vals) out += eq(a, b) + "" + ne(a, b) + loop(a, b); out`},
		{"switch", `function sw(x) { switch (x) { case 0: return "zero"; case 1: return "one"; case "ab": return "ab"; case true: return "t";
				case undefined: return "u"; case null: return "n"; case o: return "o"; case s: return "s"; case 10n: return "big"; case NaN: return "nan"; default: return "d"; } }
			var out = vals.map(sw).join(); out`},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, prelude+c.src)
			if got, want := runGetPropProgram(t, p, true), runGetPropProgram(t, p, false); got != want {
				t.Fatalf("native %q\nbytecode %q", got, want)
			}
		})
	}
	// The conditions and the case tests are single fused instructions.
	dis := bytecode.Disassemble(compileProgram(t, `function f(a, b) { if (a === b) return 1; if (a !== b) return 2; switch (a) { case 1: return 3; } }`))
	if !strings.Contains(dis, "JUMPIFSTRICTEQ") || !strings.Contains(dis, "JUMPIFSTRICTNEQ") || regexp.MustCompile(`\bSTRICTN?EQ\b`).MatchString(dis) {
		t.Fatalf("not fused:\n%s", dis)
	}
	p := compileProgram(t, `var o = {}, xs = [0, -0, 1, NaN, true, undefined, null, o, {}], c = 0;
		function f(a, b) { if (a === b) c++; if (a !== b) c += 2; c += (a === b) ? 4 : 0; switch (a) { case 1: c += 8; break; case o: c += 16; } }
		for (const a of xs) for (const b of xs) f(a, b); c`)
	want := runGetPropProgram(t, p, false)
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		switch op {
		case bytecode.OpStrictEq, bytecode.OpStrictNeq, bytecode.OpJumpIfStrictEq, bytecode.OpJumpIfStrictNeq:
			n++
		}
	}
	got := runGetPropProgram(t, p, true)
	ZZBaselineStepHook = nil
	if got != want || n != 0 {
		t.Fatalf("native %q, bytecode %q, %d strict equalities handed off", got, want, n)
	}
}
