//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/value"
)

// TestPromiseFinallyNative calls finally on fulfilled, rejected and pending promises with onFinally
// returning a value, a promise, a rejected promise or a thenable, throwing, not a function or
// missing, on a promise with an own property and on a subclass instance, in a chain, through call on
// a primitive and on a thenable, then again once %Promise.prototype%.then is replaced (which trips
// the protector the kernel needs): results and job order are node's, on both tiers and under GC
// stress.
func TestPromiseFinallyNative(t *testing.T) {
	const src = `var log = [];
function run(tag) {
  Promise.resolve(1).finally(() => log.push(tag + " f1")).then(x => log.push(tag + " v1 " + x));
  Promise.reject(2).finally(() => log.push(tag + " f2")).catch(x => log.push(tag + " r2 " + x));
  Promise.resolve(3).finally(() => 30).then(x => log.push(tag + " v3 " + x));
  Promise.resolve(4).finally(() => { throw 40; }).catch(x => log.push(tag + " t4 " + x));
  Promise.reject(5).finally(() => { throw 50; }).catch(x => log.push(tag + " t5 " + x));
  Promise.resolve(6).finally(() => Promise.resolve(60)).then(x => log.push(tag + " v6 " + x));
  Promise.resolve(7).finally(() => Promise.reject(70)).catch(x => log.push(tag + " r7 " + x));
  Promise.resolve(8).finally(() => ({then(f) { log.push(tag + " th8"); f(80); }})).then(x => log.push(tag + " v8 " + x));
  Promise.resolve(9).finally(1).then(x => log.push(tag + " nc9 " + x));
  Promise.resolve(10).finally().then(x => log.push(tag + " none10 " + x));
  var p = new Promise(r => setTimeoutish(() => r(11)));
  p.finally(() => log.push(tag + " f11")).then(x => log.push(tag + " v11 " + x));
  var own = Promise.resolve(12); own.x = 1;
  own.finally(() => log.push(tag + " f12")).then(x => log.push(tag + " v12 " + x));
  class Sub extends Promise {}
  var s = Sub.resolve(13).finally(() => log.push(tag + " f13"));
  log.push(tag + " sub " + (s instanceof Sub));
  s.then(x => log.push(tag + " v13 " + x));
  Promise.resolve(14).finally(function () { log.push(tag + " args " + arguments.length + " " + (this === undefined || this === globalThis)); }).then(x => log.push(tag + " v14 " + x));
  var chain = Promise.resolve(15);
  for (var i = 0; i < 5; i++) chain = chain.finally(() => log.push(tag + " c"));
  chain.then(x => log.push(tag + " v15 " + x));
  var q = Promise.resolve(16);
  log.push(tag + " fresh " + (q.finally(() => {}) !== q) + " " + (q.finally(() => {}) instanceof Promise));
  try { Promise.prototype.finally.call(1, () => {}); } catch (e) { log.push(tag + " nonobj " + e.constructor.name); }
  var thenable = {then(a, b) { log.push(tag + " generic " + typeof a + " " + typeof b + " " + a.length + " " + JSON.stringify(a.name)); a(17); return "ret"; }};
  log.push(tag + " gen " + Promise.prototype.finally.call(thenable, () => log.push(tag + " f17")));
}
var pending = [];
function setTimeoutish(f) { pending.push(f); }
for (var k = 0; k < 3; k++) run("r" + k);
Promise.prototype.then = (function (t) { return function (a, b) { return t.call(this, a, b); }; })(Promise.prototype.then);
run("p");
Promise.resolve().then(() => { pending.forEach(f => f()); });
`
	const want = `r0 sub true|r0 fresh true true|r0 nonobj TypeError|r0 generic function function 1 ""|r0 f17|r0 gen ret|r1 sub true|r1 fresh true true|r1 nonobj TypeError|r1 generic function function 1 ""|r1 f17|r1 gen ret|r2 sub true|r2 fresh true true|r2 nonobj TypeError|r2 generic function function 1 ""|r2 f17|r2 gen ret|p sub true|p fresh true true|p nonobj TypeError|p generic function function 1 ""|p f17|p gen ret|r0 f1|r0 f2|r0 f12|r0 f13|r0 args 0 true|r0 c|r1 f1|r1 f2|r1 f12|r1 f13|r1 args 0 true|r1 c|r2 f1|r2 f2|r2 f12|r2 f13|r2 args 0 true|r2 c|p f1|p f2|p f12|p f13|p args 0 true|p c|r0 t4 40|r0 t5 50|r0 th8|r0 nc9 9|r0 none10 10|r1 t4 40|r1 t5 50|r1 th8|r1 nc9 9|r1 none10 10|r2 t4 40|r2 t5 50|r2 th8|r2 nc9 9|r2 none10 10|p t4 40|p t5 50|p th8|p nc9 9|p none10 10|r0 f11|r1 f11|r2 f11|p f11|r0 v1 1|r0 r2 2|r0 v3 3|r0 v6 6|r0 r7 70|r0 v12 12|r0 v13 13|r0 v14 14|r0 c|r1 v1 1|r1 r2 2|r1 v3 3|r1 v6 6|r1 r7 70|r1 v12 12|r1 v13 13|r1 v14 14|r1 c|r2 v1 1|r2 r2 2|r2 v3 3|r2 v6 6|r2 r7 70|r2 v12 12|r2 v13 13|r2 v14 14|r2 c|p v1 1|p r2 2|p v3 3|p v6 6|p r7 70|p v12 12|p v13 13|p v14 14|p c|r0 v8 8|r1 v8 8|r2 v8 8|p v8 8|r0 v11 11|r1 v11 11|r2 v11 11|p v11 11|r0 c|r1 c|r2 c|p c|r0 c|r1 c|r2 c|p c|r0 c|r1 c|r2 c|p c|r0 v15 15|r1 v15 15|r2 v15 15|p v15 15`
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

// TestPromiseFinallyRunsNative counts the calls machine code hands to Go in a loop of finally calls:
// Promise.resolve's and finally's first, which arm their kernels, alone.
func TestPromiseFinallyRunsNative(t *testing.T) {
	const src = `var n = 0, last;
function g() { n++; }
function f(p) { return p.finally(g); }
var p = Promise.resolve(1);
for (var i = 0; i < 50; i++) p = f(p);
p.then(x => { last = x; });`
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpCall {
			n++
		}
	}
	v := drainVM(t, src, true, false)
	ZZBaselineStepHook = nil
	got, err := v.EvalScript(`n + "/" + last`)
	if err != nil {
		t.Fatal(err)
	}
	if s := v.ToString(got); s != "50/1" {
		t.Fatalf("got %s, want 50/1", s)
	}
	if n > 2 {
		t.Fatalf("%d calls handed off, want at most 2", n)
	}
}

