//go:build amd64 || arm64

package runtime

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/samyfodil/warp/internal/hot"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/tier2"
	"github.com/samyfodil/warp/internal/value"
)

// ZZ_TIER2_SPEC=i32 (int32s) or =num (Numbers) has the SSA tier's compiles, which have no recorded
// feedback yet, speculate on every operand: with ZZ_TIER2=b the suites run its checked arithmetic and
// its deopts.
func init() {
	switch os.Getenv("ZZ_TIER2_SPEC") {
	case "i32":
		hot.SetSpeculateForTest(tier2.SeenInt32)
	case "num":
		hot.SetSpeculateForTest(tier2.SeenInt32 | tier2.SeenDouble)
	}
}

// runHot runs String(src) with every function the SSA tier ("b") takes on its code from its first
// call, speculating that every operand held kinds, with a collection at every allocation when stress
// is set, and returns the result and how many functions got tier-2 code.
func runHot(t *testing.T, src string, stress bool, kinds tier2.KindSet) (string, int) {
	s, st := runHotAt(t, src, stress, kinds, 1)
	return s, int(st.Installed)
}

// runHotAt is runHot with functions compiling once their calls and back edges reach calls, so a
// running loop moves onto tier-2 code at a back edge (OSR); it returns tier 2's counts.
func runHotAt(t *testing.T, src string, stress bool, kinds tier2.KindSet, calls uint32) (string, Tier2Stats) {
	t.Helper()
	return runHotRecorded(t, src, stress, kinds, calls, 0)
}

