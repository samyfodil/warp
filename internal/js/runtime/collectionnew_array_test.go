//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

type collectionArrayCase struct {
	name, src string
	max, min  int
}

// runCollectionArrayCases runs each source on both tiers, plain and under GC stress, and counts the
// CONSTRUCTs that hand off: at most max when max is not negative, at least min.
func runCollectionArrayCases(t *testing.T, cases []collectionArrayCase) {
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runStressed(t, p, false)
			if got := runStressed(t, p, true); got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpConstruct {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q unstressed, bytecode %q", got, want)
			}
			if c.max >= 0 && n > c.max && boundsHold() {
				t.Fatalf("%d CONSTRUCT handoffs, want at most %d", n, c.max)
			}
			if n < c.min {
				t.Fatalf("%d CONSTRUCT handoffs, want at least %d", n, c.min)
			}
		})
	}
}

// TestCollectionNewArray: new Map(a) and new Set(a) of a plain array build the table in machine code
// and agree with the bytecode tier under GC stress: duplicate keys keep the first entry's place and the
// last value, -0 is +0, NaN is one key, strings are equal by content, the table is presized for the
// length so it never grows while it is built, and grows, shrinks and iterates after as one built by
// adding. None of them hands off but for a construct or two the allocation buffer cannot fit (Go
// refills it) or that runs before the realm's for-of block is armed: a refused array hands off at
// every construct.
func TestCollectionNewArray(t *testing.T) {
	runCollectionArrayCases(t, []collectionArrayCase{
		{"map keys", `function f(a) { return new Map(a); } var o = {v: 1}, fn = function () {}, s = Symbol("s"), r = "",
			src = [["a", 1], [2, "b"], [o, o], [fn, 3], [true, 4], [null, 5], [undefined, 6], [s, 7], [NaN, 8], [-0, 9], ["a", 10], [0, 11], [NaN, 12], [false, 13]];
			for (var i = 0; i < 30; i++) { var m = f(src); m.set("z", i); r = m.size + ":" + [...m.values()].join("|") + ":" + m.get("a") + m.get(0) + m.get(NaN) + (m.get(o) === o) + m.get(fn) + m.get(true) + m.get(null) + m.get(undefined) + m.get(s) + m.get(false) + src.length + Object.is([...m.keys()][9], 0); } r`, 2, 0},
		{"set values", `function f(a) { return new Set(a); } var o = {}, r = "", src = ["a", 1, 1.5, null, undefined, NaN, NaN, -0, 0, "a", o, o, true, 1];
			for (var i = 0; i < 30; i++) { var s = f(src); s.add(i); r = s.size + ":" + [...s].join("|") + s.has(NaN) + s.has(o) + s.has(0) + Object.is([...s][6], 0) + (Object.getPrototypeOf(s) === Set.prototype); } r`, 2, 0},
		{"numbers", `function f(a) { return new Map(a); } function g(a) { return new Set(a); } var r = "";
			for (var i = 0; i < 30; i++) { var m = f([[1, 2], [3, 4], [1, 5], [NaN, 6], [-0, 7], [0, 8]]), s = g([1, 2, 3, 2, 1, 1.5, 2.5, 1.5, NaN, NaN, -0, 0]);
				r = m.size + ":" + [...m].join("|") + s.size + ":" + [...s].join("|") + m.get(NaN) + m.get(0) + s.has(0); } r`, 2, 0},
		{"mixed pairs", `function f(a) { return new Map(a); } var r = "";
			for (var i = 0; i < 30; i++) { var m = f([[1, "a"], ["b", 2], [3.5, 4.5], [{}, [1]], [2, undefined]]); r = m.size + ":" + m.get(1) + m.get("b") + m.get(3.5) + m.get(2) + m.has(2) + m.get(5); } r`, 2, 0},
		{"lengths", `function f(a) { return new Map(a); } function g(a) { return new Set(a); } var r = "";
			for (var n of [0, 1, 3, 4, 5, 8, 9, 33, 100, 1000]) { var a = [], b = [];
				for (var j = 0; j < n; j++) { a.push(["k" + (j % 600), j]); b.push("k" + (j % 600)); }
				for (var i = 0; i < 6; i++) { var m = f(a), s = g(b); m.set("x", 1); s.add("x"); r += n + ":" + m.size + s.size + m.get("k0") + m.get("k" + (n - 1)) + [...s].length + ","; } } r`, 4, 0},
		{"after", `function f(a) { return new Map(a); } var src = [["a", 1], ["b", 2], ["c", 3]], r = "";
			for (var i = 0; i < 30; i++) { var m = f(src); src[0][1] = i; src.push(["d", i]); src.pop(); m.delete("b"); for (var k = 0; k < 40; k++) m.set(k, k);
				for (var k = 0; k < 40; k += 3) m.delete(k); var t = 0; m.forEach(function (v) { t += v; }); r = m.size + ":" + t + m.get("a") + m.has("b") + m.get("c"); } r`, 2, 0},
		{"strings", `function f(a) { return new Map(a); } function g(a) { return new Set(a); } var r = "", big = "x".repeat(300), src = [], keys = [];
			for (var j = 0; j < 20; j++) { src.push(["k" + (j % 7), j], ["k" + (j % 7) + "", j * 2]); keys.push("k" + (j % 7)); }
			src.push([big + "y", 1], [big + "y", 2], [big, 3], ["é" + j, 4], ["é" + j, 5]); keys.push(big + "y", big + "y", big);
			for (var i = 0; i < 30; i++) { var m = f(src), s = g(keys); r = m.size + ":" + [...m.values()].join("|") + s.size + m.get(big + "y") + m.get("k3") + s.has("k6"); } r`, -1, 0},
		{"empty", `function f(a) { return new Map(a); } var r = 0; for (var i = 0; i < 30; i++) r += f([]).size + new Set([]).size; r`, 2, 0},
	})
}

