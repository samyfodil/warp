//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/hot"
	"github.com/samyfodil/warp/internal/tier2"
)

// Property reads whose recorded feedback saw plain receivers with the name at a direct entry are
// field loads on tier-2 code (docs/74 §4): the value kept in a register for the truth test, the
// compare and the next read of it. Every guard of theirs that fails deopts into the read's baseline
// code: another layout, a deleted or added property, an accessor, a prototype's property, a frozen or
// non-plain receiver, a primitive. Each case runs on the bytecode tier and on tier-2 code built from
// recorded feedback, with and without a collection at every allocation, and the field loads must
// have been emitted.
//
// Ablate: have hot.LoadField read the entry after the one it checks, or a vector operand's payload
// load (HotAsm.load, Vec) read its kind; the sums differ. Have it read the entry after an index past
// the direct ones; extEntries differs.
func TestHotTierFieldLoads(t *testing.T) {
	cases := []struct{ name, src string }{
		{"chain", `(function(){ function f(o, n){ let t = 0; for (let i = 0; i < n; i++) { if (o.on) t += o.v; if (o.next && o.next.v > 1) t += o.next.v; } return t; } const o = { on: true, v: 2, next: { v: 3 } }; return [f(o, 200), f({ on: 0, v: 9, next: null }, 50), f(o, 10)]; })()`},
		{"twoLayouts", `(function(){ function g(o){ return o.x * 2 + (o.y ? 1 : 0); } let t = 0; const a = { x: 1, y: true }, b = { y: false, x: 3 }; for (let i = 0; i < 400; i++) t += g(i % 2 ? a : b); return t; })()`},
		{"megamorphic", `(function(){ function g(o){ return o.k; } const os = [{ k: 1 }, { a: 0, k: 2 }, { a: 0, b: 0, k: 3 }, { a: 0, b: 0, c: 0, k: 4 }, { a: 0, b: 0, c: 0, d: 0, k: 5 }]; let t = 0; for (let i = 0; i < 1000; i++) t += g(os[i % (i < 600 ? 1 : 5)]); return t; })()`},
		{"deleteMidLoop", `(function(){ function f(o, n){ let t = 0; for (let i = 0; i < n; i++) { t += o.v || 100; if (i === 150) delete o.v; } return t; } return f({ v: 1, w: 2 }, 300); })()`},
		{"addBefore", `(function(){ function f(o){ return o.v; } const os = []; for (let i = 0; i < 300; i++) os.push({ v: i }); let t = 0; for (let i = 0; i < 300; i++) { const o = os[i]; if (i > 200) { delete o.v; o.w = 1; o.v = -i; } t += f(o); } return t; })()`},
		{"accessor", `(function(){ let calls = 0; function f(o){ return o.v; } const o = { v: 1 }; let t = 0; for (let i = 0; i < 300; i++) { if (i === 200) Object.defineProperty(o, "v", { get(){ calls++; return 1000; } }); t += f(o); } return [t, calls]; })()`},
		{"protoChange", `(function(){ function f(o){ return o.p; } const o = { p: 1 }; let t = 0; for (let i = 0; i < 300; i++) { if (i === 200) { delete o.p; Object.setPrototypeOf(o, { p: 7 }); } t += f(o); } return t; })()`},
		{"frozenAndWritable", `(function(){ function f(o){ return o.v; } const a = { v: 1 }; let t = 0; for (let i = 0; i < 300; i++) { if (i === 100) Object.freeze(a); if (i === 200) a.zz = 1; t += f(a); } return t; })()`},
		{"nonPlain", `(function(){ function f(o){ return o.length; } let t = 0; for (let i = 0; i < 300; i++) t += f(i < 200 ? { length: 1 } : i < 250 ? [1, 2, 3] : "abcd"); return t; })()`},
		{"primitives", `(function(){ function f(o){ return o.v; } let t = ""; for (let i = 0; i < 300; i++) { const r = f(i < 250 ? { v: 1 } : i < 270 ? 5 : i < 290 ? "s" : true); t = r === undefined ? t + "u" : t; } let e = "none"; try { f(null); } catch (x) { e = x.constructor.name; } return [t.length, e]; })()`},
		{"truthyKinds", `(function(){ function f(o){ let c = 0; if (o.v) c++; if (!o.v) c += 10; return c; } const vs = [true, false, 0, -0, NaN, 1.5, "", "s", null, undefined, {}, Symbol(), 0n, 1n]; let t = 0; for (let i = 0; i < 400; i++) t += f({ v: vs[i % (i < 300 ? 3 : vs.length)] }); return t; })()`},
		{"compareKeep", `(function(){ function f(o, n){ let c = 0; for (let i = 0; i < n; i++) { if (o.a === 1) c += o.b; if (o.a !== o.b) c++; } return c; } const o = { a: 1, b: 2 }; let r = f(o, 200); o.a = "1"; r += f(o, 50); return r; })()`},
		{"thisRead", `(function(){ class P { constructor(x){ this.x = x; this.y = x + 1; } sum(n){ let t = 0; for (let i = 0; i < n; i++) t += this.x * this.y; return t; } } const ps = [new P(1), new P(2)]; let t = 0; for (let i = 0; i < 100; i++) t += ps[i & 1].sum(3); return t; })()`},
		{"storeBetween", `(function(){ function f(o, n){ let t = 0; for (let i = 0; i < n; i++) { t += o.v; o.v = i; t += o.v; } return t; } return f({ v: 5 }, 300); })()`},
		{"bigObject", `(function(){ function f(o){ return o.p9 + o.p0; } const o = {}; for (let i = 0; i < 12; i++) o["p" + i] = i; let t = 0; for (let i = 0; i < 300; i++) t += f(o); return t; })()`},
		{"extEntries", `(function(){ class T { constructor(i){ this.a = i; this.b = 1; this.c = 2; this.d = 3; this.e = 4; this.f = 5; this.g = 6; this.h = 7; this.j = 8; this.k = 9; } } const get = [function(o){ return o.j + o.k; }][0]; const lit = { a: 0, b: 1, c: 2, d: 3, e: 4, f: 5, g: 6, h: 7 }; lit.j = 1; lit.k = 2; const os = [new T(1), new T(2), lit, { j: 1, k: 2 }]; let t = 0; for (let i = 0; i < 400; i++) { if (i === 200) delete os[1].a; if (i === 300) os[0].k = "s"; t += get(os[i < 350 ? i % 3 : 3]); } return t; })()`},
	}
	before := hot.FieldLoadsForTest()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want, _ := runStringTiers(t, tc.src)
			for _, at := range [][2]uint32{{2, 40}, {5, 120}} {
				got, st := runHotRecorded(t, tc.src, false, 0, at[0], at[1])
				if got != want {
					t.Fatalf("tier 2 (recording from %d to %d) = %q, bytecode = %q (%+v)", at[0], at[1], got, want, st)
				}
				if gc, _ := runHotRecorded(t, tc.src, true, 0, at[0], at[1]); gc != want {
					t.Fatalf("tier 2 (recording from %d to %d) gcstress = %q, bytecode = %q", at[0], at[1], gc, want)
				}
			}
		})
	}
	if n := hot.FieldLoadsForTest() - before; n < uint64(len(cases)) {
		t.Fatalf("%d field loads emitted over %d programs", n, len(cases))
	}
}

