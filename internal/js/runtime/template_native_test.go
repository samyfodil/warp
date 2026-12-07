//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Hand-written templates (docs/71) link moves, constants, + and -, < and <=, and the jumps of
// baseline functions: their answers are the bytecode tier's, through NaN, -0, Booleans, undefined and
// null tests, loop back edges, and operands they hand to the bytecode tier (strings, objects, BigInt).
func TestTemplatesMatchBytecode(t *testing.T) {
	const src = `
"use strict";
function arith(a, b) { let x = a + b, y = a - b; return [x, y, a < b, a <= b, b < a, b <= a]; }
function loop(n) { let s = 0, t = 0; for (let i = 0; i < n; i = i + 1) { s = s + i; t = t - 0.5; } return s + t; }
function truthy(v) { if (v) return 1; return 0; }
function falsy(v) { while (!v) { return 1; } return 0; }
function probe() {
  const out = [];
  const vals = [1, -1, 0, -0, 0.5, NaN, Infinity, -Infinity, 1e300];
  for (const a of vals) for (const b of vals) out.push(arith(a, b).map(v => Object.is(v, -0) ? "-0" : String(v)).join(","));
  out.push(arith("x", 1).join(","), arith(1, "2").join(","), arith(2n, 3n).map(String).join(","), arith({ valueOf() { return 4; } }, 1).join(","));
  out.push(loop(1000), loop(0));
  for (const v of [true, false, undefined, null, 0, -0, NaN, 3, "", "s", {}, 0n, 1n]) out.push(truthy(v) + "" + falsy(v));
  return out.join("|");
}
probe`
	checkTemplates(t, src)
}

// Hand-written kernels (docs/71) for closures, boxes, upvalues, this, ===, NOT, the bitwise operators,
// * and /, > and >=, the fused compare-and-jumps and ??: their answers are the bytecode tier's,
// through the TDZ, derived constructors, -0 and NaN, strings that are not the same cell, BigInts,
// out-of-range shift operands, object values stored into boxes, and enough boxes to collect.
func TestHandKernelsMatchBytecode(t *testing.T) {
	const src = `
"use strict";
const show = v => typeof v === "number" && Object.is(v, -0) ? "-0" : String(v);
function eq(a, b) { return [a === b, a !== b, !a, !b]; }
function bits(a, b) { return [a & b, a | b, a ^ b, a << b, a >> b, a >>> b, a * b, a / b, a > b, a >= b]; }
function counter() { let n = 0; const inc = () => { n = n + 1; return n; }; inc(); inc(); return [n, inc()]; }
function boxes(x) { let y = x; function get() { return y; } function set(v) { y = v; } set(get() + 1); return get(); }
function objbox() { let o = { k: 1 }; const g = () => o; o = { k: 2 }; return g().k; }
function tdzRead() { const g = () => z; try { return [g][0](); } catch (e) { return e.constructor.name; } let z = 1; }
function tdzWrite() { const f = () => { w = 2; }; try { [f][0](); } catch (e) { return e.constructor.name; } let w = 1; return w; }
class A { constructor(v) { this.v = v; } get() { return this.v; } }
class B extends A { constructor(v) { super(v * 2); } }
class C extends A { constructor() { let r; try { r = this.v; } catch (e) { r = e.constructor.name; super(1); } this.r = r; } }
function nullish(v) { return v ?? "d"; }
function loops(n) { let s = 0; for (let i = n; i > 0; i = i - 1) s = s + i; let j = 0; while (j >= -3) j = j - 1; let k = 0; while (!(k > 5)) k = k + 2; return s + j + k; }
function many() { const fs = []; for (let i = 0; i < 20000; i = i + 1) { let v = i; fs.push(() => v); } let s = 0; for (const f of fs) s = s + f(); return s; }
function probe() {
  const out = [];
  const o = {}, sym = Symbol("s"), f = () => 1, ab = "a" + String.fromCharCode(98);
  const pairs = [[1, 1], [NaN, NaN], [0, -0], ["ab", ab], ["ab", "ab"], ["", ""], [null, undefined], [undefined, undefined],
    [null, null], [{}, {}], [o, o], [sym, sym], [sym, Symbol("s")], [1n, 1n], [1n, 2n], [true, 1], [true, true], ["1", 1], [f, f], [o, f]];
  for (const [a, b] of pairs) out.push(eq(a, b).join(","));
  const vals = [1, -1, 3.7, -3.7, 2 ** 31, 2 ** 32 + 5, 2 ** 53, NaN, Infinity, 0, -0, 1e300, 31, 32, 33];
  for (const a of vals) for (const b of vals) out.push(bits(a, b).map(show).join(","));
  out.push(bits("3", 1).join(","));
  try { out.push(bits(5n, 1n).join(",")); } catch (e) { out.push(e.constructor.name); } // 5n >>> 1n throws
  out.push(counter().join(","), boxes(1), boxes("s"), objbox(), tdzRead(), tdzWrite());
  out.push(new B(3).get(), new C().r, new A(7).get());
  for (const v of [null, undefined, 0, "", false, NaN, o]) out.push(String(nullish(v)));
  out.push(loops(10), loops(0), many());
  return out.join("|");
}
probe`
	checkTemplates(t, src)
}

// checkTemplates runs src's function three times on the bytecode tier and on baseline code, and
// wants the same answer.
func checkTemplates(t *testing.T, src string) {
	t.Helper()
	run := func(native bool) string {
		t.Helper()
		defer SetBaselineForTest(native)()
		var opts []Option
		if native {
			opts = append(opts, WithNative())
		}
		p := compileProgram(t, src)
		v := New(mem.New(1<<24, 1<<18), opts...)
		if native {
			if err := v.LoadProgram(p); err != nil {
				t.Fatal(err)
			}
		} else if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		fn, err := v.Run()
		if err != nil {
			t.Fatal(err)
		}
		var res string
		for range 3 {
			r, err := v.Call(fn, value.Undefined, nil)
			if err != nil {
				t.Fatalf("native %v: %v", native, err)
			}
			res = v.ToString(r)
		}
		return res
	}
	if got, want := run(true), run(false); got != want {
		t.Fatalf("baseline code answers\n%q\nthe bytecode tier answers\n%q", got, want)
	}
}

