//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// toStringValues is the JavaScript source of an array of Numbers to format, the shortest round-trip
// digits, exponents, signed zero, NaN and the infinities among them, then a sweep of integers,
// fractions, powers of two and of ten.
const toStringValues = `var vals = [0, -0, 1, -1, 7, 10, 100, 123456789, 2147483647, 2147483648, 4294967296, -2147483648,
	9007199254740991, 9007199254740992, 9007199254740993, 1e20, 1e21, 1e22, 123456789012345680000, 1e300,
	1.7976931348623157e308, 5e-324, 2.2250738585072014e-308, 1e-6, 1e-7, 0.000001234, 1.5, -2.5, 0.1, 0.5,
	0.30000000000000004, 100.25, 4.35, 1 / 3, 2 / 3, NaN, Infinity, -Infinity, 1e21 + 1, 0.1 + 0.7, 3.14159];
	for (var i = 0; i < 100; i++) vals.push(i * 0.37, i * i * i * 1234.5, Math.pow(2, i - 50), Math.pow(10, i - 50), -i / 3, i * 1e15 + 0.5);
	` + toStringPrims

// toStringPrims is the JavaScript source of an array of the primitives that are no Number or String.
// The cases over them alone leave toStringValues out: its additions make Numbers, which hand off
// where the allocation buffer fills, and where that falls moves with every allocation the realm makes.
const toStringPrims = `var prims = [undefined, null, true, false];`

// TestToStringKernel: ToString of a Number, undefined, null or a Boolean (a template literal's
// substitution) and a string joined with one on its left are made in machine code and agree with the
// bytecode tier under GC stress, every Number formatted as ToString does. handoffs counts the
// instructions that hand off with no stress: none, but a few for a Number when the allocation buffer
// is full (the kernel asks for room). Every operand that could run code or throw (an object, a
// Symbol, a BigInt), a left side that is no ASCII string and a Number or primitive on the left hand off
// and give the bytecode tier's answer.
func TestToStringKernel(t *testing.T) {
	for _, c := range []struct {
		name, src      string
		toString, adds int
	}{
		{"template numbers", toStringValues + `function f(x) { return "<" + ` + "`${x}`" + `+ ">"; }
			var r = []; for (var k = 0; k < 3; k++) for (var i = 0; i < vals.length; i++) r.push(f(vals[i])); r.join("")`, 4, 4},
		{"template primitives", toStringPrims + `function f(x) { return ` + "`a${x}b${x}c`" + `; }
			var r = []; for (var k = 0; k < 20; k++) for (var i = 0; i < prims.length; i++) r.push(f(prims[i])); r.join("|")`, 0, 0},
		{"template strings", `function f(x) { return ` + "`[${x}]`" + `; } var r = ""; for (var i = 0; i < 30; i++) r = f("s" + i) + f(""); r`, 0, 0},
		{"concat numbers", toStringValues + `function g(s, x) { return s + x; }
			var ss = ["", "a", "abc", "abcdefghij".repeat(40)], r = [];
			for (var k = 0; k < 1; k++) for (var j = 0; j < ss.length; j++) for (var i = 0; i < vals.length; i++) r.push(g(ss[j], vals[i]));
			r.join("")`, 4, 4},
		{"concat primitives", toStringPrims + `function g(s, x) { return s + x; }
			var ss = ["", "x", "y".repeat(300)], r = [];
			for (var k = 0; k < 20; k++) for (var j = 0; j < ss.length; j++) for (var i = 0; i < prims.length; i++) r.push(g(ss[j], prims[i]));
			r.join("|")`, 0, 0},
		{"number left", `function g(x, s) { return x + s; } var r = []; for (var i = 0; i < 30; i++) r.push(g(i, "a"), g(true, "b"), g(null, "c"), g(undefined, "d")); r.join()`, 0, 120},
		{"non-ASCII left", `function g(s, x) { return s + x; } var r = []; for (var i = 0; i < 30; i++) r.push(g("é", i), g("é", true), g("aሴ", 1.5)); r.join()`, 0, 90},
		{"objects", `function g(s, x) { return s + x; } function f(x) { return ` + "`${x}`" + `; }
			var log = [], o = {toString() { log.push("t"); return "T"; }, valueOf() { log.push("v"); return 7; }}, r = [];
			for (var i = 0; i < 20; i++) r.push(g("a", o), f(o), g("a", [1, 2]), f([3]), g("a", {}), f(new Number(5)), g("a", new String("q")), g("a", function () {}));
			r.join() + log.join("")`, 80, 100},
		{"symbol", `function g(s, x) { return s + x; } function f(x) { return ` + "`${x}`" + `; } var r = "";
			for (var i = 0; i < 20; i++) { try { g("a", Symbol("s")); } catch (e) { r += e.constructor.name; } try { f(Symbol("s")); } catch (e) { r += e.constructor.name; } } r`, 20, 20},
		{"bigint", `function g(s, x) { return s + x; } function f(x) { return ` + "`${x}`" + `; } var r = [];
			for (var i = 0; i < 20; i++) r.push(g("a", 10n ** BigInt(i)), f(-(2n ** BigInt(i)))); r.join()`, 20, 20},
		{"patched prototypes", `Number.prototype.toString = function () { return "N"; }; Boolean.prototype.toString = function () { return "B"; };
			Number.prototype.valueOf = function () { return 9; }; function g(s, x) { return s + x; } function f(x) { return ` + "`${x}`" + `; }
			var r = []; for (var i = 0; i < 20; i++) r.push(g("a", i), g("a", true), f(i), f(false), g("a", undefined), g("a", null)); r.join()`, 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runStressed(t, p, false)
			if got := runStressed(t, p, true); got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			var toString, adds int
			ZZBaselineStepHook = func(op bytecode.Op) {
				switch op {
				case bytecode.OpToString:
					toString++
				case bytecode.OpAdd:
					adds++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q unstressed, bytecode %q", got, want)
			}
			if (toString > c.toString || adds > c.adds) && boundsHold() {
				t.Fatalf("%d TOSTRING and %d ADD handoffs, want at most %d and %d", toString, adds, c.toString, c.adds)
			}
		})
	}
}
