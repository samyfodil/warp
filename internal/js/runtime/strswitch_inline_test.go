//go:build arm64 || amd64

package runtime

import "testing"

// TestStringSwitchInMachineCode: switches over string cases, and lone === and !== tests of a string
// literal, answer in machine code what the bytecode tier answers, for literals (interned), strings made
// at run time (ropes, flat strings that are not interned, the empty string), numbers and every other
// kind, through duplicate cases, fallthrough, a default between cases, chains a non-string case splits,
// case expressions that branch into a test (|| ?: ??) and a chain inside a loop.
func TestStringSwitchInMachineCode(t *testing.T) {
	p := compileProgram(t, `
var d = "d", made = [d + "iv", ("sp" + d.slice(1)).slice(0), ["s", "p", "a", "n"].join(""), "xdiv".substring(1), "DIV".toLowerCase(), " span ".trim(),
	"gmi".split("").reverse().join(""), "di".concat("v"), String.fromCharCode(97), JSON.parse('"img"'), "", "x".repeat(0)];
var vals = ["div", "span", "img", "a", "p", "", "DIV", "divx", "1", 1, 0, -0, NaN, true, false, null, undefined, {}, [], 1n, Symbol.iterator].concat(made);
function tag(x) { switch (x) { case "div": return 1; case "span": return 2; case "img": return 3; case "a": return 4; case "div": return 5; case "": return 6; } return 0; }
function fall(x) { let s = ""; switch (x) { case "a": s += "a"; case "b": s += "b"; break; default: s += "d"; case "c": s += "c"; case "img": s += "i"; } return s; }
function mixed(x, y) { switch (x) { case "div": return "a"; case y: return "y"; case "span": return "b"; case 1: return "one"; case "img": return "c"; case "p": return "pp"; } return "-"; }
function cond(x) { let n = 0; if (x === "div") n += 1; if (x !== "div") n += 2; if ("" === x) n += 4; n += x === "a" ? 8 : 0; n += x !== "a" ? 16 : 0; return n; }
function or(x, y) { switch (x) { case (y || "div"): return "one"; case "span": return "two"; case "img": return "three"; } return "-"; }
function tern(x, c) { switch (x) { case (c ? "div" : "span"): return "c"; case "img": return "three"; case "a": return "four"; } return "-"; }
function nullish(x, y) { switch (x) { case "div": return "a"; case (y ?? "span"): return "b"; case "img": return "c"; } return "-"; }
function loop(xs) { let c = 0; for (let i = 0; i < 40; i++) { switch (xs[i % xs.length]) { case "div": c += 1; break; case "span": c += 10; break; case "img": c += 100; break; default: c += 1000; } } return c; }
var out = vals.map(v => [tag(v), fall(v), mixed(v, "a"), mixed(v, 1), cond(v), or(v, ""), or(v, "a"), tern(v, 1), tern(v, 0), nullish(v, null), nullish(v, "a")].join(":")).join("|");
out + "|" + loop(vals) + "|" + loop(made)`)
	if got, want := runGetPropProgram(t, p, true), runGetPropProgram(t, p, false); got != want {
		t.Fatalf("native %q\nbytecode %q", got, want)
	}
}

// TestKnownBooleanBranches: a JUMPIFFALSE or JUMPIFTRUE right after an operator whose answer is always a
// Boolean (! === !== == != < <= > >= typeof-is nullish-test instanceof in) branches on its payload alone
// in machine code, as the bytecode tier does, and one a branch also reaches keeps its full test.
func TestKnownBooleanBranches(t *testing.T) {
	p := compileProgram(t, `
var vals = [0, -0, 1, NaN, "", "a", "1", null, undefined, true, false, {}, [], 1n, Symbol.iterator, function () {}];
function f(a, b) {
	var o = typeof a === "object" && a !== null ? a : {x: 1};
	return [!a || 1, !b && 2, a === b && 3, a !== b || 4, a == b && 5, a != b || 6, (typeof a === "number") && 7, (typeof b !== "string") || 8,
		(a == null) && 9, (b === undefined) || 10, (o instanceof Array) && 11, ("x" in o) || 12,
		typeof a === "number" && typeof b === "number" ? [a < b && 13, a <= b || 14, a > b && 15, a >= b || 16].join() : "-",
		(a ? b : !b) && 17, (a, !b) || 18].join(";");
}
var out = [];
for (const a of vals) for (const b of vals) out.push(f(a, b));
out.join("|")`)
	if got, want := runGetPropProgram(t, p, true), runGetPropProgram(t, p, false); got != want {
		t.Fatalf("native %q\nbytecode %q", got, want)
	}
}

// TestReturnUndefinedInMachineCode: a function's implicit return, `return;` and a return of a slot just
// set to undefined answer undefined in machine code, from plain functions, arrows, methods, constructors
// (which answer this), a return a branch reaches, and ones under try/finally, in generators and in async
// functions, which keep their own return.
func TestReturnUndefinedInMachineCode(t *testing.T) {
	p := compileProgram(t, `
var log = [];
function a() {}
function b(x) { if (x) return; log.push(1); }
function c(x) { let u; if (x) { u = 1; } return u; }
var d = (x) => { log.push(x); };
var o = { m(x) { if (x) { return; } else { log.push(2); } } };
function K(x) { this.x = x; return; }
class B { constructor() { this.b = 1; } }
class D extends B { constructor() { super(); return; } }
function f(x) { try { if (x) return; } finally { log.push(3); } }
function* g() { yield 1; return; }
async function h() { return; }
var r = [a(), b(0), b(1), c(0), c(1), d(5), o.m(0), o.m(1), new K(7).x, new D().b, f(0), f(1), [...g()].length, typeof h()];
r.map(String).join() + "|" + log.join()`)
	if got, want := runGetPropProgram(t, p, true), runGetPropProgram(t, p, false); got != want || got != "undefined,undefined,undefined,undefined,1,undefined,undefined,undefined,7,1,undefined,undefined,1,object|1,5,2,3,3" {
		t.Fatalf("native %q\nbytecode %q", got, want)
	}
}

// TestConstantEqualityInMachineCode: === and !== of a value and a constant the instruction before loaded
// (small integers, other Numbers, ±0, NaN, undefined, null, Booleans), as a value and as a branch,
// answer in machine code what the bytecode tier answers over every kind.
func TestConstantEqualityInMachineCode(t *testing.T) {
	p := compileProgram(t, `
var vals = [0, -0, 1, -1, 2, 0.5, 1e300, NaN, Infinity, "", "1", "a", null, undefined, true, false, {}, [], 1n, 0n, Symbol.iterator, function () {}];
function val(x) {
	return [x === 1, x !== 1, x === -0, x !== 0, x === 0.5, x === 1e300, x === NaN, x !== NaN, x === void 0, x !== void 0,
		x === null, x !== null, x === true, x !== false, 2 === x, x === -32768, x === 70000].map(Number).join("");
}
function br(x) {
	let s = "";
	if (x === 1) s += "a"; if (x !== 1) s += "b"; if (x === 0) s += "c"; if (x === 0.5) s += "d"; if (x !== NaN) s += "e";
	if (x === void 0) s += "f"; if (x !== void 0) s += "g"; if (x === null) s += "h"; if (x !== null) s += "i";
	if (x === true) s += "j"; if (x !== false) s += "k"; if (x === 1e300) s += "l"; if (null === x) s += "m";
	return s;
}
vals.map(v => val(v) + ":" + br(v)).join("|")`)
	if got, want := runGetPropProgram(t, p, true), runGetPropProgram(t, p, false); got != want {
		t.Fatalf("native %q\nbytecode %q", got, want)
	}
}