// A property read of a plain object runs in its kernel (jitcore.HandGetProp): own data properties
// from the cache, from the direct block on a cache miss, and a class's methods from the prototype's
// cached entry, with only each site's first reads handed to the bytecode tier, which fills the cache.
// Getters, objects past the direct block, deleted and shadowed properties, arrays, functions and
// strings give the bytecode tier's answers.
func TestGetPropKernel(t *testing.T) {
	const src = `
"use strict";
class P { constructor(x) { this.x = x; this.y = x + 1; } m() { return this.x; } get g() { return this.y; } }
function own(o) { return o.x + o.y; }
function method(o) { return o.m(); }
function getter(o) { return o.g; }
function wide(o) { return o.k9 + o.k0; }
function poly(o) { return o.x; }
function probe() {
  let s = 0;
  const p = new P(2), q = new P(3), lit = { x: 5, y: 6 }, w = {};
  for (let i = 0; i < 12; i = i + 1) w["k" + i] = i;
  for (let i = 0; i < 2000; i = i + 1) s = s + own(i & 1 ? p : lit) + method(i & 1 ? p : q);
  const out = [s];
  out.push(getter(p), wide(w), poly([1, 2]), poly(function () {}), poly("str"));
  const d = { x: 1, y: 2 }; delete d.x; out.push(poly(d), own(d));
  const sh = Object.create(p); sh.x = 9; out.push(method(sh), poly(sh));
  const pr = Object.create({ x: 4 }); out.push(poly(pr));
  return out.join(",");
}
probe`
	steps := map[bytecode.Op]int{}
	ZZBaselineStepHook = func(op bytecode.Op) { steps[op]++ }
	defer func() { ZZBaselineStepHook = nil }()
	checkTemplates(t, src)
	// Two runs of checkTemplates' three calls on baseline code; each site's first reads miss.
	if n := steps[bytecode.OpGetProp]; n > 200 {
		t.Fatalf("%d property reads handed to the bytecode tier", n)
	} else {
		t.Logf("%d property reads handed to the bytecode tier", n)
	}
}

// A call of a JavaScript function with code runs in its kernel (jitcore.HandCall): the callee's
// frame is pushed and entered in machine code and returns to the site, so only each callee's first
// call (before it links) and the calls the kernel leaves to the bytecode tier (builtins, rest
// parameters, a sloppy callee's primitive this) are handed off. Recursion, methods, closures,
// missing and extra arguments, arguments.length, a throw caught by a caller and a sloppy callee's
// this give the bytecode tier's answers.
func TestCallKernel(t *testing.T) {
	const src = `
function fib(n) { return n < 2 ? n : fib(n - 1) + fib(n - 2); }
class C { constructor(k) { this.k = k; } add(x) { return this.k + x; } }
function mk(k) { return function (x) { return x * k; }; }
function opt(a, b, c) { return "" + a + b + c; }
function count() { return arguments.length; }
function rest(...xs) { return xs.length; }
function thrower(x) { if (x > 3) throw new Error("t" + x); return x; }
function catcher(x) { try { return thrower(x); } catch (e) { return e.message; } }
function sloppyThis() { return typeof this; }
function probe() {
  const out = [fib(20)];
  const c = new C(5), f = mk(3);
  let s = 0;
  for (let i = 0; i < 1000; i = i + 1) s = s + c.add(i) + f(i);
  out.push(s, opt(1), opt(1, 2, 3, 4), count(1, 2, 3), rest(1, 2), catcher(2), catcher(7));
  out.push(sloppyThis(), sloppyThis.call(1), Math.max(1, 2), [3, 1, 2].map(f).join());
  return out.join(",");
}
probe`
	steps := map[bytecode.Op]int{}
	ZZBaselineStepHook = func(op bytecode.Op) { steps[op]++ }
	defer func() { ZZBaselineStepHook = nil }()
	checkTemplates(t, src)
	// fib(20) alone makes 21,891 calls a run.
	if n := steps[bytecode.OpCall]; n > 100 {
		t.Fatalf("%d calls handed to the bytecode tier", n)
	} else {
		t.Logf("%d calls handed to the bytecode tier", n)
	}
}

// An object literal's keys are defined in their kernel (jitcore.HandDefineProp): appended to the
// fresh object's direct block. Duplicate keys, a literal past the direct block, accessor and computed
// keys and a __proto__ key give the bytecode tier's answers, every object reading back alike.
func TestDefinePropKernel(t *testing.T) {
	const src = `
"use strict";
function lit(i) { return { a: i, b: "s", c: null, d: { e: i } }; }
function dup(i) { return { a: 1, b: 2, a: i }; }
function wide(i) { return { k0: 0, k1: 1, k2: 2, k3: 3, k4: 4, k5: 5, k6: 6, k7: 7, k8: 8, k9: i }; }
function mixed(i) { return { get g() { return i; }, ["c" + i]: i, __proto__: { p: 1 }, q: i }; }
function probe() {
  let s = 0;
  for (let i = 0; i < 2000; i = i + 1) { const o = lit(i); s = s + o.a + o.d.e; }
  const out = [s, JSON.stringify(lit(3)), JSON.stringify(dup(9)), JSON.stringify(wide(5))];
  const m = mixed(4); out.push(m.g, m.c4, m.p, m.q, Object.keys(m).join());
  return out.join("|");
}
probe`
	steps := map[bytecode.Op]int{}
	ZZBaselineStepHook = func(op bytecode.Op) { steps[op]++ }
	defer func() { ZZBaselineStepHook = nil }()
	checkTemplates(t, src)
	if n := steps[bytecode.OpDefineProp]; n > 100 {
		t.Fatalf("%d defines handed to the bytecode tier", n)
	} else {
		t.Logf("%d defines handed to the bytecode tier", n)
	}
}

// A free global's read runs in its kernel (jitcore.HandGetGlobal) through the global box cache,
// which the read's handoff fills: a var, a function, a builtin and a script-level let and const,
// each after its first read. A reassigned global reads its new value; typeof of an undeclared
// name, a ReferenceError and a let read before its initialization give the bytecode tier's answers.
func TestGetGlobalKernel(t *testing.T) {
	const src = `
var g = 1;
let lx = 2;
const cx = 3;
function helper() { return 4; }
function reads() { return g + lx + cx + helper() + Math.abs(-1); }
function undeclared() { try { return nope; } catch (e) { return e.constructor.name; } }
function early() { try { return late; } catch (e) { return e.constructor.name; } }
early();
let late = 9;
function probe() {
  let s = 0;
  for (let i = 0; i < 2000; i = i + 1) s = s + reads();
  g = 10; lx = 20;
  return [s, reads(), typeof nope, undeclared(), early()].join(",");
}
probe`
	steps := map[bytecode.Op]int{}
	ZZBaselineStepHook = func(op bytecode.Op) { steps[op]++ }
	defer func() { ZZBaselineStepHook = nil }()
	checkTemplates(t, src)
	if n := steps[bytecode.OpGetGlobal] + steps[bytecode.OpGetGlobalLex]; n > 100 {
		t.Fatalf("%d global reads handed to the bytecode tier", n)
	} else {
		t.Logf("%d global reads handed to the bytecode tier", n)
	}
}

