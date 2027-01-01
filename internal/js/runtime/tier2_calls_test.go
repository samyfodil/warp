//go:build arm64 || amd64

package runtime

import (
	"fmt"
	"slices"
	"testing"

	"github.com/samyfodil/warp/internal/hot"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/tier2"
)

type hotCallCase struct {
	name, src string
	// built is the count of what the case inlines.
	built func() uint64
	// exits says the program fails a guard inside an inlined body.
	exits bool
	// sites is the fewest call sites the installed code has a body built into.
	sites uint64
}

// hotCallCases are TestHotTierCalls' programs: an accessor, a call site of two functions or a bound
// function's call that tier 2 builds into the loop, then, with a guard or the target failing at some
// iteration, deoptimizes. run is first called with a short loop, so that its recording body has seen
// what it calls when it compiles.
var hotCallCases = []hotCallCase{
	{name: "getter", built: tier2.AccessorCallsForTest, exits: true, src: `(function(){ class P { constructor(x){ this.x = x } get d(){ return this.x * 2 } }
		function run(os){ let s = 0; const out = []; for (let i = 0; i < os.length; i++) { const r = os[i].d; if (i >= 348) out.push(r); else s += r } return [s, out] }
		const os = []; for (let i = 0; i < 400; i++) os.push(new P(i)); os[350].x = "7";
		run(os.slice(0, 20)); run(os.slice(0, 20)); return run(os) })()`},
	{name: "getterUpvalue", built: tier2.AccessorCallsForTest, exits: true, src: `(function(){ let k = 3; class P { constructor(x){ this.x = x } get d(){ return this.x * k } }
		function run(os, next){ let s = 0; for (let i = 0; i < os.length; i++) { if (i === 300) k = next; s += os[i].d } return s }
		const os = []; for (let i = 0; i < 400; i++) os.push(new P(i));
		run(os.slice(0, 20), 3); run(os.slice(0, 20), 3); return run(os, "5") })()`},
	{name: "getterThrows", built: tier2.AccessorCallsForTest, exits: true, src: `(function(){ class P { constructor(x){ this.x = x } get d(){ return this.x + 1 } }
		function run(os, out){ for (let i = 0; i < os.length; i++) { out[1] = i; out[0] += os[i].d } return out }
		const os = []; for (let i = 0; i < 400; i++) os.push(new P(i)); os[350].x = Symbol();
		for (let k = 0; k < 10; k++) run(os.slice(0, 20), [0, 0]); const out = [0, 0]; try { run(os, out) } catch (e) { out.push(e.name, /get d/.test(e.stack), /run/.test(e.stack)) } return out })()`},
	{name: "getterSwap", built: tier2.AccessorCallsForTest, src: `(function(){ class P { constructor(x){ this.x = x } get d(){ return this.x } }
		function swap(){ Object.defineProperty(P.prototype, "d", { get(){ return this.x + 1000 }, configurable: true }) }
		function run(os){ let s = 0; for (let i = 0; i < os.length; i++) { if (i === 300) swap(); s += os[i].d } return s }
		const os = []; for (let i = 0; i < 400; i++) os.push(new P(i));
		run(os.slice(0, 20)); run(os.slice(0, 20)); return run(os) })()`},
	{name: "getterShadowed", built: tier2.AccessorCallsForTest, src: `(function(){ class P { constructor(x){ this.x = x } get d(){ return this.x } }
		function run(os){ let s = 0; for (let i = 0; i < os.length; i++) s += os[i].d; return s }
		const os = []; for (let i = 0; i < 400; i++) os.push(new P(i));
		Object.defineProperty(os[350], "d", { value: 100000 });
		run(os.slice(0, 20)); run(os.slice(0, 20)); return run(os) })()`},
	{name: "setter", built: tier2.AccessorCallsForTest, exits: true, src: `(function(){ class P { constructor(){ this.x = 0 } set d(v){ this.x = v * 2 } }
		function run(o, xs){ let s = 0; for (let i = 0; i < xs.length; i++) { const v = xs[i]; o.d = v; s += o.x + i; if (v !== xs[i]) s = -1 } return s }
		const o = new P(), xs = []; for (let i = 0; i < 400; i++) xs.push(i); xs[350] = "7";
		run(o, xs.slice(0, 20)); run(o, xs.slice(0, 20)); return run(o, xs) })()`},
	{name: "setterThrows", built: tier2.AccessorCallsForTest, exits: true, src: `(function(){ class P { constructor(){ this.x = 0 } set d(v){ this.x = v + 1 } }
		function run(o, xs, out){ for (let i = 0; i < xs.length; i++) { out[1] = i; o.d = xs[i]; out[0] += o.x } return out }
		const o = new P(), xs = []; for (let i = 0; i < 400; i++) xs.push(i); xs[350] = Symbol();
		for (let k = 0; k < 10; k++) run(o, xs.slice(0, 20), [0, 0]); const out = [0, 0]; try { run(o, xs, out) } catch (e) { out.push(e.name, /set d/.test(e.stack), /run/.test(e.stack)) } return out })()`},
	{name: "setterSwap", built: tier2.AccessorCallsForTest, src: `(function(){ class P { constructor(){ this.x = 0 } set d(v){ this.x = v } }
		function swap(){ Object.defineProperty(P.prototype, "d", { set(v){ this.x = v + 1000 }, configurable: true }) }
		function run(o, n){ let s = 0; for (let i = 0; i < n; i++) { if (i === 300) swap(); o.d = i; s += o.x } return s }
		const o = new P(); run(o, 20); run(o, 20); return run(o, 400) })()`},
	{name: "poly", built: tier2.PolyCallsForTest, exits: true, src: `(function(){ function add(x){ return x + 1 } function dbl(x){ return x * 2 } function neg(x){ return -x }
		function run(fs, xs){ let s = 0; const out = []; for (let i = 0; i < xs.length; i++) { let f = fs[i & 1]; if (i === 390) f = fs[2]; const r = f(xs[i]); if (i >= 348) out.push(r); else s += r } return [s, out] }
		const fs = [add, dbl, neg], xs = []; for (let i = 0; i < 400; i++) xs.push(i); xs[350] = "7"; xs[351] = "8";
		run(fs, xs.slice(0, 20)); run(fs, xs.slice(0, 20)); return run(fs, xs) })()`},
	{name: "polyMethod", built: tier2.PolyCallsForTest, src: `(function(){ class A { constructor(k){ this.k = k } at(x){ return this.k + x } } class B { constructor(k){ this.k = k } at(x){ return this.k * x } }
		function run(os, n){ let s = 0; for (let i = 0; i < n; i++) { const o = os[i % 3 % 2]; s += o.at(i) } return s }
		const os = [new A(3), new B(5)]; run(os, 30); run(os, 30); return run(os, 400) })()`},
	{name: "polyOne", built: tier2.PolyCallsForTest, src: `(function(){ function add(x){ return x + 1 } function loop(x){ let s = 0; for (let k = 0; k < 3; k++) s += x; return s }
		function run(a, b, n){ let s = 0; for (let i = 0; i < n; i++) { const f = i & 1 ? a : b; s += f(i) } return s }
		run(add, loop, 30); run(add, loop, 30); return run(add, loop, 400) })()`},
	{name: "boundThis", built: tier2.BoundCallsForTest, exits: true, src: `(function(){ class C { constructor(){ this.n = 0 } bump(v){ this.n = this.n + v * 1; return this.n } }
		function run(f, xs){ let s = 0; for (let i = 0; i < xs.length; i++) s += f(xs[i]); return s }
		const c = new C(), f = c.bump.bind(c), xs = []; for (let i = 0; i < 400; i++) xs.push(i); xs[350] = "7";
		run(f, xs.slice(0, 20)); run(f, xs.slice(0, 20)); return [run(f, xs), c.n] })()`},
	{name: "boundArgs", built: tier2.BoundCallsForTest, exits: true, src: `(function(){ "use strict"; function add3(a, b, c){ return a * 100 + b * 10 + c * 1 }
		function run(f, g, xs){ let s = 0; for (let i = 0; i < xs.length; i++) { if (i === 300) f = g; s += f(xs[i]) } return s }
		const f = add3.bind(null, 1, 2), g = add3.bind(null, 3, 4), xs = []; for (let i = 0; i < 400; i++) xs.push(i); xs[350] = "7";
		run(f, g, xs.slice(0, 20)); run(f, g, xs.slice(0, 20)); return run(f, g, xs) })()`},
	{name: "boundMany", built: tier2.BoundCallsForTest, src: `(function(){ "use strict"; function pick(a, b, c, d, e, f, g, h, i, j, k, l, m, n, o, p, q, x){ return a + p * 1000 + q * 100000 + x }
		function run(f, n){ let s = 0; for (let i = 0; i < n; i++) s += f(i); return s }
		const f = pick.bind(null, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17); run(f, 20); run(f, 20); return run(f, 400) })()`},
	{name: "boundDefault", built: tier2.BoundCallsForTest, sites: 1, src: `(function(){ class C { constructor(){ this.n = 0 } bump(by = 1){ this.n += by; return this.n } }
		function run(c, f, n){ let s = 0; for (let i = 0; i < n; i++) s += f() + c.bump(2); return s }
		const c = new C(), f = c.bump.bind(c); run(c, f, 20); run(c, f, 20); return [run(c, f, 400), c.n] })()`},
	{name: "boundSwap", built: tier2.BoundCallsForTest, src: `(function(){ "use strict"; function add(a, b){ return a + b } function sub(a, b){ return a - b }
		function run(fs, n){ let f = fs[0], s = 0; for (let i = 0; i < n; i++) { if (i === 200) f = fs[1]; if (i === 300) f = fs[2]; if (i === 350) f = fs[3]; s += f(i) } return s }
		const fs = [add.bind(null, 1), sub.bind(null, 2), add.bind(null), add]; run(fs, 20); run(fs, 20); return run(fs, 400) })()`},
}