// TestCollectionNewArrayRefusals: every array whose iteration or adder could be observed, or that the
// kernel does not read, hands off and gives the bytecode tier's answer: holes (read through the
// prototype), accessor, frozen and sparse elements, entries that are not arrays of the prototype or lack
// an element, array subclasses, own properties, BigInt keys and a length past the bound, then a patched
// @@iterator, next and adder, and a subclass.
func TestCollectionNewArrayRefusals(t *testing.T) {
	runCollectionArrayCases(t, []collectionArrayCase{
		{"hole", `function f(a) { try { return new Map(a).size; } catch (e) { return e.constructor.name; } } var a = [[1, 2], , [3, 4]], r = "";
			for (var i = 0; i < 20; i++) r += f(a); Array.prototype[1] = [9, 9]; r += f(a) + [...new Map(a).keys()].join(); delete Array.prototype[1]; r`, -1, 20},
		{"sparse", `function f(a) { return [...new Set(a)].length; } var a = [1, 2]; a[100] = 3; var r = ""; for (var i = 0; i < 20; i++) r += f(a);
			Array.prototype[50] = 7; r + f(a); `, -1, 20},
		{"accessor", `var calls = 0, a = [["a", 1]], e = [1, 2]; Object.defineProperty(a, 1, {get() { calls++; return ["b", 2]; }, enumerable: true});
			Object.defineProperty(e, 0, {get() { calls++; return 5; }, enumerable: true}); a[2] = e; function f(x) { return new Map(x).size; } var r = ""; for (var i = 0; i < 20; i++) r += f(a);
			var s = [1]; Object.defineProperty(s, 1, {get() { calls++; return 2; }, enumerable: true}); r + calls + new Set(s).size`, -1, 20},
		{"short entry", `function f(a) { var m = new Map(a); return m.size + ":" + m.get(1) + m.has(2) + m.get(3); } var r = ""; for (var i = 0; i < 20; i++) r = f([[1], [2, 3], [3, undefined, 4], []]); r`, -1, 20},
		{"object entry", `function f(a) { try { var m = new Map(a); return [...m].join(); } catch (e) { return e.constructor.name; } } var r = "";
			for (var i = 0; i < 20; i++) r = f([{0: "a", 1: "b"}]) + f(["ab"]) + f([1]) + f([null]) + f([[1, 2], new String("xy")]); r`, -1, 20},
		{"entry subclass", `class A extends Array {} function f(a) { return [...new Map(a)].join(); } var e = A.from([1, 2]), r = ""; for (var i = 0; i < 20; i++) r = f([e, [3, 4]]); r`, -1, 20},
		{"entry prototype", `function f(a) { return [...new Map(a)].join(); } var e = [1, 2]; Object.setPrototypeOf(e, null); var r = ""; for (var i = 0; i < 20; i++) r = f([e, [3, 4]]); r`, -1, 20},
		{"array subclass", `class A extends Array {} function f(a) { return [...new Set(a)].join(); } var a = A.from([1, 2, 3]), r = ""; for (var i = 0; i < 20; i++) r = f(a); r`, -1, 20},
		{"own property", `function f(a) { return [...new Set(a)].join(); } var a = [1, 2]; a.x = 3; var r = ""; for (var i = 0; i < 20; i++) r = f(a); r`, -1, 20},
		{"frozen", `function f(a) { return [...new Map(a)].join(); } var a = Object.freeze([Object.freeze([1, 2]), [3, 4]]), b = [Object.freeze(["k", "v"])], r = "";
			for (var i = 0; i < 20; i++) r = f(a) + f(b) + [...new Set(Object.freeze([1, 2]))].join(); r`, -1, 20},
		{"bigint", `function f(a) { return new Set(a).size; } function g(a) { return new Map(a).size; } var r = ""; for (var i = 0; i < 20; i++) r = f([1n, 1n, 2n, 1]) + ":" + g([[1n, 1], [1n, 2], [2, 3]]); r`, -1, 20},
		{"beyond the bound", `function f(a) { return new Map(a).size; } function g(a) { return new Set(a).size; } var a = [], b = []; for (var j = 0; j < 5000; j++) { a.push([j, j]); b.push(j); }
			var r = ""; for (var i = 0; i < 5; i++) r += f(a) + ":" + g(b); r`, -1, 10},
		{"rope key", `function f(a) { return [...new Map(a).keys()].join().length; } var big = "x".repeat(2000), t = "t".repeat(2000), a = [[big + t, 1], [big + t, 2], [t + big, 3]], r = "";
			for (var i = 0; i < 20; i++) r += f(a); r`, -1, 0},
		{"patched iterator", `function f(a) { return new Map(a).size; } var a = [[1, 2], [3, 4]], r = ""; for (var i = 0; i < 20; i++) r += f(a);
			Array.prototype[Symbol.iterator] = function* () { yield [8, 8]; }; r + f(a) + [...new Set(a)].length + [...new Map(a).keys()].join()`, -1, 3},
		{"patched next", `function f(a) { return new Set(a).size; } var a = [1, 2, 3], r = ""; for (var i = 0; i < 20; i++) r += f(a);
			var it = Object.getPrototypeOf([][Symbol.iterator]()), next = it.next, n = 0; it.next = function () { n++; return next.call(this); }; r + f(a) + n`, -1, 1},
		{"patched adder", `function f(a) { return new Map(a).size; } var a = [[1, 1], [2, 2]], r = "", calls = 0; for (var i = 0; i < 20; i++) r += f(a);
			var set = Map.prototype.set; Map.prototype.set = function (k, v) { calls++; return set.call(this, k, v); }; r + f(a) + calls`, -1, 1},
		{"patched add", `function f(a) { return new Set(a).size; } var a = [1, 2, 3], r = "", calls = 0; for (var i = 0; i < 20; i++) r += f(a);
			var add = Set.prototype.add; Set.prototype.add = function (v) { calls++; return add.call(this, v); }; r + f(a) + calls`, -1, 1},
		// A subclass enters Map and Set from machine code (handSuperCall) with no CONSTRUCT handoff:
		// the overriding set and add show in the answer the bytecode tier agrees with.
		{"subclass", `class M extends Map { set(k, v) { return super.set(k, v * 10); } } class S extends Set { add(v) { return super.add(v + 1); } } function f(a) { return [...new M(a).values()].join() + [...new S(a.map(function (e) { return e[0]; }))].join(); }
			var a = [[1, 1], [2, 2]], r = ""; for (var i = 0; i < 10; i++) r = f(a); r`, -1, 0},
	})
}
