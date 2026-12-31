//go:build arm64 || amd64

package runtime

import (
	"fmt"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/hot"
)

// show renders numbers so that -0 and 0 differ.
const show = `const show = a => a.map(x => Object.is(x, -0) ? "-0" : String(x)).join();`

// floats are the Math cases' operands: the roundings' ties, both zeros, the infinities, NaN, values
// past the int32 and the int53 ranges.
const floats = `const floats = [0, -0, 0.5, -0.5, 1.5, -1.5, 2.5, -2.5, 3, -3, NaN, Infinity, -Infinity, 1e300, -1e300,
	4503599627370497, -4503599627370497, 9007199254740993, 0.49999999999999994, -0.49999999999999994, 2147483648, 5e-324, -5e-324];`

// hotBuiltinCases are TestHotTierBuiltins' programs: each runs a loop whose tier-2 code builds the
// node built counts, and most then fail its guard, at the instruction deopt names.
var hotBuiltinCases = []struct {
	name, src string
	built     func() uint64
	deopt     string
}{
	{name: "rounding", built: hot.MathOpsForTest, deopt: "MATHFLOOR", src: `(function(){ ` + show + floats + `
		function run(xs){ const out = []; for (let i = 0; i < xs.length; i++) { const x = xs[i];
			out.push(Math.floor(x), Math.ceil(x), Math.trunc(x), Math.round(x), Math.abs(x), Math.sqrt(x)) } return show(out) }
		const xs = []; for (let i = 0; i < 40; i++) for (const f of floats) xs.push(f);
		run(floats); run(floats); const a = run(xs); xs[800] = "4"; return a + run(xs) })()`},
	{name: "minmax", built: hot.MathOpsForTest, deopt: "MATHMIN", src: `(function(){ ` + show + floats + `
		function run(xs, ys){ const out = []; for (let i = 0; i < xs.length; i++) for (let j = 0; j < ys.length; j++)
			out.push(Math.min(xs[i], ys[j]), Math.max(xs[i], ys[j])); return show(out) }
		run(floats, floats); run(floats, floats); const a = run(floats, floats);
		const ys = floats.slice(); ys[20] = { valueOf(){ return -7 } }; return a + run(floats, ys) })()`},
	{name: "intOperands", built: hot.MathOpsForTest, src: `(function(){ ` + show + `
		function run(n){ const out = []; for (let i = -n; i < n; i++)
			out.push(Math.floor(i), Math.abs(i), Math.min(i, 3), Math.max(i, -2), Math.sqrt(i), Math.round(i)); return show(out) }
		run(20); run(20); return run(300) })()`},
	{name: "swappedMethod", built: hot.BuiltinChecksForTest, deopt: "METHODGUARD", src: `(function(){ const floor = Math.floor;
		function run(n, at){ let s = 0; for (let i = 0; i < n; i++) { if (i === at) Math.floor = x => 1000; s += Math.floor(i + 0.5) } return s }
		run(20, -1); run(20, -1); const a = run(400, -1), b = run(400, 350); Math.floor = floor; return [a, b, run(400, -1)] })()`},
	{name: "swappedGlobal", built: hot.GlobalLoadsForTest, deopt: "METHODGUARD", src: `(function(){ const real = Math;
		function run(n, at){ let s = 0; for (let i = 0; i < n; i++) { if (i === at) globalThis.Math = { abs: x => 7 }; s += Math.abs(-i) } return s }
		run(20, -1); run(20, -1); const a = run(400, -1), b = run(400, 350); globalThis.Math = real; return [a, b, run(400, -1)] })()`},
	{name: "shadowedGlobal", built: hot.GlobalLoadsForTest, deopt: "GETGLOBAL", src: `(function(){
		var limit = 3;
		function run(n){ let s = 0; for (let i = 0; i < n; i++) s += limit + Math.PI; return s }
		run(20); run(20); const a = run(400);
		Object.defineProperty(globalThis, "Math", { get: () => ({ PI: 1 }), configurable: true });
		return [a, run(400)] })()`},
	{name: "imul", built: hot.MathOpsForTest, deopt: "CALL", src: `(function(){ ` + show + floats + `
		function run(xs){ const out = []; for (let i = 0; i < xs.length; i++) out.push(Math.imul(xs[i], 0x1234567), Math.imul(i, i)); return show(out) }
		run(floats); run(floats); const xs = []; for (let i = 0; i < 40; i++) for (const f of floats) xs.push(f);
		const a = run(xs); xs[800] = "12"; return a + run(xs) })()`},
	{name: "swappedImul", built: hot.BuiltinChecksForTest, deopt: "GETPROP", src: `(function(){ const imul = Math.imul;
		function run(n, at){ let s = 0; for (let i = 0; i < n; i++) { if (i === at) Math.imul = (a, b) => 5; s += Math.imul(i, 3) } return s }
		run(20, -1); run(20, -1); const a = run(400, -1), b = run(400, 350); Math.imul = imul; return [a, b] })()`},
	{name: "pow", built: hot.MathOpsForTest, deopt: "POW", src: `(function(){ ` + show + floats + `
		function run(xs){ const out = []; for (let i = 0; i < xs.length; i++) { const x = xs[i];
			out.push(x ** 2, x ** 0.5, Math.pow(x, 2), Math.pow(x, 0.5), x ** 1.5, x ** -1.5, Math.pow(x, 3)) } return show(out) }
		run(floats); run(floats); const xs = []; for (let i = 0; i < 40; i++) for (const f of floats) xs.push(f);
		const a = run(xs); xs[800] = "4"; return a + run(xs) })()`},
	{name: "length", built: hot.LengthLoadsForTest, deopt: "GETPROP", src: `(function(){
		function run(xs){ let s = 0; for (let i = 0; i < xs.length; i++) s += xs[i].length + "abc".length; return s }
		const xs = []; for (let i = 0; i < 400; i++) xs.push(i & 1 ? "ab" + (i % 7) : [1, 2, 3].slice(0, i % 4));
		run(xs.slice(0, 20)); run(xs.slice(0, 20)); const a = run(xs);
		xs[340] = "é€😀"; xs[350] = function(p, q){}; xs[360] = { length: 9 }; xs[370] = new Uint8Array(5); const sparse = []; sparse[100000] = 1; xs[380] = sparse;
		return [a, run(xs), run(xs)] })()`},
	{name: "load", built: hot.ElemLoadsForTest, deopt: "GETINDEX", src: `(function(){
		function run(a, idx){ const out = []; for (let i = 0; i < idx.length; i++) out.push(a[idx[i]]); return out.join() }
		const nums = [], objs = [], idx = []; for (let i = 0; i < 400; i++) { nums.push(i + 0.5); objs.push(i & 1 ? "s" + i : { toString(){ return "o" } }); idx.push(i) }
		run(nums, idx.slice(0, 20)); run(objs, idx.slice(0, 20)); const a = run(nums, idx) + run(objs, idx);
		const odd = idx.slice(); odd[300] = 400; odd[310] = -1; odd[320] = 1.5; odd[330] = "length"; odd[340] = 1e9;
		const holes = nums.slice(); delete holes[350]; Object.defineProperty(holes, 360, { get: () => "got" }); Array.prototype[350] = "proto";
		const b = run(holes, odd) + run(objs, odd); delete Array.prototype[350];
		return a + b + run(new Float64Array(nums), idx) + run("x".repeat(400), idx) })()`},
	{name: "store", built: hot.ElemStoresForTest, deopt: "SETINDEX", src: `(function(){
		function run(a, idx, v){ for (let i = 0; i < idx.length; i++) a[idx[i]] = v(i); return a }
		const idx = []; for (let i = 0; i < 400; i++) idx.push(i);
		const fresh = () => { const a = []; for (let i = 0; i < 400; i++) a.push(i); return a };
		const num = i => i * 2, mixed = i => i % 5 === 0 ? { n: i } : i % 5 === 1 ? "s" + i : i % 5 === 2 ? undefined : i % 5 === 3 ? i > 200 : null;
		const show = a => JSON.stringify(a) + Object.keys(a).length;
		run(fresh(), idx.slice(0, 20), num); run(fresh(), idx.slice(0, 20), num);
		const out = [show(run(fresh(), idx, num)), show(run(fresh(), idx, mixed))];
		const kept = fresh(); for (let k = 0; k < 20; k++) run(kept, idx, i => ({ k, i })); out.push(show(kept));
		out.push(show(run(Object.freeze(fresh()), idx, num)));
		const holes = fresh(); delete holes[350]; let set = 0; Object.defineProperty(Array.prototype, 350, { set(v){ set = v }, configurable: true });
		out.push(show(run(holes, idx, num)), set); delete Array.prototype[350];
		const grown = fresh(); out.push(show(run(grown, [399, 400, 401, 500, -1], num)));
		const ro = fresh(); Object.defineProperty(ro, 5, { writable: false }); out.push(show(run(ro, idx, num)));
		out.push(run(new Int32Array(400), idx, num).join());
		function lit(a){ for (let i = 0; i < 400; i++) a[i] = "a literal longer than a few bytes"; return a }
		lit(fresh()); lit(fresh()); for (let k = 0; k < 20; k++) lit(kept); out.push(show(lit(fresh())), show(kept));
		return out.join("|") })()`},
}

