//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestPromiseCtorNative constructs promises whose executors resolve, reject, throw (before and after
// resolving, deep in a callee, in a host function, inside their own try, out of a for-of whose
// iterator is closed), return objects, resolve with thenables and promises, keep their resolving
// functions for later, run sloppy, strict, with arguments, a rest parameter, async and bound, nest,
// and subclass Promise: results and job order are node's, on both tiers and under GC stress.
func TestPromiseCtorNative(t *testing.T) {
	const src = `var log = [];
function thrower(x) { throw new Error("deep " + x); }
function run(tag) {
  new Promise(r => r(1)).then(x => log.push(tag + " sync " + x));
  new Promise(() => { throw new Error("t"); }).catch(e => log.push(tag + " throw " + e.message));
  new Promise((r) => { r(1); throw 2; }).then(x => log.push(tag + " after " + x), e => log.push(tag + " bad " + e));
  new Promise((r, j) => { r(1); r(2); j(3); }).then(x => log.push(tag + " double " + x));
  new Promise((r, j) => { j(4); r(5); }).catch(x => log.push(tag + " rej " + x));
  new Promise(r => r({then(f) { log.push(tag + " thenable-then"); f(7); }})).then(x => log.push(tag + " thenable " + x));
  new Promise(r => r(Promise.resolve(8))).then(x => log.push(tag + " prom " + x));
  var o = new Promise(function (r) { r(9); return {x: 1}; });
  log.push(tag + " retobj " + (o instanceof Promise) + " " + (o.x === undefined));
  var f = new Promise(function (r) { r(10); return function () {}; });
  log.push(tag + " retfn " + (f instanceof Promise));
  try { new Promise(() => { throw 11; }).catch(e => log.push(tag + " caught " + e)); } catch (e) { log.push(tag + " leaked " + e); }
  new Promise((r) => { try { throw 12; } catch (e) { r(e); } }).then(x => log.push(tag + " inner " + x));
  new Promise(() => thrower(tag)).catch(e => log.push(tag + " " + e.message));
  new Promise(() => JSON.parse("{")).catch(e => log.push(tag + " host " + e.name));
  var res, rej;
  var p = new Promise((a, b) => { res = a; rej = b; });
  log.push(tag + " fns " + res.length + " " + JSON.stringify(res.name) + " " + (res !== rej) + " " + (Object.getPrototypeOf(res) === Function.prototype) + " " + Object.getOwnPropertyNames(res).join() + " " + res.hasOwnProperty("prototype"));
  try { new res(); } catch (e) { log.push(tag + " newres " + e.constructor.name); }
  p.then(x => log.push(tag + " later " + x));
  res(13); rej(14); res(15);
  new Promise(function () { log.push(tag + " sloppy " + (this === globalThis)); });
  new Promise(function () { "use strict"; log.push(tag + " strict " + (this === undefined)); });
  new Promise(function () { log.push(tag + " args " + arguments.length); });
  new Promise((...a) => log.push(tag + " rest " + a.length));
  new Promise(() => { new Promise(() => { throw 16; }).catch(e => log.push(tag + " nested " + e)); log.push(tag + " outer"); });
  var it = {[Symbol.iterator]() { var i = 0; return {next() { return {value: i++, done: false}; }, return() { log.push(tag + " closed"); return {}; }}; }};
  new Promise(() => { for (const x of it) { if (x === 2) throw 17; } }).catch(e => log.push(tag + " forof " + e));
  new Promise(() => { [1, 2, 3].forEach(x => { if (x === 2) throw 18; }); }).catch(e => log.push(tag + " foreach " + e));
  new Promise(async (r) => { await 0; r(19); }).then(x => log.push(tag + " async " + x));
  class Sub extends Promise {}
  var s = new Sub(r => r(20));
  log.push(tag + " sub " + (s instanceof Sub) + " " + (s.then(() => {}) instanceof Sub));
  s.then(x => log.push(tag + " subv " + x));
  try { Promise(() => {}); } catch (e) { log.push(tag + " nonew " + e.constructor.name); }
  try { new Promise(1); } catch (e) { log.push(tag + " nonfn " + e.constructor.name); }
  new Promise(r => r()).then(x => log.push(tag + " undef " + x));
  var b = function (r) { r(this.k); }.bind({k: 21});
  new Promise(b).then(x => log.push(tag + " bound " + x));
  new Promise(r => r(22)).finally(() => log.push(tag + " fin")).then(x => log.push(tag + " finv " + x));
  for (var i = 0; i < 40; i++) new Promise(r => r(i));
}
for (var k = 0; k < 3; k++) run("r" + k);
`
	const want = "r0 retobj true true|r0 retfn true|r0 fns 1 \"\" true true length,name false|r0 newres TypeError|r0 sloppy true|r0 strict true|r0 args 2|r0 rest 2|r0 outer|r0 closed|r0 sub true true|r0 nonew TypeError|r0 nonfn TypeError|r1 retobj true true|r1 retfn true|r1 fns 1 \"\" true true length,name false|r1 newres TypeError|r1 sloppy true|r1 strict true|r1 args 2|r1 rest 2|r1 outer|r1 closed|r1 sub true true|r1 nonew TypeError|r1 nonfn TypeError|r2 retobj true true|r2 retfn true|r2 fns 1 \"\" true true length,name false|r2 newres TypeError|r2 sloppy true|r2 strict true|r2 args 2|r2 rest 2|r2 outer|r2 closed|r2 sub true true|r2 nonew TypeError|r2 nonfn TypeError|r0 sync 1|r0 throw t|r0 after 1|r0 double 1|r0 rej 4|r0 thenable-then|r0 caught 11|r0 inner 12|r0 deep r0|r0 host SyntaxError|r0 later 13|r0 nested 16|r0 forof 17|r0 foreach 18|r0 subv 20|r0 undef undefined|r0 bound 21|r0 fin|r1 sync 1|r1 throw t|r1 after 1|r1 double 1|r1 rej 4|r1 thenable-then|r1 caught 11|r1 inner 12|r1 deep r1|r1 host SyntaxError|r1 later 13|r1 nested 16|r1 forof 17|r1 foreach 18|r1 subv 20|r1 undef undefined|r1 bound 21|r1 fin|r2 sync 1|r2 throw t|r2 after 1|r2 double 1|r2 rej 4|r2 thenable-then|r2 caught 11|r2 inner 12|r2 deep r2|r2 host SyntaxError|r2 later 13|r2 nested 16|r2 forof 17|r2 foreach 18|r2 subv 20|r2 undef undefined|r2 bound 21|r2 fin|r0 thenable 7|r0 async 19|r1 thenable 7|r1 async 19|r2 thenable 7|r2 async 19|r0 prom 8|r1 prom 8|r2 prom 8|r0 finv 22|r1 finv 22|r2 finv 22"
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

// TestPromiseCtorRunsNative counts the constructs of %Promise% that machine code hands to Go: the
// first, which arms the kernel, alone.
func TestPromiseCtorRunsNative(t *testing.T) {
	const src = `var n = 0, last;
function f(i) { last = new Promise(r => r(i)); return new Promise((r, j) => { if (i & 1) j(i); else r(i); }); }
for (var i = 0; i < 50; i++) f(i).then(x => { n += x; }, e => { n -= e; });
last.then(x => { n += 1000 * x; });`
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpConstruct {
			n++
		}
	}
	v := drainVM(t, src, true, false)
	ZZBaselineStepHook = nil
	got, err := v.EvalScript(`n`)
	if err != nil {
		t.Fatal(err)
	}
	if s := v.ToString(got); s != "48975" {
		t.Fatalf("n = %s, want 48975", s)
	}
	if n > 1 && boundsHold() {
		t.Fatalf("%d Promise constructs handed off, want at most 1", n)
	}
}

