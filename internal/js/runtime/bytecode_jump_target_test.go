package runtime

import (
	"strconv"
	"strings"
	"testing"
)

// TestLargeFunctionJumpTargets pins that a function's size does not decide whether it compiles.
//
// A branch target is counted in instructions, with its high 8 bits in the instruction's byte 1
// (bytecode.MaxTarget / TargetAt / Emitter.EmitJump/PatchTarget), so the ceiling is 16,777,215
// instructions. A function with a single jump and more than 8,191 instructions must compile
// (ECMA-262 20.2.1.1.1 CreateDynamicFunction step 21 throws only when the parse fails; node and bun
// return the callable). The "over the old limit" rows pin that; the "under the old limit" rows are
// ordinary control flow (loops, labeled continue, switch, try/catch/finally, ?: && || ??, optional
// chaining, for-of, for-in, generators, recursion) whose exact values must not move. Wants agree
// with node and bun.
func TestLargeFunctionJumpTargets(t *testing.T) {
	// repeat builds a function body of n copies of stmt — a statement list, never a nested
	// expression, so the parser's recursion depth stays flat however large n gets.
	repeat := func(stmt string, n int) string {
		var b strings.Builder
		b.Grow(len(stmt) * n)
		for i := 0; i < n; i++ {
			b.WriteString(stmt)
		}
		return b.String()
	}
	// dynFn wraps a function body in the reported shape: build it with `new Function`, evaluate
	// `call` (JS with the built function bound to f), and report either the value or the error NAME.
	// The construction is INSIDE the try, so a capacity bail reads back as the value
	// "ERR:SyntaxError" — precisely the divergence from node/bun this test exists for — instead of
	// escaping as an opaque uncaught throw.
	dynFn := func(params, body, call string) string {
		mk := `new Function(`
		if params != "" {
			mk += strconv.Quote(params) + `, `
		}
		mk += strconv.Quote(body) + `)`
		return `var out; try { var f = ` + mk + `; out = "ok:" + (` + call + `); }` +
			` catch (e) { out = "ERR:" + e.name; } out;`
	}
	// switchBody is the reported repro shape: n cases, every one of which contributes a backpatched
	// case-start target and a backpatched `break`.
	switchBody := func(n int) string {
		var b strings.Builder
		b.WriteString("var r='none'; switch(k){")
		for i := 0; i < n; i++ {
			b.WriteString("case " + strconv.Itoa(i) + ": r = 'v" + strconv.Itoa(i) + "'; break;")
		}
		b.WriteString("} return r;")
		return b.String()
	}
	// addChain is an additive chain of n `+x` terms plus one `if`, straddling the 0xFFFF byte boundary
	// of the old encoding.
	addChain := func(n int) string {
		return "var y = 0" + repeat("+x", n) + "; if (y > 0) y += 1; return y;"
	}

	cases := []struct {
		name string
		src  string
		want string
	}{
		// // ── over the old limit ──────────────
		{
			// The switch table's ~1,400 case-start patches all land past the old 8,191-instruction ceiling.
			name: "1400-case switch via new Function",
			src:  dynFn("k", switchBody(1400), "f(1399)"),
			want: "ok:v1399",
		},
		{
			// The bundler shape at full size: ~85,000 instructions, so the case table's own targets need byte 1.
			// Calls hit the last case, the first case and the no-match edge, so a target that lost its high
			// byte answers wrongly rather than merely refusing to compile.
			name: "12000-case switch via new Function",
			src:  dynFn("k", switchBody(12000), `f(11999) + "/" + f(0) + "/" + f(-1)`),
			want: "ok:v11999/v0/none",
		},
		{
			// 8,190 `+x` terms and one `if`, one branch past the boundary.
			name: "8190-term additive chain then an if",
			src:  dynFn("x", addChain(8190), "f(1)"),
			want: "ok:8191",
		},
		{
			// ~3,000 statements then one `if`: the jump is the LAST instruction, so its target is
			// the largest one in the function.
			name: "3000 statements then an if",
			src:  dynFn("", "var s=0;"+repeat("s+=1;", 3000)+"if (s > 0) s += 100; return s;", "f()"),
			want: "ok:3100",
		},
		{
			// Position dependence: a loop at the END of a long function. Its back-edge target (an
			// EmitJump, not a backpatch) and its exit target are both past the old ceiling.
			name: "loop after 5000 statements",
			src:  dynFn("", "var s=0;"+repeat("s+=1;", 5000)+"for (var j=0;j<3;j++) s+=10; return s;", "f()"),
			want: "ok:5030",
		},
		{
			// OpPushHandler carries a target too — the catch/finally block PC the runtime resumes
			// at. A try region opened past the old ceiling exercises it on every tier.
			name: "try/catch/finally after 4000 statements",
			src: dynFn("", "var s=0; var log='';"+repeat("s+=1;", 4000)+
				"try { s += 1; throw new Error('x'); } catch (e) { log += 'C'; } finally { log += 'F'; }"+
				"return log + ':' + s;", "f()"),
			want: "ok:CF:4001",
		},
		{
			// Not `new Function`: a plain script, so the whole program must compile.
			name: "plain-source function past the limit",
			src:  "function big(){ var s=0;" + repeat("s+=1;", 3000) + "if (s > 0) s += 100; return s; } '' + big();",
			want: "3100",
		},
		{
			// Past 65,536 instructions: the target no longer fits operand A at all, so this row is
			// the one that pins byte 1 (the high 8 bits) being both written and read. It carries a
			// wide FORWARD target (the trailing if) and a wide BACK-EDGE (the loop header).
			name: "70000 statements then a loop and an if",
			src: dynFn("", "var s=0;"+repeat("s+=1;", 70000)+
				"for (var j=0;j<3;j++) s+=10; if (s > 0) s += 7; return s;", "f()"),
			want: "ok:70037",
		},
		{
			// The mirror image: a loop whose BODY is huge. The header is at a small index (a narrow
			// back-edge) while the loop-exit branch reaches past 65,536 — the two halves of one
			// loop encoded differently.
			name: "loop with a 20000-statement body",
			src: dynFn("", "var s=0; var n=0; while (n < 2) {"+repeat("s+=1;", 20000)+
				"n++; } if (s > 0) s += 7; return s;", "f()"),
			want: "ok:40007",
		},

		// ── under the old limit: ordinary control flow, which must not move ────────────────
		{
			name: "loops, labels, switch, try, and the short-circuit operators",
			src: `var out = "";
for (var i = 0; i < 5; i++) { if (i === 2) continue; if (i === 4) break; out += i; }
var j = 0; while (j < 3) { out += "w" + j; j++; }
do { out += "d"; j--; } while (j > 1);
outer: for (var a = 0; a < 3; a++) { for (var b = 0; b < 3; b++) { if (b === 1) continue outer; out += "" + a + b; } }
switch (2) { case 1: out += "one"; case 2: out += "two"; case 3: out += "three"; break; default: out += "def"; }
switch (99) { case 1: out += "x"; break; default: out += "D"; }
try { throw new Error("e"); } catch (e) { out += "C"; } finally { out += "F"; }
try { out += "T"; } finally { out += "G"; }
out += (1 < 2 ? "t" : "f");
out += (0 || "or") + (1 && "and") + (null ?? "nul");
var o = null; out += (o?.x === undefined ? "opt" : "bad");
for (var k of [1, 2, 3]) { if (k === 2) continue; out += "L" + k; }
for (var p in { z: 1 }) out += p;
out;`,
			want: "013w0w1w2dd001020twothreeDCFTGtorandnuloptL1L3z",
		},
		{
			name: "generator suspend points, recursion, and a loop-built array",
			src: `var out = "";
function* g() { for (var i = 0; i < 3; i++) { if (i === 1) continue; yield i; } try { yield 9; } finally { out += "gf"; } }
var it = g();
var r = it.next(); out += r.value;
r = it.next(); out += r.value;
r = it.next(); out += r.value;
out += it.return(0).done;
function fact(n) { var t = 1; for (var i = 2; i <= n; i++) t *= i; return t; }
out += ":" + fact(6);
function fib(n) { return n < 2 ? n : fib(n - 1) + fib(n - 2); }
out += ":" + fib(12);
var arr = []; for (var i = 0; i < 10; i++) { if (i % 2) arr.push(i); }
out += ":" + arr.join(",");
out;`,
			want: "029true:720:144:1,3,5,7,9",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := evalStr(t, tc.src); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