// runHotRecorded is runHotAt with functions running their recording bodies from calls to compile (0:
// no recording body) before they compile.
func runHotRecorded(t *testing.T, src string, stress bool, kinds tier2.KindSet, calls, compile uint32) (string, Tier2Stats) {
	t.Helper()
	defer SetTier2ForTest("b", calls)()
	defer SetTier2HotForTest(compile)()
	defer hot.SetSpeculateForTest(kinds)()
	p := compileProgram(t, "String("+src+")")
	v := New(mem.New(1<<25, 1<<19), WithNative())
	if err := v.LoadProgram(p); err != nil {
		t.Fatalf("LoadProgram: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	if stress {
		v.mem.SetGCStress(true)
	}
	got, err := v.Run()
	if err != nil {
		return "THROW: " + err.Error(), Tier2Stats{}
	}
	s, serr := v.toStringErr(value.Value(got))
	if serr != nil {
		t.Fatalf("toString: %v", serr)
	}
	st, _ := v.Tier2Stats()
	return s, st
}

// hotArithCases are TestHotTierArithLoopsDeopt's and TestTier2DeoptStress's programs.
var hotArithCases = []struct{ name, src string }{
	{"sum", `(function(n){ let s = 0; for (let i = 0; i < n; i++) s += i; return s; })(100)`},
	{"float", `(function(a, b){ return [a*b - a/b, a + b, a - b]; })(3.5, 2)`},
	{"down", `(function(n){ let s = 1; for (let i = n; i > 0; i--) s = s * 1.5 - i; return s; })(20)`},
	{"cmps", `(function(){ let c = 0; for (let i = 0; i <= 10; i++) { if (i >= 5) c += 2; if (i < 3) c -= 1; } return c; })()`},
	{"nan", `(function(){ let c = 0; for (let i = 0; i < NaN; i++) c++; const z = 0, n = z / z, d = Infinity - Infinity; return [c, n, d, Object.is(n, NaN), Object.is(d, NaN), n !== n]; })()`},
	{"negzero", `(function(){ const a = -1, b = 0; const z = a * b; return [Object.is(z, -0), 1 / z, Object.is(b - 0, 0)]; })()`},
	{"phi", `(function(c){ let x = 1, y = 2; if (c) { x = 2.5; } else { y = 7; } let s = 0; for (let i = 0; i < 4; i++) { s += x * y; x = x + 1; } return s; })(true) + "," + (function(c){ let x = 1; if (c) x = 2.5; return x * 2; })(false)`},
	{"moves", `(function(n){ let a = 0, b = 1; for (let i = 0; i < n; i++) { const t = a + b; a = b; b = t; } return a; })(30)`},
	{"pressure", `(function(n){ let a=1,b=2,c=3,d=4,e=5,f=6,g=7,h=8,i=9,j=10,k=11,l=12,m=13,o=14,p=15,q=16,r=17; for (let x = 0; x < n; x++) { a=b+c; b=c+d; c=d+e; d=e+f; e=f+g; f=g+h; g=h+i; h=i+j; i=j+k; j=k+l; k=l+m; l=m+o; m=o+p; o=p+q; p=q+r; q=r+a; r=a-b; } return [a,b,c,d,e,f,g,h,i,j,k,l,m,o,p,q,r].join(); })(5)`},
	{"deoptString", `(function(){ function f(x){ const y = x * 2; return y - 1; } return [f(3), f(4.5), f("5"), f({ valueOf(){ return 7; } }), f(3)]; })()`},
	{"deoptLoop", `(function(){ function g(a){ let s = 0; for (let i = 0; i < a.length; i++) s = s - a[i]; return s; } return [g([1, 2, 3]), g([1, "2", 3]), g([1, 2, { valueOf(){ return 10; } }])]; })()`},
	{"deoptBigInt", `(function(){ function h(x){ return x - 1; } let r; try { r = h(5n); } catch (e) { r = e.constructor.name; } return [h(5), String(r)]; })()`},
	{"concat", `(function(){ function k(a, b){ return a + b; } return [k(1, 2), k("a", 1), k(1, "b"), k(1.5, 2.25)]; })()`},
	{"calls", `(function(){ function sq(x){ return x * x; } function hh(n){ let t = 0; for (let i = 0; i < n; i++) t += sq(i) - i; return t; } return hh(50); })()`},
	{"props", `(function(){ function p(o){ let t = 0; for (let i = 0; i < 10; i++) t += o.x * i - o.y; return t; } return [p({ x: 2, y: 1 }), p({ x: 0.5, y: -3 })]; })()`},
	{"alloc", `(function(){ function mk(n){ const out = []; let s = 0.5; for (let i = 0; i < n; i++) { out.push({ v: s * i }); s = s + 0.25; } let t = 0; for (let i = 0; i < out.length; i++) t += out[i].v; return t; } return mk(200); })()`},
	{"inc", `(function(){ let a = 0, b = 10; for (let i = 0; i < 5; i++) { a++; b--; ++a; } let s = "x"; s++; return [a, b, s]; })()`},
	{"kinds", `(function(){ function k(x){ let c = 0; for (let i = 0; i < 10; i++) { if (x == null) c += 1; else if (typeof x === "number") c += x; else c -= 1; } return c; } return [k(null), k(undefined), k(3), k(2.5), k("s"), k({})]; })()`},
	{"this", `(function(){ const o = { v: 3, m(n){ let t = 0; for (let i = 0; i < n; i++) t += this.v * i; return t; } }; return [o.m(10), o.m.call({ v: 0.5 }, 4)]; })()`},
	{"consts", `(function(){ function s(n){ let out = "x", c = 0; for (let i = 0; i < n; i++) { out = i > 3 ? "late" : "early"; c = c + i; } return [out, c]; } return s(9); })()`},
	{"try", `(function(){ function f(a){ let s = 0; for (let i = 0; i < a.length; i++) { try { s += a[i].v * 2; } catch (e) { s -= 1; } } return s; } return f([{ v: 1 }, { v: 2 }, null, { v: 4 }]); })()`},
	{"closures", `(function(){ let total = 0, step = 2; const add = (n) => { for (let i = 0; i < n; i++) total = total + step * i; return total; }; const scale = { k: 3 }; function mk(){ let c = 1.5; return (n) => { let s = 0; for (let i = 0; i < n; i++) s += c * i - scale.k; return s; }; } return [add(10), add(5), mk()(8), total]; })()`},
	{"tdz", `(function(){ function f(){ const g = () => x * 2; let r; try { r = g(); } catch (e) { r = e.constructor.name; } let x = 21; return [r, g()]; } return f(); })()`},
	{"osrDeadTemp", `(function(){ var t = new Float64Array(3000); for (var i = 0; i < t.length; i++) t[i] = i; return [Object.prototype.toString.call(t), t.length, t[2999]]; })()`},
	{"cmpValue", `(function(){ function cb(a, b){ var r = 0; if (a >= 1) { r = (b >= 1); } return r; } return [cb(0, 0), cb(1, 0), cb(1, 2), cb(2.5, 0.5)]; })()`},
	{"truthy", `(function(){ function tr(a){ let c = 0; for (let i = 0; i < a.length; i++) { const x = a[i]; if (x) c += 1; else c += 100; if (!x) c += 10000; } return c; } return [tr([true, false, 0, -0, NaN, 1.5, "", "s", null, undefined, {}, [], Symbol()]), tr([0n, 1n]), tr(["a", 0n, 2])]; })()`},
	{"catchAssigns", `(function(){ var s = 0; var last = -1; for (var i = 0; i < 8; i = i + 1) { try { s = s + i; if (i === 5) { null.x; } } catch (e) { last = s + i; } } return last; })()`},
	{"catchAssignsCall", `(function(){ function mk(){ "use strict"; return function(){ undeclaredZZ = 1; return 1; }; } var f = mk(); var r = "none"; for (var i = 0; i < 60; i++) { try { f(); } catch (e) { r = e.constructor.name; } } return r; })()`},
	{"switchNegZero", `(function(){ function d(x){ switch (x) { case 0: return "z"; case 1: return "a"; case 2: return "b"; } return "-"; } return [d(0), d(-0), d(1), d(2), d(2.5), d("1")]; })()`},
	{"negShr", `(function(){ function f(a, b){ let s = 0; for (let i = 0; i < 6; i++) { const x = a * i - b; s += -x; s += (i - 3) >>> 1; s += -(x * 0); } return [s, -(a - a), 1 / -(a - a), (-1 >>> 0), (-8 >>> 28)]; } return [f(1.5, 2), f(2, 3)]; })()`},
	{"strictEq", `(function(){ const o = {}, sym = Symbol(); const vals = [0, -0, 1, 1.5, NaN, "a", "ab", "a" + "b", "x".repeat(2), "xx", true, false, null, undefined, o, {}, sym, 1n, 1n + 0n, [].concat]; function eq(a){ let c = 0, s = ""; for (let i = 0; i < vals.length; i++) { const b = vals[i]; if (a === b) { c++; s += i + ","; } if (a !== b) c += 100; if (b === "ab") c += 10000; } return s + c; } return vals.map(eq).join("|"); })()`},
	{"swap", `(function(){ function sw(n){ let a = "x", b = { k: 1 }, c = null; for (let i = 0; i < n; i++) { const t = a; a = b; b = c; c = t; } return [String(a), typeof b, c]; } return [sw(5), sw(6), sw(7)].join("|"); })()`},
	{"boxConds", `(function(){ let flag = 0, name = "a"; const f = (n) => { let c = 0; for (let i = 0; i < n; i++) { if (flag) c++; if (name === "a") c += 10; if (name !== "b") c += 100; flag = i % 2; } return c; }; const r1 = f(5); name = "b"; flag = 1; return [r1, f(4)]; })()`},
	{"boxRefs", `(function(){ let last = null, list = [], name = "n"; const f = (n) => { for (let i = 0; i < n; i++) { last = { i }; list = list.concat([i]); name = name + i; } return [last.i, list.length, name]; }; const r = f(20); const g = () => { const big = []; for (let i = 0; i < 3000; i++) { last = { i, pad: [i, i] }; big.push(last); } return big.length + last.i; }; const k = () => { for (let i = 0; i < 4; i++) { last = i % 2 ? null : undefined; name = i > 2; } return [last, name]; }; return [r, g(), f(3), k()]; })()`},
	{"mergeSlots", `(function(){ function chk(err, port, h){ if (err === 0) { const out = {}; err = h.get(out); if (err === 0 && port !== out.port) { err = -98; } } return err; } const h = { get(o){ o.port = 80; return this.r; }, r: 0 }; const res = []; for (const e of [0, 1, "x"]) for (const p of [80, 81]) for (const r of [0, 5]) { h.r = r; res.push(chk(e, p, h)); } return res.join(); })()`},
	{"callOnce", `(function(){ var log = 0, made = 0; var base = { set z(v) { if (++log > 50000) throw new Error("setter runaway, made=" + made); } }; function mk() { if (++made > 50000) throw new Error("mk runaway, log=" + log); return Object.create(base); } function run() { for (var i = 0; i < 3000; i++) { var m = mk(); m.z = 1; } return i; } let r; try { r = [run(), log, made]; } catch (e) { r = e.message; } return r; })()`},
	{"strictBranch", `(function(){ function f1(x) { if (x === 8) { return "T"; } return "F"; } function f2(x) { return x === 8; } const r = []; for (const v of [8, 8, 7, undefined, "8", null, 8.5, -0, 0, NaN, 8]) r.push(f1(v) + f2(v)); return r.join(); })()`},
	{"switchNum", `(function(){ function tok(c){ switch (c) { case 34: case 40: case 0: case -1: case 1.5: case 2147483647: case -2147483648: return false; default: return c >= 33 && c <= 126; } } function fld(o){ let s = ""; for (let i = 0; i < 3; i++) { if (o.v === 7) s += "7"; if (o.v === 0) s += "z"; if (o.v !== -2) s += "n"; } return s; } const vals = [34, 40, 41, 0, -0, -1, 1.5, 1.25, NaN, 2147483647, -2147483648, 2147483648, "34", null, undefined, true, {}, 34n, Infinity, -Infinity, 1e300]; const r = []; for (let k = 0; k < 4; k++) for (const v of vals) r.push(tok(v) ? 1 : 0); for (const v of vals) r.push(fld({ v })); return r.join(); })()`},
	{"strictEqNum", `(function(){ function f(a){ let c = 0; for (let i = 0; i < a.length; i++) { const x = a[i] | 0; if (x === null) c += 1000; if (x === 3) c += 1; if (x !== "3") c += 10; const y = a[i] * 0.5; if (y === 1.5) c += 100; } return c; } return [f([1, 2, 3, "3", null]), f([3, 3])]; })()`},
	{"nested", `(function(n){ let t = 0; for (let i = 0; i < n; i++) for (let j = 0; j < i; j++) t += i * j - j; return t; })(30)`},
	{"wideArith", `(function(){ function add(a, b, c){ return a + b + c; } function mul(a, b){ return a * b; } function diff(a, b){ return a - b - 1; } function chain(o, n){ let s = 0; for (let i = 0; i < n; i++) s = s + o.x + o.y; return s; } function masked(a, b, c){ return (a + b + c) & 1023; } function at(a, i, j){ return a[i + j]; } const r = []; for (const [a, b, c] of [[1, 2, 3], [2147483647, 1, 1], [-2147483648, -1, -2], [0, -5, 0], [46341, 46341, 1], [2147483647, 2147483647, 2147483647], [1.5, 2, 3], ["1", 2, 3], [-0, -0, -0], [{ valueOf(){ return 7; } }, 2, 1], [1, 2, 3]]) r.push(add(a, b, c), mul(a, b), 1 / mul(a, b), diff(a, b), masked(a, b, c), at([9, 8, 7, 6, 5], a, b)); return [r, chain({ x: 2147483600, y: 100 }, 5), chain({ x: 1, y: 2 }, 5)].join(); })()`},
	{"wordEq", `(function(){ function f(a, b = 2, c = true){ return [a === undefined, a === null, null !== a, a === true, a === false, b === undefined, c !== true, a === 0].map(Number).join(""); } function g(o){ let n = 0; for (let i = 0; i < 6; i++) { if (o.v === undefined) n += 1; if (o.v !== null) n += 10; if (false === o.v) n += 100; } return n; } const r = []; for (let k = 0; k < 3; k++) for (const v of [undefined, null, true, false, 0, -0, 1, "", "undefined", {}, NaN]) r.push(f(v), f(v, v, v), g({ v })); return r.join(); })()`},
}

// Tier-2 code (docs/74 §4) computes what the bytecode tier does: Numbers in registers across loops
// and branches, phis at merges, register pressure past the allocatable registers, NaN and -0, and
// every guard that fails (a string, an object with valueOf, a BigInt) deoptimizing into the baseline
// code mid-function and mid-loop, with property reads and calls through their templates' kernels in
// between. Each case runs on the bytecode tier and on forced tier-2 code, with and without a
// collection at every allocation.
//
// Ablate: make IntOp emit subtraction for every operator; the sums differ.
func TestHotTierArithLoopsDeopt(t *testing.T) {
	total := 0
	for _, tc := range hotArithCases {
		t.Run(tc.name, func(t *testing.T) {
			want, _ := runStringTiers(t, tc.src)
			for _, kinds := range []tier2.KindSet{tier2.SeenInt32, tier2.SeenInt32 | tier2.SeenDouble} {
				got, compiled := runHot(t, tc.src, false, kinds)
				if got != want {
					t.Fatalf("tier 2 (speculating %b) = %q, bytecode = %q", kinds, got, want)
				}
				total += compiled
				if gc, _ := runHot(t, tc.src, true, kinds); gc != want {
					t.Fatalf("tier 2 (speculating %b) gcstress = %q, bytecode = %q", kinds, gc, want)
				}
			}
		})
	}
	if total < len(hotArithCases) {
		t.Fatalf("tier 2 compiled %d functions over %d programs", total, len(hotArithCases))
	}
	// Compiled after a few calls and back edges, a running loop moves onto the body mid-loop.
	osr := uint64(0)
	for _, tc := range hotArithCases {
		want, _ := runStringTiers(t, tc.src)
		for _, calls := range []uint32{3, 7} {
			got, st := runHotAt(t, tc.src, false, tier2.SeenInt32, calls)
			if got != want {
				t.Fatalf("%s: tier 2 (compiled at %d) = %q, bytecode = %q", tc.name, calls, got, want)
			}
			osr += st.OSR
		}
	}
	if osr == 0 {
		t.Fatalf("no loop moved onto tier-2 code at a back edge")
	}
}

// A switch on Numbers compiles each case as a compare of the discriminant's kind and payload with the
// case's constant, no tagged StrictEq: the compiles emit those compares, and the results match the
// bytecode tier's for -0, NaN, doubles, int32 edges and other kinds.
//
// Ablate: have constEq compare only kinds (return k with a zero payload for any constant); results
// differ.
func TestHotTierStrictEqNum(t *testing.T) {
	src := `(function(){ function tok(c){ switch (c) { case 34: case 40: case 0: case 1.5: return false; default: return c >= 33 && c <= 126; } } const vals = [34, 40, 41, 0, -0, 1.5, NaN, "34", null, 2147483648]; let r = ""; for (let k = 0; k < 3; k++) for (const v of vals) r += tok(v) ? 1 : 0; return r; })()`
	want, _ := runStringTiers(t, src)
	before := hot.NumEqsForTest()
	got, n := runHot(t, src, false, 0)
	if got != want {
		t.Fatalf("tier 2 = %q, bytecode = %q", got, want)
	}
	if n == 0 || hot.NumEqsForTest() == before {
		t.Fatalf("installed %d, Number-constant compares emitted %d", n, hot.NumEqsForTest()-before)
	}
}

// A StrictEq with undefined, null or a Boolean compiles to a compare of the other value's kind and
// payload words, no tagged StrictEq: the compiles emit those compares, and the results match the
// bytecode tier's for every kind of value.
//
// Ablate: drop KindUndefined from constEq; no word compare is emitted for the parameter defaults.
func TestHotTierStrictEqWord(t *testing.T) {
	src := `(function(){ function kw(a, b = 2, c = 3){ return [a, b, c].join(); } const r = []; for (let k = 0; k < 4; k++) for (const v of [undefined, null, false, 0, "", "undefined", {}]) r.push(kw(v), kw(1, v), kw(1, 2, v)); return r.join("|"); })()`
	want, _ := runStringTiers(t, src)
	before := hot.WordEqsForTest()
	got, n := runHot(t, src, false, 0)
	if got != want {
		t.Fatalf("tier 2 = %q, bytecode = %q", got, want)
	}
	if n == 0 || hot.WordEqsForTest() == before {
		t.Fatalf("installed %d, word compares emitted %d", n, hot.WordEqsForTest()-before)
	}
}

// The SSA tier takes functions whose checks and tests are used again past a safe point, which made
// them again from their arguments' slots (remat), and int32 % (ModI32), which deopts for a NaN or a -0
// result: compiled with the feedback their recording bodies kept, every case's functions get tier-2
// code, and on that feedback and on speculation the results match the bytecode tier's.
//
// Ablate: make rematSlot return -1; fib declines. Make ModI32 skip its -0 test; neg differs.
func TestHotTierRematAndMod(t *testing.T) {
	cases := []struct {
		name, src string
		fns       uint64
	}{
		{"fib", `(function(){ function fib(n){ return n < 2 ? n : fib(n - 1) + fib(n - 2); } return fib(20); })()`, 1},
		{"tr", `(function(){ function id(x){ return x; } function tr(a){ const t = !!a; id(a); return t ? 1 : 2; } const vs = [0, 1, "", "s", null, {}]; let s = 0; for (let k = 0; k < 200; k++) for (let i = 0; i < vs.length; i++) s = (s * 3 + tr(vs[i])) % 1000003; return s; })()`, 1},
		{"nul", `(function(){ function id(x){ return x; } function nul(a){ const z = a == null; id(a); if (z) return 7; return 9; } let s = ""; for (let k = 0; k < 300; k++) s += [nul(null), nul(0), nul(undefined), nul("")].join(); return s; })()`, 1},
		{"mod", `(function(){ function m(a, b){ let s = 0; for (let i = 0; i < 40; i++) s += (i * a) % b; return s; } const r = []; for (let k = 0; k < 100; k++) r.push(m(3, 7), m(5, 4), m(2147483647, 1000)); return r.join(); })()`, 1},
		{"neg", `(function(){ function m(a, b){ const r = a % b; return [r, Object.is(r, -0), 1 / r]; } const out = []; for (let k = 0; k < 60; k++) for (const [a, b] of [[7, 3], [-7, 3], [-6, 3], [6, -3], [-2147483648, -1], [5, 0], [-5, 0], [0, 5], [-3, -1], [3, -1], [9, 4]]) out.push(m(a, b).join(":")); return out.join(); })()`, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want, _ := runStringTiers(t, tc.src)
			got, st := runHotRecorded(t, tc.src, false, 0, 2, 200)
			if got != want {
				t.Fatalf("tier 2 (recorded) = %q, bytecode = %q", got, want)
			}
			t.Logf("%+v", st)
			if st.Installed < tc.fns {
				t.Fatalf("tier 2 compiled %d functions, want %d: %+v", st.Installed, tc.fns, st)
			}
			for _, kinds := range []tier2.KindSet{tier2.SeenInt32, tier2.SeenInt32 | tier2.SeenDouble} {
				if got, _ := runHot(t, tc.src, false, kinds); got != want {
					t.Fatalf("tier 2 (speculating %b) = %q, bytecode = %q", kinds, got, want)
				}
				if gc, _ := runHot(t, tc.src, true, kinds); gc != want {
					t.Fatalf("tier 2 (speculating %b) gcstress = %q, bytecode = %q", kinds, gc, want)
				}
			}
		})
	}
}

