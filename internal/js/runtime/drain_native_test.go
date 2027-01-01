//go:build amd64 || arm64

package runtime

import (
	"runtime"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

// drainVM runs src on a VM with or without native code, the collector stressed or not.
func drainVM(t *testing.T, src string, native, stress bool, more ...Option) *VM {
	t.Helper()
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatal(err)
	}
	opts := more
	if native {
		opts = append(opts, WithNative())
	}
	m := mem.New(8<<20, 1<<17)
	m.SetGCStress(stress)
	v := New(m, opts...)
	if err := v.LoadProgram(art); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatal(err)
	}
	return v
}

// drainJobsOnce is one DrainJobs call over v's arena with the collector off: a collection asks the
// goroutine to stop, which a loop's back edge answers with a yield exit that hands the job back,
// and the tests that take it assert that one call runs every job.
func drainJobsOnce(v *VM, st *jitcore.DrainState) uint64 {
	runtime.GC()
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	load.NoteGoroutine(v.mem.Bytes())
	return jitcore.DrainJobs(v.mem.Bytes(), st)
}

// TestDrainNativeOrder runs .then reactions of every kind the machine-code drain takes, hands back
// or leaves to Go (a throw, an object or thenable result, host, bound, rest and async handlers,
// pass-throughs, a sloppy and a strict this, a deep chain, a long loop) interleaved with awaits:
// the order is node's.
func TestDrainNativeOrder(t *testing.T) {
	const src = `var log = [];
function sloppyThis() { log.push("sloppy " + (this === globalThis)); return 1; }
var strictThis = function () { "use strict"; log.push("strict " + (this === undefined)); return 2; };
function rest(...a) { log.push("rest " + a.length); return a[0]; }
var bound = function (x) { log.push("bound " + this.k + " " + x); return x; }.bind({k: "b"});
Promise.resolve(1).then(x => { log.push("a1 " + x); return x + 1; }).then(x => { log.push("a2 " + x); throw new Error("boom"); })
  .then(() => log.push("bad")).catch(e => { log.push("a3 " + e.message); return {v: 7}; })
  .then(o => { log.push("a4 " + o.v); return Promise.resolve("p"); }).then(x => log.push("a5 " + x));
Promise.resolve(2).then(sloppyThis).then(strictThis).then(rest).then(bound).then(String).then(x => log.push("b1 " + typeof x + " " + x));
Promise.resolve(3).then().then(undefined, () => {}).then(x => { log.push("c1 " + x); return "s" + x; }).then(x => log.push("c2 " + x));
Promise.reject(new Error("r")).then(x => log.push("bad")).then(undefined, e => { log.push("d1 " + e.message); return undefined; }).then(x => log.push("d2 " + x));
(async () => { log.push("e0"); await null; log.push("e1"); await Promise.resolve().then(() => log.push("e-inner")); log.push("e2"); })();
Promise.resolve(4).then(async x => { log.push("f1 " + x); return x; }).then(x => log.push("f2 " + x));
var thenable = {then(f) { log.push("g-then"); f("g"); }};
Promise.resolve(5).then(() => thenable).then(x => log.push("g1 " + x));
var deep = Promise.resolve(0); for (var i = 0; i < 50; i++) deep = deep.then(x => x + 1); deep.then(x => log.push("h " + x));
Promise.resolve(6).then(x => { var s = 0; for (var j = 0; j < 100000; j++) s += j; return s; }).then(x => log.push("i " + x));
Promise.resolve(7).then(function f(n) { return n > 0 ? f(n - 1) + 1 : 0; }).then(x => log.push("j " + x));
Promise.resolve(8).then(x => [x, "str" + x]).then(a => log.push("k " + a.join(",")));
Promise.resolve(9).then(x => Symbol.for("s" + x)).then(s => log.push("l " + String(s)));
Promise.resolve(10).then(x => 10n).then(b => log.push("m " + b));
var pend; var pp = new Promise(r => { pend = r; });
pp.then(x => log.push("n1 " + x)); pp.then(x => { log.push("n2 " + x); return x; }).then(x => log.push("n3 " + x));
Promise.resolve(11).then(x => { pend(x); log.push("n0"); return null; }).then(x => log.push("o " + x));
`
	const want = "e0|a1 1|sloppy true|e1|f1 4|n0|a2 2|strict true|d1 r|e-inner|g-then|i 4999950000|j 7|k 8,str8|l Symbol(s9)|m 10|n1 11|n2 11|o null|rest 1|c1 3|d2 undefined|e2|g1 g|n3 11|a3 boom|bound b 2|c2 s3|f2 4|a4 7|b1 string 2|a5 p|h 50"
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

// TestDrainNativeRunsChains checks that a chain of plain reactions runs in machine code whole: one
// DrainJobs call empties the queue and settles every derived promise.
func TestDrainNativeRunsChains(t *testing.T) {
	// A forced second tier (ZZ_TIER2) would have the reactions' calls yield to compile them.
	defer SetTier2ForTest("", 0)()
	v := drainVM(t, `var out = -1; globalThis.run = function (n) { var p = Promise.resolve(0); for (var i = 0; i < n; i++) p = p.then(x => x + 1); p.then(x => { out = x; }); };`, true, false)
	run, err := v.getMember(v.GlobalThis().Ref(), "run")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Call(run, value.Undefined, []value.Value{value.Number(100)}); err != nil {
		t.Fatal(err)
	}
	if v.jobHead() == 0 {
		t.Fatal("no job queued")
	}
	var st jitcore.DrainState
	if r := drainJobsOnce(v, &st); r != jitcore.DrainEmpty {
		t.Fatalf("DrainJobs = %#x, want an empty queue", r)
	}
	out, err := v.getMember(v.GlobalThis().Ref(), "out")
	if err != nil {
		t.Fatal(err)
	}
	if out != value.Number(100) {
		t.Fatalf("out = %v, want 100", v.ToString(out))
	}
}

// TestDrainNativeThenables resolves promises with plain promises (pending, fulfilled, rejected
// handled or not), with promises machine code leaves to Go (an own property, a subclass) and with a
// thenable, from executors, async functions and handlers: the PromiseResolveThenableJobs the
// machine-code drain takes keep node's order.
func TestDrainNativeThenables(t *testing.T) {
	const src = `var log = [];
var p1 = Promise.resolve(1);
new Promise(r => r(p1)).then(x => log.push("a " + x));
Promise.resolve().then(() => log.push("b1")).then(() => log.push("b2")).then(() => log.push("b3")).then(() => log.push("b4")).then(() => log.push("b5"));
(async () => p1)().then(x => log.push("c " + x));
var pend; var pp = new Promise(r => { pend = r; });
new Promise(r => r(pp)).then(x => log.push("d " + x));
Promise.resolve().then(() => pend("P"));
var rej = Promise.reject(new Error("e")); rej.catch(() => log.push("e-catch"));
new Promise(r => r(rej)).then(null, e => log.push("e " + e.message));
var rej2 = Promise.reject(new Error("u"));
new Promise(r => r(rej2)).then(null, e => log.push("f " + e.message));
var sub = Promise.resolve(2); sub.foo = 1;
new Promise(r => r(sub)).then(x => log.push("g " + x));
class MyP extends Promise {}
new Promise(r => r(MyP.resolve(3))).then(x => log.push("h " + x));
Promise.resolve(4).then(x => Promise.resolve(x + 1)).then(x => log.push("i " + x));
var thenable = {then(f) { log.push("j-then"); f("j"); }};
new Promise(r => r(thenable)).then(x => log.push("j " + x));
var deepP = Promise.resolve(0); for (var i = 0; i < 20; i++) deepP = deepP.then(x => Promise.resolve(x + 1)); deepP.then(x => log.push("k " + x));
var pend2; var pp2 = new Promise(r => { pend2 = r; });
var waiters = [1, 2, 3].map(n => new Promise(r => r(pp2)).then(x => log.push("l" + n + " " + x)));
Promise.resolve().then(() => 0).then(() => pend2("Q"));
new Promise(r => r(Promise.reject(7))).catch(x => log.push("m " + x));
`
	const want = "b1|e-catch|j-then|b2|j j|a 1|b3|c 1|d P|e e|f u|g 2|h 3|m 7|b4|i 5|l1 Q|l2 Q|l3 Q|b5|k 20"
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

// TestDrainNativeRunsThenables checks that PromiseResolveThenableJobs of plain promises and react
// to reactions with nothing to do run in machine code: one DrainJobs call empties the queue.
func TestDrainNativeRunsThenables(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	v := drainVM(t, `var out = 0; globalThis.run = function (n) { for (var i = 1; i <= n; i++) new Promise(r => r(Promise.resolve(i))).then(x => { out += x; }); var pend; var p = new Promise(r => { pend = r; }); new Promise(r => r(p)).then(x => { out += x; }); pend(1000); };`, true, false)
	// fulfilled, onRejected and obj are held raw across the scripts that follow, until the reactions
	// root them.
	v.HoldCollection()
	fulfilled, err := v.EvalScript(`Promise.resolve(1)`)
	if err != nil {
		t.Fatal(err)
	}
	onRejected, err := v.EvalScript(`(function () { out = -1; })`)
	if err != nil {
		t.Fatal(err)
	}
	obj, err := v.EvalScript(`({})`)
	if err != nil {
		t.Fatal(err)
	}
	run, err := v.getMember(v.GlobalThis().Ref(), "run")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Call(run, value.Undefined, []value.Value{value.Number(50)}); err != nil {
		t.Fatal(err)
	}
	for _, bound := range [][]value.Value{nil, {obj}, {obj, obj}} {
		if ok, err := v.PromiseReact(fulfilled, value.Undefined, onRejected, bound); !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	v.ReleaseCollection()
	var st jitcore.DrainState
	if r := drainJobsOnce(v, &st); r != jitcore.DrainEmpty {
		t.Fatalf("DrainJobs = %#x, want an empty queue", r)
	}
	out, err := v.getMember(v.GlobalThis().Ref(), "out")
	if err != nil {
		t.Fatal(err)
	}
	if out != value.Number(50*51/2+1000) {
		t.Fatalf("out = %v, want %d", v.ToString(out), 50*51/2+1000)
	}
}

// TestDrainNativeResolvers passes promise resolving functions to then as handlers: resolve and reject
// of pending, settled and already resolved promises, with primitives, strings, objects and promises,
// handled and unhandled rejections, a chain of them: the jobs the machine-code drain runs keep node's
// order.
func TestDrainNativeResolvers(t *testing.T) {
	const src = `var log = [];
function defer() { var d = {}; d.p = new Promise((res, rej) => { d.res = res; d.rej = rej; }); return d; }
var d1 = defer(); Promise.resolve(1).then(d1.res, d1.rej); d1.p.then(x => log.push("a " + x));
var d2 = defer(); Promise.reject(new Error("r2")).then(d2.res, d2.rej); d2.p.then(null, e => log.push("b " + e.message));
var d3 = defer(); d3.res("first"); Promise.resolve(3).then(d3.res); d3.p.then(x => log.push("c " + x));
var d4 = defer(); Promise.resolve("s4").then(d4.res); Promise.resolve("t4").then(d4.res); d4.p.then(x => log.push("d " + x));
var d5 = defer(); Promise.resolve({v: 5}).then(d5.res); d5.p.then(x => log.push("e " + x.v));
var d6 = defer(); Promise.resolve(Promise.resolve(6)).then(d6.res); d6.p.then(x => log.push("e6 " + x));
var d7 = defer(); var unh = Promise.reject(new Error("u7")); unh.then(d7.res, d7.rej);
Promise.resolve().then(() => Promise.resolve().then(() => d7.p.catch(e => log.push("f " + e.message))));
var d8 = defer(); var pend; new Promise(r => pend = r).then(d8.res); d8.p.then(x => log.push("g " + x)); Promise.resolve().then(() => pend(8));
var d9 = defer(); Promise.resolve(9).then(d9.res); d9.p.then(x => log.push("h1 " + x)); d9.p.then(x => log.push("h2 " + x));
var d10 = defer(); d10.rej(new Error("early")); d10.p.catch(e => log.push("i " + e.message)); Promise.resolve(10).then(d10.res);
var chain = defer(); var cur = chain; for (var i = 0; i < 10; i++) { var nx = defer(); cur.p.then(nx.res); cur = nx; } cur.p.then(x => log.push("j " + x)); chain.res(100);
Promise.resolve().then(() => log.push("k1")).then(() => log.push("k2")).then(() => log.push("k3")).then(() => log.push("k4"));
var d11 = defer(); Promise.resolve(11).then(d11.res).then(x => log.push("l " + x));
var d12 = defer(); Promise.resolve("str").then(d12.res); d12.p.then(x => log.push("m " + x));
var d13 = defer(); d13.p.then(x => log.push("n " + x)); Promise.reject(13).then(null, d13.res);
var d14 = defer(); d14.p.catch(x => log.push("o " + x)); Promise.reject(14).then(null, d14.rej);
`
	const want = "c first|i early|k1|a 1|b r2|d s4|e 5|e6 6|h1 9|h2 9|k2|l undefined|m str|n 13|o 14|f u7|g 8|k3|k4|j 100"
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

// TestDrainNativeResolverObjects calls resolve functions as handlers with objects: plain objects and
// arrays, a plain promise (pending or not) and a thenable a rejection carries, the promise itself, an
// already resolved function, and a then whose derived promise has a reaction: node's order.
func TestDrainNativeResolverObjects(t *testing.T) {
	const src = `var log = [];
function defer() { var d = {}; d.p = new Promise((res, rej) => { d.res = res; d.rej = rej; }); return d; }
var a = defer(); Promise.resolve({v: 1}).then(a.res); a.p.then(x => log.push("a " + x.v));
var c = defer(); Promise.reject(Promise.resolve(3)).then(null, c.res); c.p.then(x => log.push("c " + x));
var d = defer(); Promise.reject({then(f) { log.push("d-then"); f(4); }}).then(null, d.res); d.p.then(x => log.push("d " + x));
var e = defer(); var chained = Promise.resolve({v: 5}).then(e.res); chained.then(x => log.push("e-derived " + x)); e.p.then(x => log.push("e " + x.v));
var f = defer(); Promise.resolve([6]).then(f.res); f.p.then(x => log.push("f " + x[0]));
var g = defer(); g.res(0); Promise.resolve({v: 7}).then(g.res); g.p.then(x => log.push("g " + x));
var h = defer(); Promise.reject(h.p).then(null, h.res); h.p.then(null, err => log.push("h " + err.constructor.name));
var k = defer(); var pend; var pp = new Promise(r => { pend = r; }); Promise.reject(pp).then(null, k.res); k.p.then(x => log.push("k " + x)); Promise.resolve().then(() => pend(8));
Promise.resolve().then(() => log.push("t1")).then(() => log.push("t2")).then(() => log.push("t3")).then(() => log.push("t4")).then(() => log.push("t5"));
`
	const want = "g 0|t1|a 1|d-then|e 5|e-derived undefined|f 6|h TypeError|t2|d 4|t3|c 3|k 8|t4|t5"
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

// TestDrainNativeRunsResolvers checks that reactions whose handlers are promise resolving functions
// run in machine code: one DrainJobs call empties the queue of a chain of them.
func TestDrainNativeRunsResolvers(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	v := drainVM(t, `var out = 0, rout = 0; globalThis.run = function (n) { function defer() { var d = {}; d.p = new Promise((res, rej) => { d.res = res; d.rej = rej; }); return d; } var first = defer(), cur = first; for (var i = 0; i < n; i++) { var nx = defer(); cur.p.then(nx.res, nx.rej); cur = nx; } cur.p.then(x => { out = x + rout; }); var o = defer(); Promise.resolve({v: 1}).then(o.res); o.p.then(x => { rout += x.v - 1; }); var r = defer(); Promise.reject(1).then(null, r.rej); r.p.then(null, x => { rout = x; }); first.res(n); };`, true, false)
	run, err := v.getMember(v.GlobalThis().Ref(), "run")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Call(run, value.Undefined, []value.Value{value.Number(100)}); err != nil {
		t.Fatal(err)
	}
	st := jitcore.DrainState{Then: v.protectedThen(), ThenKey: uint64(v.thenKey)}
	if r := drainJobsOnce(v, &st); r != jitcore.DrainEmpty {
		if boundsHold() {
			t.Fatalf("DrainJobs = %#x, want an empty queue", r)
		}
		if err := v.RunJobs(); err != nil {
			t.Fatal(err)
		}
	}
	out, err := v.getMember(v.GlobalThis().Ref(), "out")
	if err != nil {
		t.Fatal(err)
	}
	if out != value.Number(101) {
		t.Fatalf("out = %v, want 101", v.ToString(out))
	}
}

// TestDrainNativeAdopt resolves derived promises with objects: plain promises a handler returns or a
// pass-through carries, one resolving to itself, one with an own property, a rejected one, objects,
// arrays and thenables: the adoptions the machine-code drain queues keep node's order.
func TestDrainNativeAdopt(t *testing.T) {
	const src = `var log = [];
var self = Promise.resolve(1).then(() => self);
self.catch(e => log.push("self " + e.constructor.name));
var p = Promise.resolve(2); var q = p.then(x => p); q.then(x => log.push("q " + x));
Promise.resolve(3).then(() => Promise.resolve(4)).then(x => log.push("r " + x));
var pend; var pp = new Promise(r => { pend = r; });
Promise.resolve().then(() => pp).then(x => log.push("pp " + x));
Promise.resolve().then(() => 0).then(() => 0).then(() => pend(5));
Promise.resolve(6).then().then(x => log.push("pass " + x));
Promise.resolve().then(() => Promise.reject(8)).catch(x => log.push("rej " + x));
var o = Promise.resolve(9); o.extra = 1; Promise.resolve().then(() => o).then(x => log.push("own " + x));
Promise.resolve({a: 1}).then().then(x => log.push("obj " + x.a));
Promise.resolve([2]).then(x => x).then(x => log.push("arr " + x[0]));
var thenable = {then(f) { log.push("t-then"); f(13); }};
Promise.resolve(thenable).then().then(x => log.push("t " + x));
Promise.resolve().then(() => thenable).then(x => log.push("t2 " + x));
var deep = Promise.resolve(0); for (var i = 0; i < 10; i++) deep = deep.then(x => Promise.resolve(x + 1)); deep.then(x => log.push("deep " + x));
Promise.resolve(14).then(x => { var s = Promise.resolve(x); s.then(y => log.push("inner " + y)); return s; }).then(x => log.push("outer " + x));
`
	const want = "t-then|self TypeError|pass 6|obj 1|arr 2|t-then|inner 14|t 13|t2 13|q 2|r 4|rej 8|own 9|outer 14|pp 5|deep 10"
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

// TestDrainNativeRunsAdoptions checks that handlers returning plain promises run in machine code
// whole: one DrainJobs call empties the queue of a chain of them.
func TestDrainNativeRunsAdoptions(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	v := drainVM(t, `var out = -1; globalThis.run = function (n) { var p = Promise.resolve(0); for (var i = 0; i < n; i++) p = p.then(x => Promise.resolve(x + 1)); p.then(x => { out = x; }); };`, true, false)
	run, err := v.getMember(v.GlobalThis().Ref(), "run")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Call(run, value.Undefined, []value.Value{value.Number(50)}); err != nil {
		t.Fatal(err)
	}
	st := jitcore.DrainState{Then: v.protectedThen(), ThenKey: uint64(v.thenKey)}
	if r := drainJobsOnce(v, &st); r != jitcore.DrainEmpty {
		t.Fatalf("DrainJobs = %#x, want an empty queue", r)
	}
	out, err := v.getMember(v.GlobalThis().Ref(), "out")
	if err != nil {
		t.Fatal(err)
	}
	if out != value.Number(50) {
		t.Fatalf("out = %v, want 50", v.ToString(out))
	}
}

// TestDrainNativeThenLookup resolves derived promises with objects whose then the machine-code drain
// looks up: plain objects, one of 20 properties, a class instance, an array, a null-prototype object,
// a non-callable and a getter then, a then on the prototype, exotic objects, a chain of objects, and
// then on Object.prototype added and removed: node's results and order.
func TestDrainNativeThenLookup(t *testing.T) {
	const src = `var log = [];
function big() { var o = {}; for (var i = 0; i < 20; i++) o["k" + i] = i; return o; }
class C { constructor(v) { this.v = v; } m() {} }
Promise.resolve(1).then(x => ({v: x})).then(o => log.push("a " + o.v));
Promise.resolve(2).then(x => big()).then(o => log.push("b " + o.k19));
Promise.resolve(3).then(x => new C(x)).then(o => log.push("c " + o.v));
Promise.resolve(4).then(x => [x, x]).then(a => log.push("d " + a.length));
Promise.resolve(5).then(x => Object.create(null)).then(o => log.push("e " + typeof o));
Promise.resolve(6).then(x => ({then: 7})).then(o => log.push("f " + o.then));
Promise.resolve(8).then(x => ({get then() { log.push("g-get"); return undefined; }})).then(o => log.push("g " + typeof o));
var withProtoThen = Object.create({then(f) { log.push("h-then"); f(9); }});
Promise.resolve().then(() => withProtoThen).then(x => log.push("h " + x));
var oo = {v: 10}; for (var j = 0; j < 3; j++) Promise.resolve().then(() => oo).then(o => log.push("i " + o.v));
Promise.resolve(11).then(x => new Map([[1, x]])).then(m => log.push("j " + m.get(1)));
Promise.resolve(12).then(x => new Date(0)).then(d => log.push("k " + d.getTime()));
var deep = Promise.resolve({n: 0}); for (var k = 0; k < 10; k++) deep = deep.then(o => ({n: o.n + 1})); deep.then(o => log.push("l " + o.n));
Promise.resolve(13).then(x => { Object.prototype.then = function (f) { log.push("m-then"); delete Object.prototype.then; f(14); }; return {}; }).then(x => log.push("m " + x));
Promise.resolve(15).then(x => ({v: x})).then(o => log.push("n " + o.v));
Promise.resolve({p: 16}).then().then(o => log.push("o " + o.p));
`
	const want = "g-get|a 1|b 19|c 3|d 2|e object|f 7|g object|h-then|i 10|i 10|i 10|j 11|k 0|m-then|m-then|m-then|h 9|m-then|m 14|n undefined|o undefined|l NaN"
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

// TestDrainNativeRunsObjects checks that handlers returning objects with no then run in machine code
// whole: one DrainJobs call empties the queue of a chain of them.
func TestDrainNativeRunsObjects(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	v := drainVM(t, `var out = -1; globalThis.run = function (n) { var p = Promise.resolve({n: 0}); for (let i = 0; i < n; i++) p = p.then(i % 2 ? (o => ({n: o[0] + 1, a: 1, b: 2})) : (o => [o.n + 1])); p.then(o => { out = o.n; }); };`, true, false)
	run, err := v.getMember(v.GlobalThis().Ref(), "run")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Call(run, value.Undefined, []value.Value{value.Number(30)}); err != nil {
		t.Fatal(err)
	}
	st := jitcore.DrainState{Then: v.protectedThen(), ThenKey: uint64(v.thenKey)}
	if r := drainJobsOnce(v, &st); r != jitcore.DrainEmpty {
		t.Fatalf("DrainJobs = %#x, want an empty queue", r)
	}
	out, err := v.getMember(v.GlobalThis().Ref(), "out")
	if err != nil {
		t.Fatal(err)
	}
	if out != value.Number(30) {
		t.Fatalf("out = %v, want 30", v.ToString(out))
	}
}

// TestDrainNativeRejections passes rejections through .then reactions with no rejection handler:
// to handled derived promises (single, several reactions, a chain), an unhandled one handled later,
// with errors, primitives and objects: node's order.
func TestDrainNativeRejections(t *testing.T) {
	const src = `var log = [];
Promise.reject(new Error("a")).then(x => log.push("bad")).catch(e => log.push("a " + e.message));
Promise.reject(1).then(f => 0).then(f => 0).then(f => 0).catch(e => log.push("b " + e));
var p = Promise.reject("c"); var q = p.then(); q.then(null, e => log.push("c1 " + e)); q.then(null, e => log.push("c2 " + e));
var r = Promise.reject("d").then(x => x); Promise.resolve().then(() => r.catch(e => log.push("d " + e)));
Promise.resolve().then(() => log.push("t1")).then(() => log.push("t2")).then(() => log.push("t3")).then(() => log.push("t4"));
var s = Promise.reject({o: 1}).then(); s.catch(e => log.push("s " + e.o));
var deep = Promise.reject(0); for (var i = 0; i < 10; i++) deep = deep.then(x => x); deep.catch(e => log.push("deep " + e));
var u = Promise.reject("u").then(x => x); u.then(null, e => log.push("u " + e)).then(() => log.push("u2"));
`
	const want = "t1|a a|c1 c|c2 c|d d|t2|s 1|u u|t3|u2|b 1|t4|deep 0"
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

// TestDrainNativeRunsRejections checks that rejections passing through a chain of handled derived
// promises run in machine code: one DrainJobs call empties the queue.
func TestDrainNativeRunsRejections(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	v := drainVM(t, `var out = -1; globalThis.run = function (n) { var p = Promise.reject(n); for (var i = 0; i < n; i++) p = p.then(x => x + 1); p.then(null, e => { out = e; }); };`, true, false)
	run, err := v.getMember(v.GlobalThis().Ref(), "run")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Call(run, value.Undefined, []value.Value{value.Number(40)}); err != nil {
		t.Fatal(err)
	}
	var st jitcore.DrainState
	if r := drainJobsOnce(v, &st); r != jitcore.DrainEmpty {
		t.Fatalf("DrainJobs = %#x, want an empty queue", r)
	}
	out, err := v.getMember(v.GlobalThis().Ref(), "out")
	if err != nil {
		t.Fatal(err)
	}
	if out != value.Number(40) {
		t.Fatalf("out = %v, want 40", v.ToString(out))
	}
}

// TestDrainNativeRunsOtherRealmResolvers checks that the resolve functions of another realm run in
// machine code too: one DrainJobs call runs a chain of them, made in a second realm, as handlers of
// that realm's promises.
func TestDrainNativeRunsOtherRealmResolvers(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	v := drainVM(t, ``, true, false)
	g2, err := v.CreateRealm()
	if err != nil {
		t.Fatal(err)
	}
	if err := v.setMember(v.GlobalThis().Ref(), "other", g2); err != nil {
		t.Fatal(err)
	}
	run, err := v.EvalScript(`(function (n) { var mk = other.eval("(function () { var d = {}; d.p = new Promise((res, rej) => { d.res = res; d.rej = rej; }); return d; })"); var first = mk(), cur = first; for (var i = 0; i < n; i++) { var nx = mk(); cur.p.then(nx.res, nx.rej); cur = nx; } first.res(n); return cur.p; })`)
	if err != nil {
		t.Fatal(err)
	}
	last, err := v.Call(run, value.Undefined, []value.Value{value.Number(20)})
	if err != nil {
		t.Fatal(err)
	}
	st := jitcore.DrainState{Then: v.protectedThen(), ThenKey: uint64(v.thenKey)}
	if r := drainJobsOnce(v, &st); r != jitcore.DrainEmpty {
		t.Fatalf("DrainJobs = %#x, want an empty queue", r)
	}
	c := v.promiseCellOf(last)
	if v.readU32(c, value.PromStateOff) != value.PromiseFulfilled || v.readCellValue(c, value.PromResultOff) != value.Number(20) {
		t.Fatalf("the last promise is not fulfilled with 20")
	}
}

// TestDrainNativeFinally runs Promise.prototype.finally's value thunks (a primitive, an object, an
// array, a string passed on; throwers and a throwing onFinally left to Go; a chain): node's order.
func TestDrainNativeFinally(t *testing.T) {
	const src = `var log = [];
Promise.resolve(1).finally(() => log.push("f1")).then(x => log.push("a " + x));
Promise.resolve({v: 2}).finally(() => log.push("f2")).then(x => log.push("b " + x.v));
Promise.reject(3).finally(() => log.push("f3")).catch(x => log.push("c " + x));
Promise.resolve("s").finally(() => 99).then(x => log.push("d " + x));
Promise.resolve(4).finally(() => Promise.resolve(5)).then(x => log.push("e " + x));
Promise.resolve(6).finally(() => { throw 7; }).catch(x => log.push("g " + x));
var p = Promise.resolve(8); var chain = p; for (var i = 0; i < 5; i++) chain = chain.finally(() => log.push("h" + i)); chain.then(x => log.push("h " + x));
Promise.resolve([9]).finally(() => {}).then(x => log.push("k " + x[0]));
Promise.resolve().then(() => log.push("t1")).then(() => log.push("t2")).then(() => log.push("t3")).then(() => log.push("t4")).then(() => log.push("t5"));
`
	const want = "f1|f2|f3|h5|t1|g 7|t2|t3|a 1|b 2|c 3|d s|e 4|h5|k 9|t4|t5|h5|h5|h5|h 8"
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

// TestDrainNativeRunsReactDerived reacts to fulfilled promises with no fulfillment handler while
// promise hooks are on, which gives each reaction a derived promise, and drains once they are off:
// one DrainJobs call fulfills every derived promise with its source's value.
func TestDrainNativeRunsReactDerived(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	v := drainVM(t, `globalThis.hook = function () {}; globalThis.ps = [Promise.resolve(1), Promise.resolve("two"), Promise.resolve({v: 3})];`, true, false)
	hook, err := v.getMember(v.GlobalThis().Ref(), "hook")
	if err != nil {
		t.Fatal(err)
	}
	ps, err := v.getMember(v.GlobalThis().Ref(), "ps")
	if err != nil {
		t.Fatal(err)
	}
	onRejected, err := v.EvalScript(`(function () {})`)
	if err != nil {
		t.Fatal(err)
	}
	v.SetPromiseHooks(hook, value.Undefined, value.Undefined, value.Undefined)
	var srcs []value.Value
	for i := uint32(0); i < 3; i++ {
		p := v.elemAt(v.arrayElements(ps.Ref()), i)
		srcs = append(srcs, p)
		if ok, err := v.PromiseReact(p, value.Undefined, onRejected, nil); !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	v.SetPromiseHooks(value.Undefined, value.Undefined, value.Undefined, value.Undefined)
	var derived []uint32
	for r := v.jobHead(); r != 0; r = v.readU32(r, value.ReactNextOff) {
		derived = append(derived, v.readU32(r, value.ReactDerivedOff))
	}
	if len(derived) != 3 || derived[0] == 0 {
		t.Fatalf("derived promises %v, want three", derived)
	}
	st := jitcore.DrainState{Then: v.protectedThen(), ThenKey: uint64(v.thenKey)}
	if r := drainJobsOnce(v, &st); r != jitcore.DrainEmpty {
		t.Fatalf("DrainJobs = %#x, want an empty queue", r)
	}
	for i, d := range derived {
		want := v.readCellValue(v.promiseCellOf(srcs[i]), value.PromResultOff)
		if v.readU32(d, value.PromStateOff) != value.PromiseFulfilled || v.readCellValue(d, value.PromResultOff) != want {
			t.Fatalf("derived %d not fulfilled with its source's value", i)
		}
	}
}

// TestDrainNativeHooksTurnedOn turns promise hooks on from a handler the machine-code drain entered:
// the jobs after it run with the hooks, as on the bytecode tier.
func TestDrainNativeHooksTurnedOn(t *testing.T) {
	const src = `var log = []; function before() { log.push("before"); }
Promise.resolve(1).then(x => { log.push("a" + x); enable(); return x + 1; }).then(x => log.push("b" + x)).then(() => log.push("c"));
Promise.resolve(5).then(x => log.push("d" + x)).then(() => log.push("e"));`
	var logs [2]string
	for i, native := range []bool{false, true} {
		prog, err := parser.Parse("test.js", src)
		if err != nil {
			t.Fatal(err)
		}
		art, err := compiler.Compile(prog)
		if err != nil {
			t.Fatal(err)
		}
		var opts []Option
		if native {
			opts = append(opts, WithNative())
		}
		v := New(mem.New(8<<20, 1<<17), opts...)
		if err := v.LoadProgram(art); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		enable, err := v.DefineHostFunc(func(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
			before, err := vm.getMember(vm.GlobalThis().Ref(), "before")
			if err != nil {
				return value.Undefined, err
			}
			vm.SetPromiseHooks(value.Undefined, before, value.Undefined, value.Undefined)
			return value.Undefined, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := v.DefineGlobal("enable", enable); err != nil {
			t.Fatal(err)
		}
		if _, err := v.Run(); err != nil {
			t.Fatal(err)
		}
		got, err := v.EvalScript(`log.join("|")`)
		if err != nil {
			t.Fatal(err)
		}
		logs[i] = v.ToString(got)
	}
	if logs[0] != logs[1] {
		t.Fatalf("native drain:\n got %s\nwant %s", logs[1], logs[0])
	}
	if !strings.Contains(logs[1], "a1|before") {
		t.Fatalf("no hook ran after it was turned on: %s", logs[1])
	}
}

// RunJobs over reactions and async bodies that machine code runs makes no Go allocation: each depth
// of native drains reuses the DrainState its last drain used (drainState), which the collector reads
// only while the drain runs (vm.drains), the roots RunJobs holds are released by mark, not by a
// closure (holdRoots), and drainAfterMain makes errors.As's target only for an error.
//
// Ablate: make drainState return new(jitcore.DrainState), holdRoots return a closure again, or the
// target unconditional; each step allocates once more.
func TestDrainNativeReusesState(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	v := drainVM(t, `var out = 0; async function g(x) { await null; out += x; } globalThis.run = function () { for (var i = 1; i <= 3; i++) { Promise.resolve(i).then(x => { out += x; }); g(i); } };`, true, false)
	run, err := v.getMember(v.GlobalThis().Ref(), "run")
	if err != nil {
		t.Fatal(err)
	}
	step := func() {
		if _, err := v.Call(run, value.Undefined, nil); err != nil {
			t.Fatal(err)
		}
		if err := v.RunJobs(); err != nil {
			t.Fatal(err)
		}
	}
	step()
	if allocs := testing.AllocsPerRun(50, step); allocs != 0 && boundsHold() {
		t.Errorf("a step allocated %v times, want 0", allocs)
	}
	if len(v.drainStates) != 1 || v.drainDepth != 0 {
		t.Errorf("%d drain states, depth %d; want 1 at depth 0", len(v.drainStates), v.drainDepth)
	}
	out, err := v.getMember(v.GlobalThis().Ref(), "out")
	if err != nil {
		t.Fatal(err)
	}
	if want := value.Number(52 * 12); out != want {
		t.Fatalf("out = %v, want %v", v.ToString(out), v.ToString(want))
	}
}
