package runtime

import (
	"runtime"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

// newRealmVM returns a VM with builtins installed plus one extra realm, and the extra realm's global.
func newRealmVM(t *testing.T) (*VM, value.Value) {
	t.Helper()
	v := New(mem.New(8<<20, 1<<17))
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	other, err := v.CreateRealm()
	if err != nil {
		t.Fatalf("CreateRealm: %v", err)
	}
	holdGlobal(v, other)
	return v, other
}

// holdGlobal roots a realm's global that only Go holds: a realm lives while its global is held.
func holdGlobal(v *VM, g value.Value) { v.SetHostRoot(len(v.hostRoots), g) }

// evalHere/evalThere are EvalScript / EvalInRealm with the error path folded into t.Fatal.
func evalHere(t *testing.T, v *VM, src string) value.Value {
	t.Helper()
	got, err := v.EvalScript(src)
	if err != nil {
		t.Fatalf("EvalScript(%q): %v", src, err)
	}
	return got
}

func evalThere(t *testing.T, v *VM, g uint32, src string) value.Value {
	t.Helper()
	got, err := v.EvalInRealm(g, src)
	if err != nil {
		t.Fatalf("EvalInRealm(%q): %v", src, err)
	}
	return got
}

// TestClassCtorCallErrorUsesCalleeRealm covers classCtorCallError (internal/js/runtime/func.go). Spec 10.2.1
// [[Call]] step 4 raises the "class constructor requires new" TypeError after PrepareForOrdinaryCall
// has made F.[[Realm]] current ("the error is created in F's realm"), so calling another realm's
// class without `new` must report that realm's %TypeError%.
func TestClassCtorCallErrorUsesCalleeRealm(t *testing.T) {
	v, other := newRealmVM(t)
	C := evalThere(t, v, other.Ref(), "(class {})")
	otherTE := evalThere(t, v, other.Ref(), "TypeError.prototype")
	hereTE := evalHere(t, v, "TypeError.prototype")
	if otherTE == hereTE {
		t.Fatal("the two realms share a TypeError.prototype — the test cannot discriminate")
	}

	_, err := v.Call(C, value.Undefined, nil)
	te, ok := err.(*ThrownError)
	if !ok {
		t.Fatalf("calling a class constructor must throw, got %v", err)
	}
	proto := v.readU32(te.Value.Ref(), value.ObjProtoOff)
	if proto != otherTE.Ref() {
		t.Errorf("TypeError came from the wrong realm: proto=%d, want the CALLEE realm's %d (caller's is %d)",
			proto, otherTE.Ref(), hereTE.Ref())
	}
}

// TestSloppyThisBindsCalleeRealmGlobal covers bindThisArg (internal/js/runtime/func.go).
// OrdinaryCallBindThis step 6.a.i reads globalEnv from calleeRealm.[[GlobalEnv]], so a sloppy function
// created by another realm's Function constructor and called with a nullish this binds that realm's
// globalThis.
func TestSloppyThisBindsCalleeRealmGlobal(t *testing.T) {
	v, other := newRealmVM(t)
	// Built by the OTHER realm's Function constructor, so its [[Realm]] is that realm.
	makeThere := evalThere(t, v, other.Ref(), "new Function('return this;')")
	if !makeThere.IsFunction() {
		t.Fatalf("expected a function, got %v", makeThere)
	}
	for _, this := range []value.Value{value.Undefined, value.Null} {
		got, err := v.Call(makeThere, this, nil)
		if err != nil {
			t.Fatalf("call: %v", err)
		}
		if !got.IsObjectLike() || got.Ref() != other.Ref() {
			t.Errorf("this for a nullish %v = %v, want the CALLEE realm's global %v", this, got, other)
		}
	}
}

// TestGetFunctionRealmFollowsProxyTarget covers getFunctionRealm (internal/js/runtime/realm.go). Spec 10.5.14
// step 3: a Proxy holds no [[Realm]] of its own, so GetFunctionRealm recurses into its
// [[ProxyTarget]]. GetPrototypeFromConstructor step 4a uses that realm when newTarget's "prototype"
// is not an Object, so `Reflect.construct(A, [], proxyOverB)` must inherit B's intrinsic prototype,
// through nested proxies too.
func TestGetFunctionRealmFollowsProxyTarget(t *testing.T) {
	v, r1 := newRealmVM(t)
	r2, err := v.CreateRealm()
	if err != nil {
		t.Fatalf("CreateRealm: %v", err)
	}
	holdGlobal(v, r2)
	if _, err := v.EvalInRealm(r1.Ref(), "var nt = new Function(); nt.prototype = false; nt"); err != nil {
		t.Fatalf("build newTarget: %v", err)
	}
	if err := v.DefineGlobal("R1", r1); err != nil {
		t.Fatal(err)
	}
	if err := v.DefineGlobal("R2", r2); err != nil {
		t.Fatal(err)
	}

	// One proxy layer, then two — both must resolve to realm 1.
	for _, expr := range []string{
		"Reflect.construct(Array, [], new R2.Proxy(R1.nt, {}))",
		"Reflect.construct(Array, [], new R2.Proxy(new R2.Proxy(R1.nt, {}), {}))",
	} {
		got := evalHere(t, v, "Object.getPrototypeOf("+expr+") === R1.Array.prototype")
		if got != value.True {
			t.Errorf("%s: [[Prototype]] did not come from the proxy target's realm", expr)
		}
	}
	// Control: an ordinary same-realm newTarget with a non-object prototype still gets THIS realm's
	// %Array.prototype%.
	got := evalHere(t, v, "var nt2 = function(){}; nt2.prototype = null; "+
		"Object.getPrototypeOf(Reflect.construct(Array, [], nt2)) === Array.prototype")
	if got != value.True {
		t.Error("same-realm fallback no longer resolves to the running realm's %Array.prototype%")
	}
}

// TestOrdinaryCallRunsInCalleeRealm covers 10.2.1 PrepareForOrdinaryCall for the ordinary (non-host)
// call path. Steps 5-6 make calleeContext (Realm = F.[[Realm]]) the running execution context, so an
// engine-thrown error inside another realm's function is built from that realm's intrinsics (all six
// language/expressions/class/private-*-brand-check-*-realm* corpus files assert this).
func TestOrdinaryCallRunsInCalleeRealm(t *testing.T) {
	v, other := newRealmVM(t)
	otherTE := evalThere(t, v, other.Ref(), "TypeError.prototype")
	hereTE := evalHere(t, v, "TypeError.prototype")
	if otherTE == hereTE {
		t.Fatal("the two realms share a TypeError.prototype — the test cannot discriminate")
	}
	// An ORDINARY function of the other realm that makes the ENGINE throw. Reaching it through a
	// caller-realm wrapper is what forces the in-loop OpCall arm; a bare v.Call would only exercise
	// the Go-entry seam, which is a different piece of the fix.
	if err := v.DefineGlobal("boom", evalThere(t, v, other.Ref(), "(function () { null.x; })")); err != nil {
		t.Fatal(err)
	}
	_, err := v.EvalScript("(function () { boom(); })()")
	te, ok := err.(*ThrownError)
	if !ok {
		t.Fatalf("expected a thrown TypeError, got %v", err)
	}
	if proto := v.readU32(te.Value.Ref(), value.ObjProtoOff); proto != otherTE.Ref() {
		t.Errorf("TypeError came from the wrong realm: proto=%d, want the CALLEE realm's %d (caller's is %d)",
			proto, otherTE.Ref(), hereTE.Ref())
	}
}

// TestCalleeRealmRestoredAfterOrdinaryCall: OrdinaryCallEvaluateBody completing pops calleeContext,
// so the caller's realm must be running again the instant the call returns. Checked for both
// completions, which leave through different code: a normal return through OpReturn's
// popCalleeRealm, a throw through the Go boundary's realmSaveRelease.
func TestCalleeRealmRestoredAfterOrdinaryCall(t *testing.T) {
	v, other := newRealmVM(t)
	if err := v.DefineGlobal("ret", evalThere(t, v, other.Ref(), "(function () { return 1; })")); err != nil {
		t.Fatal(err)
	}
	if err := v.DefineGlobal("thrower", evalThere(t, v, other.Ref(), "(function () { null.x; })")); err != nil {
		t.Fatal(err)
	}
	// `here` exists only on THIS realm's global, so resolving it proves the caller's realm is running
	// again — the same signal the corpus files trip over when the harness's own `assert` stops
	// resolving.
	if err := v.DefineGlobal("here", value.Number(7)); err != nil {
		t.Fatal(err)
	}
	// Arms 1-2 leave through OpReturn's popCalleeRealm and catchThrow's unwind walk respectively.
	for _, src := range []string{
		"(function () { ret(); return here; })()",
		"(function () { try { thrower(); } catch (e) {} return here; })()",
		"(function () { try { (function () { thrower(); })(); } catch (e) {} return here; })()",
	} {
		if got := evalHere(t, v, src); got != value.Number(7) {
			t.Errorf("%s = %v, want 7 — the callee's realm stayed active after the call returned", src, got)
		}
	}
	// Arm 3 needs realmSaveRelease to RELOAD rather than just truncate: the throw must cross a Go
	// boundary with no JS handler in between (a host builtin invoking a callback and catching the
	// error in Go, like assert.throws). The callback belongs to the caller's realm, so the boundary
	// does not swap and the only record of the caller's realm is the save stack this releases.
	cb := evalHere(t, v, "(function () { thrower(); })")
	if _, err := v.Call(cb, value.Undefined, nil); err == nil {
		t.Fatal("the callback was supposed to throw")
	}
	if got := evalHere(t, v, "here"); got != value.Number(7) {
		t.Errorf("after a throw unwound out of a Go-entered dispatch, `here` = %v, want 7 — "+
			"the cross-realm callee's realm was never unwound", got)
	}
	// Arm 4: the throw escapes the top-level dispatch with no Go call boundary on the way out, so the
	// release has to ride dispatch's own exit defer.
	if _, err := v.EvalScript("thrower()"); err == nil {
		t.Fatal("the top-level call was supposed to throw")
	}
	if got := evalHere(t, v, "here"); got != value.Number(7) {
		t.Errorf("after a throw escaped the top-level dispatch, `here` = %v, want 7 — "+
			"the cross-realm callee's realm outlived the run that entered it", got)
	}
}

// TestForeignRealmEvalIsIndirect covers %eval%'s realm-sensitivity. 13.3.6.1 step 6.a makes a call a
// direct eval only when the callee is SameValue as the CURRENT realm's %eval%; another realm's eval
// is an ordinary function, so it runs as an indirect eval (global code, in its realm, unable to touch
// the caller's variable environment).
func TestForeignRealmEvalIsIndirect(t *testing.T) {
	v, other := newRealmVM(t)
	if err := v.DefineGlobal("otherEval", evalThere(t, v, other.Ref(), "eval")); err != nil {
		t.Fatal(err)
	}
	// A direct eval would declare `x` in the IIFE's variable environment and leave the outer `x`
	// alone; an indirect one declares it on the other realm's global and leaves BOTH of ours alone.
	// The callee must be SPELLED `eval` — that bare-identifier shape is the only one the compiler
	// emits OpDirectEval for, so binding it to any other name never reaches the check under test.
	got := evalHere(t, v, `var x = 'outside';
		var result;
		(function () { var eval = otherEval; eval('var x = "inside";'); result = x; }());
		result === 'outside' && x === 'outside'`)
	if got != value.True {
		t.Error("a foreign realm's eval declared into the CALLER's variable environment — " +
			"it was treated as a direct eval instead of an indirect one")
	}
	// Control: THIS realm's eval must still be direct.
	if got := evalHere(t, v, "(function () { var y = 1; eval('y = 2;'); return y; })()"); got != value.Number(2) {
		t.Errorf("same-realm direct eval = %v, want 2 — direct eval stopped working", got)
	}
}

// TestParkedRealmSurvivesCollection covers markRealm's rooting. While a cross-realm call is in flight
// the caller's realm is live only from Go (parked on the callee-realm stack), and every realm
// CreateRealm built is reachable only through realmsByGlobal. Driven under GC stress so a safepoint
// inside the callee actually collects, and the assertions touch the restored realm's intrinsics
// (a swept %Object.prototype% shows up nowhere else).
func TestParkedRealmSurvivesCollection(t *testing.T) {
	v, other := newRealmVM(t)
	if err := v.DefineGlobal("churn", evalThere(t, v, other.Ref(), "(function () { for (var i = 0; i < 200; i++) { ({a: [i, i + 1]}); } return 1; })")); err != nil {
		t.Fatal(err)
	}
	v.mem.SetGCStress(true)
	defer v.mem.SetGCStress(false)
	got := evalHere(t, v, "(function () { churn(); return [{}, [], function () {}].length; })()")
	if got != value.Number(3) {
		t.Fatalf("cross-realm call under GC stress = %v, want 3", got)
	}
	// The caller realm's own intrinsics must still be intact and still be the ones a fresh literal
	// inherits — i.e. the parked realm came back whole, not just non-crashing.
	for _, src := range []string{
		"Object.getPrototypeOf({}) === Object.prototype",
		"Object.getPrototypeOf([]) === Array.prototype",
		"Object.getPrototypeOf(function () {}) === Function.prototype",
		"(function () { try { null.x; } catch (e) { return e instanceof TypeError; } })()",
	} {
		if v := evalHere(t, v, src); v != value.True {
			t.Errorf("%s was false after a cross-realm call under GC stress", src)
		}
	}
}

// TestCalleeUsesItsOwnModule: a callee runs against its own const pool, not the caller's: an
// in-bounds target is always a main-module function, but the running module is whatever re-entered
// JS (a host builtin invoking a callback from eval'd code). Both tiers switch modules from the
// callee's packed func ref.
//
// The shape needs an eval-created function whose body re-enters a main-module lowered callee. A proxy
// set trap on a primitive's prototype chain does it: the assignment runs in the eval unit, the trap
// is a main-module closure. No realms involved.
func TestCalleeUsesItsOwnModule(t *testing.T) {
	const src = `var n = 0;
		var spy = new Proxy({}, { set: function () { n += 1; return true; } });
		Object.setPrototypeOf(Number.prototype, spy);
		var f = (0, eval)('(function () { 0..test262 = null; })');
		f();
		n`
	ast, perr := parser.Parse("main.js", src)
	if perr != nil {
		t.Fatalf("parse: %v", perr)
	}
	art, cerr := compiler.Compile(ast)
	if cerr != nil {
		t.Fatalf("compile: %v", cerr)
	}
	for _, tier := range []struct {
		name string
		opts []Option
	}{
		{"bytecode", nil},
		{"native", []Option{WithNative()}},
	} {
		v := New(mem.New(1<<24, 1<<18), tier.opts...)
		if err := v.LoadProgram(art); err != nil {
			t.Fatalf("%s: LoadProgram: %v", tier.name, err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("%s: InstallBuiltins: %v", tier.name, err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatalf("%s: %v", tier.name, err)
		}
		if got != value.Number(1) {
			t.Errorf("%s: trap ran %v times, want 1 — the callee resolved its consts against another module's pool",
				tier.name, got)
		}
	}
}

// TestGeneratorEntryUsesItsOwnModule is TestCalleeUsesItsOwnModule's sibling for a generator's entry
// segment (default parameters, destructuring, everything up to OpGenStart): a main-module generator
// can be called from an eval unit, where vm.constsRef is the eval unit's pool.
//
// The default parameters make it observable: they are what the entry segment evaluates, and where its
// string consts live. A generator whose entry reads no string const agrees across tiers regardless.
func TestGeneratorEntryUsesItsOwnModule(t *testing.T) {
	const src = `var tag = "T";
		function* g(a = tag + "1", b = a + "2", c = ({ q: a }).q) { yield a + b + c; }
		(0, eval)('(function () { return g().next().value; })')() === "T1T12T1"`
	ast, perr := parser.Parse("main.js", src)
	if perr != nil {
		t.Fatalf("parse: %v", perr)
	}
	art, cerr := compiler.Compile(ast)
	if cerr != nil {
		t.Fatalf("compile: %v", cerr)
	}
	for _, tier := range []struct {
		name string
		opts []Option
	}{
		{"bytecode", nil},
		{"native", []Option{WithNative()}},
	} {
		v := New(mem.New(1<<24, 1<<18), tier.opts...)
		if err := v.LoadProgram(art); err != nil {
			t.Fatalf("%s: LoadProgram: %v", tier.name, err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("%s: InstallBuiltins: %v", tier.name, err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatalf("%s: %v", tier.name, err)
		}
		if got != value.True {
			t.Errorf("%s: default-parameter result wrong — the entry segment resolved its consts against another module's pool", tier.name)
		}
	}
}

// TestArgumentsObjectBuiltInCalleeRealm covers the ORDER of the 10.2.1 swap on the bytecode OpCall
// arm. PrepareForOrdinaryCall is [[Call]] step 5; FunctionDeclarationInstantiation, which builds the
// arguments object, runs in step 6's OrdinaryCallEvaluateBody. The realm must be swapped before the
// frame is furnished, or a strict callee's `callee` poison (vm.throwTypeErrorFn) is the caller
// realm's %ThrowTypeError%, which is per-realm and a singleton within its realm
// (built-ins/ThrowTypeError/distinct-cross-realm.js). Native code reaches a callee through
// bindArgsAndDispatch, whose swap is already ahead of buildArgsObject.
func TestArgumentsObjectBuiltInCalleeRealm(t *testing.T) {
	v, other := newRealmVM(t)
	// A STRICT function of the other realm: its arguments object carries the poison accessor.
	if err := v.DefineGlobal("otherArgsFn", evalThere(t, v, other.Ref(),
		`(function () { "use strict"; return arguments; })`)); err != nil {
		t.Fatal(err)
	}
	if err := v.DefineGlobal("otherGlobal", other); err != nil {
		t.Fatal(err)
	}
	// Called from THIS realm, so the in-loop OpCall arm is what builds the arguments object. The poison
	// must come from the CALLEE's realm: a different object than ours, and one that throws THEIR TypeError.
	got := evalHere(t, v, `(function () {
			var localPoison = Object.getOwnPropertyDescriptor((function () { "use strict"; return arguments; })(), "callee").get;
			var otherPoison = Object.getOwnPropertyDescriptor(otherArgsFn(), "callee").get;
			if (localPoison === otherPoison) return "the two realms share one %ThrowTypeError%";
			try { otherPoison(); } catch (e) {
				if (e instanceof otherGlobal.TypeError) return "ok";
				return "threw " + (e instanceof TypeError ? "the CALLER's TypeError" : "some other error");
			}
			return "did not throw";
		})()`)
	if s := v.mem.ReadString(got.Ref()); s != "ok" {
		t.Errorf("cross-realm arguments poison: %s", s)
	}
}

// TestSloppyThisIsTheCalleeRealmsGlobal: a sloppy function called with an undefined this binds its own
// realm's global object (OrdinaryCallBindThis, 10.2.1.2 step 5), also when the call kernel enters it
// from native code of that realm, in either realm.
func TestSloppyThisIsTheCalleeRealmsGlobal(t *testing.T) {
	v := New(mem.New(8<<20, 1<<17), WithNative())
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	other, err := v.CreateRealm()
	if err != nil {
		t.Fatalf("CreateRealm: %v", err)
	}
	v.SetHostRoot(0, other)
	const src = `(function () { function f() { return this; } var r; for (var i = 0; i < 200; i++) r = f(); return r === globalThis; })`
	var fns []value.Value
	for i, realm := range []uint32{0, other.Ref(), 0} {
		if realm == 0 {
			fns = append(fns, evalHere(t, v, src))
		} else {
			fns = append(fns, evalThere(t, v, realm, src))
		}
		v.SetHostRoot(i+1, fns[i])
	}
	for range 3 {
		for i, f := range fns {
			got, err := v.Call(f, value.Undefined, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got != value.True {
				t.Fatalf("function %d: a sloppy callee's undefined this is not its realm's global object (got %v)", i, got)
			}
		}
	}
}

// TestCrossRealmCallKernel: a call from native code into a JavaScript function of another realm runs
// it in its own realm and comes back in the caller's (10.2.1), with no exit, in the call kernel, and
// what the callee's exits, throws and callbacks into the caller see stays right: the callee's object,
// array and error births, its sloppy undefined this, a builtin it calls, a throw the caller catches,
// and the caller's own births after each return.
func TestCrossRealmCallKernel(t *testing.T) {
	v := New(mem.New(8<<20, 1<<17), WithNative())
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	other, err := v.CreateRealm()
	if err != nil {
		t.Fatalf("CreateRealm: %v", err)
	}
	evalThere(t, v, other.Ref(), `
		globalThis.id = function (x) { return x; };
		globalThis.obj = function (x) { return {v: x}; };
		globalThis.arr = function (x) { return [x]; };
		globalThis.self = function () { return this; };
		globalThis.err = function () { return new TypeError("t"); };
		globalThis.boom = function () { throw new RangeError("r"); };
		globalThis.back = function (f, x) { return f(x) + 1; };
		globalThis.keys = function (o) { return Object.keys(o).length + JSON.stringify([o.a]).length; };
		globalThis.isMine = function (o) { return Object.getPrototypeOf(o) === Object.prototype; };
		globalThis.rest = function (x, ...r) { return r; };
		globalThis.args = function () { return arguments; };
		globalThis.argsStrict = function () { "use strict"; return arguments; };
		globalThis.got = { k: 1, get v() { return [this.k]; } };
		globalThis.getSelf = function () { return this; };
		globalThis.Foo = function (x) { this.x = x; this.a = [x]; };`)
	if err := v.DefineGlobal("other", other); err != nil {
		t.Fatal(err)
	}
	f := evalHere(t, v, `(function () {
		var o = other, ok = 0, n = 0;
		Number.prototype.oself = o.self;
		var bid = o.id.bind(null), bself = o.self.bind(undefined), mo = {};
		Object.defineProperty(mo, "me", {get: o.getSelf});
		function mine(x) { return x * 2; }
		for (var i = 0; i < 300; i++) {
			n++; if (o.id(i) === i) ok++;
			n++; var b = o.obj(i); if (b.v === i && Object.getPrototypeOf(b) === o.Object.prototype) ok++;
			n++; var c = {}; if (Object.getPrototypeOf(c) === Object.prototype) ok++;
			n++; var a = o.arr(i); if (Object.getPrototypeOf(a) === o.Array.prototype && !(a instanceof Array)) ok++;
			n++; var s = o.self; if (s() === o) ok++;
			n++; if (o.self.call(c) === c) ok++;
			n++; var e = o.err(); if (e instanceof o.TypeError && !(e instanceof TypeError)) ok++;
			n++; try { o.boom(); } catch (x) { if (x instanceof o.RangeError && Object.getPrototypeOf([]) === Array.prototype) ok++; }
			n++; if (o.back(mine, i) === i * 2 + 1) ok++;
			n++; if (o.keys({a: i}) === 1 + String([i]).length + 2) ok++;
			n++; if (!o.isMine({}) && o.isMine(o.obj(1))) ok++;
			n++; if ([i].length === 1 && Object.getPrototypeOf([]) === Array.prototype) ok++;
			n++; var r = o.rest(0, i, 2); if (r.length === 2 && r[0] === i && Object.getPrototypeOf(r) === o.Array.prototype) ok++;
			n++; var g = o.args(i, 1); if (g.length === 2 && g[0] === i && Object.getPrototypeOf(g) === o.Object.prototype && g[Symbol.iterator] === o.Array.prototype.values) ok++;
			n++; var h = o.argsStrict(i); try { h.callee; } catch (x) { if (x instanceof o.TypeError && h[0] === i) ok++; }
			n++; var p = (5).oself(); if (typeof p === "object" && Object.getPrototypeOf(p) === o.Number.prototype && Object.getPrototypeOf({}) === Object.prototype) ok++;
			n++; if (o.id.call(null, i) === i && o.self.call(undefined) === o) ok++;
			n++; var q = o.rest.apply(null, [0, i, 2]); if (q.length === 2 && Object.getPrototypeOf(q) === o.Array.prototype && [].length === 0) ok++;
			n++; if (bid(i) === i && bself() === o) ok++;
			n++; var w = o.got.v; if (w[0] === 1 && Object.getPrototypeOf(w) === o.Array.prototype && Object.getPrototypeOf([]) === Array.prototype) ok++;
			n++; if (mo.me === mo && mo.me === mo) ok++;
			n++; var nf = new o.Foo(i); if (nf.x === i && nf instanceof o.Foo && Object.getPrototypeOf(nf.a) === o.Array.prototype && Object.getPrototypeOf([]) === Array.prototype) ok++;
		}
		return ok === n ? "ok" : ok + "/" + n;
	})`)
	for range 3 {
		got, err := v.Call(f, value.Undefined, nil)
		if err != nil {
			t.Fatal(err)
		}
		if s := v.ToString(got); s != "ok" {
			t.Fatalf("cross-realm calls: %s checks hold", s)
		}
	}
	if v.realmID != 0 || v.mem.ReadUint8(mem.HdrRealmID) != 0 {
		t.Fatalf("the main realm is not the running one after the calls (Go %d, header %d)", v.realmID, v.mem.ReadUint8(mem.HdrRealmID))
	}
	// The same loop over this realm's copies of the functions: what the loop hands off for no realm's
	// sake (its births when the allocation buffer runs out) it hands off there too.
	evalHere(t, v, `globalThis.here = {}; (function (o) { o.id = function (x) { return x; };
		o.back = function (f, x) { return f(x) + 1; }; o.rest = function (x, ...r) { return r; };
		o.args = function () { return arguments; }; o.got = { k: 1, get v() { return [this.k]; } };
		o.Foo = function (x) { this.x = x; this.a = [x]; }; })(here);`)
	const loop = `(function (o) { var r = 0, bid = o.id.bind(null); function mine(x) { return x; }
		for (var i = 0; i < 100; i++) r += o.id(i) + o.back(mine, i) + o.rest(i, i).length + o.args(i).length - 2 + o.id.call(null, i) + bid(i) - 2 * i + o.got.v.length - 1 + new o.Foo(i).x - i; return r; })`
	g := evalHere(t, v, loop)
	handoffs := func(o value.Value) int {
		if _, err := v.Call(g, value.Undefined, []value.Value{o}); err != nil {
			t.Fatal(err)
		}
		n := 0
		ZZBaselineStepHook = func(bytecode.Op) { n++ }
		got, err := v.Call(g, value.Undefined, []value.Value{o})
		ZZBaselineStepHook = nil
		if err != nil {
			t.Fatal(err)
		}
		if got != value.Number(10000) {
			t.Fatalf("the loop gives %v, want 10000", got)
		}
		return n
	}
	same, cross := handoffs(evalHere(t, v, `here`)), handoffs(other)
	// The loop crosses realms ten times an iteration.
	if cross > same+4 && boundsHold() {
		t.Fatalf("calls into and back out of the other realm hand off %d times, the same calls in this realm %d", cross, same)
	}
}

// TestHostExitResumeKeepsDriverModule: a host call an eval unit's function makes in machine code, called
// from a main-module function's machine code, resumes past the call (VM.HostExit) in the eval unit's
// module. When the main-module function's code then hands an instruction to the bytecode tier, the
// driver must decode it from the main module's code, not the eval unit's.
func TestHostExitResumeKeepsDriverModule(t *testing.T) {
	const src = `var g = (0, eval)('(function (x) { return id(x) + 1; })');
		function a(x) { var y = g(x); return y == "3" ? 1 : 0; }
		var n = 0;
		for (var i = 0; i < 50; i++) n += a(2);
		n`
	if got := runWithHostID(t, src); got != value.Number(50) {
		t.Errorf("got %v, want 50", got)
	}
}

// TestHostExitThrowAfterNestedResume: a host call that runs JS whose own host call resumed past in the
// trampoline, and then throws, must not resume the code: the throw goes to the driver.
func TestHostExitThrowAfterNestedResume(t *testing.T) {
	const src = `var c = 0;
		function g(x) { id(x); c++; throw x; }
		function a(x) { try { call(g, x); } catch (e) { return e; } return 0; }
		var n = 0;
		for (var i = 0; i < 50; i++) n += a(1);
		n * 1000 + c`
	if got := runWithHostID(t, src); got != value.Number(50050) {
		t.Errorf("got %v, want 50050", got)
	}
}

// TestHostExitStackScan: a Go collection during a host call the trampoline made scans the
// trampoline's frame (its stack map).
func TestHostExitStackScan(t *testing.T) {
	const src = `function f(x) { gc(); return x; }
		var n = 0;
		for (var i = 0; i < 3; i++) n += f(1);
		n`
	if got := runWithHostID(t, src); got != value.Number(3) {
		t.Errorf("got %v, want 3", got)
	}
}

// runWithHostID runs src in machine code with host functions as globals: id, the identity,
// call(f, ...args), which calls f, and gc, a Go collection.
func runWithHostID(t *testing.T, src string) value.Value {
	t.Helper()
	ast, perr := parser.Parse("main.js", src)
	if perr != nil {
		t.Fatalf("parse: %v", perr)
	}
	art, cerr := compiler.Compile(ast)
	if cerr != nil {
		t.Fatalf("compile: %v", cerr)
	}
	v := New(mem.New(1<<24, 1<<18), WithNative())
	if err := v.LoadProgram(art); err != nil {
		t.Fatalf("LoadProgram: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	id, err := v.DefineHostFunc(func(_ *VM, _ value.Value, args []value.Value) (value.Value, error) {
		return args[0], nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.DefineGlobal("id", id); err != nil {
		t.Fatal(err)
	}
	call, err := v.DefineHostFunc(func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
		return vm.Call(args[0], value.Undefined, args[1:])
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.DefineGlobal("call", call); err != nil {
		t.Fatal(err)
	}
	gc, err := v.DefineHostFunc(func(*VM, value.Value, []value.Value) (value.Value, error) {
		runtime.GC()
		return value.Undefined, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.DefineGlobal("gc", gc); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	return got
}