// A truth test of a boxed int32 or float64 tests the number in its register (zero, -0 and NaN are
// false), and a dead-zone check reads a binding from its slot: both take tier-2 code where it was
// declined before.
//
// Ablate: have hot.TruthyNum test the float64 for zero alone (no NaN); the sums differ.
func TestHotTierTruthyNumbersDeadZone(t *testing.T) {
	cases := []string{
		`(function(){ function f(n){ let c = 0; for (let i = 0; i < n; i++) { if (i & 3) c++; if (i % 5) c += 10; if (-(i & 1)) c += 100; } return c; } return f(200); })()`,
		`(function(){ function f(a){ let c = 0; for (let i = 0; i < a.length; i++) { const x = a[i] * 0.5; if (x) c++; if (!x) c += 10; if (x - x) c += 1000; } return c; } return f([0, 1, -0, 2.5, NaN, -3, 0.25, Infinity]); })()`,
		`(function(){ function f(n){ let s = 0; for (let i = 0; i < n; i++) { let k = i * 2; const g = () => k + 1; s += g(); } return s; } return f(100); })()`,
		`(function(){ function f(){ let r = []; for (let i = 0; i < 3; i++) { try { r.push(early()); } catch (e) { r.push(e.constructor.name); } } let late = 7; function early(){ return late; } r.push(early()); return r.join(); } return f(); })()`,
	}
	for _, src := range cases {
		want, _ := runStringTiers(t, src)
		for _, kinds := range []tier2.KindSet{tier2.SeenInt32, tier2.SeenInt32 | tier2.SeenDouble} {
			if got, n := runHot(t, src, false, kinds); got != want || n == 0 {
				t.Fatalf("%s: tier 2 (speculating %b) = %q (%d functions), bytecode = %q", src, kinds, got, n, want)
			}
		}
		if got, st := runHotRecorded(t, src, true, 0, 2, 40); got != want {
			t.Fatalf("%s: tier 2 (recorded, gcstress) = %q, bytecode = %q (%+v)", src, got, want, st)
		}
	}
}