// Empty objects are born in their kernel (jitcore.HandNewObject) and array elements are read in
// theirs (jitcore.HandGetIndex): packed, holey, double and int arrays by an index below the length.
// Holes, indices past the length, fractional, negative and string keys, typed arrays, strings and
// objects with index keys give the bytecode tier's answers, and enough objects to collect read back.
func TestNewObjectGetIndexKernels(t *testing.T) {
	const src = `
"use strict";
function sum(a) { let s = 0; for (let i = 0; i < a.length; i = i + 1) s = s + a[i]; return s; }
function at(a, k) { return a[k]; }
function births(n) { let keep = []; for (let i = 0; i < n; i = i + 1) { const o = {}; o.v = i; if (i % 100 === 0) keep.push(o); } return keep.length + keep[3].v; }
function probe() {
  const ints = [], dbl = [], mixed = [1, "x", null, {}, 2.5];
  for (let i = 0; i < 500; i = i + 1) { ints.push(i); dbl.push(i + 0.5); }
  const holey = [1, , 3]; const sparse = []; sparse[1000] = 7;
  const out = [sum(ints), sum(dbl), String(at(mixed, 1)), String(at(mixed, 3)), String(at(holey, 1))];
  out.push(String(at(ints, 500)), String(at(ints, 1.5)), String(at(ints, -1)), String(at(ints, "2")), at(sparse, 1000));
  out.push(at(new Float64Array([1.5, 2.5]), 1), at("abc", 1), at({ 0: "z" }, 0), births(20000));
  const pr = [0, 1]; Object.setPrototypeOf(pr, [9, 9, 9]); out.push(at(pr, 2));
  return out.join(",");
}
probe`
	steps := map[bytecode.Op]int{}
	ZZBaselineStepHook = func(op bytecode.Op) { steps[op]++ }
	defer func() { ZZBaselineStepHook = nil }()
	checkTemplates(t, src)
	if n := steps[bytecode.OpGetIndex]; n > 100 {
		t.Fatalf("%d element reads handed to the bytecode tier", n)
	} else {
		t.Logf("%d element reads handed to the bytecode tier", n)
	}
	if n := steps[bytecode.OpNewObject]; n > 20000/50 && boundsHold() { // a refill of the allocation buffer hands off
		t.Fatalf("%d object births handed to the bytecode tier", n)
	} else {
		t.Logf("%d object births handed to the bytecode tier", n)
	}
}

// A write to an object's own writable data property runs in its kernel (jitcore.HandSetProp)
// through the per-name inline cache. New properties, a setter, a frozen object and a non-writable
// property under strict mode give the bytecode tier's answers.
func TestSetPropKernel(t *testing.T) {
	const src = `
"use strict";
function bump(o, v) { o.n = o.n + v; o.s = "x" + v; o.r = o; }
function add(o) { o.fresh = 1; }
function probe() {
  const o = { n: 0, s: "", r: null };
  for (let i = 0; i < 3000; i = i + 1) bump(o, i);
  const out = [o.n, o.s, o.r === o];
  const a = {}; add(a); out.push(a.fresh);
  let seen = 0; const st = { set n(v) { seen = v; }, get n() { return 1; } }; bump(st, 5); out.push(seen);
  const fz = Object.freeze({ n: 1, s: "", r: null });
  try { bump(fz, 1); } catch (e) { out.push(e.constructor.name); }
  const ro = { s: "", r: null }; Object.defineProperty(ro, "n", { value: 2, writable: false });
  try { bump(ro, 1); } catch (e) { out.push(e.constructor.name, ro.n); }
  return out.join(",");
}
probe`
	steps := map[bytecode.Op]int{}
	ZZBaselineStepHook = func(op bytecode.Op) { steps[op]++ }
	defer func() { ZZBaselineStepHook = nil }()
	checkTemplates(t, src)
	if n := steps[bytecode.OpSetProp]; n > 100 {
		t.Fatalf("%d property writes handed to the bytecode tier", n)
	} else {
		t.Logf("%d property writes handed to the bytecode tier", n)
	}
}

// Nullish tests and typeof tests are kind tests inline, ++ and -- of a Number run in the arithmetic
// kernel, ToString of a string and the coercible check of an object stay inline. Every typeof name,
// ++ of a BigInt, a string and an object, and the destructuring of null give the bytecode tier's
// answers.
func TestSmallOpTemplates(t *testing.T) {
	const src = `
"use strict";
function kinds(v) {
  return [v === null, v === undefined, v == null, typeof v === "number", typeof v === "string", typeof v === "object",
    typeof v === "function", typeof v === "undefined", typeof v === "boolean", typeof v === "symbol", typeof v === "bigint"].map(Number).join("");
}
function incs(v) { let x = v; x++; let y = v; y--; let z = v; ++z; return [x, y, z].map(String).join(";"); }
function post(v) { let x = v; const old = x++; const o = { n: v }; const old2 = o.n--; return [old, x, old2, o.n].map(String).join(";"); }
function str(v) { return ` + "`${v}`" + `; }
function coerce(v) { try { const { a } = v; return String(a); } catch (e) { return e.constructor.name; } }
function probe() {
  const out = [];
  let s = 0;
  for (let i = 0; i < 2000; i = i + 1) { s = s + (i === null ? 1 : 0) + (typeof i === "number" ? 1 : 0); let k = i; k++; s = s + k; s = s + (k++); }
  out.push(s);
  for (const v of [null, undefined, 0, -0, 1.5, "s", "", {}, [], () => 1, true, Symbol("q"), 2n]) out.push(kinds(v));
  for (const v of [1, -0.5, NaN, 2n, "4", { valueOf() { return 7; } }]) out.push(incs(v), post(v));
  out.push(str("x"), str(5), str(null), coerce({ a: 1 }), coerce(null), coerce(undefined));
  return out.join("|");
}
probe`
	steps := map[bytecode.Op]int{}
	ZZBaselineStepHook = func(op bytecode.Op) { steps[op]++ }
	defer func() { ZZBaselineStepHook = nil }()
	checkTemplates(t, src)
	if n := steps[bytecode.OpInc] + steps[bytecode.OpNullishTest] + steps[bytecode.OpTypeofIs] + steps[bytecode.OpToNumeric]; n > 100 {
		t.Fatalf("%d of them handed to the bytecode tier", n)
	} else {
		t.Logf("%d of them handed to the bytecode tier", n)
	}
}

