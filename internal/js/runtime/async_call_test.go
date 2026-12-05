//go:build amd64 || arm64

package runtime

import (
	"testing"
	"time"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestAsyncCallOrder calls async functions from machine code (handAsyncCall) of every shape: awaits of
// primitives, promises and thenables, a throw before the first await, returns of a promise, an object
// and a thenable, try/catch/finally around awaits, nested and deep async calls, missing arguments, a
// method, sloppy and strict this, an arrow, a caught rejection and a body that exits to a host call:
// the order is node's, with the bytecode tier and under GC stress.
func TestAsyncCallOrder(t *testing.T) {
	const src = `var log = [];
async function prim(x) { log.push("prim0 " + x); var y = await x; log.push("prim1 " + y); return y + 1; }
async function pend() { var r; var p = new Promise(f => { r = f; }); Promise.resolve().then(() => { log.push("pend-r"); r("P"); }); var x = await p; log.push("pend " + x); return x; }
async function syncThrow(x) { log.push("st0"); if (x) throw new Error("sync"); await 1; }
async function thenable() { var x = await {then(f) { log.push("th-then"); f("TH"); }}; log.push("thenable " + x); return x; }
async function retProm() { return Promise.resolve("rp"); }
async function retObj() { return {o: 1}; }
async function retThenable() { return {then(f) { log.push("rt-then"); f("rt"); }}; }
async function tcf(n) { try { log.push("tcf0 " + n); await n; if (n > 1) throw new Error("tc" + n); log.push("tcf1"); } catch (e) { log.push("catch " + e.message); await 0; log.push("caught"); } finally { log.push("finally " + n); await null; log.push("fin-after"); } return "T" + n; }
async function leaf(x) { await x; return x * 2; }
async function mid(x) { var a = await leaf(x); var b = await leaf(a); return a + b; }
async function deep(n) { if (n == 0) return 0; return 1 + await deep(n - 1); }
async function noAwait(a, b, c) { return (a | 0) + (b | 0) + (c | 0); }
async function argsMissing(a, b) { await 0; return typeof b; }
var o = { v: 3, async m(x) { await 0; return this.v + x; } };
async function sloppyThis() { return this === globalThis; }
async function strictThis() { "use strict"; return this; }
var arrow = async (x) => { await x; return "arrow " + x; };
async function rejectAwait() { try { await Promise.reject(new Error("rj")); } catch (e) { log.push("rjc " + e.message); } return "rjd"; }
async function hostExit(x) { var s = String(x); log.push("he " + s); await s; return s.length; }
function caller() {
  prim(1).then(v => log.push("prim-then " + v));
  prim(Promise.resolve(7)).then(v => log.push("prim7-then " + v));
  pend().then(x => log.push("pend-then " + x));
  syncThrow(true).catch(e => log.push("st-catch " + e.message));
  syncThrow(false).then(() => log.push("st-ok"));
  thenable().then(x => log.push("thenable-then " + x));
  retProm().then(x => log.push("retProm " + x));
  retObj().then(x => log.push("retObj " + x.o));
  retThenable().then(x => log.push("retThenable " + x));
  tcf(1).then(x => log.push("tcf-then " + x));
  tcf(2).then(x => log.push("tcf-then " + x));
  mid(2).then(x => log.push("mid " + x));
  deep(30).then(x => log.push("deep " + x));
  noAwait(1, 2).then(x => log.push("noAwait " + x));
  argsMissing(1).then(x => log.push("argsMissing " + x));
  o.m(4).then(x => log.push("method " + x));
  sloppyThis().then(x => log.push("sloppyThis " + x));
  strictThis().then(x => log.push("strictThis " + x));
  arrow(5).then(x => log.push(x));
  rejectAwait().then(x => log.push("rejectAwait " + x));
  hostExit(12345).then(x => log.push("hostExit " + x));
  var p = prim(9);
  log.push("sync-end " + (p instanceof Promise));
}
for (var i = 0; i < 3; i++) caller();`
	const want = `prim0 1|prim0 [object Promise]|st0|st0|tcf0 1|tcf0 2|he 12345|prim0 9|sync-end true|prim0 1|prim0 [object Promise]|st0|st0|tcf0 1|tcf0 2|he 12345|prim0 9|sync-end true|prim0 1|prim0 [object Promise]|st0|st0|tcf0 1|tcf0 2|he 12345|prim0 9|sync-end true|prim1 1|prim1 7|pend-r|st-catch sync|th-then|retObj 1|rt-then|tcf1|finally 1|catch tc2|noAwait 3|sloppyThis true|strictThis undefined|rjc rj|prim1 9|prim1 1|prim1 7|pend-r|st-catch sync|th-then|retObj 1|rt-then|tcf1|finally 1|catch tc2|noAwait 3|sloppyThis true|strictThis undefined|rjc rj|prim1 9|prim1 1|prim1 7|pend-r|st-catch sync|th-then|retObj 1|rt-then|tcf1|finally 1|catch tc2|noAwait 3|sloppyThis true|strictThis undefined|rjc rj|prim1 9|prim-then 2|prim7-then 8|pend P|st-ok|thenable TH|retThenable rt|fin-after|caught|finally 2|argsMissing undefined|method 7|arrow 5|rejectAwait rjd|hostExit 5|prim-then 2|prim7-then 8|pend P|st-ok|thenable TH|retThenable rt|fin-after|caught|finally 2|argsMissing undefined|method 7|arrow 5|rejectAwait rjd|hostExit 5|prim-then 2|prim7-then 8|pend P|st-ok|thenable TH|retThenable rt|fin-after|caught|finally 2|argsMissing undefined|method 7|arrow 5|rejectAwait rjd|hostExit 5|pend-then P|thenable-then TH|retProm rp|tcf-then T1|fin-after|pend-then P|thenable-then TH|retProm rp|tcf-then T1|fin-after|pend-then P|thenable-then TH|retProm rp|tcf-then T1|fin-after|tcf-then T2|tcf-then T2|tcf-then T2|mid 12|mid 12|mid 12|deep 30|deep 30|deep 30`
	for _, native := range []bool{false, true} {
		for _, stress := range []bool{false, true} {
			v := drainVM(t, src, native, stress)
			got, err := v.EvalScript(`log.join("|")`)
			if err != nil {
				t.Fatal(err)
			}
			if s := v.ToString(got); s != want {
				t.Errorf("native=%v stress=%v:\n got %s\nwant %s", native, stress, s, want)
			}
		}
	}
}

// TestAsyncCallNative checks that a call of an async function from machine code makes the call and
// runs the body to its await in the kernel, with no step in Go, and that the drain then runs the rest.
func TestAsyncCallNative(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	v := drainVM(t, `var o = {n: 0}; var run = async function (x) { o.n++; await x; o.n++; return o.n; };
globalThis.call = function (x) { return run(x); };`, true, false)
	call, err := v.getMember(v.GlobalThis().Ref(), "call")
	if err != nil {
		t.Fatal(err)
	}
	// A first call fills the caches the bodies' code reads.
	if _, err := v.Call(call, value.Undefined, []value.Value{value.Number(1)}); err != nil {
		t.Fatal(err)
	}
	if err := v.RunJobs(); err != nil {
		t.Fatal(err)
	}
	steps := 0
	ZZBaselineStepHook = func(bytecode.Op) { steps++ }
	defer func() { ZZBaselineStepHook = nil }()
	runs := v.genBaselineRuns
	p, err := v.Call(call, value.Undefined, []value.Value{value.Number(2)})
	if err != nil {
		t.Fatal(err)
	}
	if steps != 0 || v.genBaselineRuns != runs {
		t.Fatalf("the call stepped %d instructions in Go and ran %d bodies from Go", steps, v.genBaselineRuns-runs)
	}
	if err := v.RunJobs(); err != nil {
		t.Fatal(err)
	}
	cell := v.promiseCellOf(p)
	if cell == 0 || v.readU32(cell, value.PromStateOff) != value.PromiseFulfilled || v.readCellValue(cell, value.PromResultOff) != value.Number(4) {
		t.Fatalf("the promise is not fulfilled with 4")
	}
}

// TestAsyncCallDeep checks that async calls from machine code nested past the call stack's room end in
// a RangeError that rejects the outermost promise, as node's do, and that a nest that fits resolves.
func TestAsyncCallDeep(t *testing.T) {
	const src = `var log = [];
async function r(n) { if (n == 0) return 0; return 1 + await r(n - 1); }
function call(n) { return r(n); }
call(1e6).then(v => log.push("value " + v), e => log.push(e.constructor.name));
call(100).then(v => log.push("value " + v), e => log.push(e.constructor.name));`
	for _, native := range []bool{false, true} {
		for _, stress := range []bool{false, true} {
			v := drainVM(t, src, native, stress)
			got, err := v.EvalScript(`log.sort().join("|")`)
			if err != nil {
				t.Fatal(err)
			}
			if s := v.ToString(got); s != "RangeError|value 100" {
				t.Errorf("native=%v stress=%v: %s", native, stress, s)
			}
		}
	}
}

// TestAsyncCallSuper calls async methods that use super and async functions that read new.target
// from machine code: the order and the values are node's.
func TestAsyncCallSuper(t *testing.T) {
	const src = `var log = [];
class A { async m(x) { log.push("A0 " + x); await 0; return "A" + x; } static async s() { return "S" + (await super.toString === undefined); } }
class B extends A { async m(x) { log.push("B0"); var r = await super.m(x); return "B" + r + typeof new.target; } }
var o = { __proto__: { async p(v) { return "P" + v; } }, async q(v) { return "Q" + await super.p(v); } };
async function nt() { log.push("nt " + (new.target === undefined)); await null; return typeof new.target; }
async function outer() { var f = () => new.target; await 0; return f() === undefined; }
function run() {
  new B().m(1).then(v => log.push(v));
  o.q(2).then(v => log.push(v));
  nt().then(v => log.push("nt-then " + v));
  outer().then(v => log.push("outer " + v));
  A.s().then(v => log.push(v));
}
for (var i = 0; i < 2; i++) run();`
	const want = `B0|A0 1|nt true|B0|A0 1|nt true|QP2|nt-then undefined|outer true|Sfalse|QP2|nt-then undefined|outer true|Sfalse|BA1undefined|BA1undefined`
	for _, native := range []bool{false, true} {
		for _, stress := range []bool{false, true} {
			v := drainVM(t, src, native, stress)
			got, err := v.EvalScript(`log.join("|")`)
			if err != nil {
				t.Fatal(err)
			}
			if s := v.ToString(got); s != want {
				t.Errorf("native=%v stress=%v:\n got %s\nwant %s", native, stress, s, want)
			}
		}
	}
}

// TestAsyncCallExitFrameClean calls async functions from machine code whose bodies call a function
// that exits to Go, under GC stress: no collection walks a frame above an async call's charge frame
// that is no parked exit's (it would be walked slot by slot, temporaries included), and every call
// completes with its result.
func TestAsyncCallExitFrameClean(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	v := drainVM(t, `var out = [];
function helper(i) { return JSON.stringify({i: i}); }
async function body(i) { var s = helper(i); await 0; out.push(s); }
globalThis.run = function (n) { for (var i = 0; i < n; i++) body(i); };`, true, false)
	run, err := v.getMember(v.GlobalThis().Ref(), "run")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Call(run, value.Undefined, []value.Value{value.Number(20)}); err != nil {
		t.Fatal(err)
	}
	if err := v.RunJobs(); err != nil {
		t.Fatal(err)
	}
	collections, unparked := 0, 0
	v.gcObserver = func(start bool) {
		if !start {
			return
		}
		collections++
		above := false
		v.mem.WalkFrames(func(frame mem.Ref, n uint32) {
			if above {
				_, parked := v.gcLowered.Frames[uint32(frame)]
				// A slotless frame (baselineStep's pushFrame(0) mark, under an inline allocation that
				// missed and ran its op as bytecode) has nothing to walk.
				if _, deopt := v.deoptSlots(frame); n != 0 && !parked && !deopt {
					unparked++
				}
			}
			if n == jitcore.AsyncCallSlots && v.gcLowered != nil {
				if r := uint32(v.mem.ReadUint64(frame + jitcore.AsyncCallReact)); r != 0 && v.mem.Cell(mem.Ref(r)).Tag == value.TagReaction {
					above = true
				}
			}
		})
	}
	v.mem.SetGCStress(true)
	_, err = v.Call(run, value.Undefined, []value.Value{value.Number(20)})
	v.mem.SetGCStress(false)
	v.gcObserver = nil
	if err != nil {
		t.Fatal(err)
	}
	if collections == 0 || unparked != 0 {
		t.Fatalf("%d collections walked %d frames above a charge frame that no parked exit names", collections, unparked)
	}
	if err := v.RunJobs(); err != nil {
		t.Fatal(err)
	}
	if got, err := v.EvalScript(`out.length + " " + out[39]`); err != nil || v.ToString(got) != `40 {"i":19}` {
		t.Fatalf("out = %v (%v)", v.ToString(got), err)
	}
}

// TestAsyncCallHandlers calls from machine code async functions whose first step pushes more handlers
// than the stack the kernel makes ahead holds (ten nested try blocks around an await, and around a
// throw before it): the order is node's, with the bytecode tier and under GC stress.
func TestAsyncCallHandlers(t *testing.T) {
	const src = `var log = [];
async function deep(n) { try { try { try { try { try { try { try { try { try { try {
  log.push("in " + n); await n; if (n % 2) throw new Error("odd" + n); log.push("even " + n);
} finally { log.push("f1"); } } catch (e) { log.push("c2 " + e.message); } } finally { log.push("f3"); } } catch (e) { log.push("c4"); } } finally { log.push("f5"); } } catch (e) { log.push("c6"); } } finally { log.push("f7"); } } catch (e) { log.push("c8"); } } finally { log.push("f9"); } } catch (e) { log.push("c10"); }
  return n; }
async function syncDeep(n) { try { try { try { try { try { try { try { try { try { throw new Error("s" + n); } finally { log.push("sf"); } } catch (e) { log.push("sc " + e.message); throw e; } } catch (e) { log.push("sc2"); } } finally {} } finally {} } finally {} } finally {} } finally {} } finally { log.push("slast"); } await 0; return "S" + n; }
function run() { for (var i = 0; i < 3; i++) { deep(i).then(v => log.push("deep " + v)); syncDeep(i).then(v => log.push(v)); } }
run();`
	const want = `in 0|sf|sc s0|sc2|slast|in 1|sf|sc s1|sc2|slast|in 2|sf|sc s2|sc2|slast|even 0|f1|f3|f5|f7|f9|f1|c2 odd1|f3|f5|f7|f9|even 2|f1|f3|f5|f7|f9|deep 0|S0|deep 1|S1|deep 2|S2`
	for _, native := range []bool{false, true} {
		for _, stress := range []bool{false, true} {
			v := drainVM(t, src, native, stress)
			got, err := v.EvalScript(`log.join("|")`)
			if err != nil {
				t.Fatal(err)
			}
			if s := v.ToString(got); s != want {
				t.Errorf("native=%v stress=%v:\n got %s\nwant %s", native, stress, s, want)
			}
		}
	}
}

// TestAsyncCallInterrupt interrupts an async function's body that machine code entered and that spins
// before its first await, and one that spins in a function it calls: the call returns the interrupt,
// and the call stack and the handoff marks are as they were.
func TestAsyncCallInterrupt(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	for _, body := range []string{`for (;;) {}`, `spin();`} {
		v := drainVM(t, `function spin() { for (;;) {} }
async function f(x) { `+body+` await x; }
globalThis.run = function () { return f(1); };`, true, false)
		run, err := v.getMember(v.GlobalThis().Ref(), "run")
		if err != nil {
			t.Fatal(err)
		}
		sp := v.mem.ReadUint64(mem.HdrStackSP)
		v.EnableInterrupt()
		time.AfterFunc(50*time.Millisecond, v.Interrupt)
		if _, err := v.Call(run, value.Undefined, nil); err == nil {
			t.Fatalf("%s: the call was not interrupted", body)
		}
		if got := v.mem.ReadUint64(mem.HdrStackSP); got != sp || v.mem.ReadUint8(mem.HdrHostCall) != 0 {
			t.Fatalf("%s: stack pointer %d (was %d), host-call mark %d", body, got, sp, v.mem.ReadUint8(mem.HdrHostCall))
		}
	}
}
