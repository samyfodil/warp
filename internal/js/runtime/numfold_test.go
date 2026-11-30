package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

const sameJS = `(function(r1, r2){ if (r1 !== r1) return r2 !== r2; return r1 === r2 && 1 / r1 === 1 / r2; })`

// A literal expression folded by the compiler must equal, bit for bit, what the VM computes for the
// same operands at run time.
func TestFoldedNumberOpsMatchRuntime(t *testing.T) {
	operands := []string{"0", "-0", "1", "-1", "2", "3", "7", "-7", "0.5", "-2.5", "31", "32", "33", "2147483647", "-2147483648",
		"4294967295", "4294967296", "1e21", "-1e21", "9007199254740993", "1e300", "NaN", "Infinity", "-Infinity"}
	ops := []string{"%", "**", "&", "|", "^", "<<", ">>", ">>>", "<", "<=", ">", ">=", "==", "!=", "===", "!=="}
	for _, op := range ops {
		for _, a := range operands {
			for _, b := range operands {
				if a == "NaN" || b == "NaN" || a == "Infinity" || b == "Infinity" || a == "-Infinity" || b == "-Infinity" {
					// not literals: the identifiers are runtime lookups, so use unary-free literal forms
					a, b := lit(a), lit(b)
					check(t, op, a, b)
					continue
				}
				check(t, op, a, b)
			}
		}
	}
	for _, u := range []string{"~0", "~-1", "~4294967295", "~1e21", "~0.5", "~-0"} {
		src := sameJS + `(` + u + `, (function(a){ return ~a; })(` + u[1:] + `))`
		if got := runSrc(t, src); got != value.True {
			t.Errorf("%s: folded result differs from run time", u)
		}
	}
}

func lit(s string) string {
	switch s {
	case "NaN":
		return "(0/0)"
	case "Infinity":
		return "(1/0)"
	}
	return "(-1/0)"
}

func check(t *testing.T, op, a, b string) {
	t.Helper()
	src := sameJS + `(` + `(` + a + `) ` + op + ` (` + b + `), (function(x, y){ return x ` + op + ` y; })(` + a + `, ` + b + `))`
	if got := runSrc(t, src); got != value.True {
		t.Errorf("%s %s %s: folded result differs from run time", a, op, b)
	}
}
