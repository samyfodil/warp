//go:build amd64

package runtime

import "testing"

// A MAPPED `arguments` object (sloppy, non-arrow, SIMPLE parameter list) aliases arguments[i] to
// the i-th parameter binding, in BOTH directions, for the positions actually passed. compile lowers
// such a callee, so the native bind builds the shared boxes itself (vm.mappedArgBoxes); this battery
// says it builds them correctly.
//
// Every expectation below was taken from node, not from reading warp: see the sibling table in
// TestMappedArgumentsMatchNode's comment. The load-bearing cases are the ones where the alias must
// NOT exist -- an index past the argument count, a strict callee, a non-simple parameter list, and
// a position severed by delete or by a non-writable redefinition -- because a bind that boxes too
// eagerly passes every aliasing test and fails only those.
func TestMappedArgumentsTierAgreement(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		want      float64
	}{
		// --- the alias exists, both directions -------------------------------------------------
		{"param write is seen by arguments", `(function(){ function f(a){ a = 7; return arguments[0]; } return f(1); })()`, 7},
		{"arguments write is seen by param", `(function(){ function f(a){ arguments[0] = 9; return a; } return f(1); })()`, 9},
		{"alias holds for 2nd param", `(function(){ function f(a,b){ b = 5; return arguments[1]; } return f(1,2); })()`, 5},
		{"alias under a loop (lowered body)", `(function(){ function f(a){ var s=0; for(var i=0;i<50;i=i+1){ a=i; s=s+arguments[0]; } return s; } return f(0); })()`, 1225},

		// --- length is argc, not numFormals ----------------------------------------------------
		{"length is actual argc", `(function(){ function f(a){ return arguments.length; } return f(1,2,3); })()`, 3},
		{"length with fewer args", `(function(){ function f(a,b,c){ return arguments.length; } return f(1); })()`, 1},
		{"the 1483x shape", `(function(){ function sum(a){ var t=a; for(var j=1;j<arguments.length;j=j+1){ t=t+j; } return t; } var s=0; for(var i=0;i<1000;i=i+1){ s=s+sum(i,1,2); } return s; })()`, 502500},

		// --- NO alias past the argument count --------------------------------------------------
		{"unpassed param is not mapped", `(function(){ function f(a,b){ b = 4; return arguments.length; } return f(1); })()`, 1},
		{"extra arg is readable, not a param", `(function(){ function f(a){ return arguments[1]; } return f(1,8); })()`, 8},

		// --- NO alias when the object is unmapped ----------------------------------------------
		{"strict is unmapped", `(function(){ "use strict"; function f(a){ a = 7; return arguments[0]; } return f(1); })()`, 1},
		{"default param unmaps", `(function(){ function f(a, b = 2){ a = 7; return arguments[0]; } return f(1); })()`, 1},
		{"rest param unmaps", `(function(){ function f(a, ...r){ a = 7; return arguments[0]; } return f(1); })()`, 1},
		{"destructured param unmaps", `(function(){ function f([a]){ a = 7; return arguments[0][0]; } return f([1]); })()`, 1},

		// --- the alias can be SEVERED ----------------------------------------------------------
		{"delete severs the alias", `(function(){ function f(a){ delete arguments[0]; a = 7; return arguments[0] === undefined ? 1 : 0; } return f(1); })()`, 1},
		{"non-writable redefine severs", `(function(){ function f(a){ Object.defineProperty(arguments,"0",{writable:false}); a = 7; return arguments[0]; } return f(1); })()`, 1},

		// --- duplicate names: only the LAST is mapped ------------------------------------------
		{"duplicate param, last wins", `(function(){ function f(a,a){ a = 7; return arguments[1]; } return f(1,2); })()`, 7},
		{"duplicate param, first unmapped", `(function(){ function f(a,a){ a = 7; return arguments[0]; } return f(1,2); })()`, 1},

		// --- dead-code arguments: the case the old gate existed for -----------------------------
		{"arguments in dead code", `(function(){ var f = function(arg){ this.foo = arg; return 0; this.bar = arguments[1]; }; return new f(1,2).foo; })()`, 1},
		{"arguments after throw", `(function(){ var f = function(arg){ this.foo = arg; return arg; this.bar = arguments[0]; }; return f(3); })()`, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := runBothTiers(t, tc.src)
			if got[0] != got[1] {
				t.Fatalf("TIER DIVERGENCE bytecode=%v native=%v", got[0], got[1])
			}
			if !got[1].IsNumber() || got[1].Number() != tc.want {
				t.Fatalf("got %v, want %v (both tiers agreed, so BOTH are wrong)", got[1], tc.want)
			}
		})
	}
}
