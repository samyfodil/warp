//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/hot"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/tier2"
	"github.com/samyfodil/warp/internal/value"
)

// tier2BirthCases are programs whose hot functions birth objects: literals and constructs, with what
// may change under an inline birth between iterations. inline says the compile is to birth inline,
// few that the births hold, so that few of them exit to Go.
var tier2BirthCases = []struct {
	name, src   string
	inline, few bool
}{
	{"literal", `(function(){ function mk(i){ return {a: i, b: {c: i + 1, d: i / 2}, e: "x", f: i > 3, g: null}; }
		let t = 0; for (let i = 0; i < 3000; i++) { const o = mk(i); t += o.a + o.b.c + o.b.d + o.e.length + (o.f ? 1 : 0); }
		return [t, Object.keys(mk(1)), JSON.stringify(mk(5)), Object.getPrototypeOf(mk(1)) === Object.prototype].join(); })()`, true, true},
	{"list", `(function(){ function push(head, i){ return {v: {n: i, s: {t: {u: i}}}, next: head}; }
		let head = null, t = 0; for (let i = 0; i < 6000; i++) { head = push(head, i); if (i % 500 === 499) { for (let p = head; p; p = p.next) t += p.v.n - p.v.s.t.u + 1; head = i % 1000 === 999 ? null : head; } }
		return t; })()`, true, false},
	{"ctor", `(function(){ function P(x, y){ this.x = x; this.y = y; this.tag = {of: x}; } P.prototype.sum = function(){ return this.x + this.y + this.tag.of; };
		function mk(i){ return new P(i, i * 2); }
		let t = 0, keep = []; for (let i = 0; i < 3000; i++) { const p = mk(i); t += p.sum(); if (i % 97 === 0) keep.push(p); }
		let s = 0; for (const p of keep) s += p.sum();
		return [t, s, keep[3] instanceof P, Object.getPrototypeOf(keep[3]) === P.prototype, keep[3].constructor === P, Object.keys(keep[3]), JSON.stringify(keep[3])].join(); })()`, true, true},
	{"class", `(function(){ class C { constructor(a){ this.a = a; this.b = a + 1; } get sum(){ return this.a + this.b; } }
		function mk(i){ return new C(i); }
		let t = 0, last; for (let i = 0; i < 3000; i++) { last = mk(i); t += last.sum; }
		return [t, last instanceof C, last.constructor === C, Object.getPrototypeOf(last) === C.prototype, String(Object.keys(last))].join(); })()`, true, true},
	{"nested", `(function(){ function L(v){ this.v = v; } function N(i){ this.l = new L(i); this.r = new L({k: i}); }
		function mk(i){ return new N(i); }
		let t = 0, keep = []; for (let i = 0; i < 3000; i++) { const n = mk(i); t += n.l.v + n.r.v.k; if (i % 301 === 0) keep.push(n); }
		return [t, keep.map(n => n.l.v + n.r.v.k).join(":"), keep[1].l instanceof L].join(); })()`, true, false},
	{"returns", `(function(){ function F(i){ this.i = i; return "s"; } function G(i){ this.i = i; if (i % 700 === 699) return {other: i}; }
		function mk(i){ return [new F(i), new G(i)]; }
		let t = 0, o = 0; for (let i = 0; i < 3000; i++) { const [f, g] = mk(i); t += f.i; if (g.other !== undefined) o += g.other; else t += g.i; if (!(f instanceof F)) return "not F"; }
		return [t, o].join(); })()`, true, false},
	{"factory", `(function(){ function make(){ return function P(i){ this.i = i; }; }
		function mk(C, i){ return new C(i); }
		let t = 0, ok = true; const A = make(); for (let i = 0; i < 1500; i++) t += mk(A, i).i;
		for (let i = 0; i < 1500; i++) { const C = make(); const p = mk(C, i); t += p.i; ok = ok && p instanceof C && !(p instanceof A); }
		return [t, ok].join(); })()`, true, false},
	{"closures", `(function(){ function make(){ return function P(i){ this.i = i; }; } const Cs = []; for (let k = 0; k < 40; k++) Cs.push(make());
		function mk(k, i){ const C = Cs[k]; return new C(i); }
		let t = 0, ok = true; for (let i = 0; i < 6000; i++) { const k = (i / 500 | 0) % 40; const p = mk(k, i); t += p.i; ok = ok && p instanceof Cs[k]; }
		return [t, ok].join(); })()`, true, false},
	{"setter", `(function(){ function P(i){ this.v = i; this.w = i; }
		function mk(i){ return new P(i); }
		let t = 0, set = 0; for (let i = 0; i < 4000; i++) { if (i === 2000) Object.defineProperty(P.prototype, "w", {set(x){ set += x; }, configurable: true});
			const p = mk(i); t += p.v + (p.w === undefined ? 1 : p.w); }
		return [t, set, Object.keys(mk(1))].join(); })()`, true, false},
	{"objectproto", `(function(){ function mk(i){ const o = {a: i}; o.zz = i + 1; return o; }
		let t = 0, set = 0; for (let i = 0; i < 4000; i++) { if (i === 2000) Object.defineProperty(Object.prototype, "zz", {set(x){ set += x; }, get(){ return 7; }, configurable: true});
			const o = mk(i); t += o.a + o.zz; }
		const k = String(Object.keys(mk(1))); delete Object.prototype.zz; return [t, set, k].join(); })()`, true, false},
	{"inherited", `(function(){ function P(i){ this.n = i; } const base = {}; P.prototype = Object.create(base);
		function mk(i){ return new P(i); }
		let t = 0, seen = 0; for (let i = 0; i < 4000; i++) { if (i === 2000) Object.defineProperty(base, "n", {set(x){ seen++; }, get(){ return 3; }, configurable: true});
			t += mk(i).n; }
		return [t, seen].join(); })()`, true, false},
	{"reassigned", `(function(){ function P(i){ this.i = i; } const A = P.prototype, B = {who(){ return "b"; }};
		function mk(i){ return new P(i); }
		let t = 0, b = 0; for (let i = 0; i < 4000; i++) { if (i === 2000) P.prototype = B; if (i === 3000) P.prototype = 5;
			const p = mk(i); t += p.i; if (Object.getPrototypeOf(p) === B) b++; else if (Object.getPrototypeOf(p) !== (i < 2000 ? A : Object.prototype)) return "bad proto at " + i; }
		return [t, b].join(); })()`, true, false},
	{"deopt", `(function(){ function P(a){ this.d = a * 2; this.s = a + 1; }
		function mk(a){ return new P(a); }
		let t = []; for (let i = 0; i < 3000; i++) { const p = mk(i < 2000 ? i : "" + i); if (i % 500 === 0 || i > 2995) t.push(p.d, p.s, p instanceof P); }
		return t.join(); })()`, true, false},
	{"private", `(function(){ class C { #x; y = 2; #m(){ return this.#x + this.y; } constructor(a){ this.#x = a; this.z = a; } get v(){ return this.#m(); } static has(o){ return #m in o && #x in o; } }
		function mk(i){ return new C(i); }
		let t = 0, ok = true; for (let i = 0; i < 3000; i++) { const c = mk(i); t += c.v + c.z; ok = ok && C.has(c); }
		return [t, ok, String(Object.keys(mk(1))), JSON.stringify(mk(2))].join(); })()`, false, false},
	{"primitiveProto", `(function(){ function P(i){ this.i = i; } P.prototype = "no"; function Q(i){ this.i = i; } Q.prototype = function(){}; Q.prototype.tag = "fn";
		function mk(i){ return {p: new P(i), q: new Q(i)}; }
		let t = 0, ok = true; for (let i = 0; i < 3000; i++) { const {p, q} = mk(i); t += p.i + q.i; ok = ok && Object.getPrototypeOf(p) === Object.prototype && q.tag === "fn"; }
		return [t, ok].join(); })()`, false, false},
	{"newtarget", `(function(){ function F(i){ this.i = i; this.own = new.target === F; } class B { constructor(i){ this.i = i; this.nt = new.target.name; } } class D extends B {}
		function mk(i){ return {f: new F(i), b: new B(i), d: new D(i)}; }
		let t = 0, ok = true; for (let i = 0; i < 3000; i++) { const {f, b, d} = mk(i); t += f.i + b.i + d.i;
			ok = ok && f.own && b.nt === "B" && d.nt === "D" && Object.getPrototypeOf(f) === F.prototype && Object.getPrototypeOf(d) === D.prototype; }
		return [t, ok].join(); })()`, false, false},
	{"lengthProto", `(function(){ function S(i){ this.length = i; this.k = i; } S.prototype = Object.create(new String("ab"));
		function A(i){ this.length = i; this.k = i; } A.prototype = Object.create(Object.freeze([1, 2, 3]));
		function W(i){ this.length = i; this.k = i; } W.prototype = Object.create([]);
		class K { constructor(i){ this.length = i; } } Object.setPrototypeOf(K.prototype, new String("abc"));
		function mk(i){ let k = "new"; try { new K(i); } catch (e) { k = e.constructor.name; } return [new S(i), new A(i), new W(i), k]; }
		let t = 0, keys = ""; for (let i = 0; i < 3000; i++) { const [s, a, w, k] = mk(i); t += s.length + a.length + w.length + s.k; if (i === 2999) keys = [Object.keys(s), Object.keys(a), Object.keys(w), k].join("/"); }
		return [t, keys].join(); })()`, false, false},
	{"throwing", `(function(){ function P(a){ this.a = a; if (a % 1000 === 999) throw new Error("at " + a); this.b = a; }
		function mk(a){ return new P(a); }
		let t = 0, e = []; for (let i = 0; i < 3000; i++) { try { t += mk(i).b; } catch (x) { e.push(x.message); } }
		return [t, e].join(); })()`, false, false},
}