// A function that ran a recording body before its compile gets tier-2 code whose returns and
// interrupts go to its baseline code's stubs: the body's base is the installed code, baseline code and
// recording body, which the runtime passes with the stubs' offsets (Tier2Code.RetStub, IntrStub).
//
// Ablate: drop RetStub and IntrStub from tier2Queue's Base; the compiles decline and nothing installs.
func TestHotTierAfterRecording(t *testing.T) {
	src := `(() => {
		function sum(n) { let s = 0; for (let i = 0; i < n; i++) s += i; return s; }
		function paths(from) {
			const out = [];
			for (let i = from.length - 1, last = from.length; i >= 0; --i) {
				if (from.charCodeAt(i) === 47) { out.push(from.slice(0, last)); last = i; }
			}
			return out;
		}
		let r = 0, p = "";
		for (let k = 0; k < 40; k++) { r += sum(k); p = paths("/a/b/c" + k).join(","); }
		return r + " " + p;
	})()`
	want := "9880 /a/b/c39,/a/b,/a"
	for _, c := range [][2]uint32{{1, 2}, {2, 5}, {3, 20}} {
		got, st := runHotRecorded(t, src, false, 0, c[0], c[1])
		if got != want {
			t.Errorf("calls %d, compile at %d: got %q, want %q", c[0], c[1], got, want)
		}
		if st.Recording == 0 || st.Installed < 2 {
			t.Errorf("calls %d, compile at %d: %+v, want recording bodies and tier-2 code for both functions", c[0], c[1], st)
		}
	}
}