// TestPromiseCtorTier2 constructs promises from a function the second tiers compile (docs/74), its
// executors resolving, returning objects and throwing: the construct's landing and the executor catch
// in second-tier code, whose installs it checks.
func TestPromiseCtorTier2(t *testing.T) {
	const src = `var ok = 0, bad = 0, objs = 0;
function mk(i) {
  var p = new Promise((r, j) => { if (i % 3 === 0) throw i; if (i % 3 === 1) { r(i); return {i}; } j(i); });
  if (p instanceof Promise) objs++;
  p.then(x => { ok += x; }, e => { bad += e; });
  return p;
}
for (var i = 0; i < 60; i++) mk(i);`
	for _, name := range []string{"relink", "a", "b"} {
		restore := SetTier2ForTest(name, 3)
		v := drainVM(t, src, true, false)
		restore()
		got, err := v.EvalScript(`ok + "/" + bad + "/" + objs`)
		if err != nil {
			t.Fatal(err)
		}
		if s := v.ToString(got); s != "590/1180/60" {
			t.Errorf("%s: got %s, want 590/1180/60", name, s)
		}
		if st, ok := v.Tier2Stats(); !ok || st.Installed == 0 {
			t.Errorf("%s: no second-tier install (%+v)", name, st)
		}
	}
}

