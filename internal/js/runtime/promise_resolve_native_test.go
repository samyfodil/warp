//go:build amd64 || arm64

package runtime

import "testing"

// TestPromiseResolveNative calls Promise.resolve with primitives (none, a string, null, a symbol, a
// bigint), plain promises (answered as themselves), promises with an own property or constructor,
// a subclass instance, a thenable, objects and functions, with a non-object and a subclass this and
// unbound, then again once %Promise.prototype%.constructor is replaced (which trips the protector the
// kernel needs): results and job order are node's, on both tiers and under GC stress.
func TestPromiseResolveNative(t *testing.T) {
	const src = `var log = [];
function run(tag) {
  var p = Promise.resolve(1);
  log.push(tag + " same " + (Promise.resolve(p) === p));
  Promise.resolve().then(x => log.push(tag + " u " + x));
  Promise.resolve("s" + tag).then(x => log.push(tag + " s " + x));
  Promise.resolve(null).then(x => log.push(tag + " n " + x));
  Promise.resolve(Symbol.for(tag)).then(x => log.push(tag + " y " + String(x)));
  Promise.resolve(2n).then(x => log.push(tag + " b " + x));
  var own = Promise.resolve(3); own.extra = 1;
  log.push(tag + " own " + (Promise.resolve(own) === own));
  var ctorOwn = Promise.resolve(4); ctorOwn.constructor = Object;
  var r = Promise.resolve(ctorOwn); log.push(tag + " ctorOwn " + (r === ctorOwn));
  r.then(x => log.push(tag + " ctorOwn-v " + x));
  class Sub extends Promise {}
  var sp = Sub.resolve(5);
  log.push(tag + " sub " + (Promise.resolve(sp) === sp) + " " + (Sub.resolve(sp) === sp) + " " + (sp instanceof Sub));
  Promise.resolve({then(f) { log.push(tag + " th-then"); f(6); }}).then(x => log.push(tag + " th " + x));
  Promise.resolve({v: 7}).then(x => log.push(tag + " o " + x.v));
  Promise.resolve(function f() {}).then(x => log.push(tag + " fn " + typeof x));
  var rej = Promise.reject(8); var rr = Promise.resolve(rej); rr.catch(() => 0); log.push(tag + " rej " + (rr === rej)); rej.catch(x => log.push(tag + " rej-c " + x));
  try { Promise.resolve.call(1, 2); } catch (e) { log.push(tag + " nonobj " + e.constructor.name); }
  log.push(tag + " callSub " + (Promise.resolve.call(Sub, 9) instanceof Sub));
  var res = Promise.resolve; try { res(10); } catch (e) { log.push(tag + " unbound " + e.constructor.name); }
}
for (var i = 0; i < 3; i++) run("r" + i);
Promise.prototype.constructor = function Fake() {};
run("p");
`
	const want = "r0 same true|r0 own true|r0 ctorOwn false|r0 sub false true true|r0 rej true|r0 nonobj TypeError|r0 callSub true|r0 unbound TypeError|r1 same true|r1 own true|r1 ctorOwn false|r1 sub false true true|r1 rej true|r1 nonobj TypeError|r1 callSub true|r1 unbound TypeError|r2 same true|r2 own true|r2 ctorOwn false|r2 sub false true true|r2 rej true|r2 nonobj TypeError|r2 callSub true|r2 unbound TypeError|p same false|p own false|p ctorOwn false|p sub false true true|p rej false|p nonobj TypeError|p callSub true|p unbound TypeError|r0 u undefined|r0 s sr0|r0 n null|r0 y Symbol(r0)|r0 b 2|r0 th-then|r0 o 7|r0 fn function|r0 rej-c 8|r1 u undefined|r1 s sr1|r1 n null|r1 y Symbol(r1)|r1 b 2|r1 th-then|r1 o 7|r1 fn function|r1 rej-c 8|r2 u undefined|r2 s sr2|r2 n null|r2 y Symbol(r2)|r2 b 2|r2 th-then|r2 o 7|r2 fn function|r2 rej-c 8|p u undefined|p s sp|p n null|p y Symbol(p)|p b 2|p th-then|p o 7|p fn function|p rej-c 8|r0 th 6|r1 th 6|r2 th 6|p th 6|r0 ctorOwn-v 4|r1 ctorOwn-v 4|r2 ctorOwn-v 4|p ctorOwn-v 4"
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

// TestPromiseResolveReplacedFirst calls the intrinsic Promise.resolve for the first time through a
// saved reference once Promise.resolve is replaced: the call answers (the kernel is not armed on the
// replacement), as node does.
func TestPromiseResolveReplacedFirst(t *testing.T) {
	const src = `var log = [], orig = Promise.resolve;
Promise.resolve = function (x) { log.push("patched"); return orig.call(this, x); };
Promise.resolve(1).then(x => log.push("v " + x));
orig.call(Promise, 2).then(x => log.push("w " + x));
`
	for _, native := range []bool{false, true} {
		v := drainVM(t, src, native, false)
		got, err := v.EvalScript(`log.join("|")`)
		if err != nil {
			t.Fatal(err)
		}
		if s := v.ToString(got); s != "patched|v 1|w 2" {
			t.Errorf("native=%v: got %s", native, s)
		}
	}
}

// TestPromiseResolveGetterFirst calls the intrinsic Promise.resolve for the first time once an accessor
// replaced Promise.resolve: arming its kernel runs no getter, and Promise.all calls a replacement once
// per element, as node does.
func TestPromiseResolveGetterFirst(t *testing.T) {
	const src = `var log = [];
var resolve = Promise.resolve, gets = 0;
Object.defineProperty(Promise, "resolve", {get() { gets++; return resolve; }, configurable: true});
log.push("first " + (resolve.call(Promise, 1) instanceof Promise) + " gets " + gets);
var p1 = new Promise(function () {}), p2 = new Promise(function () {}), p3 = new Promise(function () {}), calls = 0;
Object.defineProperty(Promise, "resolve", {value: function (v) { calls++; return resolve.apply(Promise, arguments); }, writable: true, configurable: true});
Promise.all([p1, p2, p3]).catch(e => log.push("all " + e));
log.push("calls " + calls + " gets " + gets);`
	for _, native := range []bool{false, true} {
		for _, stress := range []bool{false, true} {
			v := drainVM(t, src, native, stress)
			got, err := v.EvalScript(`log.join("|")`)
			if err != nil {
				t.Fatal(err)
			}
			if s := v.ToString(got); s != "first true gets 0|calls 3 gets 0" {
				t.Errorf("native=%v stress=%v: got %s", native, stress, s)
			}
		}
	}
}