// A derived constructor's return gives its bound this for undefined: tier-2 code returns through the
// baseline RETURN, so `new` of a class extending a built-in or another class gets the object super()
// made, not what the return register held (Next's SafeMap: "undefined is not a function").
//
// Ablate: let the builder emit a derived constructor's return as a plain BlockReturn; the results differ.
func TestHotTierDerivedReturn(t *testing.T) {
	src := `(() => {
		class SafeMap extends Map { constructor(i) { super(i); } }
		class P { constructor(x) { this.x = x; } }
		class D extends P { constructor(x) { super(x); } }
		class E extends Error { constructor(m) { super(m); this.name = "E"; } }
		const out = [];
		for (let k = 0; k < 6; k++) {
			const m = new SafeMap();
			m.set("a", k);
			const d = new D(k);
			let caught = "";
			try { throw new E("m" + k); } catch (e) { caught = e.name + e.message; }
			out.push((m instanceof SafeMap) + ":" + m.get("a") + ":" + d.x + ":" + (d instanceof D) + ":" + caught);
		}
		return out.join(",");
	})()`
	want := "true:0:0:true:Em0,true:1:1:true:Em1,true:2:2:true:Em2,true:3:3:true:Em3,true:4:4:true:Em4,true:5:5:true:Em5"
	for _, c := range [][2]uint32{{1, 0}, {1, 2}, {2, 4}} {
		got, st := runHotRecorded(t, src, false, 0, c[0], c[1])
		if got != want {
			t.Errorf("calls %d, compile at %d: got %q, want %q", c[0], c[1], got, want)
		}
		if st.Installed == 0 {
			t.Errorf("calls %d, compile at %d: %+v, want tier-2 code", c[0], c[1], st)
		}
	}
	// The derived RETURN's other outcomes: an object returned, a primitive returned (a TypeError), and
	// an implicit derived constructor between two explicit ones.
	for _, src := range []string{
		`(function(){ class A { constructor(x){ this.x = x; } } class B extends A { constructor(x){ super(x); this.y = x + 1; } } let s = 0; for (let i = 0; i < 300; i++) { const b = new B(i); s += b.x + b.y; } return s; })()`,
		`(function(){ class A { constructor(x){ this.x = x; } } class B extends A { constructor(k){ super(k); if (k % 3 == 0) return { o: k }; } } let s = 0; for (let i = 0; i < 300; i++) { const b = new B(i); s += b.o === undefined ? b.x : -b.o; } return s; })()`,
		`(function(){ class A {} class B extends A { constructor(k){ super(); if (k == 250) return 5; this.k = k; } } let s = 0, e = ""; for (let i = 0; i < 300; i++) { try { s += new B(i).k; } catch (x) { e = x.constructor.name; } } return [s, e]; })()`,
		`(function(){ class A { constructor(){ this.a = 1; } } class B extends A {} class C extends B { constructor(){ super(); this.c = 2; } } let s = 0; for (let i = 0; i < 300; i++) { const c = new C(); s += c.a + c.c; } return s; })()`,
	} {
		want, _ := runStringTiers(t, src)
		if got, n := runHot(t, src, false, tier2.SeenInt32); got != want || n == 0 {
			t.Errorf("%s: tier 2 = %q (%d functions), bytecode = %q", src, got, n, want)
		}
		if got, st := runHotRecorded(t, src, true, 0, 2, 40); got != want {
			t.Errorf("%s: tier 2 (recorded, gcstress) = %q, bytecode = %q (%+v)", src, got, want, st)
		}
	}
}

