//go:build amd64 || arm64

package runtime

import (
	"fmt"
	"strings"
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
	v.gcObserver = func(start bool, _ GCType) {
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

// asyncHostVM is drainVM with host functions, defined before src runs, and the handoff census when
// census.
func asyncHostVM(t *testing.T, src string, native, census, stress bool, hosts map[string]HostFunc) *VM {
	t.Helper()
	opts := boolOpt(native)
	if census {
		opts = append(opts, WithHandoffCensus())
	}
	m := mem.New(8<<20, 1<<17)
	m.SetGCStress(stress)
	v := New(m, opts...)
	if err := v.LoadProgram(compileProgram(t, src)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	for name, fn := range hosts {
		f, err := v.DefineHostFunc(fn)
		if err != nil {
			t.Fatal(err)
		}
		if err := v.DefineGlobal(name, f); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := v.Run(); err != nil {
		t.Fatal(err)
	}
	return v
}

// censusCount is how many handoffs census c counted under keys starting with prefix.
func censusCount(c map[string]int, prefix string) int {
	n := 0
	for k, m := range c {
		if strings.HasPrefix(k, prefix) {
			n += m
		}
	}
	return n
}

// TestAsyncCallExitsServed makes exits in the first segment of async functions machine code calls (a
// host call with no kernel, a host getter, a host call under a try in a sync function the body calls)
// and in the innermost of a chain of nested async calls: the caller's driver serves each exit, no
// call hands off but for an object returned after one, and the log is the bytecode tier's.
func TestAsyncCallExitsServed(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	const src = `var log = [];
var o = {}; Object.defineProperty(o, "g", {get: seven});
function nested(x) { try { return twice(x); } finally { log.push("nf"); } }
async function host(x) { var s = twice(x); await 0; return "h" + s; }
async function tried(x) { var s = nested(x); return "t" + s; }
async function getter(x) { var s = o.g + x; await s; return "g" + s; }
async function chain(n, x) { if (n == 0) return twice(x); return await chain(n - 1, x); }
async function obj(x) { var s = twice(x); return {s: s}; }
for (var i = 0; i < 100; i++) { host(i).then(v => log.push(v)); tried(i).then(v => log.push(v)); getter(i).then(v => log.push(v)); obj(i).then(v => log.push("o" + v.s)); }
for (var i = 0; i < 20; i++) chain(20, i).then(v => log.push("c" + v));`
	hosts := map[string]HostFunc{
		"twice": func(_ *VM, _ value.Value, args []value.Value) (value.Value, error) {
			return value.Number(2 * args[0].Number()), nil
		},
		"seven": func(*VM, value.Value, []value.Value) (value.Value, error) { return value.Number(7), nil },
	}
	ref := asyncHostVM(t, src, false, false, false, hosts)
	want, err := ref.EvalScript(`log.join("|")`)
	if err != nil {
		t.Fatal(err)
	}
	for _, stress := range []bool{false, true} {
		v := asyncHostVM(t, src, true, true, stress, hosts)
		c := v.HandoffCensus()
		calls, refused := censusCount(c, "CALL js suspendable"), 0
		for k, n := range c {
			if strings.HasSuffix(k, " refused:prologue") {
				refused += n
			}
		}
		// The host functions have no name; a full allocation buffer, after each collection under stress,
		// refuses a call at its prologue; an object returned is an end Go makes. A host call and the
		// getter are made in place (GOCALL) or handed off, under pressure with its reason, either served by
		// the caller's driver.
		ends := c["CALL js suspendable obj end:return obj"]
		hostCalls := censusCount(c, "CALL host  t=") + censusCount(c, "GOCALL CALL host  t=")
		getters := censusCount(c, "GETPROP obj .g") + censusCount(c, "GOCALL GETPROP obj .g")
		if boundsHold() && (calls != refused+ends || ends+c["CALL js suspendable obj refused:prologue"] != 100 || !stress && refused > 5) ||
			hostCalls != 320 || getters != 100 {
			t.Fatalf("stress=%v: census %v: want no async call handed off but at a full allocation buffer and obj's ends, 320 host calls, 100 reads of o.g", stress, c)
		}
		got, err := v.EvalScript(`log.join("|")`)
		if err != nil {
			t.Fatal(err)
		}
		if g, w := v.ToString(got), ref.ToString(want); g != w {
			t.Errorf("stress=%v:\n got %s\nwant %s", stress, g, w)
		}
	}
}

// TestAsyncCallHostInPlace calls a host function with no kernel in the first segment of async
// functions machine code calls: machine code makes every call in place (GoCall), as it does in any
// other function's code.
func TestAsyncCallHostInPlace(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	calls, inPlace := 0, 0
	v := asyncHostVM(t, `var out = 0;
async function body(x) { var s = probe(x); await 0; out += s; }
function run(n) { for (var i = 0; i < n; i++) body(i); }`, true, false, false, map[string]HostFunc{
		"probe": func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
			calls++
			if vm.pendHost.set && vm.pendHost.how == pendLazy {
				inPlace++
			}
			return args[0], nil
		},
	})
	run, err := v.getMember(v.GlobalThis().Ref(), "run")
	if err != nil {
		t.Fatal(err)
	}
	// A first run fills the caches the calls read.
	for range 2 {
		calls, inPlace = 0, 0
		if _, err := v.Call(run, value.Undefined, []value.Value{value.Number(100)}); err != nil {
			t.Fatal(err)
		}
		if err := v.RunJobs(); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 100 || inPlace != 100 && boundsHold() {
		t.Fatalf("%d of %d calls made in place", inPlace, calls)
	}
	if got, err := v.EvalScript(`out`); err != nil || got != value.Number(2*4950) {
		t.Fatalf("out = %v (%v)", v.ToString(got), err)
	}
}

// TestAsyncCallThrowsAfterExit throws in the first segment of async functions machine code calls,
// after an exit: caught in the body, in a sync function it calls, through a finally and out of a
// for-of over a generator, uncaught (the promise rejects and the caller goes on, its own handlers
// where they were), and after an await. The order is node's, with the bytecode tier and under GC
// stress.
func TestAsyncCallThrowsAfterExit(t *testing.T) {
	const src = `var log = [];
var px = new Proxy(function (x) { return x; }, {});
var thrower = new Proxy(function (m) { throw new Error(m); }, {});
function* g3() { try { yield 1; yield 2; yield 3; } finally { log.push("g3 fin"); } }
async function inBody(x) { px(x); try { thrower("b" + x); } catch (e) { log.push("cb " + e.message); } await 0; return "ib" + x; }
function nestedCatch(x) { try { thrower("n" + x); } catch (e) { return "nc " + e.message; } }
async function inNested(x) { px(x); log.push(nestedCatch(x)); return "in" + x; }
async function uncaught(x) { px(x); thrower("u" + x); log.push("bad"); }
async function viaFinally(x) { px(x); try { thrower("f" + x); } finally { log.push("fin " + x); } }
async function finallyCatch(x) { try { try { px(x); thrower("fc" + x); } finally { log.push("fin2 " + x); } } catch (e) { log.push("fc " + e.message); } return "fc" + x; }
async function direct(x) { px(x); throw new Error("d" + x); }
async function forOf(x) { for (var v of g3()) { px(v); if (v == 2) throw new Error("fo" + x); } }
async function afterAwait(x) { await px(x); thrower("aa" + x); }
async function outer(x) { try { await uncaught(x); } catch (e) { log.push("outer " + e.message); } return "o" + x; }
function tryCaller(x) { try { uncaught(x).catch(e => log.push("tu " + e.message)); log.push("tc-cont " + x); throw new Error("own" + x); } catch (e) { log.push("tc " + e.message); } }
function caller(i) {
  inBody(i).then(v => log.push(v));
  inNested(i).then(v => log.push(v));
  uncaught(i).catch(e => log.push("u-catch " + e.message));
  log.push("after-uncaught " + i);
  viaFinally(i).catch(e => log.push("vf " + e.message));
  finallyCatch(i).then(v => log.push(v));
  direct(i).catch(e => log.push("d-catch " + e.message));
  forOf(i).catch(e => log.push("fo-catch " + e.message));
  afterAwait(i).catch(e => log.push("aa-catch " + e.message));
  outer(i).then(v => log.push(v));
  tryCaller(i);
}
for (var i = 0; i < 2; i++) caller(i);`
	const want = `cb b0|nc n0|after-uncaught 0|fin 0|fin2 0|fc fc0|g3 fin|tc-cont 0|tc own0|cb b1|nc n1|after-uncaught 1|fin 1|fin2 1|fc fc1|g3 fin|tc-cont 1|tc own1|in0|u-catch u0|vf f0|fc0|d-catch d0|fo-catch fo0|outer u0|tu u0|in1|u-catch u1|vf f1|fc1|d-catch d1|fo-catch fo1|outer u1|tu u1|ib0|aa-catch aa0|o0|ib1|aa-catch aa1|o1`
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

// TestAsyncCallFastPanic panics in a host function's fast variant that the first segment of async
// functions machine code calls: the panic is the throw SetFastPanic makes of it, caught in the body or
// rejecting the call's promise, in node's order.
func TestAsyncCallFastPanic(t *testing.T) {
	const src = `var log = [];
async function caught(x) { try { boom(x); } catch (e) { log.push("caught " + e); } await 0; return "c" + x; }
async function rejects(x) { boom(x); log.push("bad"); }
for (var i = 0; i < 3; i++) { caught(i).then(v => log.push(v)); rejects(i).catch(e => log.push("rej " + e)); }`
	const want = `caught boom0|caught boom1|caught boom2|rej boom0|rej boom1|rej boom2|c0|c1|c2`
	for _, native := range []bool{false, true} {
		for _, stress := range []bool{false, true} {
			m := mem.New(8<<20, 1<<17)
			m.SetGCStress(stress)
			v := New(m, boolOpt(native)...)
			if err := v.LoadProgram(compileProgram(t, src)); err != nil {
				t.Fatal(err)
			}
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			msg := func(args []value.Value) string { return fmt.Sprint("boom", args[0].Number()) }
			v.SetFastPanic(func(p any) error {
				s, err := v.AllocString(p.(string))
				if err != nil {
					return err
				}
				return &ThrownError{Value: s}
			})
			boom, err := v.DefineFastHostFunc(func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
				s, err := vm.AllocString(msg(args))
				if err != nil {
					return value.Value{}, err
				}
				return value.Value{}, &ThrownError{Value: s}
			}, func(_ value.Value, args []value.Value) (value.Value, bool) {
				panic(msg(args))
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := v.DefineGlobal("boom", boom); err != nil {
				t.Fatal(err)
			}
			if _, err := v.Run(); err != nil {
				t.Fatal(err)
			}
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

// TestAsyncCallInterruptAfterExit interrupts the bodies of async functions machine code called after
// an exit their caller's driver served, on the caller's handler stack and on stacks of their own: the
// call returns the interrupt, no finally or catch runs, the call stack, the handler stack and the
// handoff mark are as they were, and a throw after is caught where it should be.
func TestAsyncCallInterruptAfterExit(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	for _, body := range []string{
		`px(x); for (;;) {}`,
		`px(x); spin();`,
		`px(x); try { for (;;) {} } catch (e) { log.push("bad"); }`,
		`try { px(x); spin(); } finally { log.push("bad"); }`,
	} {
		v := drainVM(t, `var log = []; var px = new Proxy(function (x) { return x; }, {});
function spin() { for (;;) {} }
async function f(x) { `+body+` await x; }
globalThis.run = function () { try { return f(1); } catch (e) { log.push("caller"); } };`, true, false)
		run, err := v.getMember(v.GlobalThis().Ref(), "run")
		if err != nil {
			t.Fatal(err)
		}
		// The VM's handler stack, which the caller's try would make.
		if _, err := v.EvalScript(`(function () { try { throw 1; } catch (e) {} })()`); err != nil {
			t.Fatal(err)
		}
		sp, hs, hsp := v.mem.ReadUint64(mem.HdrStackSP), v.handlerStack(), v.mem.ReadUint64(mem.HdrHandlerSP)
		v.EnableInterrupt()
		time.AfterFunc(50*time.Millisecond, v.Interrupt)
		if _, err := v.Call(run, value.Undefined, nil); err == nil {
			t.Fatalf("%s: the call was not interrupted", body)
		}
		if got := v.mem.ReadUint64(mem.HdrStackSP); got != sp || v.mem.ReadUint8(mem.HdrHostCall) != 0 {
			t.Fatalf("%s: stack pointer %d (was %d), host-call mark %d", body, got, sp, v.mem.ReadUint8(mem.HdrHostCall))
		}
		if v.handlerStack() != hs || v.mem.ReadUint64(mem.HdrHandlerSP) != hsp {
			t.Fatalf("%s: handler stack %#x %#x (was %#x %#x)", body, v.handlerStack(), v.mem.ReadUint64(mem.HdrHandlerSP), hs, hsp)
		}
		v.ClearInterrupt()
		got, err := v.EvalScript(`(function () { try { throw new Error("after"); } catch (e) { return e.message + " " + log.length; } })()`)
		if err != nil || v.ToString(got) != "after 0" {
			t.Fatalf("%s: %v (%v)", body, v.ToString(got), err)
		}
	}
}

// TestAsyncCallRealm calls async functions from machine code whose bodies call into another realm, and
// ones of another realm, after exits: each body runs on in its own realm, and the values are node's.
func TestAsyncCallRealm(t *testing.T) {
	for _, native := range []bool{false, true} {
		for _, stress := range []bool{false, true} {
			v := drainVM(t, `var log = [];`, native, stress)
			g2, err := v.CreateRealm()
			if err != nil {
				t.Fatal(err)
			}
			if err := v.setMember(v.GlobalThis().Ref(), "other", g2); err != nil {
				t.Fatal(err)
			}
			if _, err := v.EvalScript(`var inc = other.eval("(function (x) { return x + 1; })");
var oasync = other.eval("(async function (x) { await 0; return x * 2; })");
var ocall = other.eval("(function () { var px = new Proxy(function (x) { return x; }, {}); async function ob(x) { px(x); var own = [].constructor === Array; await 0; return own + ' ' + ([].constructor === Array); } return function (x) { return ob(x); }; })()");
var px = new Proxy(function (x) { return x; }, {});
async function body(x) { var a = inc(x); px(a); var b = await oasync(a); var c = inc(b); return [a, b, c, Object.getPrototypeOf([]) === Array.prototype].join(","); }
async function ends(x) { px(x); return inc(x); }
for (var i = 0; i < 3; i++) { body(i).then(v => log.push(v)); ends(i).then(v => log.push("e" + v)); ocall(i).then(v => log.push("o " + v + " " + (v.constructor === String))); }`); err != nil {
				t.Fatal(err)
			}
			if err := v.RunJobs(); err != nil {
				t.Fatal(err)
			}
			got, err := v.EvalScript(`log.join("|")`)
			if err != nil {
				t.Fatal(err)
			}
			const want = `e1|e2|e3|o true true true|o true true true|o true true true|1,2,3,true|2,4,5,true|3,6,7,true`
			if s := v.ToString(got); s != want {
				t.Errorf("native=%v stress=%v:\n got %s\nwant %s", native, stress, s, want)
			}
		}
	}
}

// TestAsyncCallStack captures stacks in the first segment of async functions machine code calls, after
// an exit: the trace goes on past the body to its caller, as node's does.
func TestAsyncCallStack(t *testing.T) {
	const src = `var log = [];
var px = new Proxy(function (x) { return x; }, {});
function names(s) { return s.split("\n").slice(1).map(l => l.trim().split(" ")[1]).filter(n => /^(inner|outer|caller|thrower)$/.test(n)).join(","); }
async function inner(x) { px(x); return names(new Error("e").stack); }
async function outer(x) { var s = await inner(x); return s; }
async function thrower(x) { px(x); throw new Error("t"); }
function caller(x) { inner(x).then(s => log.push("inner " + s)); outer(x).then(s => log.push("outer " + s)); thrower(x).catch(e => log.push("thrower " + names(e.stack))); }
for (var i = 0; i < 2; i++) caller(i);`
	const want = `inner inner,caller|thrower thrower,caller|inner inner,caller|thrower thrower,caller|outer inner,outer,caller|outer inner,outer,caller`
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

// TestAsyncCallInDrain calls async functions from .then handlers the drain runs, with exits in their
// bodies: ends of every kind (a primitive and an object returned, a throw, an await, a throw caught in
// the body) under an activation the drain entered, in node's order, with the bytecode tier and under
// GC stress.
func TestAsyncCallInDrain(t *testing.T) {
	const src = `var log = [];
var px = new Proxy(function (x) { return x; }, {});
async function host(x) { px(x); return "h" + x; }
async function obj(x) { px(x); return {v: x}; }
async function thrower(x) { px(x); throw new Error("t" + x); }
async function awaits(x) { px(x); var y = await x; return "a" + y; }
async function tried(x) { try { px(x); if (x == 1) throw new Error("in"); } catch (e) { log.push("caught " + e.message); } return "tr" + x; }
for (var i = 0; i < 3; i++) {
  Promise.resolve(i).then(v => host(v)).then(v => log.push(v));
  Promise.resolve(i).then(v => obj(v)).then(v => log.push("o" + v.v));
  Promise.resolve(i).then(v => thrower(v)).catch(e => log.push("c" + e.message));
  Promise.resolve(i).then(v => { var p = awaits(v); log.push("sync " + v); return p; }).then(v => log.push(v));
  Promise.resolve(i).then(v => tried(v)).then(v => log.push(v));
}`
	const want = `sync 0|sync 1|caught in|sync 2|h0|o0|ct0|a0|tr0|h1|o1|ct1|a1|tr1|h2|o2|ct2|a2|tr2`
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

// A host function machine code calls in place may collect, as the js facade's does within a host
// function's body. Under the native drain, the async call a drained body makes runs its first segment
// on its generator's heap frame, which only the call's charge roots: the collection walks the drain's
// native frames through the exit stack, and the charge with them.
//
// Ablate: drop the loweredDepth bracket in drainJobs — the collection frees the callee's frame, and
// the call faults or returns another value.
func TestDrainAsyncCallHostCollects(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	inDrain := 0
	v := asyncHostVM(t, `var out = 0;
async function inner(i) { collectNow(); var o = { i: i }; await 0; return o.i; }
async function outer(n) { for (var i = 0; i < n; i++) { await 0; out += await inner(i); } }
function run(n) { outer(n); }`, true, false, false, map[string]HostFunc{
		"collectNow": func(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
			for !vm.mem.HeapPressure() {
				if _, err := vm.mem.Alloc(value.TagElements, 1<<12); err != nil {
					return value.Undefined, err
				}
			}
			before := vm.gcCycles
			vm.LeaveHostCall()
			vm.CollectIfPressured()
			vm.ReenterHostCall()
			if vm.gcCycles != before && len(vm.drains) > 0 {
				inDrain++
			}
			return value.Undefined, nil
		},
	})
	v.mem.SetSweepPoison(true)
	run, err := v.getMember(v.GlobalThis().Ref(), "run")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Call(run, value.Undefined, []value.Value{value.Number(30)}); err != nil {
		t.Fatal(err)
	}
	if err := v.RunJobs(); err != nil {
		t.Fatal(err)
	}
	out, err := v.getMember(v.GlobalThis().Ref(), "out")
	if err != nil {
		t.Fatal(err)
	}
	if out != value.Number(435) {
		t.Fatalf("out = %v, want 435", v.ToString(out))
	}
	if inDrain == 0 {
		t.Fatal("no collection ran within the drain")
	}
}

// A host function called in place from an async body the drain resumed may start another async
// function, whose first step runs in a drain nested in the first. That drain sets the resumed body's
// handler stack aside, which nothing in the arena holds while the step runs, nor after the step exits
// to Go and runs on there, and a collection in either keeps it: the body's try catches through it
// afterwards.
//
// Ablate: drop the HStack mark from the drains' roots in markRootSet (the first case), or the hold in
// finishDrainedAwait (the second) — the collection frees the stack, and the throw unwinds through
// the swept cell.
func TestDrainKeepsCallerHandlers(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	for _, tc := range []struct {
		name, inner string
		drains      int // the drains running at the collection
	}{
		{"in the nested drain", `async function inner(i) { try { collectNow(); } catch (e) {} await 0; return i; }`, 2},
		{"after it", `function slow(o) { with (o) { return collectNow(), k; } }
async function inner(i) { try { slow({ k: i }); } catch (e) {} await 0; return i; }`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inCall, seen := false, 0
			v := asyncHostVM(t, `var out = 0;
`+tc.inner+`
async function outer(n) {
	for (var i = 0; i < n; i++) {
		await 0;
		try { callInner(i); throw i; } catch (e) { out += e; }
	}
}
function run(n) { outer(n); }`, true, false, false, map[string]HostFunc{
				"collectNow": func(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
					for !vm.mem.HeapPressure() {
						if _, err := vm.mem.Alloc(value.TagElements, 1<<12); err != nil {
							return value.Undefined, err
						}
					}
					before := vm.gcCycles
					vm.LeaveHostCall()
					vm.CollectIfPressured()
					vm.ReenterHostCall()
					if vm.gcCycles != before && inCall && len(vm.drains) == tc.drains {
						seen++
					}
					return value.Undefined, nil
				},
				"callInner": func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
					inner, err := vm.getMember(vm.GlobalThis().Ref(), "inner")
					if err != nil {
						return value.Undefined, err
					}
					vm.LeaveHostCall()
					inCall = true
					p, err := vm.Call(inner, value.Undefined, args)
					inCall = false
					vm.ReenterHostCall()
					return p, err
				},
			})
			v.mem.SetSweepPoison(true)
			run, err := v.getMember(v.GlobalThis().Ref(), "run")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := v.Call(run, value.Undefined, []value.Value{value.Number(30)}); err != nil {
				t.Fatal(err)
			}
			if err := v.RunJobs(); err != nil {
				t.Fatal(err)
			}
			out, err := v.getMember(v.GlobalThis().Ref(), "out")
			if err != nil {
				t.Fatal(err)
			}
			if out != value.Number(435) {
				t.Fatalf("out = %v, want 435", v.ToString(out))
			}
			if seen == 0 {
				t.Fatalf("no collection ran with %d drains running", tc.drains)
			}
		})
	}
}
