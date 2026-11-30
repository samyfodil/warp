package parser

import (
	"testing"

	"github.com/samyfodil/warp/internal/ast"
)

// TestMaxCodePointEscape pins the lexer's `\u{...}` scan for the largest legal code point: the loop
// guard must not stop one digit early on `\u{10FFFF}`, leaving the closing brace unconsumed, which
// made scanString and parseStringLiteral disagree on the length and panic.
//
// Ablation: use a `value < utf8.MaxRune` guard and this test fails with
// "recovered panic: unexpected unicode length".
func TestMaxCodePointEscape(t *testing.T) {
	for _, src := range []string{`"a\u{10FFFF}b"`, `'a\u{10FFFF}b'`, `"a\u{0010FFFF}b"`, "t`a\\u{10FFFF}b`"} {
		prog, err := Parse("test.js", src)
		if err != nil {
			t.Fatalf("Parse(%s): %v", src, err)
		}
		var units []uint16
		switch x := prog.Body[0].(*ast.ExprStmt).X.(type) {
		case *ast.StringLit:
			units = x.Value
		case *ast.TaggedTemplateExpr:
			units = x.Cooked[0]
		default:
			t.Fatalf("Parse(%s): %T", src, x)
		}
		// 'a' + the surrogate pair for U+10FFFF + 'b'.
		want := []uint16{'a', 0xDBFF, 0xDFFF, 'b'}
		if len(units) != len(want) {
			t.Fatalf("Parse(%s): %d code units %v, want %d %v", src, len(units), units, len(want), want)
		}
		for i := range want {
			if units[i] != want[i] {
				t.Fatalf("Parse(%s): unit %d = %#04x, want %#04x", src, i, units[i], want[i])
			}
		}
	}
	// One past the maximum is still a SyntaxError, not a panic.
	if _, err := Parse("test.js", `"\u{110000}"`); err == nil {
		t.Fatal(`Parse("\u{110000}"): want an error`)
	}
}