// Baseline code that counts for the second tier forwards results in registers too, and a tier-2 body
// deoptimizing into an instruction linked to read the one before's result there loads it first
// (baseline.Linked.FwdIns): a guard failing at an ADD, a compare or a derived constructor's RETURN
// whose operand the instruction before produced continues with that operand, after a getter's call
// too.
//
// Ablate: have FwdReload load register r^1; the results differ.
func TestHotTierDeoptIntoForwardedRead(t *testing.T) {
	for _, body := range []string{
		`function f(a, b) { const o = typeof a === "number" ? {p: a} : {get p() { return "s" + b; }}; return g(o, b); }
		function g(o, b) { const t = o.p; return t + b; }`,
		`function f(a, b) { const o = typeof a === "number" ? {p: a} : {get p() { return a; }}; return g(o, b); }
		function g(o, b) { const t = o.p; return t < b; }`,
		`function f(a, b) { let t = a; return t + b; }`,
		`function f(a, b) { let t = a; let u = b; return t - u + (t * 2); }`,
		`class P { constructor(x) { this.x = x; } }
		class D extends P { constructor(x, r) { super(x); let v = r; return v; } }
		function f(a, b) { const d = new D(a, typeof b === "number" ? {y: b} : undefined); return d.x + ":" + d.y; }`,
	} {
		src := `(() => { ` + body + `
			const r = [];
			for (let k = 0; k < 5; k++) r.push(f(k, k + 1));
			r.push(f("x", 2), f(1.5, 2), f({valueOf() { return 7; }}, 2), f(3, "s"));
			return r.join(",");
		})()`
		for _, kinds := range []tier2.KindSet{tier2.SeenInt32, tier2.SeenInt32 | tier2.SeenDouble} {
			want, _ := runHotAt(t, src, false, kinds, 1<<30)
			got, st := runHotAt(t, src, false, kinds, 1)
			if got != want {
				t.Errorf("%s, kinds %d: got %q, want %q", body, kinds, got, want)
			}
			if st.Installed == 0 {
				t.Errorf("%s, kinds %d: %+v, want tier-2 code", body, kinds, st)
			}
		}
	}
}