// Holes take their element in machine code: [[Set]] into the holes of new Array(n) (references,
// strings, numbers) while no prototype holds an index, proved in the kernel, and the map loop's
// CreateDataProperty into ArrayCreate's holes, which asks nothing of the chain, with few handoffs. An
// inherited index setter (which runs) and its deletion, a frozen or holey array prototype, a
// non-extensible array (sloppy and strict), an own accessor behind a hole, and an Object.prototype
// index read through holes and past the length give the bytecode tier's answers (node v26's).
func TestHoleStoreKernel(t *testing.T) {
	const src = `
function probe() {
  var out = [];
  function fill(a, v) { for (var i = 0; i < a.length; i++) a[i] = v; return a; }
  function fillS(a, v) { "use strict"; for (var i = 0; i < a.length; i++) a[i] = v; return a; }
  function rd(a, i) { return a[i]; }
  var o = {k: 1};
  var big = [];
  for (var r = 0; r < 300; r++) { big = fill(new Array(8), o); fill(new Array(4), "s" + r); fill(new Array(3), r); }
  out.push(big.length, big[7] === o, rd(big, 8), String(rd(new Array(3), 1)));
  var m = [1, 2, 3, 4];
  for (var r = 0; r < 300; r++) var mm = m.map(function (x) { return {x: x}; });
  out.push(mm.length, mm[3].x, JSON.stringify(m.map(function (x) { return "v" + x; })));
  return out.join(";");
}
probe`
	steps := map[bytecode.Op]int{}
	ZZBaselineStepHook = func(op bytecode.Op) { steps[op]++ }
	checkTemplates(t, src)
	ZZBaselineStepHook = nil
	if n := steps[bytecode.OpSetIndex] + steps[bytecode.OpDefineIndex]; n > 100 {
		t.Fatalf("%d hole stores handed to the bytecode tier", n)
	}
	const chains = `
function probe() {
  var out = [];
  function fill(a, v) { for (var i = 0; i < a.length; i++) a[i] = v; return a; }
  function fillS(a, v) { "use strict"; for (var i = 0; i < a.length; i++) a[i] = v; return a; }
  function rd(a, i) { return a[i]; }
  var m = [1, 2, 3, 4];
  var log = [];
  Object.defineProperty(Array.prototype, "3", {set: function (v) { log.push("set" + v); }, get: function () { return "inh"; }, configurable: true});
  var a1 = fill(new Array(5), 7);
  out.push(JSON.stringify(log), String(Object.hasOwn(a1, 3)), rd(a1, 3), rd(new Array(5), 3));
  out.push(JSON.stringify(m.map(function (x) { return x * 2; })), String(log.length));
  delete Array.prototype[3];
  var a2 = fill(new Array(5), 8);
  out.push(String(Object.hasOwn(a2, 3)), rd(a2, 3), String(log.length));
  var p = Object.freeze([9, 9, 9]);
  var b = new Array(3); Object.setPrototypeOf(b, p);
  fill(b, 5); out.push(JSON.stringify(Object.keys(b)), rd(b, 1));
  try { fillS(b, 6); } catch (e) { out.push(e.constructor.name); }
  var p2 = [1, , 3]; var b2 = new Array(3); Object.setPrototypeOf(b2, p2);
  fill(b2, 4); out.push(JSON.stringify(Object.keys(b2)), String(p2[1]));
  var ne = Object.preventExtensions(new Array(3));
  fill(ne, 1); out.push(JSON.stringify(Object.keys(ne)));
  try { fillS(ne, 1); } catch (e) { out.push(e.constructor.name); }
  var na = new Array(3); var nl = [];
  Object.defineProperty(na, "1", {set: function (v) { nl.push(v); }, get: function () { return "own"; }, configurable: true, enumerable: true});
  fill(na, 2); out.push(JSON.stringify(nl), rd(na, 1), JSON.stringify(Object.keys(na)));
  Object.prototype[5] = "op";
  var a3 = new Array(7); fill(a3, 1);
  var a4 = new Array(7);
  out.push(rd(a3, 5), rd(a4, 5), rd([1, 2], 5));
  delete Object.prototype[5];
  out.push(String(rd(a4, 5)), String(rd([1, 2], 5)));
  var s = new Array(4); s[1] = "a"; s[3] = {}; out.push(JSON.stringify(Object.keys(s)), String(s[0]));
  return out.join(";");
}
probe`
	checkTemplates(t, chains)
}

// The inlined array methods' presence test (OpArrayHas) runs in its kernel: elements of packed,
// holey and double arrays, holes and indices past the length while no prototype holds an index, the
// holes of new Array(n), a hole filled and a length cut by the callback, with few handoffs. Indexed
// properties of Array.prototype, Object.prototype or an array prototype, and an own accessor behind
// a hole, give the bytecode tier's answers (node v26's).
func TestArrayHasKernel(t *testing.T) {
	const src = `
function probe() {
  var out = [];
  var a = [1, 2, 3, 4], h = [1, , 3], d = [1.5, 2.5], s = ["x", , "z"];
  var cnt = 0;
  function inc(x) { cnt++; return x; }
  for (var r = 0; r < 300; r++) { a.map(inc); h.forEach(inc); d.map(inc); s.filter(inc); new Array(5).forEach(inc); }
  out.push(cnt, JSON.stringify(h.map(function (x) { return x * 2; })), JSON.stringify(Object.keys(h.map(function (x) { return x; }))));
  out.push(JSON.stringify(s.filter(function () { return true; })), String([, , 1].indexOf(undefined)), String([, , 1].findIndex(function (x) { return x === undefined; })));
  var seen = [];
  var g = [1, , 3];
  g.forEach(function (x, i) { seen.push(i); if (i === 0) g[1] = "late"; });
  out.push(JSON.stringify(seen));
  var sh = [1, 2, 3, 4]; var visit = [];
  sh.forEach(function (x, i) { visit.push(x); if (i === 0) sh.length = 2; });
  out.push(JSON.stringify(visit));
  return out.join(";");
}
probe`
	steps := map[bytecode.Op]int{}
	ZZBaselineStepHook = func(op bytecode.Op) { steps[op]++ }
	checkTemplates(t, src)
	ZZBaselineStepHook = nil
	if n := steps[bytecode.OpArrayHas]; n > 100 {
		t.Fatalf("%d presence tests handed to the bytecode tier", n)
	}
	const chains = `
function probe() {
  var out = [];
  var h = [1, , 3];
  Array.prototype[1] = "proto";
  out.push(JSON.stringify(h.map(function (x) { return x; })));
  var c = 0; h.forEach(function () { c++; }); out.push(c);
  delete Array.prototype[1];
  Object.prototype[1] = "op";
  out.push(JSON.stringify([7, , 9].map(function (x) { return x; })));
  delete Object.prototype[1];
  var p = [, "pp"]; var b = [0, , 2]; Object.setPrototypeOf(b, p);
  out.push(JSON.stringify(Array.prototype.map.call(b, function (x) { return x; })));
  var acc = [1, , 3]; Object.defineProperty(acc, 1, {get: function () { return "g"; }, configurable: true});
  out.push(JSON.stringify(acc.map(function (x) { return x; })));
  return out.join(";");
}
probe`
	checkTemplates(t, chains)
}

