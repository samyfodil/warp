package runtime

import "testing"

// TestForInLowered covers `for (k in o)` on the native tier. It needed TWO ops lowered: OpEnumKeys
// (the key snapshot) and OpForInAlive (the per-iteration deletion re-check). The census only named
// ENUMKEYS because that is the one it reached first; lowering it alone just moved the bail.
//
// for-in is mostly edge cases, and the ones that matter here are the ones a naive "list the keys"
// implementation gets wrong: integer keys come first in ascending order regardless of insertion,
// an own key SHADOWS a prototype key of the same name (visited once, in the own position), a
// non-enumerable key is skipped, and a key DELETED mid-loop before it is reached must not be
// visited — that last one is the whole reason OpForInAlive exists.
func TestForInLowered(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"insertion order", `(function(){var o={a:1,b:2,c:3};var s="";for(var k in o){s=s+k}return s})()`, "abc"},
		{"integer keys first, ascending", `(function(){var o={2:1,0:1,1:1,x:1};var s="";for(var k in o){s=s+k+","}return s})()`, "0,1,2,x,"},
		{"own then inherited", `(function(){var p={inh:1};var o=Object.create(p);o.own=2;var s="";for(var k in o){s=s+k+","}return s})()`, "own,inh,"},
		{"own shadows prototype", `(function(){var p={x:1};var o=Object.create(p);o.x=2;var s="";for(var k in o){s=s+k+","}return s})()`, "x,"},
		// the deletion guard: b is deleted on the first iteration, before it would be visited.
		{"key deleted mid-loop is skipped", `(function(){var o={a:1,b:2,c:3};var s="";for(var k in o){delete o.b;s=s+k}return s})()`, "ac"},
		{"non-enumerable skipped", `(function(){var o={};Object.defineProperty(o,"h",{value:1,enumerable:false});o.v=2;var s="";for(var k in o){s=s+k}return s})()`, "v"},
		{"nullish source yields nothing", `(function(){var s="";for(var k in null){s=s+k}for(var k2 in undefined){s=s+k2}return "["+s+"]"})()`, "[]"},
		{"number source yields nothing", `(function(){var s="";for(var k in 5){s=s+k}return "["+s+"]"})()`, "[]"},
		{"string source yields indices", `(function(){var s="";for(var k in "ab"){s=s+k}return s})()`, "01"},
		{"body reads through the key", `(function(){var o={a:1,b:2};var s=0;for(var k in o){s=s+o[k]}return String(s)})()`, "3"},
		{"continue in body", `(function(){var o={a:1,b:2,c:3};var s="";for(var k in o){if(k==="a")continue;s=s+k}return s})()`, "bc"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bc, nat := runStringTiers(t, tc.src)
			if bc != nat {
				t.Fatalf("tier divergence: bytecode=%q native=%q", bc, nat)
			}
			if bc != tc.want {
				t.Fatalf("got %q, want %q", bc, tc.want)
			}
		})
	}
}