// TestHotTierBuiltins runs each program on baseline code, on tier 2, with every few guards forced to
// deoptimize and under GC stress: the results agree, the tier-2 code really built the node, and its
// guard really failed.
func TestHotTierBuiltins(t *testing.T) {
	defer noSplices()()
	for _, tc := range hotBuiltinCases {
		t.Run(tc.name, func(t *testing.T) {
			bc, want := runStringTiers(t, tc.src)
			if bc != want {
				t.Fatalf("baseline %q, bytecode %q", want, bc)
			}
			before := tc.built()
			got, st := runHotRecorded(t, tc.src, false, 0, 2, 100)
			if got != want {
				t.Errorf("tier 2 %q, want %q", got, want)
			}
			if tc.built() == before {
				t.Errorf("no node built (declines %v)", st.Declines)
			}
			if tc.deopt != "" && st.Deopts[tc.deopt] == 0 {
				t.Errorf("no deopt at a %s (deopts %v)", tc.deopt, st.Deopts)
			}
			for _, every := range []uint32{2, 7, 31} {
				t.Run(fmt.Sprint("stress", every), func(t *testing.T) {
					defer SetTier2DeoptStressForTest(every)()
					if got, _ := runHotRecorded(t, tc.src, false, 0, 2, 100); got != want {
						t.Errorf("tier 2 under deopt stress %q, want %q", got, want)
					}
				})
			}
			if got, _ := runHotRecorded(t, tc.src, true, 0, 2, 100); got != want {
				t.Errorf("tier 2 under gc stress %q, want %q", got, want)
			}
		})
	}
}

