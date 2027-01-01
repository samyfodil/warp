//go:build arm64 || amd64

package runtime

import (
	"fmt"
	"regexp"
	goruntime "runtime"
	"testing"
	"time"

	"github.com/samyfodil/warp/internal/hot"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// hotFrameCases are TestHotTierFrames' programs: the callee built into run's loop has a safe point or
// a loop, which tier 2 runs on frames it pushes for the inlined bodies. pick's functions take turns,
// so their call has no one callee and stays a call.
var hotFrameCases = []struct {
	name, src string
	// loop says the case's inlined body has a loop and no safe point.
	loop bool
	// bails says Go leaves a template for the callee's own code.
	bails bool
}{
	{name: "call", src: `(function(){ const pick = [x => x + 1, x => x + 2, x => x + 3];
		function mid(i){ const y = i * 3, z = i + 0.5, b = i > 7, r = pick[i % 3](i); return y + z + r + (b ? 1 : 0) }
		function run(m, n){ let s = 0; for (let i = 0; i < n; i++) s += m(i); return s }
		run(mid, 20); run(mid, 20); return run(mid, 400) })()`},
	{name: "objects", src: `(function(){ const pick = [x => ({ v: x }), x => [x], x => "s" + x];
		function mid(o, i){ const a = o.k, t = o.tag, r = pick[i % 3](i); return a.n + t + JSON.stringify(r) + o.k.n + a.n }
		function run(m, o, n){ let s = ""; for (let i = 0; i < n; i++) s += m(o, i); return s }
		const o = { k: { n: 5 }, tag: "t" }; run(mid, o, 20); run(mid, o, 20); return run(mid, o, 400) })()`},
	{name: "siteTables", src: `(function(){ const pick = [x => x, x => x, x => x];
		function mid(o, i){ const r = pick[i % 3](i); return i < 150 ? r : o.b + r }
		function run(m, o, n){ let s = 0; for (let i = 0; i < n; i++) { const t = i < 120 ? 0 : o.a; s += m(o, i) + t } return s }
		const o = { a: 1, b: 1000 };
		run(mid, o, 20); run(mid, o, 20); return run(mid, o, 400) })()`},
	{name: "depth2", src: `(function(){ const pick = [x => x + 1, x => x + 2, x => x + 3];
		function inner(i){ const a = i + 1; const r = pick[i % 3](a); return r * 10 + a }
		function mid(g, i){ const b = i * 2; const r = g(i); return r + b }
		function run(m, g, n){ let s = 0; for (let i = 0; i < n; i++) s += m(g, i); return s }
		run(mid, inner, 20); run(mid, inner, 20); return run(mid, inner, 400) })()`},
	{name: "merge", src: `(function(){ const pick = [x => x, x => x, x => x];
		function mid(o, i){ let v = o.a; if (i & 1) v = o.b; else if (i > 100) v = "c"; const r = pick[i % 3](i); return v + ":" + r }
		function run(m, o, n){ let s = ""; for (let i = 0; i < n; i++) s = m(o, i) + ";" + s.slice(0, 100); return s }
		const o = { a: "a", b: "b" }; run(mid, o, 20); run(mid, o, 20); return run(mid, o, 400) })()`},
	{name: "throws", src: `(function(){ function ok(x){ return x } function boom(x){ if (x === 350 || x === 381) throw new Error("boom " + x); return x }
		const pick = [ok, boom, ok];
		function inner(i){ const r = pick[i % 3 === 0 ? 0 : i % 2 === 0 ? 1 : 1](i); return r + 1 }
		function mid(g, i){ const r = g(i); return r + 1 }
		function run(m, g, n, out){ let s = 0; for (let i = 0; i < n; i++) { try { s += m(g, i) } catch (e) { out.push(e.message, e.stack) } } return s }
		run(mid, inner, 20, []); run(mid, inner, 20, []); const out = []; out.unshift(run(mid, inner, 400, out)); return out.join("\n") })()`},
	{name: "stack", src: `(function(){ const names = s => s.split("\n").slice(0, 5).join("|");
		const here = x => x === 350 || x === 397 ? names(new Error("here").stack) : x;
		const pick = [here, here.bind(null), x => here(x)];
		function inner(i){ const r = pick[i % 3](i); return r }
		function mid(g, i){ const r = g(i); return r }
		function run(m, g, n){ const out = []; for (let i = 0; i < n; i++) { const r = m(g, i); if (i === 350 || i === 397) out.push(r) } return out.join("\n") }
		run(mid, inner, 20); run(mid, inner, 20); return run(mid, inner, 400) })()`},
	{name: "caller", src: `(function(){ function probe(x){ return x === 350 ? [probe.caller.name, probe.caller.caller.name, probe.caller.arguments[0] === inner, probe.caller.arguments.length].join() : x }
		const pick = [probe, probe.bind(null), x => probe(x)];
		function inner(i){ const r = pick[i % 3 === 2 ? 0 : 0](i); return r }
		function mid(g, i){ const r = inner(i); return r }
		function run(m, g, n){ const out = []; for (let i = 0; i < n; i++) { const r = m(g, i); if (i === 350) out.push(r) } return out.join("\n") }
		run(mid, inner, 20); run(mid, inner, 20); return run(mid, inner, 400) })()`},
	{name: "collects", src: `(function(){ const churn = x => { let a = []; for (let k = 0; k < 8; k++) a.push({ k, s: "s" + k + x }); return a[x % 8].s };
		const pick = [churn, x => churn(x + 1), x => churn(x + 2)];
		function mid(o, i){ const keep = { i, s: "k" + i }, d = i * 1.5, r = pick[i % 3](i); return keep.s + keep.i + d + r + o.x }
		function run(m, o, n){ let s = ""; for (let i = 0; i < n; i++) s = m(o, i) + ";" + s.slice(0, 200); return s }
		const o = { x: "x" }; run(mid, o, 20); run(mid, o, 20); return run(mid, o, 400) })()`},
	{name: "overwritten", src: `(function(){ const pick = [x => x, x => x, x => x];
		const os = []; for (let i = 0; i < 64; i++) os.push(i % 3 === 0 ? { v: i, next: { v: -i } } : i % 3 === 1 ? { a: 0, v: i, next: { v: -i } } : { b: 0, c: 1, v: i, next: { v: -i } });
		function mid(i){ let x = os[i % 64]; const y = x; x = x.next; const r = pick[i % 3](i); return y.v * 1000 + x.v + r }
		function run(m, n){ let s = 0; for (let i = 0; i < n; i++) s += m(i); return s }
		run(mid, 20); run(mid, 20); return run(mid, 400) })()`},
	{name: "deoptAfter", src: `(function(){ const pick = [x => x, x => x, x => x === 350 ? "7" : x];
		function mid(i){ const a = i + 1, r = pick[i % 3](i); return r * 2 + a }
		function run(m, n){ let s = 0; for (let i = 0; i < n; i++) s += m(i); return s }
		run(mid, 20); run(mid, 20); return run(mid, 400) })()`},
	{name: "sloppyThis", src: `(function(){ function probe(x){ return x === 350 ? new Error().stack.split("\n").slice(0, 4).join("|") : "" }
		const pick = [probe, probe.bind(null), x => probe(x)];
		function mid(i){ const r = pick[i % 3](i); return r }
		Error.prepareStackTrace = (e, cs) => cs.map(c => String(c.getFunctionName()) + ":" + (c.getThis() === globalThis) + ":" + c.getLineNumber() + ":" + c.getColumnNumber()).join("\n");
		function run(m, n){ let s = ""; for (let i = 0; i < n; i++) s += m(i); return s }
		run(mid, 20); run(mid, 20); const out = run(mid, 400); delete Error.prepareStackTrace; return out })()`},
	{name: "methods", src: `(function(){ class P { constructor(n){ this.n = n; this.seen = [] }
			note(x){ const m = this.n; this.log(x); return m + this.n }
			log(x){ if (x === 350) this.seen.push(new Error().stack.split("\n").slice(1, 4).join("|")); this.n = (this.n + x) % 1000 } }
		class Q extends P { log(x){ super.log(x + 1) } }
		class R extends P { log(x){ super.log(x + 2) } }
		const ps = [new P(1), new Q(2), new R(3)];
		function run(ps, n){ let s = 0; for (let i = 0; i < n; i++) s += ps[i % 3].note(i); return s }
		run(ps, 20); run(ps, 20); return [run(ps, 400), ps[0].seen, ps[1].seen, ps[2].seen].join("\n") })()`},
	{name: "proxy", bails: true, src: `(function(){ "use strict"; const trap = new Proxy({}, { has(t, k){ return new Error().stack.split("\n").slice(1, 4).join("|").length > 0 } });
		function mid(o, i){ const a = i * 2, r = "v" in o; return r + a }
		function run(m, os, n){ let s = 0; for (let i = 0; i < n; i++) s += m(os[i], i); return s }
		const os = []; for (let i = 0; i < 400; i++) os.push(i % 3 === 0 ? { v: 1 } : i % 3 === 1 ? { a: 0, v: 2 } : { b: 0, v: 3 });
		for (let i = 300; i < 400; i += 2) os[i] = trap;
		run(mid, os, 20); run(mid, os, 20); return run(mid, os, 400) })()`},
	{name: "hostCall", src: `(function(){ let seen = "";
		const o = { toJSON(){ if (this.n === 350) seen = new Error().stack.split("\n").slice(1, 6).join("|"); return this.n } , n: 0 };
		function mid(o, i){ const a = i + 1; o.n = i; const r = JSON.stringify(o); return r + ":" + a }
		function run(m, o, n){ let s = ""; for (let i = 0; i < n; i++) s = m(o, i) + ";" + s.slice(0, 100); return s }
		run(mid, o, 20); run(mid, o, 20); return run(mid, o, 400) + seen })()`},
	{name: "async", src: `(function(){ "use strict"; const log = [];
		async function a(x){ if (x === 350) throw new Error("async " + x); return x }
		const pick = [a, x => a(x), a.bind(null)];
		function mid(i){ const y = i * 2, p = pick[i % 3](i); if (i % 97 === 0 || i === 350) p.then(v => log.push(v), e => log.push(e.message, e.stack.split("\n").slice(1, 4).join("|"))); return y }
		function run(m, n){ let s = 0; for (let i = 0; i < n; i++) s += m(i); return s }
		run(mid, 20); run(mid, 20); const s = run(mid, 400); log.push(s); Promise.resolve().then(() => {}); return { toString(){ return log.join() } } })()`},
	{name: "generator", src: `(function(){ function* count(){ let k = 0; for (;;) { k++; if (k === 351) throw new Error("gen"); yield k } }
		const gs = [count(), count(), count()];
		function mid(i){ const y = i * 2, r = gs[i % 3].next(); return y + r.value }
		function run(m, n){ let s = 0; for (let i = 0; i < n; i++) { try { s += m(i) } catch (e) { return [s, i, e.stack.split("\n").slice(1, 4).join("|")].join() } } return s }
		run(mid, 20); run(mid, 20); return run(mid, 1200) })()`},
	{name: "recursion", src: `(function(){ function fib(n){ return n < 2 ? n : fib(n - 1) + fib(n - 2) }
		function run(f, n){ let s = 0; for (let i = 0; i < n; i++) s += f(i % 15); return s }
		run(fib, 20); run(fib, 20); return run(fib, 400) })()`},
	{name: "overflow", src: `(function(){ const pick = [x => deep(x), x => deep(x), x => deep(x)];
		function deep(x){ return x < 0 ? x : down(x + 1) }
		function down(x){ const r = pick[x % 3](x); return r + 1 }
		function mid(g, i){ const r = i < 350 ? i : g(i); return r }
		function run(m, g, n){ let s = 0; for (let i = 0; i < n; i++) { try { s += m(g, i) } catch (e) { return [s, i, e.name] } } return s }
		run(mid, down, 20); run(mid, down, 20); return run(mid, down, 400) })()`},
	{name: "loop", loop: true, src: `(function(){ function sum(n){ let t = 0; for (let k = 0; k < n; k++) t = (t + k) | 0; return t }
		function run(f, n){ let s = 0; for (let i = 0; i < n; i++) s += f(i % 50); return s }
		run(sum, 20); run(sum, 20); return run(sum, 400) })()`},
	{name: "longLoop", loop: true, src: `(function(){ function sum(n){ let t = 0; for (let k = 0; k < n; k++) t = (t + k) | 0; return t }
		function run(f, n){ let s = 0; for (let i = 0; i < n; i++) s = (s + f(i > 390 ? 3000000 : 10)) | 0; return s }
		run(sum, 20); run(sum, 20); return run(sum, 400) })()`},
}

// hotFramePad is code run never reaches, which keeps the growth budget (the caller's own length)
// above the bodies built into it.
const hotFramePad = ` if (n === -1) { let u = n; u = u * 3 + 1; u = u * 5 + 2; u = u * 7 + 3; u = u * 11 + 4; u = u * 13 + 5;
	u = u * 17 + 6; u = u * 19 + 7; u = u * 23 + 8; u = u * 29 + 9; u = u * 31 + 10; u = u * 37 + 11; return u }`

var hotFrameRun = regexp.MustCompile(`function run\([^)]*\)\{`)

// A loop in an inlined body that Go preempts leaves for the callee's baseline code; that is no
// reason to give up the function's tier-2 code, and it goes back onto it.
func TestHotTierInlinedLoopPreempted(t *testing.T) {
	defer noSplices()()
	defer SetTier2ThresholdsForTest(10, 100)()
	defer func(n int) { tier2MaxReturns = n }(tier2MaxReturns)
	tier2MaxReturns = 3
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
				goruntime.GC() // preempts the JS goroutine
			}
		}
	}()
	src := `(function(){ function sum(n){ let t = 0; for (let k = 0; k < n; k++) t = (t + k) | 0; return t }
		function run(f, n){` + hotFramePad + ` let s = 0; for (let i = 0; i < n; i++) s = (s + f(i % 100)) | 0; return s }
		return run(sum, 2000000) })()`
	v := New(mem.New(1<<25, 1<<19), WithNative(), WithTier2("b"))
	if err := v.LoadProgram(compileProgram(t, "String("+src+")")); err != nil {
		t.Fatalf("LoadProgram: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	if st, _ := v.Tier2Stats(); st.Reverted != 0 {
		t.Errorf("tier-2 code reverted: %+v", st)
	}
}

