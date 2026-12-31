//go:build arm64 || amd64

package runtime

import (
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
)

// noSplices keeps the compiler from splicing the cases' callees into their callers, so that they are
// calls tier 2 can inline.
func noSplices() (restore func()) {
	r := []func(){compiler.SetCallSpliceForTest(false), compiler.SetClosureSpliceForTest(false),
		compiler.SetLiteralSpliceForTest(false), compiler.SetLexUpSpliceForTest(false), compiler.SetInlineForTest(false)}
	return func() {
		for _, f := range r {
			f()
		}
	}
}

// hotInlineCases are TestHotTierInline's programs: each has a call whose callee tier 2 builds into
// the loop calling it, then, for most, fails a guard inside it. The callees are passed in, so the
// compiler cannot splice them into their callers, and run is first called with a short loop, so
// that its recording body has seen its callee when it compiles.
var hotInlineCases = []struct {
	name, src string
	// exits says the program fails a guard inside an inlined body.
	exits bool
	// sites is the fewest calls its tier-2 code inlines, 1 where 0.
	sites uint64
}{
	{name: "leaf", src: `(function(){ function add(a, b){ return a + b } function run(f, n){ let s = 0; for (let i = 0; i < n; i++) s += f(i, 1); return s }
		run(add, 20); run(add, 20); return run(add, 400) })()`},
	{name: "kind", exits: true, src: `(function(){ function add(a, b){ return a + b }
		function run(f, xs){ const out = []; let s = 0; for (let i = 0; i < xs.length; i++) { const r = f(xs[i], 1); if (i >= 348) out.push(r); else s += r } return [s, out] }
		const xs = []; for (let i = 0; i < 400; i++) xs.push(i); xs[350] = "x";
		run(add, xs.slice(0, 20)); run(add, xs.slice(0, 20)); return run(add, xs) })()`},
	{name: "depth2", exits: true, sites: 2, src: `(function(){ function inner(x){ return x * 2 + 1 } function mid(g, x, y){ return g(x) - y }
		function run(m, g, xs){ let s = 0; for (let i = 0; i < xs.length; i++) s += m(g, xs[i], 3); return s }
		const xs = []; for (let i = 0; i < 400; i++) xs.push(i); xs[350] = "7";
		run(mid, inner, xs.slice(0, 20)); run(mid, inner, xs.slice(0, 20)); return run(mid, inner, xs) })()`},
	{name: "depth2upvalue", exits: true, sites: 2, src: `(function(){ function mk(){ const k = 2, inner = x => x * k + 1; return [x => inner(x) - 3, inner] }
		function run(m, xs){ let s = 0; for (let i = 0; i < xs.length; i++) s += m(xs[i]); return s }
		const m = mk()[0], xs = []; for (let i = 0; i < 400; i++) xs.push(i); xs[350] = "7";
		run(m, xs.slice(0, 20)); run(m, xs.slice(0, 20)); return run(m, xs) })()`},
	{name: "storeBeforeGuard", exits: true, src: `(function(){ function f(o, v){ o.count = o.count + 1; return v * 2 }
		function run(f, o, xs){ let s = 0; for (let i = 0; i < xs.length; i++) s += f(o, xs[i]); return [s, o.count] }
		const o = { count: 0 }, xs = []; for (let i = 0; i < 400; i++) xs.push(i); xs[350] = "3";
		run(f, o, xs.slice(0, 20)); run(f, o, xs.slice(0, 20)); return run(f, o, xs) })()`},
	{name: "upvalue", exits: true, src: `(function(){ function mk(k){ return function(x){ return x + k } }
		function run(a, b, c, n){ let f = a, s = 0; const out = [];
			for (let i = 0; i < n; i++) { if (i === 200) f = b; if (i === 350) f = c; const r = f(i); if (i < 350) s += r; else out.push(r) }
			return [s, out] }
		const a = mk(10), b = mk(20), c = mk("c"); run(a, b, c, 20); run(a, b, c, 20); return run(a, b, c, 400) })()`},
	{name: "otherCallee", src: `(function(){ function add(x){ return x + 1 } function sub(x){ return x - 1 }
		function run(a, b, n){ let f = a, s = 0; for (let i = 0; i < n; i++) { if (i === 300) f = b; s += f(i) } return s }
		run(add, sub, 20); run(add, sub, 20); return run(add, sub, 400) })()`},
	{name: "method", exits: true, src: `(function(){ const o = { v: 3, plus(x){ "use strict"; return this.v + x } }, p = { v: "5", plus: o.plus };
		function run(o, p, n){ let r = o, s = 0; for (let i = 0; i < n; i++) { if (i === 350) r = p; s += r.plus(i) } return s }
		run(o, p, 20); run(o, p, 20); return run(o, p, 400) })()`},
	{name: "returns", exits: true, src: `(function(){ function sign(x){ if (0 < x) return 1; if (x < 0) return -1; return 0 }
		function run(f, xs){ let s = 0; for (let i = 0; i < xs.length; i++) s = s * 3 % 1000 + f(xs[i]); return s }
		const xs = []; for (let i = 0; i < 400; i++) xs.push(i % 3 - 1); xs[350] = "5";
		run(sign, xs.slice(0, 20)); run(sign, xs.slice(0, 20)); return run(sign, xs) })()`},
	{name: "greater", exits: true, src: `(function(){ function sign(x){ if (x > 0) return 1; if (x >= 0) return 0; return -1 }
		function run(f, xs){ let s = 0; for (let i = 0; i < xs.length; i++) s = s * 3 % 1000 + f(xs[i]); return s }
		const xs = []; for (let i = 0; i < 400; i++) xs.push(i % 3 - 1); xs[350] = "5";
		run(sign, xs.slice(0, 20)); run(sign, xs.slice(0, 20)); return run(sign, xs) })()`},
	{name: "throw", exits: true, src: `(function(){ function f(o){ return o.a.b }
		function run(f, xs){ let s = 0; for (let i = 0; i < xs.length; i++) s += f(xs[i]); return s }
		const xs = []; for (let i = 0; i < 400; i++) xs.push({ a: { b: i } }); xs[350] = { a: undefined };
		run(f, xs.slice(0, 20)); run(f, xs.slice(0, 20));
		try { return run(f, xs) } catch (e) { return [e.constructor.name, e.stack.split("\n").slice(1, 3).map(l => l.trim().split(" ")[1])] } })()`},
	{name: "sloppyArguments", exits: true, src: `(function(){ let seen = [];
		function f(a, b){ return a * 2 }
		function run(g, xs){ let s = 0; for (let i = 0; i < xs.length; i++) s += g(xs[i], i); return s }
		const obj = { valueOf(){ seen = [f.arguments.length, f.arguments[0] === obj, f.arguments[1], f.caller === run]; return 21 } };
		const xs = []; for (let i = 0; i < 400; i++) xs.push(i); xs[350] = obj;
		run(f, xs.slice(0, 20)); run(f, xs.slice(0, 20)); return [run(f, xs), seen] })()`},
	{name: "temps", exits: true, src: `(function(){ function f(o, x){ const a = o.k + x, b = a * 2, c = b - x; return c + a }
		function run(f, o, q, n){ let s = 0; for (let i = 0; i < n; i++) s += f(i === 350 ? q : o, i); return s }
		const o = { k: 2 }, q = { z: 0, k: 9 }; run(f, o, q, 20); run(f, o, q, 20); return run(f, o, q, 400) })()`},
}