// The length of a string constant past the pool's 16-bit indexes (LOADWIDECONST) folds as one in
// it does: the compile neither panics nor declines.
func TestHotTierWideConstLength(t *testing.T) {
	defer noSplices()()
	var b strings.Builder
	b.WriteString(`(function(){ function pad(){ let x; `)
	for i := range 70000 {
		fmt.Fprintf(&b, `x = "c%d"; `, i)
	}
	b.WriteString(`return x }
		function run(n){ let s = 0; for (let i = 0; i < n; i++) s += "a wide constant é".length + i; return s }
		run(20); run(20); return run(400) })()`)
	src := b.String()
	bc, want := runStringTiers(t, src)
	got, st := runHotRecorded(t, src, false, 0, 2, 100)
	if bc != want || got != want || st.Panics != 0 || st.Installed == 0 {
		t.Errorf("tier 2 %q, baseline %q, want %q (panics %d, installed %d, declines %v)", got, bc, want, st.Panics,
			st.Installed, st.Declines)
	}
}

// An element load makes no safe point, so a loop variable's slot can still hold an outer loop's
// value where the inner loop needs the slot: the compile must not decline for it.
func TestHotTierDeadSlot(t *testing.T) {
	defer noSplices()()
	src := `(function(){ function advance(n, bodies, pairs){
			for (let s = 0; s < n; s++) {
				for (const [[r1, m1], [r2, m2]] of pairs) { r1[0] += m2; r2[0] += m1 }
				for (const [r, [vx]] of bodies) r[0] += vx } }
		const bodies = [[[1.5], [1], 2], [[2.5], [2], 3]], pairs = [[[bodies[0][0], 1], [bodies[1][0], 2]]];
		for (let k = 0; k < 20; k++) advance(100, bodies, pairs);
		return String(bodies[0][0][0] + bodies[1][0][0]) })()`
	bc, want := runStringTiers(t, src)
	got, st := runHotRecorded(t, src, false, 0, 2, 100)
	if bc != want || got != want || len(st.Declines) != 0 {
		t.Errorf("tier 2 %q, baseline %q, want %q (declines %v)", got, bc, want, st.Declines)
	}
}
