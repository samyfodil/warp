package compiler

import (
	"strings"
	"testing"
)

func TestNumberFoldOperators(t *testing.T) {
	for _, src := range []string{
		`var x = 7 % 3;`, `var x = -7 % 7;`, `var x = 2 ** 10;`, `var x = 5 & 3;`, `var x = 5 | 3;`, `var x = 5 ^ 3;`,
		`var x = ~5;`, `var x = 1 << 31;`, `var x = -8 >> 1;`, `var x = -1 >>> 0;`, `var x = 1 < 2;`,
		`var x = 0 === -0;`, `var x = 1 !== 1;`, `var x = (1 + 2) * 3 % 4;`,
	} {
		d := disasmOf(t, src)
		for _, op := range []string{"MOD", "POW", "BITAND", "BITOR", "BITXOR", "BITNOT", "SHL", "SHR", "USHR", " LT", " STRICTEQ", " EQ"} {
			if strings.Contains(d, op) {
				t.Errorf("%q: runtime %s left\n%s", src, op, d)
			}
		}
	}
	if d := disasmOf(t, `var y = 3; var x = y % 3;`); !strings.Contains(d, "MOD") {
		t.Errorf("non-literal operand folded\n%s", d)
	}
}
