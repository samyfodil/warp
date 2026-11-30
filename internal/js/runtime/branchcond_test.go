//go:build arm64 || amd64

package runtime

import "testing"

// TestBranchConditions: conditions of if, while, do-while, for and ?: built from !, && and ||, typeof and null / undefined tests, which branch
// on each operand instead of computing a value, evaluate their operands in order, each at most once,
// and take the branch node takes, on both tiers; the answer is node's.
func TestBranchConditions(t *testing.T) {
	const src = `
var log = [];
function v(tag, x) { log.push(tag); return x; }
var vals = [0, -0, 1, NaN, "", "a", null, undefined, true, false, {}, [], 0n, 1n];
function f1(a, b) { if (!a) return "n"; return "y"; }
function f2(a, b) { if (!!a && !b) return "x"; else return "z"; }
function f3(a, b) { if (v("a", a) && v("b", b)) return "and"; return "-"; }
function f4(a, b) { if (v("a", a) || v("b", b)) return "or"; return "-"; }
function f5(a, b) { if (!(v("a", a) && v("b", b))) return "nand"; return "-"; }
function f6(a, b) { if (!(v("a", a) || v("b", b))) return "nor"; return "-"; }
function f7(a, b) { if (a === b || !(a !== b)) return "eq"; if (!(a === b) && a !== 1) return "ne"; return "one"; }
function f8(a, b) { if ((a && b) || (!a && !b)) return "same"; return "diff"; }
function f9(a, b) { if (typeof a !== "object" && !(a < 1) || a == null) return "t"; return "f"; }
function f10(a, b) { let n = 0; while (!(n > 3) && (a || n < 2)) n++; for (let i = 0; !(i >= 3) && !b; i++) n += 10; do n += 100; while (n < 300 && !a); return n; }
function f11(a, b) { var s = ""; for (var i = 0; i < 3 && (a || i < 1) || (b && i < 2); i++) s += i; return s; }
function f12(a, b) { let x = a, y = b; if (x) { if (!y) return "x!y"; return "xy"; } else if (y || !x && y) return "!xy"; return "!x!y"; }
function f13(a, b) { if ((a, b)) return "seq"; if (a ? b : !b) return "tern"; if (a ?? b) return "nullish"; return "-"; }
function f14(a, b) { return [!a ? 1 : 2, a && !b ? 3 : 4, (v("a", a) || v("b", b)) ? 5 : 6, a === b ? 7 : a !== 1 ? 8 : 9, !(a && b) ? (b ? 10 : 11) : 12].join(""); }
function f15(a, b) { let s = ""; if (typeof a === "number" || a === undefined) s += "n"; if (!(typeof b !== "string") && b !== null) s += "s"; if (a == null || b === null) s += "z";
  while (typeof a !== "object" && a !== void 0 && s.length < 6) s += "w"; return s + (typeof b === "boolean" ? "b" : a === null ? "l" : "-"); }
var out = [];
for (var a of vals) for (var b of vals) {
  log.length = 0;
  out.push([f1(a, b), f2(a, b), f3(a, b), f4(a, b), f5(a, b), f6(a, b), f7(a, b), f8(a, b), f9(a, b), f10(a, b), f11(a, b), f12(a, b), f13(a, b), f14(a, b), f15(a, b), log.join("")].join(","));
}
var res = out.join("|");
var h = 0; for (var i = 0; i < res.length; i++) h = (h * 31 + res.charCodeAt(i)) | 0;
h + ":" + res.length + ":" + out[17] + ":" + out[100]`
	const want = "403275550:12716:n,z,-,-,nand,nor,ne,same,f,332,0,!x!y,tern,146811,nwwwww-,aabaabab:n,z,-,or,nand,-,ne,diff,t,302,01,!xy,seq,145810,nz-,aabaabab"
	for _, native := range []bool{false, true} {
		if got := evalStrTier(t, src, boolOpt(native)...); got != want {
			t.Errorf("native %v: %q, want %q", native, got, want)
		}
	}
}
