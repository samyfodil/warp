package runtime

import "testing"

// A spliced call compiles the callee's body at the call site (compiler/splicelocal.go), so its free names
// resolve in the caller's scope. When the call sits inside a block, catch clause, for-head or switch that
// declares one of those names, the body bound the inner binding: a wrong value, the same on every tier,
// so the corpus (which compares tiers) could not see it:
//
//	var t = 'o'; var f = function(){ return t }; { let t = 'i'; return f() }   // node 'o'
//
// Function declarations reach the same pass (funcdecl_splice.go), hence S2. Every expected value is node's.
func TestSpliceCalleeSeesItsOwnBindings(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"S1 block let read", `(function(){ var tz='outer'; var f = function(){ return tz }; { let tz = 'inner'; return f() } })()`, "outer"},
		{"S2 funcdecl", `(function(){ var tz='o'; function f(){ return tz } { let tz = 'i'; return f() } })()`, "o"},
		{"S3 catch param", `(function(){ var e='o'; var f=function(){ return e }; try { throw 'i' } catch (e) { return f() } })()`, "o"},
		{"S4 for let head", `(function(){ var i='o'; var f=function(){ return i }; var r; for (let i=0;i<1;i++) { r = f() } return r })()`, "o"},
		{"S5 for-of const", `(function(){ var x='o'; var f=function(){ return x }; var r; for (const x of ['i']) r = f(); return r })()`, "o"},
		{"S6 switch let", `(function(v){ var t='o'; var f=function(){ return t }; switch(v){ case 1: let t='i'; return f() } })(1)`, "o"},
		{"S7 block class", `(function(){ var C='o'; var f=function(){ return typeof C }; { class C {} return f() } })()`, "string"},
		{"S8 write through", `(function(){ var tz='o'; var f=function(){ tz='w' }; { let tz='i'; f(); } return tz })()`, "w"},
		{"S9 unresolvable", `(function(){ var f = function(q){ return q+tz9 }; try { { let tz9 = 1; return f(1) } } catch(e) { return e.name } })()`, "ReferenceError"},
		{"S10 block func decl", `(function(){ var g='o'; var f=function(){ return typeof g }; { function g(){} return f() } })()`, "function"},
	})
}

// The refusal must stay narrow: a callee parameter sharing a name with a loop's `let`, and a `let` in the
// declaration's own scope, see the same binding at both sites and must still splice. A spliced callee
// compiles no FuncProto of its own, so these count <main> plus the outer function, while a shadowed call
// site keeps f as a third.
func TestSpliceStillFiresWithoutShadowing(t *testing.T) {
	for _, c := range []struct {
		src   string
		funcs int
	}{
		{`(function(){ const f = i => i*2; var s=0; for (let i=0;i<3;i++) s += f(i); return s })()`, 2},
		{`(function(){ var f=function(){ return tz }; let tz = 5; return f() })()`, 2},
		{`(function(){ var n=2; var f=function(x){ return x+n }; var s=0; for (let k=0;k<3;k++) { let j=k; s += f(j) } return s })()`, 2},
		{`(function(){ var tz='o'; var f = function(){ return tz }; { let tz = 'i'; return f() } })()`, 3},
	} {
		if n := len(compileProgram(t, c.src).Funcs); n != c.funcs {
			t.Errorf("%d functions compiled, want %d: %s", n, c.funcs, c.src)
		}
	}
}