// Property writes whose recorded feedback saw the name at a direct entry past the first are field
// stores on tier-2 code: an int32, a float64, a boolean, a constant or a tagged value written in
// place, a ref with the collector's barrier (into an old object only once Go remembered it). Every
// guard of theirs that fails deopts into the write's baseline code: another layout, an accessor, a
// read-only or deleted property, a frozen or non-plain receiver, an old receiver not remembered.
//
// Ablate: have hot.StoreFieldCheck skip the writable test; frozen and accessor differ. Have
// StoreFieldVec store into the entry after own; accessor differs and the collector panics on a broken
// cell. Have claimSlots count a loop header's back edges; sloppyReadOnly declines.
func TestHotTierFieldStores(t *testing.T) {
	cases := []struct{ name, src string }{
		{"kinds", `(function(){ function P(){ this.a = 0; this.b = 0; this.c = null; this.d = 0; this.e = false; } function set(o, i){ o.b = i; o.c = i & 1 ? o : "s" + (i & 7); o.d = i * 0.5; o.e = i > 3; o.d = o.d + 0.25; o.c = null; o.c = i & 2 ? {i} : o.c; return o.b + o.d + (o.e ? 1 : 0); } const ps = [new P(), new P()]; let t = 0; for (let i = 0; i < 400; i++) t += set(ps[i & 1], i); return [t, ps[0].b, ps[1].d, typeof ps[0].c, ps[1].c && ps[1].c.i, ps[0].e].join(); })()`},
		{"frozen", `(function(){ "use strict"; function set(o, v){ o.y = v; return o.y; } const a = { x: 1, y: 2 }; let t = 0, errs = 0; for (let i = 0; i < 300; i++) { if (i === 200) Object.freeze(a); try { t += set(a, i); } catch (e) { errs++; } } return [t, errs, a.y].join(); })()`},
		{"sloppyReadOnly", `(function(){ function set(o, v){ o.y = v; return o.y; } const a = { x: 1, y: 2 }; let t = 0; for (let i = 0; i < 300; i++) { if (i === 200) Object.defineProperty(a, "y", { writable: false }); t += set(a, i); } return [t, a.y].join(); })()`},
		{"accessor", `(function(){ let seen = 0; function set(o, v){ o.y = v; } const a = { x: 1, y: 2 }; for (let i = 0; i < 300; i++) { if (i === 200) Object.defineProperty(a, "y", { set(v){ seen += v; }, get(){ return -1; } }); set(a, i); } return [seen, a.y].join(); })()`},
		{"layouts", `(function(){ function set(o, v){ o.y = v; return o.x + o.y; } const a = { x: 1, y: 2 }, b = { y: 0, x: 5 }, c = { x: 1, z: 0, y: 3 }; let t = 0; for (let i = 0; i < 400; i++) t += set(i < 250 ? a : i & 1 ? b : c, i); return [t, a.y, b.y, c.y].join(); })()`},
		{"deleted", `(function(){ function set(o, v){ o.y = v; return o.y; } const os = [{ x: 0, y: 0 }, { x: 1, y: 0 }]; let t = 0; for (let i = 0; i < 300; i++) { if (i === 200) delete os[1].y; t += set(os[i & 1], i); } return [t, Object.keys(os[1]).join(""), os[1].y].join(); })()`},
		{"nonPlain", `(function(){ function set(o, v){ o.y = v; return o.y; } let t = 0; const arr = [1]; arr.y = 0; for (let i = 0; i < 300; i++) t += set(i < 200 ? { x: 0, y: 0 } : arr, i); return [t, arr.y].join(); })()`},
		{"oldReceiver", `(function(){ function set(o, v){ o.y = v; return o; } const keep = { x: 0, y: null }; const junk = []; for (let i = 0; i < 300; i++) { set(keep, { i }); if (i % 50 === 0) for (let k = 0; k < 2000; k++) junk.push({ k }); } let n = 0; for (let k = 0; k < junk.length; k += 997) n += junk[k].k; return [keep.y.i, n].join(); })()`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want, _ := runStringTiers(t, tc.src)
			before := hot.FieldStoresForTest()
			for _, at := range [][2]uint32{{2, 40}, {5, 120}} {
				got, st := runHotRecorded(t, tc.src, false, 0, at[0], at[1])
				if got != want {
					t.Fatalf("tier 2 (recording from %d to %d) = %q, bytecode = %q (%+v)", at[0], at[1], got, want, st)
				}
				if gc, _ := runHotRecorded(t, tc.src, true, 0, at[0], at[1]); gc != want {
					t.Fatalf("tier 2 (recording from %d to %d) gcstress = %q, bytecode = %q", at[0], at[1], gc, want)
				}
			}
			if hot.FieldStoresForTest() == before {
				t.Fatal("no field store emitted")
			}
		})
	}
}