// A plain object's index key reads in the get-index kernel as the property its canonical string
// names (webpack's module table keyed by number among them): direct and hash-indexed objects, keys the
// object lacks and keys no object has (undefined), -0, the largest index, a getter, a null-prototype
// object and a class instance, with few handoffs. A fraction, 2**32-1, an array, a proxy, a String
// wrapper or an object with an index on the chain, Object.prototype's index and a frozen object give
// the bytecode tier's answers (node v26's).
func TestPlainIndexKeyKernel(t *testing.T) {
	const src = `
function probe() {
  var out = [];
  function rd(o, k) { return o[k]; }
  var mods = {}; for (var i = 0; i < 500; i++) mods[i * 7 + 3] = "m" + i;
  var cache = {12: "c12"}, small = {0: "a", 1: "b", x: 1};
  var s = 0;
  for (var r = 0; r < 300; r++) { s += rd(mods, 3 + 7 * (r % 400)).length; s += rd(cache, 12).length; s += rd(small, r & 1).length; if (rd(cache, 13) === undefined) s++; if (rd(small, 98765432) === undefined) s++; }
  out.push(s, rd(mods, 4), rd(mods, 3493), rd(small, -0), rd(small, 1.5), rd(small, 4294967294), rd(small, 4294967295));
  var big = {}; big[4294967294] = "max"; big[4294967295] = "past"; out.push(rd(big, 4294967294), rd(big, 4294967295));
  var gt = {get 5() { return "g5"; }}; out.push(rd(gt, 5));
  var nul = Object.create(null); nul[3] = "n3"; out.push(rd(nul, 3), String(rd(nul, 4)));
  class K { constructor() { this[7] = "k7"; } } var kk = new K(); out.push(rd(kk, 7), String(rd(kk, 8)));
  var pa = Object.setPrototypeOf({}, [10, 20, 30]); out.push(rd(pa, 1), String(rd(pa, 5)));
  var pt = Object.setPrototypeOf({}, {9: "inh"}); out.push(rd(pt, 9));
  var px = Object.setPrototypeOf({}, new Proxy({}, {get: function (t, k) { return "px" + String(k); }})); out.push(rd(px, 2));
  var sw = Object.setPrototypeOf({}, new String("abc")); out.push(rd(sw, 1));
  var fz = Object.freeze({2: "f2"}); out.push(rd(fz, 2));
  return out.join(";");
}
probe`
	steps := map[bytecode.Op]int{}
	ZZBaselineStepHook = func(op bytecode.Op) { steps[op]++ }
	checkTemplates(t, src)
	ZZBaselineStepHook = nil
	if n := steps[bytecode.OpGetIndex]; n > 100 {
		t.Fatalf("%d index-key reads handed to the bytecode tier", n)
	}
	const chains = `
function probe() {
  var out = [];
  function rd(o, k) { return o[k]; }
  var small = {0: "a", 1: "b", x: 1};
  Object.prototype[11] = "op11"; out.push(rd({}, 11), rd(small, 11)); delete Object.prototype[11];
  out.push(String(rd({}, 11)), String(rd(small, 11)));
  return out.join(";");
}
probe`
	checkTemplates(t, chains)
}

// The inlined map's ArrayCreate runs in the array-birth kernel: results of 0, 1, 64 and a holey
// array's elements, their holes and growth after, with few handoffs; 65 elements hand off.
func TestArrayCreateKernel(t *testing.T) {
	const src = `
function probe() {
  var out = [];
  function mk(n) { var a = []; for (var i = 0; i < n; i++) a.push(i); return a; }
  function dbl(x) { return x * 2; }
  var a0 = [], a1 = [7], a64 = mk(64), a65 = mk(65), h = [1, , 3];
  var t = 0;
  for (var r = 0; r < 300; r++) { t += a0.map(dbl).length + a1.map(dbl).length + a64.map(dbl).length + h.map(dbl).length; }
  out.push(t, JSON.stringify(a0.map(dbl)), JSON.stringify(a1.map(dbl)), a64.map(dbl)[63], a65.map(dbl)[64], JSON.stringify(h.map(dbl)), String(1 in h.map(dbl)));
  var m = h.map(dbl); m.push(9); m[1] = "f"; out.push(JSON.stringify(m), m.length);
  var e = a0.map(dbl); e.push(1, 2); e[5] = 3; out.push(JSON.stringify(e), e.length);
  var big = a64.map(function (x) { return {x: x}; }); out.push(big[10].x, big.length, JSON.stringify(Object.keys(big).slice(0, 3)));
  out.push(Array.isArray(a1.map(dbl)), Object.getPrototypeOf(a1.map(dbl)) === Array.prototype);
  return out.join(";");
}
probe`
	steps := map[bytecode.Op]int{}
	ZZBaselineStepHook = func(op bytecode.Op) { steps[op]++ }
	checkTemplates(t, src)
	ZZBaselineStepHook = nil
	if n := steps[bytecode.OpArrayCreate]; n > 100 && boundsHold() {
		t.Fatalf("%d array creations handed to the bytecode tier", n)
	}
}

// The inlined map's entry guard runs in its kernel, species included: a hot map with the default
// species, with few handoffs, then Array.prototype.constructor set to a subclass, to a plain function
// and back, Array[@@species] redefined and restored, an own constructor, a subclass instance and a
// constructor getter (read once) give the bytecode tier's answers (node v26's).
func TestMapSpeciesGuardKernel(t *testing.T) {
	const src = `
function probe() {
  var out = [];
  function dbl(x) { return x * 2; }
  var a = [1, 2, 3];
  var t = 0;
  for (var r = 0; r < 300; r++) t += a.map(dbl)[2];
  out.push(t);
  class MyA extends Array {}
  var oc = Array.prototype.constructor;
  Array.prototype.constructor = MyA;
  var m1 = a.map(dbl); out.push(m1 instanceof MyA, JSON.stringify(m1));
  Array.prototype.constructor = function F() {};
  var m2 = a.map(dbl); out.push(m2 instanceof MyA, Array.isArray(m2), JSON.stringify(m2));
  Array.prototype.constructor = oc;
  var m3 = a.map(dbl); out.push(m3 instanceof MyA, Object.getPrototypeOf(m3) === Array.prototype);
  var sd = Object.getOwnPropertyDescriptor(Array, Symbol.species);
  Object.defineProperty(Array, Symbol.species, {get: function () { return MyA; }, configurable: true});
  var m4 = a.map(dbl); out.push(m4 instanceof MyA);
  Object.defineProperty(Array, Symbol.species, sd);
  var m5 = a.map(dbl); out.push(m5 instanceof MyA, JSON.stringify(m5));
  var own = [4, 5]; own.constructor = MyA; out.push(own.map(dbl) instanceof MyA);
  var sub = MyA.from([1, 2]); out.push(sub.map(dbl) instanceof MyA);
  var cnt = 0; var ctorGet = Object.getOwnPropertyDescriptor(Array.prototype, "constructor");
  Object.defineProperty(Array.prototype, "constructor", {get: function () { cnt++; return Array; }, configurable: true});
  a.map(dbl); out.push(cnt);
  Object.defineProperty(Array.prototype, "constructor", ctorGet);
  out.push(a.map(dbl) instanceof MyA, cnt);
  return out.join(";");
}
probe`
	steps := map[bytecode.Op]int{}
	ZZBaselineStepHook = func(op bytecode.Op) { steps[op]++ }
	checkTemplates(t, src)
	ZZBaselineStepHook = nil
	if n := steps[bytecode.OpArrayMethodGuard]; n > 100 {
		t.Fatalf("%d map guards handed to the bytecode tier", n)
	}
}

