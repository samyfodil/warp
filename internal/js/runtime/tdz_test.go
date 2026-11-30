package runtime

// let/const temporal dead zone: a lexical binding read before its declaration runs is a
// ReferenceError. var keeps its hoist-to-undefined behavior. Covers the global, captured-closure,
// and non-boxed-local read paths plus the bare-`let x;` exit from the dead zone.

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

func TestRunTDZ(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		// Read-before-init throws a ReferenceError, by binding path.
		{"global let before init", `var t=false; function f(){ return x; } try { f(); } catch(e){ t = e instanceof ReferenceError; } let x = 1; t`, true},
		{"captured local let before init", `(function(){ var t=false; function f(){ return x+1; } try { f(); } catch(e){ t = e instanceof ReferenceError; } let x; return t; })()`, true},
		{"non-boxed local let before init", `(function(){ var t=false; try { y; } catch(e){ t = e instanceof ReferenceError; } let y = 1; return t; })()`, true},
		{"const before init", `(function(){ var t=false; try { z; } catch(e){ t = e instanceof ReferenceError; } const z = 1; return t; })()`, true},

		// Exiting the dead zone and the var contrast.
		{"bare let reads undefined after decl", `(function(){ let x; return typeof x === 'undefined'; })()`, true},
		{"let initialized reads value", `(function(){ let x = 5; return x === 5; })()`, true},
		{"var has no TDZ", `(function(){ var ok = (x === undefined); var x = 5; return ok; })()`, true},
		{"let after init does not throw", `var t=true; function f(){ return x; } let x = 9; try { t = f() === 9; } catch(e){ t = false; } t`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runClass(t, tc.src); got != value.Bool(tc.want) {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, value.Bool(tc.want))
			}
		})
	}
}

// Assignment to a const binding is always a TypeError (every assignment form), in any scope, while a
// let stays reassignable and a shadowing let masks an outer const. The const's declaration still binds.
func TestRunConstAssign(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"simple reassign throws", `var t=false; (function(){ const c=1; try { c=2 } catch(e){ t = e instanceof TypeError } })(); t`, true},
		{"global const reassign throws", `var t=false; const c=1; try { c=2 } catch(e){ t = e instanceof TypeError } t`, true},
		{"destructuring assign throws", `var t=false; const c=null; try { [c]=[1] } catch(e){ t = e instanceof TypeError } t`, true},
		{"object destructuring assign throws", `var t=false; const c=null; try { ({x:c}={x:1}) } catch(e){ t = e instanceof TypeError } t`, true},
		{"increment throws", `var t=false; (function(){ const c=1; try { c++ } catch(e){ t = e instanceof TypeError } })(); t`, true},
		{"compound assign throws", `var t=false; (function(){ const c=1; try { c+=1 } catch(e){ t = e instanceof TypeError } })(); t`, true},
		{"for-of const target throws, body not run", `var t=false,n=0; const c=null; try { for([c] of [[1]]){ n++ } } catch(e){ t = (e instanceof TypeError) && n===0 } t`, true},
		{"captured const reassign throws", `var t=false; (function(){ const c=1; (function(){ try { c=2 } catch(e){ t = e instanceof TypeError } })() })(); t`, true},
		{"let stays reassignable", `(function(){ let x=1; x=2; return x===2 })()`, true},
		{"shadowing let is not const", `(function(){ const c=1; return (function(){ let c=5; c=6; return c===6 })() })()`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runClass(t, tc.src); got != value.Bool(tc.want) {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, value.Bool(tc.want))
			}
		})
	}
}

// Parameter-scope TDZ: inside a default initializer, a reference to the parameter itself or a later
// one is in the dead zone (ReferenceError) — but only when the default is actually evaluated (the arg
// was undefined), and a backward reference to an already-bound parameter is fine. Plus: assignment to
// a script-level let/const before its declaration ran is a ReferenceError (putGlobal TDZ check).
func TestRunParamTDZ(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"param self-reference in default", `var t=false; var f=(x=x)=>x; try { f(); } catch(e){ t = e instanceof ReferenceError; } t`, true},
		{"param forward-reference in default", `var t=false; function f(a=b,b){ return a; } try { f(); } catch(e){ t = e instanceof ReferenceError; } t`, true},
		{"passing the arg skips the dead-zone default", `((x=x)=>x)(5) === 5`, true},
		{"backward-reference to a bound param is fine", `((a,b=a)=>b)(7) === 7`, true},
		{"assign to a let before its declaration throws", `var t=false; function f(){ x = 1; } try { f(); } catch(e){ t = e instanceof ReferenceError; } let x; t`, true},
		{"destructuring-assign to a let before declaration throws", `var t=false; function f(){ [x] = []; } try { f(); } catch(e){ t = e instanceof ReferenceError; } let x; t`, true},
		{"declaring a let destructuring at script scope still works", `let [a] = [3]; a === 3`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runClass(t, tc.src); got != value.Bool(tc.want) {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, value.Bool(tc.want))
			}
		})
	}
}