// Property reads whose receivers had one shape and found the name in their prototype's own entries
// are tier-2 shape checks and prototype loads; a guard of theirs that fails deopts into the read:
// another shape (an own property that shadows the name, another prototype), the prototype's entry
// changed (a deleted, moved or accessor property). A prototype's value written meanwhile is read.
//
// Ablate: have hot.LoadProto skip the shape compare; shadowed and otherProto differ. Have it skip
// the name test; moved differs.
func TestHotTierProtoLoads(t *testing.T) {
	const c = `class C { constructor(i){ this.i = i; } m(){ return this.i; } } C.prototype.v = 3; const get = [function(o){ return o.m() + (o.v || 0); }][0]; const os = [new C(1), new C(2)]; let t = 0;`
	cases := []struct{ name, src string }{
		{"methods", `(function(){ ` + c + ` for (let i = 0; i < 400; i++) t += get(os[i & 1]); return t; })()`},
		{"written", `(function(){ ` + c + ` for (let i = 0; i < 400; i++) { if (i === 200) C.prototype.v = 10; t += get(os[i & 1]); } return t; })()`},
		{"shadowed", `(function(){ ` + c + ` for (let i = 0; i < 400; i++) { if (i === 200) { os[1].v = 100; os[1].m = function(){ return 50; }; } t += get(os[i & 1]); } return t; })()`},
		{"otherProto", `(function(){ ` + c + ` class D { m(){ return 20; } } D.prototype.v = 7; for (let i = 0; i < 400; i++) { if (i === 200) Object.setPrototypeOf(os[1], D.prototype); t += get(os[i & 1]); } return t; })()`},
		{"deleted", `(function(){ ` + c + ` for (let i = 0; i < 400; i++) { if (i === 200) delete C.prototype.v; t += get(os[i & 1]); } return t; })()`},
		{"moved", `(function(){ ` + c + ` for (let i = 0; i < 400; i++) { if (i === 200) { delete C.prototype.v; C.prototype.x = 9; C.prototype.v = 4; } t += get(os[i & 1]); } return [t, Object.keys(C.prototype).join()].join(); })()`},
		{"accessor", `(function(){ ` + c + ` for (let i = 0; i < 400; i++) { if (i === 200) Object.defineProperty(C.prototype, "v", { get(){ return 9; } }); t += get(os[i & 1]); } return t; })()`},
		{"fresh", `(function(){ ` + c + ` for (let i = 0; i < 400; i++) t += get(new C(i)); return t; })()`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want, _ := runStringTiers(t, tc.src)
			before := hot.ProtoLoadsForTest()
			for _, at := range [][2]uint32{{2, 40}, {5, 120}} {
				got, st := runHotRecorded(t, tc.src, false, 0, at[0], at[1])
				if got != want {
					t.Fatalf("tier 2 (recording from %d to %d) = %q, bytecode = %q (%+v)", at[0], at[1], got, want, st)
				}
				if gc, _ := runHotRecorded(t, tc.src, true, 0, at[0], at[1]); gc != want {
					t.Fatalf("tier 2 (recording from %d to %d) gcstress = %q, bytecode = %q", at[0], at[1], gc, want)
				}
			}
			if hot.ProtoLoadsForTest() == before {
				t.Fatal("no prototype load emitted")
			}
		})
	}
}