func TestHotTierCalls(t *testing.T) {
	defer noSplices()()
	for _, tc := range hotCallCases {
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
				t.Errorf("nothing inlined (declines %v)", st.Declines)
			}
			if st.Inlined < tc.sites {
				t.Errorf("%d sites inlined, want %d", st.Inlined, tc.sites)
			}
			if tc.exits && st.FrameExits == 0 && boundsHold() {
				t.Errorf("no deopt inside an inlined body (deopts %v, %d sites inlined, declines %v)", st.Deopts, st.Inlined, st.Declines)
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

// A loop with a test hoisted out of it, which no register holds at the back edge, has an OSR entry:
// without one, an activation Go preempts stays on its baseline code, and the guards of the bodies
// built into the loop no longer run.
func TestHotTierPreemptedLoopEntry(t *testing.T) {
	defer noSplices()()
	defer SetTier2ForTest("b", 2)()
	defer SetTier2HotForTest(100)()
	defer hot.SetSpeculateForTest(0)()
	i := slices.IndexFunc(hotCallCases, func(c hotCallCase) bool { return c.name == "getterThrows" })
	v := New(mem.New(1<<25, 1<<19), WithNative())
	if err := v.LoadProgram(compileProgram(t, "String("+hotCallCases[i].src+")")); err != nil {
		t.Fatalf("LoadProgram: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	for idx, f := range v.nat.Fns {
		m := v.modules[v.fnMid[idx]]
		if m.art.Funcs[idx-int(m.fnBase)].Name != "run" {
			continue
		}
		if f == nil || f.Tier2 == nil || !slices.ContainsFunc(f.Tier2.OSR, func(o int32) bool { return o >= 0 }) {
			t.Fatalf("run's loop has no OSR entry")
		}
		return
	}
	t.Fatal("no function run")
}
