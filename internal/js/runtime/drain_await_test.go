//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestDrainAwaitOrder runs awaits of every kind the machine-code drain resumes and parks, hands back
// or leaves to Go (primitives, pending, settled and rejected promises, a subclass, a constructor
// getter, thenables, functions and objects, awaits in try, catch and finally, a return through a
// finally, object, thenable, promise and undefined returns, a throw, deep async recursion, a loop of
// awaits under a try, first steps that exit, throw in their parameters or return at once) interleaved
// with .then reactions and generators: the order is node's.
func TestDrainAwaitOrder(t *testing.T) {
	const src = `var log = [];
async function prim() { var s = 0; for (var i = 0; i < 5; i++) s += await i; log.push("prim " + s); return s; }
async function pend() { var r; var p = new Promise(f => { r = f; }); Promise.resolve().then(() => { log.push("pend-r"); r("P"); }); var x = await p; log.push("pend " + x); return x; }
async function settled() { var x = await Promise.resolve("S"); log.push("settled " + x); var y = await Promise.reject(new Error("no")).catch(e => "c" + e.message); log.push("settled2 " + y); }
async function tryAwait() { try { await 1; log.push("t1"); await Promise.reject(new Error("rj")); log.push("bad"); } catch (e) { log.push("t-catch " + e.message); } finally { await 2; log.push("t-finally"); } return "T"; }
async function throws() { await null; log.push("th1"); throw new Error("thrown"); }
async function retFinally() { try { await 3; return "R"; } finally { log.push("rf-finally"); await 4; log.push("rf-after"); } }
class MyP extends Promise {}
async function subclass() { var x = await MyP.resolve("M"); log.push("sub " + x); }
async function thenable() { var x = await {then(f) { log.push("th-then"); f("TH"); }}; log.push("thenable " + x); }
async function fnAwait() { var x = await function q() {}; log.push("fn " + typeof x); }
async function objAwait() { var x = await {v: 9}; log.push("obj " + x.v); }
async function nested(n) { if (n == 0) return 0; var x = await nested(n - 1); return x + 1; }
async function loopTry(n) { var s = 0; for (var i = 0; i < n; i++) { try { s += await i; } catch (e) {} } log.push("loopTry " + s); }
var ctorGetter = Promise.resolve("G"); Object.defineProperty(ctorGetter, "constructor", {get() { log.push("ctor-get"); return Promise; }});
async function getterAwait() { var x = await ctorGetter; log.push("getter " + x); }
function* gen() { try { var a = yield 1; log.push("gen a " + a); yield a * 2; } finally { log.push("gen finally"); } }
async function asyncGenUse() { var g = gen(); var r1 = g.next(); var r2 = g.next(5); var r3 = g.return(7); log.push("gen " + r1.value + " " + r2.value + " " + r3.value + " " + r3.done); await 0; for (var x of gen()) log.push("forof " + x); }
prim().then(s => log.push("prim-then " + s));
pend().then(x => log.push("pend-then " + x));
settled();
tryAwait().then(x => log.push("try-then " + x));
throws().catch(e => log.push("throws-catch " + e.message));
retFinally().then(x => log.push("rf-then " + x));
subclass();
thenable();
fnAwait();
objAwait();
nested(20).then(x => log.push("nested " + x));
loopTry(10);
getterAwait();
asyncGenUse();
Promise.resolve().then(() => log.push("then-1")).then(() => log.push("then-2")).then(() => log.push("then-3"));
Promise.resolve().then(() => log.push("qm"));
(async () => { log.push("arrow0"); await undefined; log.push("arrow1"); await new Promise(r => r("x")); log.push("arrow2"); })();
async function objRet() { await 0; return {k: "o"}; }
objRet().then(o => log.push("objRet " + o.k));
async function thenRet() { await 0; return {then(f) { log.push("thenRet-then"); f("tr"); }}; }
thenRet().then(x => log.push("thenRet " + x));
async function promRet() { await 0; return Promise.resolve("pr"); }
promRet().then(x => log.push("promRet " + x));
async function undefRet() { await 0; }
undefRet().then(x => log.push("undefRet " + x));
async function startExit(x = String(1)) { log.push("se " + JSON.stringify(x)); return x; }
startExit().then(x => log.push("se-then " + x));
async function startThrow(x = (() => { throw new Error("param"); })()) { log.push("bad"); }
startThrow().catch(e => log.push("st-catch " + e.message));
async function startRet() { return 5; }
startRet().then(x => log.push("sr " + x));
async function startObj() { return {o: 1}; }
startObj().then(x => log.push("so " + x.o));`
	const want = `ctor-get|gen a 5|gen finally|gen 1 10 7 true|arrow0|se "1"|pend-r|settled S|t1|th1|rf-finally|th-then|fn function|obj 9|getter G|forof 1|gen a undefined|forof NaN|gen finally|then-1|qm|arrow1|se-then 1|st-catch param|sr 5|so 1|pend P|t-catch rj|throws-catch thrown|rf-after|thenable TH|then-2|arrow2|objRet o|thenRet-then|undefRet undefined|pend-then P|settled2 cno|t-finally|rf-then R|sub M|then-3|thenRet tr|try-then T|promRet pr|prim 10|prim-then 10|loopTry 45|nested 20`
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

// TestDrainAwaitRunsLoops checks that a loop of awaits resumes and parks in machine code whole: one
// DrainJobs call runs every iteration and the function's return, which settles its promise.
func TestDrainAwaitRunsLoops(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	v := drainVM(t, `var o = {n: 0, p: 0, out: -1}; var one = Promise.resolve(1);
async function run(n) { var s = 0; for (var i = 0; i < n; i++) { s += await i; o.n++; s += await one; o.p++; } return s; }
globalThis.start = function (n) { run(n).then(x => { o.out = x; }); };`, true, false)
	start, err := v.getMember(v.GlobalThis().Ref(), "start")
	if err != nil {
		t.Fatal(err)
	}
	// A first run fills the global and property caches the loop's code reads.
	if _, err := v.Call(start, value.Undefined, []value.Value{value.Number(2)}); err != nil {
		t.Fatal(err)
	}
	if err := v.RunJobs(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Call(start, value.Undefined, []value.Value{value.Number(100)}); err != nil {
		t.Fatal(err)
	}
	if v.jobHead() == 0 {
		t.Fatal("no job queued")
	}
	var st jitcore.DrainState
	if r := drainJobsOnce(v, &st); r != jitcore.DrainEmpty {
		t.Fatalf("DrainJobs = %#x, want an empty queue", r)
	}
	o, err := v.getMember(v.GlobalThis().Ref(), "o")
	if err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]float64{"n": 102, "p": 102, "out": 5050} {
		if n, err := v.getMember(o.Ref(), k); err != nil || n != value.Number(want) {
			t.Fatalf("o.%s = %v (%v), want %v", k, v.ToString(n), err, want)
		}
	}
}

// TestDrainAwaitChargeFrameClean resumes an await in machine code over a stack whose free space holds
// a stale ref, the body exiting to Go: a collection while the body runs on in Go walks the frame that
// charges the activation to the stack, which holds nothing.
func TestDrainAwaitChargeFrameClean(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	v := drainVM(t, `var out = [];
globalThis.run = async function (n) { for (var i = 0; i < n; i++) { await i; out.push(JSON.stringify({i: i})); } };`, true, false)
	run, err := v.getMember(v.GlobalThis().Ref(), "run")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Call(run, value.Undefined, []value.Value{value.Number(20)}); err != nil {
		t.Fatal(err)
	}
	// A ref into the middle of a live cell, which the collector's sweep rejects if anything marks it.
	out, err := v.getMember(v.GlobalThis().Ref(), "out")
	if err != nil {
		t.Fatal(err)
	}
	sp := mem.Ref(v.mem.ReadUint64(mem.HdrStackSP))
	for off := mem.Ref(0); off < 4096; off += mem.SlotSize {
		v.mem.WriteSlot(sp+off, [2]uint64{uint64(value.KindObject), uint64(out.Ref() + 8)})
	}
	var st jitcore.DrainState
	r := drainJobsOnce(v, &st)
	if r>>32 != jitcore.DrainExited {
		t.Fatalf("DrainJobs = %#x, want the body's exit handed back", r)
	}
	if n := v.mem.ReadUint32(mem.Ref(st.Acct) + 4); n != 0 {
		t.Fatalf("the charge frame has %d slots of the stack's old contents", n)
	}
	v.liveReacts = append(v.liveReacts, uint32(r))
	v.collect()
	v.liveReacts = v.liveReacts[:len(v.liveReacts)-1]
	if err := v.finishDrained(uint32(r), &st, true); err != nil {
		t.Fatal(err)
	}
	if err := v.RunJobs(); err != nil {
		t.Fatal(err)
	}
	if got, err := v.EvalScript(`out.length + " " + out[19]`); err != nil || v.ToString(got) != `20 {"i":19}` {
		t.Fatalf("out = %v (%v)", v.ToString(got), err)
	}
}

// TestDrainAwaitStartsNative checks that an async function's first step runs in machine code: a call
// of it parks at its first await with no step of the frame from Go, and its promise settles.
func TestDrainAwaitStartsNative(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	v := drainVM(t, `var o = {n: 0}; globalThis.run = async function (x) { o.n++; await x; o.n++; return o.n; };`, true, false)
	run, err := v.getMember(v.GlobalThis().Ref(), "run")
	if err != nil {
		t.Fatal(err)
	}
	// A first call fills the caches the body's code reads.
	if _, err := v.Call(run, value.Undefined, []value.Value{value.Number(1)}); err != nil {
		t.Fatal(err)
	}
	if err := v.RunJobs(); err != nil {
		t.Fatal(err)
	}
	before := v.genBaselineRuns
	p, err := v.Call(run, value.Undefined, []value.Value{value.Number(2)})
	if err != nil {
		t.Fatal(err)
	}
	if v.genBaselineRuns != before {
		t.Fatalf("the first step ran from Go (%d steps)", v.genBaselineRuns-before)
	}
	if err := v.RunJobs(); err != nil {
		t.Fatal(err)
	}
	cell := v.promiseCellOf(p)
	if cell == 0 || v.readU32(cell, value.PromStateOff) != value.PromiseFulfilled || v.readCellValue(cell, value.PromResultOff) != value.Number(4) {
		t.Fatalf("the promise is not fulfilled with 4: %v", v.ToString(v.readCellValue(cell, value.PromResultOff)))
	}
}

// TestAwaitKeepsContinuationData checks that each await keeps the continuation-preserved data current
// when it parks, which its resume restores, whether the body's first step, a resume or Go parks it: a
// body that sets the data between two awaits finds it after the second, as node's AsyncContextFrame
// does.
func TestAwaitKeepsContinuationData(t *testing.T) {
	const src = `var log = [];
async function body(tag) { setC(tag + "0"); await 0; log.push(tag + " a " + getC()); setC(tag + "1"); await 0; log.push(tag + " b " + getC());
	setC(tag + "2"); await null; log.push(tag + " c " + getC()); }
function run() { setC("main"); body("x"); body("y"); log.push("sync " + getC()); }
for (var i = 0; i < 3; i++) run();`
	const want = `sync y0|sync y0|sync y0|x a x0|y a y0|x a x0|y a y0|x a x0|y a y0|x b x1|y b y1|x b x1|y b y1|x b x1|y b y1|x c x2|y c y2|x c x2|y c y2|x c x2|y c y2`
	p := compileProgram(t, src)
	for _, native := range []bool{false, true} {
		v := New(mem.New(1<<24, 1<<18), boolOpt(native)...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		for _, d := range []struct {
			name string
			set  bool
		}{{"getC", false}, {"setC", true}} {
			fn, err := v.NewContinuationFunction(d.set)
			if err != nil {
				t.Fatal(err)
			}
			if err := v.DefineGlobal(d.name, fn); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := v.Run(); err != nil {
			t.Fatal(err)
		}
		if err := v.RunJobs(); err != nil {
			t.Fatal(err)
		}
		got, err := v.EvalScript(`log.join("|")`)
		if err != nil {
			t.Fatal(err)
		}
		if s := v.ToString(value.Value(got)); s != want {
			t.Errorf("native=%v:\n got %s\nwant %s", native, s, want)
		}
	}
}

// TestDrainAwaitRejectedPassesThrough checks that an await of a rejection with no handler active in
// the body rejects the async function's promise in the drain (one DrainJobs call empties the queue),
// and that the order of rejections through chains of awaits, a try/catch/finally and a for-of
// around the await is node's.
func TestDrainAwaitRejectedPassesThrough(t *testing.T) {
	const src = `var log = [];
async function thrower(x) { await 0; throw new Error("e" + x); }
async function mid(x) { await thrower(x); log.push("bad"); }
async function top(x) { try { await mid(x); } catch (e) { log.push("caught " + e.message); } finally { log.push("fin " + x); } }
async function chain(n, x) { if (n == 0) return thrower(x); await chain(n - 1, x); log.push("bad2"); }
async function loopy(x) { for (var v of [1]) { await thrower(x); } }
function run(i) {
  top(i);
  mid(i + 10).catch(e => log.push("catch " + e.message));
  chain(3, i + 20).catch(e => log.push("chain " + e.message));
  loopy(i + 30).catch(e => log.push("loopy " + e.message));
  Promise.resolve().then(() => log.push("then " + i));
}
for (var i = 0; i < 2; i++) run(i);
var rejected = Promise.reject(new Error("r")); rejected.catch(() => {});
async function pass(q) { await q; return 1; }
globalThis.passAll = function () { var out = []; for (var i = 0; i < 10; i++) pass(rejected).catch(e => out.push(e)); return out; };`
	const want = `then 0|then 1|caught e0|fin 0|catch e10|loopy e30|caught e1|fin 1|catch e11|loopy e31|chain e20|chain e21`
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
	defer SetTier2ForTest("", 0)()
	v := drainVM(t, src, true, false)
	passAll, err := v.getMember(v.GlobalThis().Ref(), "passAll")
	if err != nil {
		t.Fatal(err)
	}
	// A first round fills the caches the bodies' code reads.
	if _, err := v.Call(passAll, value.Undefined, nil); err != nil {
		t.Fatal(err)
	}
	if err := v.RunJobs(); err != nil {
		t.Fatal(err)
	}
	out, err := v.Call(passAll, value.Undefined, nil)
	if err != nil {
		t.Fatal(err)
	}
	st := jitcore.DrainState{Rejects: 1}
	if r := drainJobsOnce(v, &st); r != jitcore.DrainEmpty {
		t.Fatalf("DrainJobs = %#x, want an empty queue", r)
	}
	n, err := v.getMember(out.Ref(), "length")
	if err != nil {
		t.Fatal(err)
	}
	if n != value.Number(10) {
		t.Fatalf("%v rejections reached the catch handlers, want 10", v.ToString(n))
	}
}
