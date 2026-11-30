package compiler

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestStrConcatFold pins the compile-time folding of `+` chains of string literals into a single
// string constant: no runtime OpAdd/OpConcatStr remains, and a mixed operand (a non-literal or a
// non-`+`) falls through to the runtime `+`. Pure literals ⇒ no side effects ⇒ folding is sound.
func TestStrConcatFold(t *testing.T) {
	cases := []struct {
		src            string
		wantRuntimeAdd bool // expect a runtime ADD/CONCATSTR still present?
	}{
		{`var x = "a" + "b";`, false},
		{`var x = "a" + "b" + "c" + "d";`, false},
		{`var x = "" + "z";`, false},
		{`var y = 5; var x = "a" + y;`, true},       // mixed → runtime
		{`var y = 5; var x = "a" + "b" + y;`, true}, // outer + is mixed → runtime (inner "a"+"b" still folds)
		{`var y = 5; var x = y + "a";`, true},
	}
	for _, tc := range cases {
		d := bytecode.Disassemble(compileSrc(t, tc.src))
		has := strings.Contains(d, "ADD") || strings.Contains(d, "CONCATSTR")
		if has != tc.wantRuntimeAdd {
			t.Errorf("%q: runtime-add=%v, want %v\n%s", tc.src, has, tc.wantRuntimeAdd, d)
		}
	}
}