// TestPromiseFinallyRunsDrain runs chains of finally reactions on fulfilled promises: one DrainJobs
// call takes every job, the thunks' onFinally calls and the rest of thenFinally among them, tier-2
// code's too. A handler whose hotness counter runs out leaves the drain at its yield exit
// (DrainExited, code YieldExitFlag) for Go to move it up a tier (tier2Yield), and the driver finishes
// the job and drains on: rounds on the driver come first until the tiers settle, at once without a
// second tier, a round or three with ZZ_TIER2's at the second call. Every round's jobs run.
func TestPromiseFinallyRunsDrain(t *testing.T) {
	v := drainVM(t, `var out = 0; function g() { out += 1; } function h() { out += 10; return "x"; }
globalThis.run = function (n) { var p = Promise.resolve(0); for (var i = 0; i < n; i++) p = p.finally(i & 1 ? g : h); p.then(x => { out += 1000 * (x + 1); }); };`, true, false)
	run, err := v.getMember(v.GlobalThis().Ref(), "run")
	if err != nil {
		t.Fatal(err)
	}
	call := func() {
		if _, err := v.Call(run, value.Undefined, []value.Value{value.Number(20)}); err != nil {
			t.Fatal(err)
		}
	}
	tiers := func() [3]uint64 {
		s, _ := v.Tier2Stats()
		return [3]uint64{s.Recording, s.Queued, s.Installed}
	}
	rounds := 0
	for same := 0; same < 2 && rounds < 10; rounds++ {
		before := tiers()
		call()
		if err := v.RunJobs(); err != nil {
			t.Fatal(err)
		}
		if same++; tiers() != before {
			same = 0
		}
	}
	call()
	// A derived promise that is old and unremembered hands its job back for Go to settle.
	if !boundsHold() {
		if err := v.RunJobs(); err != nil {
			t.Fatal(err)
		}
	} else {
		st := jitcore.DrainState{Then: v.protectedThen(), ThenKey: uint64(v.thenKey), FinData: v.finallyDrainData()}
		if r := drainJobsOnce(v, &st); r != jitcore.DrainEmpty {
			t.Fatalf("DrainJobs after %d rounds = %#x (exit code %#x), want an empty queue", rounds, r, st.Code)
		}
	}
	out, err := v.getMember(v.GlobalThis().Ref(), "out")
	if err != nil {
		t.Fatal(err)
	}
	if want := value.Number(float64(1110 * (rounds + 1))); out != want {
		t.Fatalf("out = %v, want %v", v.ToString(out), v.ToString(want))
	}
}