// for-in's key list (OpEnumKeys) is born in the array kernel for a plain object whose chain adds no
// key: plain literals, a class instance, empty and null-prototype objects, deleted, non-enumerable,
// symbol and accessor own entries, and deletes and adds during the loop, with few handoffs. An
// inherited enumerable or shadowed key, an inherited non-enumerable one, index keys, arrays, strings,
// more than eight keys, a polluted Object.prototype, a function or a proxy on the chain give the
// bytecode tier's answers (node v26's).
func TestEnumKeysKernel(t *testing.T) {
	const src = `
function probe() {
  var out = [];
  function keys(o) { var r = []; for (var k in o) r.push(k); return r.join(","); }
  var o1 = {a: 1, b: 2, c: 3};
  class K { constructor() { this.x = 1; this.y = 2; } m() {} get g() { return 1; } }
  var kk = new K();
  var t = 0;
  for (var r = 0; r < 300; r++) { for (var k in o1) t++; for (var k2 in kk) t++; for (var k3 in {}) t++; }
  out.push(t, keys(o1), keys(kk), keys({}), keys(Object.create(null)));
  var d = {a: 1, b: 2, c: 3}; delete d.b; out.push(keys(d));
  var ne = {a: 1}; Object.defineProperty(ne, "h", {value: 2, enumerable: false}); ne.z = 3; out.push(keys(ne));
  var sy = {a: 1}; sy[Symbol("s")] = 2; sy.b = 3; out.push(keys(sy));
  var ac = {get q() { return 1; }, w: 2}; out.push(keys(ac));
  var nul = Object.create(null); nul.p = 1; nul.q = 2; out.push(keys(nul));
  var del = {a: 1, b: 2, c: 3}; var seen = []; for (var k in del) { seen.push(k); delete del.c; } out.push(seen.join(","));
  var add = {a: 1}; var seen2 = []; for (var k in add) { seen2.push(k); add.b = 2; } out.push(seen2.join(","));
  return out.join(";");
}
probe`
	steps := map[bytecode.Op]int{}
	ZZBaselineStepHook = func(op bytecode.Op) { steps[op]++ }
	checkTemplates(t, src)
	ZZBaselineStepHook = nil
	if n := steps[bytecode.OpEnumKeys]; n > 100 && boundsHold() {
		t.Fatalf("%d for-in key lists handed to the bytecode tier", n)
	}
	const chains = `
function probe() {
  var out = [];
  function keys(o) { var r = []; for (var k in o) r.push(k); return r.join(","); }
  var ih = Object.create({inh: 1, sh: 2}); ih.own = 1; ih.sh = 3; out.push(keys(ih));
  var nh = Object.create(Object.defineProperty({vis: 1}, "hid", {value: 1, enumerable: false})); nh.hid = 2; out.push(keys(nh));
  out.push(keys({2: "x", b: 1, 1: "y"}), keys([5, 6]), keys("ab"));
  var big = {}; for (var i = 0; i < 12; i++) big["k" + i] = i; out.push(keys(big));
  Object.prototype.polluted = 1; out.push(keys({a: 1}), keys(new (class { constructor() { this.z = 1; } })()));
  delete Object.prototype.polluted; out.push(keys({a: 1}));
  var fp = Object.setPrototypeOf({o: 1}, function f() {}); out.push(keys(fp));
  var pp = Object.setPrototypeOf({o: 1}, new Proxy({}, {ownKeys: function () { return ["pk"]; }, getOwnPropertyDescriptor: function () { return {value: 1, enumerable: true, configurable: true}; }})); out.push(keys(pp));
  return out.join(";");
}
probe`
	checkTemplates(t, chains)
}

// A literal's defines past the hash index's threshold run in the define kernel, which asks the index
// for the name and puts the entry in it: a fifty-key literal read back by name, by computed key, with
// in, hasOwnProperty, Object.keys and JSON, with few handoffs; duplicate keys, a delete and re-add,
// growth past a rehash and a getter among them give the bytecode tier's answers (node v26's).
func TestHashedDefineKernel(t *testing.T) {
	const src = `
function probe() {
  var out = [];
  function mk(i) { return {k0: 0, k1: 1, k2: 2, k3: 3, k4: 4, k5: 5, k6: 6, k7: 7, k8: 8, k9: 9, k10: 10, k11: 11, k12: 12, k13: 13, k14: 14, k15: 15, k16: 16, k17: 17, k18: 18, k19: 19, k20: 20, k21: 21, k22: 22, k23: 23, k24: 24, k25: 25, k26: 26, k27: 27, k28: 28, k29: 29, k30: 30, k31: 31, k32: 32, k33: 33, k34: 34, k35: 35, k36: 36, k37: 37, k38: 38, k39: 39, k40: 40, k41: 41, k42: 42, k43: 43, k44: 44, k45: 45, k46: 46, k47: 47, k48: 48, k49: 49}; }
  function dupk() { return {d0: 0, d1: 1, d2: 2, d3: 3, d4: 4, d5: 5, d6: 6, d7: 7, d8: 8, d9: 9, d10: 10, d11: 11, d12: 12, d13: 13, d14: 14, d15: 15, d16: 16, d17: 17, d18: 18, d19: 19, d20: 20, d21: 21, d22: 22, d23: 23, d24: 24, d25: 25, d26: 26, d27: 27, d28: 28, d29: 29, d30: 30, d31: 31, d32: 32, d33: 33, d34: 34, d35: 35, d36: 36, d37: 37, d38: 38, d39: 39, d35: 'again', d39: 'last'}; }
  var o, s = 0;
  for (var r = 0; r < 300; r++) { o = mk(r); s += o.k49 + o.k33 + o.k0; }
  out.push(s, Object.keys(o).length, o.k31, o.k32, o.k45, String("k47" in o), String(o.hasOwnProperty("k48")), String(o.k50));
  var ks = ""; for (var i = 30; i < 50; i++) ks += o["k" + i] + ","; out.push(ks);
  out.push(JSON.stringify(o).length, Object.keys(o).slice(28, 36).join());
  var d = dupk(); out.push(d.d35, d.d39, Object.keys(d).length, Object.keys(d).slice(33).join());
  var m = mk(1); delete m.k40; m.k40 = "re"; out.push(m.k40, Object.keys(m).slice(-2).join(), Object.keys(m).length);
  var p = mk(2); for (var j = 0; j < 40; j++) p["x" + j] = j; out.push(p.x39, p.k49, Object.keys(p).length, p.x0);
  var gs = {k0: 0, k1: 1, k2: 2, k3: 3, k4: 4, k5: 5, k6: 6, k7: 7, k8: 8, k9: 9, k10: 10, k11: 11, k12: 12, k13: 13, k14: 14, k15: 15, k16: 16, k17: 17, k18: 18, k19: 19, k20: 20, k21: 21, k22: 22, k23: 23, k24: 24, k25: 25, k26: 26, k27: 27, k28: 28, k29: 29, k30: 30, k31: 31, k32: 32, k33: 33, k34: 34, k35: 35, k36: 36, k37: 37, k38: 38, k39: 39, k40: 40, k41: 41, k42: 42, k43: 43, k44: 44, k45: 45, k46: 46, k47: 47, k48: 48, k49: 49, get g() { return "getter"; }, z: 1}; out.push(gs.g, gs.z, Object.keys(gs).length);
  return out.join(";");
}
probe`
	steps := map[bytecode.Op]int{}
	ZZBaselineStepHook = func(op bytecode.Op) { steps[op]++ }
	checkTemplates(t, src)
	ZZBaselineStepHook = nil
	if n := steps[bytecode.OpDefineProp]; n > 2000 && boundsHold() {
		t.Fatalf("%d defines handed to the bytecode tier", n)
	}
}