// TestPromiseCtorRealms constructs promises of another realm from this one and the other way round,
// with executors of either realm, resolves one realm's promises with the other's, and calls each
// realm's finally on the other's promises: node's results and order (node's vm contexts), on both
// tiers. Machine code takes what is of the running realm and hands the rest off.
func TestPromiseCtorRealms(t *testing.T) {
	const src = `var log = [];
var bmk = other.eval("(function (log, tag) { var ps = []; ps.push(new Promise(r => r(tag + ' b1'))); ps.push(new Promise(() => { throw tag + ' b2'; })); ps.push(Promise.resolve(tag + ' b3').finally(() => log.push(tag + ' bfin'))); ps.push(new Promise(r => r(Promise.resolve(tag + ' b4')))); return ps; })");
var OP = other.eval("Promise"), oex = other.eval("(function (r) { r('oex'); })"), othrow = other.eval("(function () { throw 'othrow'; })");
function run(tag) {
  bmk(log, tag).forEach(p => p.then(x => log.push('ok ' + x), e => log.push('err ' + e)));
  var a = new OP(r => r(tag + ' a1'));
  log.push(tag + ' a1 realm ' + (a instanceof OP) + ' ' + (a instanceof Promise));
  a.then(x => log.push('ok ' + x));
  new OP(() => { throw tag + ' a2'; }).catch(e => log.push('err ' + e));
  new Promise(oex).then(x => log.push(tag + ' ' + x));
  new Promise(othrow).catch(e => log.push(tag + ' ' + e));
  OP.prototype.finally.call(Promise.resolve(tag + ' a3'), () => log.push(tag + ' afin')).then(x => log.push('ok ' + x));
  Promise.prototype.finally.call(OP.resolve(tag + ' a4'), () => log.push(tag + ' afin2')).then(x => log.push('ok ' + x));
  new Promise(r => r(OP.resolve(tag + ' a5'))).then(x => log.push('ok ' + x));
  new OP(r => r(Promise.resolve(tag + ' a6'))).then(x => log.push('ok ' + x));
}
for (var k = 0; k < 3; k++) run('r' + k);
`
	const want = `r0 a1 realm true false|r1 a1 realm true false|r2 a1 realm true false|r0 bfin|ok r0 b1|err r0 b2|ok r0 a1|err r0 a2|r0 oex|r0 othrow|r0 afin|r0 afin2|r1 bfin|ok r1 b1|err r1 b2|ok r1 a1|err r1 a2|r1 oex|r1 othrow|r1 afin|r1 afin2|r2 bfin|ok r2 b1|err r2 b2|ok r2 a1|err r2 a2|r2 oex|r2 othrow|r2 afin|r2 afin2|ok r0 b4|ok r0 a5|ok r0 a6|ok r1 b4|ok r1 a5|ok r1 a6|ok r2 b4|ok r2 a5|ok r2 a6|ok r0 b3|ok r0 a3|ok r0 a4|ok r1 b3|ok r1 a3|ok r1 a4|ok r2 b3|ok r2 a3|ok r2 a4`
	for _, native := range []bool{false, true} {
		v := drainVM(t, ``, native, false)
		g2, err := v.CreateRealm()
		if err != nil {
			t.Fatal(err)
		}
		if err := v.setMember(v.GlobalThis().Ref(), "other", g2); err != nil {
			t.Fatal(err)
		}
		if _, err := v.EvalScript(src); err != nil {
			t.Fatal(err)
		}
		if err := v.RunJobs(); err != nil {
			t.Fatal(err)
		}
		got, err := v.EvalScript(`log.join("|")`)
		if err != nil {
			t.Fatal(err)
		}
		if s := v.ToString(got); s != want {
			t.Errorf("native=%v:\n got %s\nwant %s", native, s, want)
		}
	}
}

