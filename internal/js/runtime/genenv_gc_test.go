package runtime

import (
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
	"testing"
)

// TestSuspendedGeneratorEnvChainSurvivesCollection: a suspended env-mode generator's Environment
// Record chain must survive a collection taken while the generator is parked.
//
// markGeneratorFrame walks a heap generator frame BY HAND (registers 0..NumRegs-1, `this`, and for a
// super-aware frame funcObj/new.target), so the lexEnv / varEnv metadata slots at NumRegs+4 / +5 that
// mem.WalkFrames marks on a stack frame must be marked here too. Nothing else reaches that chain: an
// env's parent pointer runs OUTWARD, and the generator's own function Environment Record is
// referenced only from those two slots.
//
// Ablate: delete the EnvRole/TopLevelEval block at the end of markGeneratorFrame (object.go).
func TestSuspendedGeneratorEnvChainSurvivesCollection(t *testing.T) {
	churn := `for (var qq=0; qq<300; qq++) { var junk = {a:qq, b:[qq,qq+1,qq+2], c:"s"+qq}; }`
	for _, c := range []struct{ name, expr, want string }{
		// The generator's own function Environment Record, read back by a direct eval.
		{"func_env_eval", `(function(){ function* g(){ eval(""); var zq='LIVE'; yield 1; return eval("zq") }
		   var it=g(); it.next(); ` + churn + ` return it.next().value })() + ""`, "LIVE"},
		// …and by a nested function (env mode reroutes an upvalue read through the same chain).
		{"func_env_nested_fn", `(function(){ eval(""); function* g(){ var zq='LIVE'; yield 1; return (function(){ return zq })() }
		   var it=g(); it.next(); ` + churn + ` return it.next().value })() + ""`, "LIVE"},
		// A BLOCK record pushed before the yield: a child of the captured env, reachable from nothing else.
		{"block_env", `(function(){ eval(""); function* g(){ { let zq='LIVE'; yield 1; return (function(){ return zq })() } }
		   var it=g(); it.next(); ` + churn + ` return it.next().value })() + ""`, "LIVE"},
		// A `with` Object Environment Record across the same suspension.
		{"with_env", `(function(){ eval(""); function* g(){ with({zq:'OBJ'}){ yield 1; return (function(){ return zq })() } }
		   var it=g(); it.next(); ` + churn + ` return it.next().value })() + ""`, "OBJ"},
		// The chain a landing pad reinstates from its save register, parked across a suspension first.
		{"restored_env", `(function(){ eval(""); function* g(){ try { { let zq='LIVE'; yield 1; throw 1 } } catch(e){} return (function(){ return zq2 })() }
		   var zq2='OUTER'; var it=g(); it.next(); ` + churn + ` return it.next().value })() + ""`, "OUTER"},
	} {
		if got := evalStrGCStress(t, c.expr); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestSuspendedAsyncFrameKeepsItsEnvChain is the ASYNC half of the test above: an async function
// parks at an `await` in the same kind of heap frame, walked by markGeneratorFrame. An async
// function's result is not the completion value, so each case writes to a global read after Run
// returns. These cases run WITHOUT mem.SetGCStress, on a small arena with real allocation churn.
//
// Ablate: delete the EnvRole/TopLevelEval block at the end of markGeneratorFrame (object.go).
// `async_reads_block` fails; `async_throw_after_resume` still passes (it reads the OUTER binding,
// which the ordinary slots root), so only the second row proves the hole.
func TestSuspendedAsyncFrameKeepsItsEnvChain(t *testing.T) {
	const churn = `var junk=[]; for(var i=0;i<20000;i++){ junk.push({a:i,b:"s"+i}); if(junk.length>100) junk.length=0 }`
	for _, c := range []struct{ name, expr, want string }{
		// Parked at an await inside a published block, under a try (so the frame also carries a lexEnv
		// checkpoint register), resuming to throw and then read the outer binding.
		{"async_throw_after_resume", `globalThis.ZQOUT='?'; (function(){ eval("");
		   async function f(){ var zq='OUTER';
		     try { { let zq='DEAD'; (function(){return zq})(); await 0; throw 1 } } catch(e){}
		     globalThis.ZQOUT = (function(){ return zq })() }
		   f(); ` + churn + ` return 0 })()`, "OUTER"},
		// Parked inside a published block, resuming to read the BLOCK's own binding: the record itself
		// has to survive, not just its parent.
		{"async_reads_block", `globalThis.ZQOUT='?'; (function(){ eval("");
		   async function f(){ var zq='OUTER';
		     { let zq='INNER'; (function(){return zq})(); await 0; globalThis.ZQOUT = (function(){ return zq })() } }
		   f(); ` + churn + ` return 0 })()`, "INNER"},
	} {
		if got := runReadingGlobal(t, c.expr, "ZQOUT"); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestSuspendedGeneratorKeepsItsFunctionObject: markGeneratorFrame must mark the funcObj (NumRegs+2)
// and new.target (NumRegs+3) metadata slots for every frame frameSlots allocates them for
// (`needsFuncObj || UsesNewTarget || !Strict`, needsFuncObj = `UsesSuper || hasUpvalues || SelfName != ""`),
// not only `fn.UsesSuper`. For closure shapes the parked slot is the only reference to the function
// object, its upvalue array and their boxes; a collection while parked sweeps them (the generator
// reads back "undefined", the async spelling panics in currentUpvals).
//
// Not every row proves the bug: `upval_str` and `selfname` pass without the fix (a swept cell is not
// reused; selfname reads funcObj from an ordinary local register). Only `upval_obj` and `upval_write`,
// reached through a cell the churn recycles, observe the sweep. Node is the oracle.
//
// Ablate: narrow markGeneratorFrame's `hasFuncObjSlots(fn)` gate back to `fn.UsesSuper` (object.go);
// `upval_obj` and `upval_write` fail with "undefined".
func TestSuspendedGeneratorKeepsItsFunctionObject(t *testing.T) {
	// Under mem.SetGCStress every safepoint takes a full mark-sweep, so this needs a small fraction of
	// the churn suspendedFrameRootCases carries for the un-stressed three-tier runner.
	churn := `for (var qq=0; qq<400; qq++) { var junk = {a:qq, b:[qq,qq+1,qq+2], c:"s"+qq}; }`
	for _, c := range []envCase{
		// hasUpvalues, value behind a recycled object cell — the row that observes the sweep.
		{"upval_obj", `(function(){
		   function mk(){ var o = {tag:'LIVE'}; return (function*(){ yield 1; return o.tag })(); }
		   var it = mk(); it.next(); ` + churn + ` return it.next().value })() + ""`, "LIVE"},
		// hasUpvalues, box written after the generator object already exists.
		{"upval_write", `(function(){
		   function mk(){ var n = {v:1}; var g = (function*(){ yield 1; return n.v })(); n.v = 41; return [g, n]; }
		   var pair = mk(); pair[0].next(); pair[1] = null; ` + churn + ` return pair[0].next().value })() + ""`, "41"},
		// hasUpvalues over a string constant; see the note above.
		{"upval_str", `(function(){
		   function mk(v){ var x = v; return (function*(){ yield 1; return x })(); }
		   var it = mk('LIVE'); it.next(); ` + churn + ` return it.next().value })() + ""`, "LIVE"},
		// SelfName != "" — OpLoadFuncObj reads the slot directly.
		{"selfname", `(function(){
		   function mk(){ return (function* gg(){ yield 1; return typeof gg })(); }
		   var it = mk(); it.next(); ` + churn + ` return it.next().value })() + ""`, "function"},
		// The NON-STRICT leg: this generator has no upvalues and no self-name, so it stores its funcObj
		// ONLY so a callee's legacy Function.prototype.caller can walk back to it. It is bytecode-only —
		// on the native tier this shape answers "object" on master with no GC involved at all (a
		// separate pre-existing divergence; see the note in suspendedFrameRootCases).
		{"sloppy_caller", `(function(){
		   function mk(){ return (function*(){ var probe = function(){ return probe.caller }; yield 1;
		     return typeof probe() })(); }
		   var it = mk(); it.next(); ` + churn + ` return it.next().value })() + ""`, "function"},
	} {
		if got := evalStrGCStress(t, c.expr); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestSuspendedAsyncFrameKeepsItsFunctionObject is the ASYNC half; it reports through a global (see
// runReadingGlobal).
//
// Ablate: the same narrowing; both cases panic with `index out of range` inside currentUpvals.
func TestSuspendedAsyncFrameKeepsItsFunctionObject(t *testing.T) {
	const churn = `var junk=[]; for(var i=0;i<20000;i++){ junk.push({a:i,b:"s"+i}); if(junk.length>100) junk.length=0 }`
	for _, c := range []struct{ name, expr, want string }{
		// The async function closes over `x`; its own function object is unreachable the moment mk
		// returns, so funcObj -> upvals -> box is the only route to the value the continuation reads.
		{"async_upval", `globalThis.ZQOUT='?'; (function(){
		   function mk(v){ var x = v; return (async function(){ await 0; globalThis.ZQOUT = x })(); }
		   mk('LIVE'); ` + churn + ` return 0 })()`, "LIVE"},
		// …and through a nested closure, which allocates on the resume side too.
		{"async_upval_nested", `globalThis.ZQOUT='?'; (function(){
		   function mk(){ var o = {tag:'LIVE'}; return (async function(){ await 0;
		     globalThis.ZQOUT = (function(){ return o.tag })() })(); }
		   mk(); ` + churn + ` return 0 })()`, "LIVE"},
	} {
		if got := runReadingGlobal(t, c.expr, "ZQOUT"); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// runReadingGlobal runs src on a small arena (so the churn in the source really collects) and returns
// a named global read AFTER Run returns. VM.Run drains the microtask queue (drainAfterMain), so an
// async continuation HAS run by then — it is only the program's completion VALUE that settles first.
func runReadingGlobal(t *testing.T, src, name string) string {
	t.Helper()
	p := compileProgram(t, src)
	v := New(mem.New(1<<22, 1<<17))
	if err := v.LoadProgram(p); err != nil {
		t.Fatalf("LoadProgram: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	got, gerr := v.GetProperty(value.NewObject(v.globalObj), name)
	if gerr != nil {
		t.Fatalf("read %s: %v", name, gerr)
	}
	if got.IsString() {
		return v.strContentBE(got.Ref())
	}
	return got.String()
}

// evalStrGCStress runs src with mem.SetGCStress on, so every safe point takes a full mark-sweep and a
// parked frame is collected over many times rather than "probably once".
func evalStrGCStress(t *testing.T, src string) string {
	t.Helper()
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	m := mem.New(1<<24, 1<<17)
	v := New(m)
	if err := v.LoadProgram(art); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("builtins: %v", err)
	}
	m.SetGCStress(true)
	defer m.SetGCStress(false)
	got, err := v.Run()
	if err != nil {
		return "<threw> " + err.Error()
	}
	if got.IsString() {
		return v.strContentBE(got.Ref())
	}
	return got.String()
}