// An empty array that is another array's prototype gains its first element in machine code (an
// append at the length, push, push.call): the holes of the array below it read the element, as the
// indexed-prototype memo the append drops no longer holds.
func TestAppendDropsIndexedProtoMemo(t *testing.T) {
	const src = `
function probe() {
  var r = [];
  function rd(x, i) { return x[i]; }
  function wr(x, i, v) { x[i] = v; }
  function ps(x, v) { x.push(v); }
  function one(grow) {
    var a = [];
    var b = [, 1];
    Object.setPrototypeOf(b, a);
    for (var k = 0; k < 3; k++) r.push(String(rd(b, 0)));
    grow(a);
    r.push(String(rd(b, 0)), String(b.indexOf(5)), String(0 in b), String(b.includes(5)), String(b.join()));
  }
  one(function (a) { wr(a, 0, 5); });
  one(function (a) { ps(a, 5); });
  one(function (a) { a.unshift(5); });
  one(function (a) { [].push.call(a, 5); });
  return r.join(",");
}
probe`
	checkTemplates(t, src)
}

// Array elements are written in their kernel (jitcore.HandSetIndex): in-bounds stores into packed,
// holey and double arrays, numbers and references, into arrays old enough to be tenured as well. A
// hole, an index at or past the length, fractional, negative and string keys, a double array given a
// non-number, frozen elements, typed arrays, Array.prototype, an object and an inherited setter give
// the bytecode tier's answers, and stores through collections read back.
func TestSetIndexKernel(t *testing.T) {
	const src = `
"use strict";
const old = [1, 2, 3, 4];
function put(a, k, v) { a[k] = v; }
function fill(a, n) { for (let i = 0; i < n; i = i + 1) a[i] = a[i] + i; return a; }
function churn(n) { let keep = 0; for (let i = 0; i < n; i = i + 1) { const o = { v: i }; keep = keep + o.v; } return keep; }
function probe() {
  const out = [];
  const nums = []; for (let i = 0; i < 500; i = i + 1) nums.push(i);
  const dbl = []; for (let i = 0; i < 500; i = i + 1) dbl.push(i + 0.5);
  out.push(fill(nums, 500)[499], fill(dbl, 500)[499]);
  const mixed = [1, "x", null, {}];
  for (let i = 0; i < 400; i = i + 1) { put(mixed, i & 3, i & 1 ? { n: i } : "s" + i); }
  out.push(JSON.stringify(mixed));
  churn(50000);
  for (let i = 0; i < 4; i = i + 1) put(old, i, { tenured: i });
  churn(50000);
  out.push(old.map(o => o.tenured).join(":"));
  const holey = [1, , 3]; put(holey, 1, 9); out.push(holey.join("|"));
  const short = [1, 2]; put(short, 2, 3); put(short, 5, 6); out.push(short.length, String(short));
  const grow = [0]; for (let i = 1; i < 3000; i = i + 1) put(grow, i, i & 1 ? i : "s" + i); out.push(grow.length, grow[2999], grow[2998]);
  const gd = [0.5]; for (let i = 1; i < 300; i = i + 1) put(gd, i, i + 0.25); out.push(gd.length, gd[299]);
  const sealed = Object.preventExtensions([1]); try { put(sealed, 1, 2); } catch (e) { out.push(e.constructor.name); } out.push(sealed.length);
  const ro = [1]; Object.defineProperty(ro, "length", { writable: false }); try { put(ro, 1, 2); } catch (e) { out.push(e.constructor.name); } out.push(ro.length);
  let hit = 0; const ip = Object.create(Array.prototype); Object.defineProperty(ip, "3", { set(v) { hit = v; } });
  const inh = [0, 1, 2]; Object.setPrototypeOf(inh, ip); put(inh, 3, 9); out.push(hit, inh.length);
  const after = [0, 1, 2]; put(after, 3, 9); out.push(after.length, after[3]);
  const keys = [0, 0, 0]; put(keys, 1.5, 7); put(keys, -1, 8); put(keys, "2", 9); out.push(String(keys), keys[1.5], keys[-1]);
  const d2 = [0.5, 1.5]; put(d2, 0, "s"); put(d2, 1, true); out.push(String(d2));
  const fr = Object.freeze([1, 2]); try { put(fr, 0, 5); } catch (e) { out.push(e.constructor.name); } out.push(String(fr));
  const ta = new Float64Array(2); put(ta, 1, 2.5); out.push(ta[1]);
  const o = {}; put(o, 0, "z"); out.push(o[0]);
  let seen = 0; const pr = [0, 1]; Object.setPrototypeOf(pr, { set 2(v) { seen = v; } }); put(pr, 2, 4); out.push(seen, pr.length);
  return out.join(",");
}
probe`
	steps := map[bytecode.Op]int{}
	ZZBaselineStepHook = func(op bytecode.Op) { steps[op]++ }
	defer func() { ZZBaselineStepHook = nil }()
	checkTemplates(t, src)
	if n := steps[bytecode.OpSetIndex]; n > 200 {
		t.Fatalf("%d element writes handed to the bytecode tier", n)
	} else {
		t.Logf("%d element writes handed to the bytecode tier", n)
	}
}