// Property accesses whose receivers all had one shape that held the name in a direct entry are
// tier-2 shape checks and loads or stores at the entry, the checks shared by the accesses between
// safe points; a guard of theirs that fails deopts into the access: another shape (an added, deleted
// or redefined property, a frozen object, another layout), a read-only entry. A shape that dies
// empties the copy the code compares with.
//
// Ablate: have hot.CheckShape skip the compare; otherShape differs (a redefined, read-only or frozen
// entry changes the shape as well, and a stale read's int32 check deopts). StoreSlotCheck's writable
// test stands behind the shape, as the template's does: no write here reaches it.
func TestHotTierShapedAccess(t *testing.T) {
	const p = `class P { constructor(i){ this.x = i; this.y = 0; this.z = 1; } } const f = [function(o, n){ let t = 0; for (let i = 0; i < n; i++) { t += o.x + o.z; o.y = t & 1023; o.z = i & 3; } return t + o.y; }][0];`
	cases := []struct{ name, src string }{
		{"fields", `(function(){ ` + p + ` const os = [new P(1), new P(2)]; let t = 0; for (let k = 0; k < 300; k++) t += f(os[k & 1], 20); return t; })()`},
		{"otherShape", `(function(){ ` + p + ` const os = [new P(1), new P(2), { z: 5, x: 7, y: 0 }]; let t = 0; for (let k = 0; k < 300; k++) t += f(os[k < 200 ? k & 1 : 2], 20); return t; })()`},
		{"added", `(function(){ ` + p + ` const os = [new P(1), new P(2)]; let t = 0; for (let k = 0; k < 300; k++) { if (k === 200) os[1].w = 4; t += f(os[k & 1], 20); } return t; })()`},
		{"deleted", `(function(){ ` + p + ` const os = [new P(1), new P(2)]; let t = 0; for (let k = 0; k < 300; k++) { if (k === 200) delete os[1].x; t += f(os[k & 1], 20) || 0; } return t; })()`},
		{"accessor", `(function(){ ` + p + ` const os = [new P(1), new P(2)]; let t = 0; for (let k = 0; k < 300; k++) { if (k === 200) Object.defineProperty(os[1], "x", { get(){ return 100; } }); t += f(os[k & 1], 20); } return t; })()`},
		{"readOnly", `(function(){ ` + p + ` const os = [new P(1), new P(2)]; let t = 0; for (let k = 0; k < 300; k++) { if (k === 200) Object.defineProperty(os[1], "z", { writable: false }); t += f(os[k & 1], 20); } return [t, os[1].z].join(); })()`},
		{"frozen", `(function(){ ` + p + ` const os = [new P(1), new P(2)]; let t = 0; for (let k = 0; k < 300; k++) { if (k === 200) Object.freeze(os[1]); t += f(os[k & 1], 20); } return [t, os[1].y, os[1].z].join(); })()`},
		{"bigCell", `(function(){ class T { constructor(i){ this.a = i; this.b = 1; this.c = 2; this.d = 3; this.e = 4; this.f = 5; this.g = 6; this.h = 7; this.j = 8; this.k = 9; } } const g = [function(o){ return o.j + o.k + o.a; }][0]; const os = [new T(1), new T(2)]; let t = 0; for (let i = 0; i < 400; i++) t += g(os[i & 1]); return t; })()`},
		{"dyingShapes", `(function(){ let t = 0; for (let r = 0; r < 6; r++) { const C = new Function("i", "this.q" + r + " = i; this.v = i + 1;"); const g = [function(o){ return o.v; }][0]; for (let i = 0; i < 200; i++) t += g(new C(i)); } return t; })()`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want, _ := runStringTiers(t, tc.src)
			before := hot.ShapeChecksForTest()
			for _, at := range [][2]uint32{{2, 40}, {5, 120}} {
				got, st := runHotRecorded(t, tc.src, false, 0, at[0], at[1])
				if got != want {
					t.Fatalf("tier 2 (recording from %d to %d) = %q, bytecode = %q (%+v)", at[0], at[1], got, want, st)
				}
				if gc, _ := runHotRecorded(t, tc.src, true, 0, at[0], at[1]); gc != want {
					t.Fatalf("tier 2 (recording from %d to %d) gcstress = %q, bytecode = %q", at[0], at[1], gc, want)
				}
			}
			if hot.ShapeChecksForTest() == before {
				t.Fatal("no shape check emitted")
			}
		})
	}
}