// Generators and async functions, which the second tier does not take, are linked without hotness
// counting: they never tick, so nothing declines them, and their calls and iterations pay no count.
//
// Ablate: count in them again (baseline link's counts); each one ticks and is declined.
func TestHotTierUncountedGenerators(t *testing.T) {
	src := `(() => {
		function* gen(n) { for (let i = 0; i < n; i++) yield i; }
		async function af(x) { return x + 1; }
		let s = 0;
		const it = gen(3);
		s += it.next().value + it.next().value + it.next().value;
		af(1);
		af(2);
		return s;
	})()`
	got, st := runHotAt(t, src, false, 0, 1)
	if got != "3" {
		t.Errorf("got %q, want 3", got)
	}
	if st.Declined != 0 || st.Installed == 0 {
		t.Errorf("%+v, want tier-2 code for the arrow and no declines", st)
	}
}

// A function the second tier declines after its recording body ran goes back to its baseline code:
// its calls record its sites, and count, no more.
//
// Ablate: drop tier2InstallJob's tier2Revert of a declined function; its recording body stays entered.
// Or drop tier2Revert's SkipCounts; its counter runs down again past the decline.
func TestHotTierDeclinedStopsRecording(t *testing.T) {
	defer SetTier2ForTest("b", 1)()
	defer SetTier2HotForTest(3)()
	p := compileProgram(t, `String((() => {
		function f(a) { return arguments.length + a; }
		let s = 0;
		for (let k = 0; k < 20; k++) s += f(k);
		return s;
	})())`)
	v := New(mem.New(1<<25, 1<<19), WithNative())
	if err := v.LoadProgram(p); err != nil {
		t.Fatalf("LoadProgram: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if s, _ := v.toStringErr(value.Value(got)); s != "210" {
		t.Errorf("got %q, want 210", s)
	}
	declined := 0
	for idx, s := range v.t2.state {
		if s != t2Declined {
			continue
		}
		declined++
		if f := v.nat.Fns[idx]; f != nil && f.Tier2 != nil && f.Tier2.Entry >= 0 {
			t.Errorf("function %d: declined, its body still entered at %d", idx, f.Tier2.Entry)
		}
		// The decline set the counter to the hot threshold less one; calls that counted would have
		// run it below zero, ticked, and set it near MaxInt32.
		if c := int32(v.mem.ReadUint32(v.tier2Counter(idx))); c != 2 {
			t.Errorf("function %d: counter %d after its decline, want 2: its calls still count", idx, c)
		}
	}
	if st, _ := v.Tier2Stats(); declined == 0 || st.Recording == 0 {
		t.Errorf("%+v, want a function declined after recording", st)
	}
}

// An int32 + or - that overflows deopts with its operands as they were: one computed in an operand's
// register is undone before the frame state is written back.
//
// Ablate: make IntUndo and IntUndoImm emit nothing; commuted (38656015789 for 107375486125) and
// imm differ.
func TestHotTierOverflowUndo(t *testing.T) {
	cases := []struct{ name, src string }{
		{"add", `(function(){ const f = [function(a, b, n){ let s = a; for (let i = 0; i < n; i++) { s = s + b; s = s + b; } return s; }][0]; let r = 0; for (let k = 0; k < 300; k++) r += f(k < 250 ? k : k & 1 ? 2147483000 : -2147483000, k < 250 ? 7 : k & 1 ? 400 : -400, 30); return r; })()`},
		{"commuted", `(function(){ const f = [function(a, b, n){ let s = a; for (let i = 0; i < n; i++) { s = b + s; s = b + s; } return s; }][0]; let r = 0; for (let k = 0; k < 300; k++) r += f(k < 250 ? k : 2147483000, k < 250 ? 7 : 400, 30); return r; })()`},
		{"sub", `(function(){ const f = [function(a, b, n){ let s = a; for (let i = 0; i < n; i++) { s = s - b; s = s - b; } return s; }][0]; let r = 0; for (let k = 0; k < 300; k++) r += f(k < 250 ? k : k & 1 ? -2147483000 : 2147483000, k < 250 ? 7 : k & 1 ? 400 : -400, 30); return r; })()`},
		{"imm", `(function(){ const f = [function(a, n){ let s = a; for (let i = 0; i < n; i++) { s = s + 1; s = s + 100000000; } return s; }][0]; const g = [function(a, n){ let s = a; for (let i = 0; i < n; i++) { s = s - 1; s = s - 100000000; } return s; }][0]; let r = 0; for (let k = 0; k < 300; k++) r += f(k < 250 ? k : 2100000000, 3) + g(k < 250 ? k : -2100000000, 3); return r; })()`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want, _ := runStringTiers(t, tc.src)
			before := hot.OverflowUndosForTest()
			for _, at := range [][2]uint32{{2, 40}, {5, 120}} {
				if got, st := runHotRecorded(t, tc.src, false, 0, at[0], at[1]); got != want {
					t.Fatalf("tier 2 (recording from %d to %d) = %q, bytecode = %q (%+v)", at[0], at[1], got, want, st)
				}
			}
			if hot.OverflowUndosForTest() == before {
				t.Fatal("no + or - computed into an operand's register")
			}
		})
	}
}

