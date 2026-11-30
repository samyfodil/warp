package compiler

import (
	"errors"
	"testing"

	"github.com/samyfodil/warp/internal/parser"
)

// TestDuplicateLexicalNameIsEarlySyntaxError: "It is a Syntax Error if the BoundNames of
// LexicalDeclaration contains any duplicate entries" (14.7.4.1 for a ForStatement head, 14.2.1 for a
// StatementList) is an Early Error, so the host must see a throwable SyntaxError rather than
// the ErrUnsupported channel the compiler uses for coverage gaps.
//
// Only the for-head shapes reach openLexScope; the parser catches brace blocks first. Inside eval the
// difference is invisible (eval turns any compile error into a SyntaxError), so the test asserts on the
// error class at the top-level Compile API.
func TestDuplicateLexicalNameIsEarlySyntaxError(t *testing.T) {
	for _, c := range []struct {
		name, src string
		wantEarly bool // true: must be ErrEarlySyntax; false: must compile cleanly
	}{
		{"for_head_let", `for (let i = 0, i = 1; false; ) { } "ran";`, true},
		{"for_head_const", `for (const a = 1, a = 2; false; ) { } "ran";`, true},

		// Already reported correctly — pinned so the shared openLexScope stays consistent with them.
		{"block_const", `{ const a = 1, a = 2; }`, true},
		{"block_let_pattern", `let [a, a] = [1, 2];`, true},
		{"block_let_class", `{ let x; class x {} }`, true},
		{"switch_case_split", `switch (1) { case 1: let d; case 2: const d = 1; }`, true},
		{"forof_head_pattern", `for (let [a, a] of [[1, 2]]) { }`, true},

		// ── NEGATIVE rows: legal programs must still compile ─────────────────────────────
		{"for_head_distinct", `for (let i = 0, j = 1; false; ) { } "ran";`, false},
		{"for_head_var_dup", `for (var i = 0, i = 1; false; ) { } "ran";`, false}, // var redeclaration is legal
		{"same_name_sibling_blocks", `{ let a = 1; } { let a = 2; }`, false},
		{"for_head_shadows_outer", `let i = 9; for (let i = 0; false; ) { } "ran";`, false},
		{"nested_block_shadows", `{ let a = 1; { let a = 2; } }`, false},
	} {
		prog, err := parser.Parse("test.js", c.src)
		if err != nil {
			// A parser-level rejection is also a SyntaxError to the host, which is fine for a
			// wantEarly row but never acceptable for a program that must compile.
			if !c.wantEarly {
				t.Errorf("%s: parse: %v", c.name, err)
			}
			continue
		}
		_, err = Compile(prog)
		switch {
		case !c.wantEarly && err != nil:
			t.Errorf("%s: compile: %v, want success", c.name, err)
		case c.wantEarly && err == nil:
			t.Errorf("%s: compiled cleanly, want ErrEarlySyntax", c.name)
		case c.wantEarly && !errors.Is(err, ErrEarlySyntax):
			t.Errorf("%s: err = %v, want ErrEarlySyntax", c.name, err)
		}
	}
}