// runBirth runs src on tier 2, each function compiled once hot after recording, under leg.
func runBirth(t *testing.T, src string, leg birthLeg) (string, Tier2Stats) {
	t.Helper()
	defer SetTier2ForTest("b", 2)()
	defer SetTier2HotForTest(40)()
	defer SetTier2DeoptStressForTest(leg.stress)()
	defer SetGenerationalForTest(leg.gen, leg.gen)()
	defer SetIncrementalForTest(leg.inc, leg.inc)()
	if leg.gen {
		defer mem.SetYoungBudgetForTest(64 << 10)()
	}
	if leg.inc {
		defer mem.SetMarkPacingForTest(16<<10, 4<<10)()
	}
	p := compileProgram(t, "String("+src+")")
	v := New(mem.New(1<<25, 1<<19), WithNative())
	if err := v.LoadProgram(p); err != nil {
		t.Fatalf("LoadProgram: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	v.mem.SetGCStress(leg.gcStress)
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

type birthLeg struct {
	name     string
	stress   uint32
	gcStress bool
	gen, inc bool
}

// Literals and base-class constructs born inline by tier-2 code are what the bytecode tier makes, and
// most births take no exit to Go.
//
// Ablate: have inlineConstruct report false; ctor, class and nested fail the counts. Have
// absentOnChain report true at once, or the inline birth not compare the chain epoch: setter,
// objectproto and inherited differ. Have it not compare the prototype: reassigned differs.
func TestTier2Birth(t *testing.T) {
	for _, tc := range tier2BirthCases {
		t.Run(tc.name, func(t *testing.T) {
			want, _ := runStringTiers(t, tc.src)
			before, constructs := hot.InlineBirthsForTest(), tier2.ConstructsForTest()
			got, st := runBirth(t, tc.src, birthLeg{})
			if got != want {
				t.Fatalf("tier 2 = %q, bytecode = %q (%+v)", got, want, st)
			}
			n := hot.InlineBirthsForTest() - before
			t.Logf("%d inline births compiled, %d exits, deopts %v", n, st.Births, st.Deopts)
			if tc.inline && n == 0 {
				t.Errorf("no birth compiled inline (%+v)", st)
			}
			if tc.inline && tc.name != "literal" && tc.name != "list" && tc.name != "objectproto" && tier2.ConstructsForTest() == constructs {
				t.Errorf("no constructor inlined (%+v)", st)
			}
			if tc.name == "deopt" && st.FrameExits == 0 {
				t.Errorf("no deoptimization inside an inlined constructor (%+v)", st)
			}
			// Every birth is at least 1500 iterations: an exit each would be as many.
			if tc.few && st.Births > 300 {
				t.Errorf("%d births exited to Go: the cache does not hold (%+v)", st.Births, st)
			}
		})
	}
}

// The names an object born inline takes by appends inline are any but array indices and
// "__proto__": "length", "return" and other names the runtime watches on prototypes and exotic
// objects only are appended inline too, and the objects are what the bytecode tier makes.
//
// Ablate: have tier2's appendable refuse 6-letter names starting with 'r' and "length": no append
// is compiled inline.
func TestTier2BirthAppendNames(t *testing.T) {
	const src = `(function(){ function mk(i){ const o = {}; o.result = i; o.render = i + 1; o.return = i + 2; o.length = 3; o.remove = "r"; return o; }
		function P(i){ this.resize = i; this.length = i * 2; }
		function mkP(i){ return new P(i); }
		function mkN(i){ return {"01": i, 1: i, x: i}; }
		let t = 0, last; for (let i = 0; i < 3000; i++) { const o = mk(i), p = mkP(i), n = mkN(i); t += o.result + o.render + o.return + o.length + p.resize + p.length + n["01"] + n[1] + n.x; last = o; }
		return [t, Object.keys(last), JSON.stringify(mkP(4)), Array.from(mk(1)).length, Object.keys(mkN(2))].join(); })()`
	want, _ := runStringTiers(t, src)
	before := hot.InlineAppendsForTest()
	got, st := runBirth(t, src, birthLeg{})
	if got != want {
		t.Fatalf("tier 2 = %q, bytecode = %q (%+v)", got, want, st)
	}
	if n := hot.InlineAppendsForTest() - before; n < 7 {
		t.Errorf("%d appends compiled inline, want at least mk's 5 and P's 2 (%+v)", n, st)
	}
}

// A birth's cache and spill cell are addressed from the arena's base by a 32-bit displacement, which
// reaches 2 GiB: in an arena whose cells all lie past that, nothing is born inline and the program
// computes what the bytecode tier does.
//
// Ablate: have hot's birthCellsReach report true: the amd64 code addresses the caches below the
// arena and the run faults.
func TestTier2BirthFarCells(t *testing.T) {
	src := tier2BirthCases[2].src
	want, _ := runStringTiers(t, src)
	defer SetTier2ForTest("b", 2)()
	defer SetTier2HotForTest(40)()
	// The deopt stress counter's cell would lie past 2 GiB too, out of the stress code's reach.
	defer SetTier2DeoptStressForTest(0)()
	v := New(mem.New(3<<30, 1<<19), WithNative())
	defer v.Close()
	far, err := v.mem.AllocRaw(value.TagString, 1<<31)
	if err != nil {
		t.Fatal(err)
	}
	v.mem.Pin(far)
	if err := v.LoadProgram(compileProgram(t, "String("+src+")")); err != nil {
		t.Fatalf("LoadProgram: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	before := hot.InlineBirthsForTest()
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if s := v.ToString(value.Value(got)); s != want {
		t.Fatalf("tier 2 = %q, bytecode = %q", s, want)
	}
	if st, _ := v.Tier2Stats(); st.Installed == 0 {
		t.Errorf("no tier-2 code installed (%+v)", st)
	}
	if n := hot.InlineBirthsForTest() - before; n != 0 {
		t.Errorf("%d births compiled inline with their cells past 2 GiB", n)
	}
}

// The births' slow path is a safe point: with every guard's and birth's stress, a collection at every
// safe point, and checked minor and incremental collections (the sweep poisoning what it frees), the
// programs compute what the bytecode tier does.
//
// Ablate: have tier2Birth skip the barriers (remember): list's generational leg panics on a young
// cell an old one holds (verifyMinor). Have markBirthSpill mark nothing: the gcstress legs of list,
// ctor and nested differ.
func TestTier2BirthGC(t *testing.T) {
	legs := []birthLeg{
		{name: "births", stress: 1},
		{name: "gcstress", gcStress: true},
		{name: "gcstress-births", stress: 3, gcStress: true},
		{name: "gen", stress: 2, gen: true},
		{name: "gen-gcstress", stress: 1, gcStress: true, gen: true},
		{name: "inc", stress: 2, inc: true},
	}
	for _, tc := range tier2BirthCases {
		want, _ := runStringTiers(t, tc.src)
		for _, leg := range legs {
			t.Run(tc.name+"/"+leg.name, func(t *testing.T) {
				got, st := runBirth(t, tc.src, leg)
				if got != want {
					t.Errorf("= %q, bytecode = %q (%+v)", got, want, st)
				}
				t.Logf("%d births exited, deopts %v", st.Births, st.Deopts)
			})
		}
	}
}