// A property read whose site recorded no shape (its template found the name at the entry its index
// word names, inline) reads the entry that a shape check of the same object, before it or later
// between the same safe points, proves the name at; a later check moves up to the read. A receiver of
// another shape deopts at the check.
//
// Ablate: have shapeAccesses leave a later check where it is; otherOrder reads y for x.
func TestHotTierShapeProvesOtherNames(t *testing.T) {
	const f = `const f = [function(o, n){ let s = 0; for (let i = 0; i < n; i++) { s += o.x; o.y = s & 1023; } return s + o.y; }][0];`
	cases := []struct{ name, src string }{
		{"loop", `(function(){ ` + f + ` const a = { x: 1, y: 0 }; let t = 0; for (let k = 0; k < 300; k++) t += f(a, 20); return t; })()`},
		{"otherOrder", `(function(){ ` + f + ` const os = [{ x: 1, y: 0 }, { x: 2, y: 0 }, { y: 5, x: 3 }]; let t = 0; for (let k = 0; k < 300; k++) t += f(os[k < 200 ? k & 1 : 2], 20); return t; })()`},
		{"added", `(function(){ ` + f + ` const a = { x: 1, y: 0 }; let t = 0; for (let k = 0; k < 300; k++) { if (k === 200) a.w = 1; t += f(a, 20); } return t; })()`},
		{"accessor", `(function(){ ` + f + ` const a = { x: 1, y: 0 }; let t = 0; for (let k = 0; k < 300; k++) { if (k === 200) Object.defineProperty(a, "x", { get(){ return 7; } }); t += f(a, 20); } return t; })()`},
		{"double", `(function(){ ` + f + ` const os = [{ x: 1, y: 0 }, { x: 2.5, y: 0 }]; let t = 0; for (let k = 0; k < 300; k++) t += f(os[k < 200 ? 0 : 1], 20); return t; })()`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want, _ := runStringTiers(t, tc.src)
			before := tier2.ShapedAccessesForTest()
			for _, at := range [][2]uint32{{2, 40}, {5, 120}} {
				got, st := runHotRecorded(t, tc.src, false, 0, at[0], at[1])
				if got != want {
					t.Fatalf("tier 2 (recording from %d to %d) = %q, bytecode = %q (%+v)", at[0], at[1], got, want, st)
				}
				if gc, _ := runHotRecorded(t, tc.src, true, 0, at[0], at[1]); gc != want {
					t.Fatalf("tier 2 (recording from %d to %d) gcstress = %q, bytecode = %q", at[0], at[1], gc, want)
				}
			}
			if tier2.ShapedAccessesForTest() == before {
				t.Fatal("no access made a slot access by another site's shape check")
			}
		})
	}
}