// TestHotTierInline runs each program on baseline code, on tier 2 with its callees recorded and
// inlined, with every few guards forced to deoptimize, and on the tier-2 IR interpreter: the
// results agree, and the tier-2 code really has inlined callees and left them by their guards.
func TestHotTierInline(t *testing.T) {
	defer noSplices()()
	for _, tc := range hotInlineCases {
		t.Run(tc.name, func(t *testing.T) {
			bc, want := runStringTiers(t, tc.src)
			if bc != want {
				t.Fatalf("baseline %q, bytecode %q", want, bc)
			}
			got, st := runHotRecorded(t, tc.src, false, 0, 2, 100)
			if got != want {
				t.Errorf("tier 2 %q, want %q", got, want)
			}
			if st.Inlined < max(tc.sites, 1) {
				t.Errorf("%d inlined sites (declines %v)", st.Inlined, st.Declines)
			}
			if tc.exits && st.FrameExits == 0 {
				t.Errorf("no deopt inside an inlined body (deopts %v)", st.Deopts)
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
			if got := runTier2Program(t, "String("+tc.src+")", true); got != want {
				t.Errorf("IR interpreter %q, want %q", got, want)
			}
		})
	}
}

// A guard failing inside an inlined body where its frame no longer fits throws the RangeError the
// call would have thrown.
func TestHotTierInlineOverflow(t *testing.T) {
	defer noSplices()()
	src := `(function(){
		function leaf(x){ const a = x * 1, b = a * 2, c = b * 3, d = c * 4, e = d * 5, f = e * 6, g = f * 7, h = g * 8, i = h * 9, j = i * 10;
			return a + b + c + d + e + f + g + h + i + j }
		function rec(f, n, v){ if (n === 0) return f(v); let m = n
			m = m + 1; m = m - 1; m = m + 1; m = m - 1; m = m + 1; m = m - 1; m = m + 1; m = m - 1; m = m + 1; m = m - 1
			m = m + 1; m = m - 1; m = m + 1; m = m - 1; m = m + 1; m = m - 1; m = m + 1; m = m - 1; m = m + 1; m = m - 1
			return rec(f, m - 1, v) }
		for (let k = 0; k < 200; k++) rec(leaf, 3, k);
		let lo = 0, hi = 1 << 20;
		while (hi - lo > 1) { const m = (lo + hi) >> 1; try { rec(leaf, m, 1); lo = m } catch (e) { hi = m } }
		try { rec(leaf, lo, "1"); return "fit" } catch (e) { return e.constructor.name } })()`
	got, st := runHotRecorded(t, src, false, 0, 2, 100)
	if got != "RangeError" || st.Inlined == 0 || st.Overflows == 0 {
		t.Errorf("tier 2 %q with %d inlined sites, %d overflowed deopts; want RangeError", got, st.Inlined, st.Overflows)
	}
}

// A deopt whose this binding fails leaves no frame behind: the stack is as deep after the error as
// before it.
func TestHotTierInlineBindFault(t *testing.T) {
	defer noSplices()()
	tier2BindFault = func(vm *VM) error { return vm.throwStackOverflow(mem.ErrStackOverflow) }
	defer func() { tier2BindFault = nil }()
	src := `(function(){ function add(a, b){ return a + b }
		function depth(n){ try { return depth(n + 1) } catch (e) { return n } }
		function run(f, xs){ const before = depth(0); let faults = 0
			for (let i = 0; i < xs.length; i++) { try { f(xs[i], 1) } catch (e) { faults++ } }
			return [faults > 0, before - depth(0)] }
		const xs = []; for (let i = 0; i < 400; i++) xs.push(i < 350 ? i : "x");
		run(add, xs.slice(0, 20)); run(add, xs.slice(0, 20)); return String(run(add, xs)) })()`
	got, st := runHotRecorded(t, src, false, 0, 2, 100)
	if got != "true,0" || st.Inlined == 0 || st.FrameExits == 0 {
		t.Errorf("tier 2 %q with %d inlined sites, %d deopts in inlined bodies; want true,0", got, st.Inlined, st.FrameExits)
	}
}

// A loop in a function called once moves onto its code with the callee built in: the frame slots it
// expects that no live register holds (an inlined call's undefined this, the caller's this a hoisted
// check reads) are filled at the entry.
func TestHotTierInlineOSR(t *testing.T) {
	defer noSplices()()
	for _, tc := range []struct{ name, src string }{
		{"undefinedThis", `(function(){ function run(n){ const g = [function(a){ return a + 1 }][0];
			let s = 0; for (let i = 0; i < n; i++) s = g(s) & 0xffff; return s } return run(2000) })()`},
		{"callerThis", `(function(){ const o = { n: 3, held(k){ "use strict"; return this.n < k },
			run(t, n){ "use strict"; let s = 0; for (let i = 0; i < n; i++) if (this.held(i & 7)) s += this.n; return s } };
			return o.run(o, 2000) })()`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, want := runStringTiers(t, tc.src)
			got, st := runHotRecorded(t, tc.src, false, 0, 2, 100)
			if got != want {
				t.Errorf("tier 2 %q, want %q", got, want)
			}
			if st.Inlined == 0 || st.OSR == 0 {
				t.Errorf("%d inlined sites, %d OSR entries", st.Inlined, st.OSR)
			}
		})
	}
}
