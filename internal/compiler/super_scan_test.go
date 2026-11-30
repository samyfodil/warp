package compiler

import (
	"testing"

	"github.com/samyfodil/warp/internal/parser"
)

// evalLexicalUse must report super / new.target in the region governed by the caller's context — the
// eval's top level and any nested ARROW (both are lexical) — but NOT inside a nested non-arrow function,
// method, or class, which establishes its own context.
func TestEvalLexicalUse(t *testing.T) {
	cases := []struct {
		src                        string
		wantProp, wantCall, wantNT bool
	}{
		{`super.x;`, true, false, false},
		{`super["x"];`, true, false, false},
		{`super.x = 1;`, true, false, false},
		{`super();`, false, true, false},
		{`new.target;`, false, false, true},
		{`var f = () => super.x;`, true, false, false},       // arrow inherits → descend
		{`var f = () => () => super();`, false, true, false}, // nested arrows still inherit
		{`var f = () => new.target;`, false, false, true},    // new.target is lexical too
		// A non-arrow function establishes its own context. `function(){ super.x }` is rejected by the
		// parser's SuperProperty early error, so the super sits in a nested METHOD, which is legal anywhere.
		{`var f = function(){ var o = { m(){ super.x; } }; };`, false, false, false},
		{`var f = function(){ new.target; };`, false, false, false}, // own context, not reported
		{`var o = { m(){ super.x; } };`, false, false, false},       // method: own context, not reported
		{`class C extends B { m(){ super.x; } }`, false, false, false},
		{`1 + 2;`, false, false, false},
		{`if (x) { super.x; }`, true, false, false}, // blocks are transparent
	}
	for _, tc := range cases {
		// ParseEval, not Parse: these snippets ARE eval code, and a Script's top level has no
		// [[HomeObject]] — `super.x` there is an early SyntaxError, while in eval code the caller's
		// context decides (which is exactly what evalLexicalUse feeds).
		prog, err := parser.ParseEval("t.js", tc.src, false)
		if err != nil {
			t.Fatalf("%s: parse: %v", tc.src, err)
		}
		prop, call, nt, _ := evalLexicalUse(prog.Body)
		if prop != tc.wantProp || call != tc.wantCall || nt != tc.wantNT {
			t.Errorf("%s: got prop=%v call=%v nt=%v, want prop=%v call=%v nt=%v", tc.src, prop, call, nt, tc.wantProp, tc.wantCall, tc.wantNT)
		}
	}
}