// A shape check of an object from outside a loop whose only safe points are its polls runs once,
// before the loop; an OSR entry into the loop (after its check failed or a poll exited) checks the
// shape again. A loop with a call keeps its check, the call may change the shape.
//
// Ablate: drop the OSR entry's shape checks (osrEntries' shapes); otherOrder and nested read y for x.
// Have hoist take every loop for polls-only; called reads the slot an accessor replaced.
func TestHotTierShapeHoist(t *testing.T) {
	const f = `const f = [function(o, n){ let s = 0; for (let i = 0; i < n; i++) { s += o.x; o.y = s & 1023; } return s + o.y; }][0];`
	const g = `const g = [function(o, n){ let s = 0; for (let j = 0; j < n; j++) { for (let i = 0; i < 50; i++) { s += o.x; o.y = s & 1023; } } return s + o.y; }][0];`
	const h = `const h = [function(o, n, c){ let s = 0; for (let i = 0; i < n; i++) { s += o.x; o.y = s & 1023; c(o, i); } return s + o.y; }][0];`
	cases := []struct{ name, src string }{
		{"loop", `(function(){ ` + f + ` const a = { x: 1, y: 0 }; let t = 0; for (let k = 0; k < 300; k++) t += f(a, 20); return t; })()`},
		{"otherOrder", `(function(){ ` + f + ` const a = { x: 1, y: 0 }; let t = 0; for (let k = 0; k < 300; k++) t += f(a, 20); return t + f({ y: 5, x: 3 }, 20000); })()`},
		{"nested", `(function(){ ` + g + ` const a = { x: 1, y: 0 }; let t = 0; for (let k = 0; k < 300; k++) t += g(a, 2); return t + g({ y: 5, x: 3 }, 400); })()`},
		{"called", `(function(){ ` + h + ` const a = { x: 1, y: 0 }; let t = 0; const c = (o, i) => { if (i === 7000) Object.defineProperty(o, "x", { get(){ return 100; } }); }; for (let k = 0; k < 300; k++) t += h({ x: 1, y: 0 }, 20, c); return t + h(a, 20000, c); })()`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want, _ := runStringTiers(t, tc.src)
			before := tier2.HoistedShapesForTest()
			for _, at := range [][2]uint32{{2, 40}, {5, 120}} {
				got, st := runHotRecorded(t, tc.src, false, 0, at[0], at[1])
				if got != want {
					t.Fatalf("tier 2 (recording from %d to %d) = %q, bytecode = %q (%+v)", at[0], at[1], got, want, st)
				}
				if gc, _ := runHotRecorded(t, tc.src, true, 0, at[0], at[1]); gc != want {
					t.Fatalf("tier 2 (recording from %d to %d) gcstress = %q, bytecode = %q", at[0], at[1], gc, want)
				}
			}
			if hoisted := tier2.HoistedShapesForTest() != before; hoisted == (tc.name == "called") {
				t.Fatalf("shape checks hoisted: %v", hoisted)
			}
		})
	}
}