// Code a function gets from the second tier, its recording body's and its tier-2 body's, and the
// baseline code it goes back to keep the function's site tables: the templates of the instructions
// the tier hands off read their caches there, a call template with none taking the call kernel's
// lookup at every call.
//
// Ablate: leave Sites and CallSites out of tier2InstallJob's Fn; the tables are 0.
func TestHotTierKeepsSiteTables(t *testing.T) {
	src := `(function(){ function g(o){ return o.x + 1; } function f(n){ const o = {x: 1}; let s = 0; for (let i = 0; i < n; i++) s += g(o) + o.x; return s; } let r = 0; for (let k = 0; k < 300; k++) r += f(30); return r; })()`
	defer SetTier2ForTest("b", 2)()
	defer SetTier2HotForTest(40)()
	p := compileProgram(t, "String("+src+")")
	v := New(mem.New(1<<25, 1<<19), WithNative())
	if err := v.LoadProgram(p); err != nil {
		t.Fatalf("LoadProgram: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	type tables struct{ sites, calls uint32 }
	n := 0
	for i, f := range v.nat.Fns {
		if f == nil || f.Tier2 == nil {
			continue
		}
		n++
		m := v.modules[v.fnMid[i]]
		fi := i - int(m.fnBase)
		var want tables
		if m.siteCells != nil {
			want.sites = m.siteCells[fi]
		}
		if m.callSites != nil {
			want.calls = m.callSites[fi]
		}
		if want.sites == 0 && want.calls == 0 {
			t.Fatalf("function %d has no site table", i)
		}
		if got := (tables{f.Sites, f.CallSites}); got != want {
			t.Errorf("function %d: site tables %+v, its module's %+v", i, got, want)
		}
	}
	if n == 0 {
		t.Fatal("no function got tier-2 code")
	}
}

// A long activation whose back edge's poll fires (Go preempting it, which collections running
// meanwhile make it do) gives Go the goroutine and goes on in the body, at the loop's OSR entry, which
// checks again from their arguments' slots the checked values the loop holds in registers (a hoisted
// check of a parameter, a plain object's). It is no deoptimization, which would compile the function
// again, and no exit to the baseline code, which an OSR would have to bring it back from.
//
// Ablate: have osrEntries' at give -1 for a value the jump's state does not hold; no OSR entry. Give
// the poll's stub its instruction as its origin; the function is reoptimized. Drop the stub's Yield;
// the activation is moved onto the body again after polls.
func TestHotTierOSRReentry(t *testing.T) {
	const n = 30000000
	src := fmt.Sprintf(`(function(){ function f(o, n){ let s = 0; for (let i = 0; i < n; i++) { s = (s + o.x + i) & 0xffffff; } return s; } return f({ x: 3 }, %d); })()`, n)
	s := 0
	for i := range n {
		s = (s + 3 + i) & 0xffffff
	}
	want := strconv.Itoa(s)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
				runtime.GC()
				time.Sleep(200 * time.Microsecond)
			}
		}
	}()
	got, st := runHotRecorded(t, src, false, 0, 2, 40)
	if got != want {
		t.Fatalf("tier 2 = %q, want %q (%+v)", got, want, st)
	}
	if st.OSR < 1 || st.OSR > 2 || st.Reoptimized != 0 {
		t.Fatalf("%+v: want one compile, its loop entered by OSR and polls that stay on it", st)
	}
}