// Assignments to global bindings are written in their kernel (jitcore.HandSetGlobal): script vars
// and lets, numbers and references, and boxes old enough to be tenured as well. A const, a
// non-writable global, a let in its dead zone, an undeclared name (sloppy and strict), a binding made
// an accessor, a deleted one and a define give the bytecode tier's answers.
const setGlobalSrc = `
var g = 0, h = null, acc = 0;
let lx = 0;
const K = 1;
function bump(n) { for (let i = 0; i < n; i = i + 1) { g = g + 1; lx = lx + 2; acc = acc + g; } return g + lx; }
function keep(o) { h = o; return h; }
function churn(n) { let k = 0; for (let i = 0; i < n; i = i + 1) { const o = { v: i }; k = k + o.v; } return k; }
function sloppyFresh() { freshGlobal = 7; return freshGlobal; }
function strictFresh() { "use strict"; try { undeclaredZ = 1; return "set"; } catch (e) { return e.constructor.name; } }
function constSet() { try { K = 2; return "set"; } catch (e) { return e.constructor.name; } }
function nanSet() { "use strict"; try { NaN = 1; return "set"; } catch (e) { return e.constructor.name; } }
function early() { try { late = 1; return "set"; } catch (e) { return e.constructor.name; } }
var tdz = early();
let late = 0;
globalThis.cfg = 0;
function setCfg(v) { cfg = v; return cfg; }
function probe() {
  const out = [bump(3000)];
  churn(50000);
  for (let i = 0; i < 100; i = i + 1) keep({ i: i });
  churn(50000);
  out.push(h.i, sloppyFresh(), strictFresh(), constSet(), nanSet(), acc, tdz, early(), late);
  for (let i = 0; i < 100; i = i + 1) setCfg(i);
  let seen = 0;
  Object.defineProperty(globalThis, "cfg", { set(v) { seen = v; }, get() { return seen; }, configurable: true });
  out.push(setCfg(5), seen);
  Object.defineProperty(globalThis, "cfg", { value: 1, writable: true, configurable: true });
  delete globalThis.freshGlobal; out.push(sloppyFresh());
  return out.join(",");
}
probe`

func TestSetGlobalKernel(t *testing.T) {
	steps := map[bytecode.Op]int{}
	ZZBaselineStepHook = func(op bytecode.Op) { steps[op]++ }
	defer func() { ZZBaselineStepHook = nil }()
	checkTemplates(t, setGlobalSrc)
	if n := steps[bytecode.OpSetGlobal] + steps[bytecode.OpSetGlobalLex]; n > 400 {
		t.Fatalf("%d global assignments handed to the bytecode tier", n)
	} else {
		t.Logf("%d global assignments handed to the bytecode tier", n)
	}
}

// Functions and closures are born in their kernel (jitcore.HandMakeFunc) and the site's fill:
// arrows, ordinary functions (whose .prototype is born lazily), closures capturing a boxed local, a
// transitive upvalue and a value, in numbers enough to collect. Their length, name, prototype, calls
// and captures give the bytecode tier's answers; class constructors and generators are handed off.
func TestBirthKernel(t *testing.T) {
	const src = `
"use strict";
function outer(k) {
  let shared = k;
  const byval = k * 2;
  function mid(m) { return (x) => x + shared + m + byval; }
  return mid(1);
}
function many(n) { let s = 0; for (let i = 0; i < n; i = i + 1) { const f = (y) => y + i; s = s + f(1); } return s; }
function outer2(k) {
  let shared = k;
  const byval = k * 3;
  function mid(m) { const c = m + 1; return () => shared + c + byval; }
  return mid(2);
}
function shapes() {
  function named(a, b) { return a + b; }
  const arrow = (p, q, r) => p;
  class K { constructor(v) { this.v = v; } }
  function* g() { yield 1; }
  async function af() { return 1; }
  return [named.length, named.name, arrow.length, arrow.name, typeof named.prototype, Object.keys(named).length,
    "prototype" in arrow, new K(3).v, g().next().value, typeof af, named(2, 3), Object.getOwnPropertyNames(named).join()].join(";");
}
function probe() {
  const fs = [];
  for (let i = 0; i < 500; i = i + 1) fs.push(outer(i));
  let s = 0;
  for (const f of fs) s = s + f(1);
  for (let i = 0; i < 500; i = i + 1) s = s + outer2(i)();
  return [s, many(20000), shapes()].join("|");
}
probe`
	steps := map[bytecode.Op]int{}
	ZZBaselineStepHook = func(op bytecode.Op) { steps[op]++ }
	defer func() { ZZBaselineStepHook = nil }()
	checkTemplates(t, src)
	if n := steps[bytecode.OpMakeFunc] + steps[bytecode.OpMakeClosure]; n > 100 && boundsHold() {
		t.Fatalf("%d births handed to the bytecode tier", n)
	} else {
		t.Logf("%d births handed to the bytecode tier", n)
	}
}

// Async functions and async arrows are born in the birth kernel with AsyncFunction.prototype for their
// prototype and no .prototype: their prototype, own keys, constructor, length, name and tag, a `new`
// that throws and the promise a call returns give the bytecode tier's answers.
func TestAsyncBirthKernel(t *testing.T) {
	const src = `
"use strict";
function make(k) { return async (x) => x + k; }
function probe() {
  const fs = [];
  for (let i = 0; i < 2000; i = i + 1) fs.push(make(i));
  async function named(a, b) { return a + b; }
  const AF = Object.getPrototypeOf(named);
  const f = fs[7];
  let e = "";
  try { new f(); } catch (err) { e = err.constructor.name; }
  let e2 = "";
  try { new named(); } catch (err) { e2 = err.constructor.name; }
  return [Object.getPrototypeOf(f) === AF, AF === Object.getPrototypeOf(async function () {}), f.constructor.name,
    Object.getOwnPropertyNames(f).join(), Object.getOwnPropertyNames(named).join(), "prototype" in named,
    named.length, named.name, f.length, JSON.stringify(f.name), e, e2, f(1) instanceof Promise,
    Object.prototype.toString.call(named), typeof named.prototype, Object.keys(f).length].join(";");
}
probe`
	steps := map[bytecode.Op]int{}
	ZZBaselineStepHook = func(op bytecode.Op) { steps[op]++ }
	defer func() { ZZBaselineStepHook = nil }()
	checkTemplates(t, src)
	if n := steps[bytecode.OpMakeFunc] + steps[bytecode.OpMakeClosure]; n > 100 {
		t.Fatalf("%d async births handed to the bytecode tier", n)
	}
}
