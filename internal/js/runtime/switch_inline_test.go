//go:build arm64 || amd64

package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestSmallIntSwitchInMachineCode: switches over small-integer cases (a jump table when they are dense,
// int32 compares when not), and lone === and !== tests of a small integer, answer in machine code what
// the bytecode tier answers, over integers inside and outside the cases, ±0, fractions, NaN, the
// infinities, numbers past int32 and every other kind, through duplicate cases, fallthrough, a default
// between cases, chains a non-integer case splits, case expressions that branch into a test (|| ?: ??),
// a chain past maxSwitchValues, a generator resumed ahead of a chain and a chain under a handler; none
// of their tests is handed to the bytecode tier.
func TestSmallIntSwitchInMachineCode(t *testing.T) {
	const fns = `
var vals = [0, -0, 1, 2, 3, 4, 5, 6, 7, 9, -1, -2, -3, 100, 4095, -4095, 5000, -5000, 32767, -32768, 0.5, -0.5, 2.5, NaN, Infinity, -Infinity,
	2147483647, -2147483648, 2147483648, 4294967297, -4294967296, 1e300, "1", "0", true, false, null, undefined, {}, [], 1n, 0n, Symbol.iterator];
function dense(x) { switch (x) { case 0: return "z"; case 1: return "a"; case 2: return "b"; case 3: return "c"; case 5: return "e"; case 2: return "dup"; } return "-"; }
function sparse(x) { switch (x) { case 1: return "a"; case -3: return "m3"; case 4095: return "big"; case -4095: return "nbig"; case 5000: return "k"; case -5000: return "nk"; case 32767: return "max"; case -32768: return "min"; default: return "d"; } }
function fall(x) { let s = ""; switch (x) { case 1: s += "1"; case 2: s += "2"; break; default: s += "d"; case 3: s += "3"; case -1: s += "m"; } return s; }
function neg(x) { switch (x) { case -2: return "m2"; case -1: return "m1"; case 0: return "z"; case 1: return "p1"; } return "-"; }
function cond(x) { let n = 0; if (x === 3) n += 1; if (x !== 3) n += 2; if (-3 === x) n += 4; n += x === 7 ? 8 : 0; n += x !== 7 ? 16 : 0; return n; }
function loop(n) { let c = 0; for (let i = 0; i < n; i++) { switch (i % 4) { case 0: c += 1; break; case 1: c += 10; break; case 2: c += 100; break; case 3: c += 1000; break; } } return c; }
function* gen(xs) { for (const x of xs) { const y = yield x; switch (y) { case 1: yield "one"; break; case 2: case 3: yield "few"; break; default: yield "many"; } } }
function guarded(x) { try { switch (x) { case 1: throw new Error("one"); case 2: return "two"; } return "none"; } catch (e) { return e.message; } finally { x = 0; } }
function genRun(v) { const g = gen([v, v]); const out = [g.next().value]; for (const y of [1, 3, 9, 2]) out.push(g.next(y).value); return out.join(); }
`
	p := compileProgram(t, fns+`function mixed(x, y) { switch (x) { case 1: return "a"; case y: return "y"; case 3: return "c"; case "1": return "s"; case 4: return "d"; } return "-"; }
		var out = vals.map(v => [dense(v), sparse(v), fall(v), neg(v), mixed(v, 2), cond(v), guarded(v), genRun(v)].join(":")).join("|") + "|" + loop(103); out`)
	if got, want := runGetPropProgram(t, p, true), runGetPropProgram(t, p, false); got != want {
		t.Fatalf("native %q\nbytecode %q", got, want)
	}
	p = compileProgram(t, `function or(x, y) { switch (x) { case (y || 1): return "one"; case 2: return "two"; case 3: return "three"; } return "-"; }
		function tern(x, c) { switch (x) { case (c ? 1 : 2): return "c"; case 3: return "three"; case 4: return "four"; } return "-"; }
		function nullish(x, y) { switch (x) { case 1: return "a"; case (y ?? 2): return "b"; case 3: return "c"; } return "-"; }
		function big(x) { switch (x) { `+strings.Repeat("case -5000: ", 70000)+`return "hit"; case 7: return "seven"; } return "none"; }
		var out = [];
		for (const x of [0, 1, 2, 3, 4, 5, "1"]) for (const y of [0, 1, 2, 7, null, undefined]) out.push(or(x, y) + tern(x, y) + nullish(x, y));
		out.push(big(-5000), big(7), big(1.5), big("s"), big(8)); out.join()`)
	if got, want := runGetPropProgram(t, p, true), runGetPropProgram(t, p, false); got != want {
		t.Fatalf("native %q\nbytecode %q", got, want)
	}
	p = compileProgram(t, fns+`var out = ""; for (let i = 0; i < 3; i++) out = vals.map(v => [dense(v), sparse(v), fall(v), neg(v), cond(v)].join(":")).join("|") + "|" + loop(50); out`)
	want := runGetPropProgram(t, p, false)
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpJumpIfStrictEq || op == bytecode.OpJumpIfStrictNeq || op == bytecode.OpLoadSmallInt {
			n++
		}
	}
	got := runGetPropProgram(t, p, true)
	ZZBaselineStepHook = nil
	if got != want || n != 0 {
		t.Fatalf("native %q, bytecode %q, %d case tests handed off", got, want, n)
	}
}