// A two-way branch whose false successor comes next branches when its test holds and falls into
// that successor (an int32 compare, a boolean); a float compare, false on NaN, branches when it fails.
//
// Ablate: make BranchIHolds branch on its compare failing (BranchI); int differs.
func TestHotTierBranchHolds(t *testing.T) {
	cases := []struct{ name, src string }{
		{"float", `(function(){ function f(a, b, n){ let c = 0; for (let i = 0; i < n; i++) { if (!(a < b)) c += 1; if (!(a <= b)) c += 2; if (!(a > b)) c += 4; if (!(a >= b)) c += 8; if (!(a == b)) c += 16; if (!(a != b)) c += 32; a += 0.5; } return c; } const xs = [0, 0.5, NaN, -0, 1e300, -Infinity, 2.5]; const r = []; for (let k = 0; k < 300; k++) r.push(f(xs[k % 7], xs[(k * 5) % 7], 4)); return r.join(); })()`},
		{"int", `(function(){ function f(a, b, n){ let c = 0; for (let i = 0; i < n; i++) { if (!(a < b)) c += 1; if (!(a <= b)) c += 2; if (!(a > b)) c += 4; if (!(a >= b)) c += 8; if (!(a === b)) c += 16; if (!(a !== b)) c += 32; a = (a + 1) | 0; } return c; } const r = []; for (let k = 0; k < 300; k++) r.push(f(k % 7, (k * 5) % 7, 4)); return r.join(); })()`},
		{"bool", `(function(){ function f(a, n){ let c = 0; for (let i = 0; i < n; i++) { const p = (a & i) > 1; if (!p) c += 1; else c += 3; } return c; } let r = 0; for (let k = 0; k < 300; k++) r += f(k, 9); return r; })()`},
		{"doWhile", `(function(){ function f(a, b, n){ let c = 0, i = 0; do { c += 1; a += 0.5; i++; } while (a < b && i < n); do { c += 2; a -= 0.25; i++; } while (!(a <= b) && i < 2 * n); return c; } const xs = [0, 0.5, NaN, -0, 1e300, -Infinity, 2.5]; let r = 0; for (let k = 0; k < 300; k++) r += f(xs[k % 7], xs[(k * 5) % 7], 6); return r; })()`},
		{"breaks", `(function(){ function f(a, b, n){ let c = 0; for (let i = 0; i < n; i++) { if (a > b) break; if (a != b) continue; c += i; a += 0.5; } return c; } const xs = [0, 0.5, NaN, -0, 2.5]; let r = 0; for (let k = 0; k < 300; k++) r += f(xs[k % 5], xs[(k * 3) % 5], 6); return r; })()`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want, _ := runStringTiers(t, tc.src)
			before := hot.BranchFlipsForTest()
			for _, at := range [][2]uint32{{2, 40}, {5, 120}} {
				if got, st := runHotRecorded(t, tc.src, false, 0, at[0], at[1]); got != want {
					t.Fatalf("tier 2 (recording from %d to %d) = %q, bytecode = %q (%+v)", at[0], at[1], got, want, st)
				}
			}
			if hot.BranchFlipsForTest() == before && tc.name == "int" {
				t.Fatal("no branch on a test holding")
			}
		})
	}
}

// A sloppy function's legacy arguments show its parameters' current values, read from their slots
// while a call it makes runs: tier-2 code writes back a parameter it assigned that no later code
// reads, its own and a spliced call's (a framed inline run's window).
//
// Ablate: drop computeLiveness's keep calls; own reads 0..4 for a, spliced the i passed.
func TestHotTierLegacyArguments(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"own", `(function(){ function peek() { const A = direct.arguments; return A.length + ':' + Array.prototype.join.call(A, ','); } function direct(a, b) { a = 9; return peek(); } const d = [direct][0]; let r = ''; for (let i = 0; i < 5; i++) r += d(i, 7) + ';'; return r; })()`, "2:9,7;2:9,7;2:9,7;2:9,7;2:9,7;"},
		{"spliced", `(function(){ function peek() { const A = inl.arguments; return A.length + ':' + Array.prototype.join.call(A, ','); } function inl(a) { a = 3; return peek(); } let r = ''; for (let i = 0; i < 5; i++) r += inl(i, 'x') + ';'; return r; })()`, "2:3,x;2:3,x;2:3,x;2:3,x;2:3,x;"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, at := range [][2]uint32{{2, 0}, {2, 40}} {
				got, st := runHotRecorded(t, tc.src, false, 0, at[0], at[1])
				if got != tc.want {
					t.Fatalf("tier 2 (recording from %d to %d) = %q, want %q (%+v)", at[0], at[1], got, tc.want, st)
				}
				if st.Entries == 0 {
					t.Fatalf("%+v: tier-2 code never ran", st)
				}
			}
		})
	}
}