func TestHotTierFrames(t *testing.T) {
	defer noSplices()()
	for _, tc := range hotFrameCases {
		t.Run(tc.name, func(t *testing.T) {
			tc.src = hotFrameRun.ReplaceAllString(tc.src, "$0"+hotFramePad)
			bc, want := runStringTiers(t, tc.src)
			if bc != want {
				t.Fatalf("baseline %q, bytecode %q", want, bc)
			}
			before := hot.FramedForTest()
			got, st := runHotRecorded(t, tc.src, false, 0, 2, 100)
			if got != want {
				t.Errorf("tier 2 %q, want %q", got, want)
			}
			if st.Inlined == 0 {
				t.Errorf("nothing inlined (declines %v, refused %v)", st.Declines, st.Refused)
			}
			if !tc.loop && hot.FramedForTest() == before {
				t.Errorf("no template on pushed frames (refused %v, declines %v)", st.Refused, st.Declines)
			}
			if tc.bails && st.Bails == 0 {
				t.Errorf("no bail")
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

// An interrupt in an async function a template on pushed frames called leaves every async call
// between it and the entry, the one the tier-2 function runs in too: its caller's handler stack is
// back.
func TestHotTierFramesAsyncInterrupt(t *testing.T) {
	defer noSplices()()
	defer SetTier2ForTest("b", 2)()
	defer SetTier2HotForTest(100)()
	before := hot.FramedForTest()
	v := drainVM(t, `var log = [];
async function s0(x){ if (x === 350) { for (;;) {} } return x }
async function s1(x){ if (x === 350) { for (;;) {} } return x }
async function s2(x){ if (x === 350) { for (;;) {} } return x }
const pick = [s0, s1, s2];
function mid(i){ const y = i * 2; const p = pick[i % 3](i); return y }
function run(m, n){`+hotFramePad+` let s = 0; for (let i = 0; i < n; i++) s += m(i); return s }
run(mid, 20); run(mid, 20);
async function outer(){ try { return run(mid, 400) } finally { log.push("bad") } }
globalThis.go = function () { try { return outer() } catch (e) { log.push("caller") } };`, true, false)
	g, err := v.getMember(v.GlobalThis().Ref(), "go")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.EvalScript(`(function () { try { throw 1; } catch (e) {} })()`); err != nil {
		t.Fatal(err)
	}
	sp, hs, hsp := v.mem.ReadUint64(mem.HdrStackSP), v.handlerStack(), v.mem.ReadUint64(mem.HdrHandlerSP)
	v.EnableInterrupt()
	time.AfterFunc(300*time.Millisecond, v.Interrupt)
	if _, err := v.Call(g, value.Undefined, nil); err == nil {
		t.Fatal("the call was not interrupted")
	}
	if hot.FramedForTest() == before {
		t.Fatal("no template on pushed frames")
	}
	if got := v.mem.ReadUint64(mem.HdrStackSP); got != sp || v.mem.ReadUint8(mem.HdrHostCall) != 0 {
		t.Errorf("stack pointer %d (was %d), host-call mark %d", got, sp, v.mem.ReadUint8(mem.HdrHostCall))
	}
	if v.handlerStack() != hs || v.mem.ReadUint64(mem.HdrHandlerSP) != hsp {
		t.Errorf("handler stack %#x %#x (was %#x %#x)", v.handlerStack(), v.mem.ReadUint64(mem.HdrHandlerSP), hs, hsp)
	}
	v.ClearInterrupt()
	got, err := v.EvalScript(`(function () { try { throw new Error("after"); } catch (e) { return e.message + " " + log.length; } })()`)
	if err != nil || v.ToString(got) != "after 0" {
		t.Errorf("after the interrupt: %v (%v)", v.ToString(got), err)
	}
}