// TestPromiseResolveFnAdopts calls executors' resolve functions with fulfilled, rejected and
// pending plain promises, the promise itself, a promise with its own then, a subclass instance and a
// derived promise, once and after a reject, then again once %Promise.prototype%.then is replaced:
// results and job order are node's, on both tiers and under GC stress.
func TestPromiseResolveFnAdopts(t *testing.T) {
	const src = `var log = [];
function run(tag) {
  var f = Promise.resolve(1), r = Promise.reject(2), pend, pp = new Promise(x => { pend = x; });
  r.catch(() => {});
  new Promise(res => res(f)).then(x => log.push(tag + " f " + x));
  new Promise(res => res(r)).catch(x => log.push(tag + " r " + x));
  new Promise(res => res(pp)).then(x => log.push(tag + " pend " + x));
  var self; self = new Promise(res => { Promise.resolve().then(() => res(self)); }); self.catch(e => log.push(tag + " self " + e.constructor.name));
  new Promise((res, rej) => { res(f); rej(9); res(3); }).then(x => log.push(tag + " once " + x));
  var own = Promise.resolve(4); own.then = function (a, b) { log.push(tag + " ownthen"); return Promise.prototype.then.call(this, a, b); };
  new Promise(res => res(own)).then(x => log.push(tag + " own " + x));
  class Sub extends Promise {}
  new Promise(res => res(Sub.resolve(5))).then(x => log.push(tag + " sub " + x));
  new Promise(res => res(f.then(x => x + 10))).then(x => log.push(tag + " chained " + x));
  Promise.resolve().then(() => log.push(tag + " tick1")).then(() => log.push(tag + " tick2")).then(() => log.push(tag + " tick3"));
  pend(6);
  var later; new Promise(res => { later = res; }).then(x => log.push(tag + " later " + x));
  later(Promise.resolve(7));
}
for (var k = 0; k < 3; k++) run("r" + k);
Promise.prototype.then = (function (t) { return function (a, b) { return t.call(this, a, b); }; })(Promise.prototype.then);
run("p");
`
	const want = `r0 ownthen|r0 tick1|r1 ownthen|r1 tick1|r2 ownthen|r2 tick1|p ownthen|p tick1|r0 self TypeError|r0 tick2|r1 self TypeError|r1 tick2|r2 self TypeError|r2 tick2|p self TypeError|p tick2|r0 f 1|r0 r 2|r0 pend 6|r0 once 1|r0 own 4|r0 sub 5|r0 chained 11|r0 tick3|r0 later 7|r1 f 1|r1 r 2|r1 pend 6|r1 once 1|r1 own 4|r1 sub 5|r1 chained 11|r1 tick3|r1 later 7|r2 f 1|r2 r 2|r2 pend 6|r2 once 1|r2 own 4|r2 sub 5|r2 chained 11|r2 tick3|r2 later 7|p f 1|p r 2|p pend 6|p once 1|p own 4|p sub 5|p chained 11|p tick3|p later 7`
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

// TestPromiseResolveFnAdoptsRunsNative counts the calls machine code hands to Go while executors
// resolve their promises with plain promises: Promise.resolve's first, alone.
func TestPromiseResolveFnAdoptsRunsNative(t *testing.T) {
	const src = `var n = 0, one = Promise.resolve(1);
function f() { return new Promise(r => r(one)); }
for (var i = 0; i < 50; i++) f().then(x => { n += x; });`
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpCall {
			n++
		}
	}
	v := drainVM(t, src, true, false)
	ZZBaselineStepHook = nil
	got, err := v.EvalScript(`n`)
	if err != nil {
		t.Fatal(err)
	}
	if s := v.ToString(got); s != "50" {
		t.Fatalf("n = %s, want 50", s)
	}
	if n > 1 {
		t.Fatalf("%d calls handed off, want at most 1", n)
	}
}
