//go:build arm64 || amd64

package runtime

import (
	"fmt"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestGetPropFarName: a read whose name constant's inline cache entry lies past a 12-bit scaled load
// offset (arm64's, from the 455th constant on) probes the receiver's own entry inline all the same,
// and reads what the bytecode tier reads.
func TestGetPropFarName(t *testing.T) {
	var src strings.Builder
	src.WriteString("var big = {};")
	for i := range 600 {
		fmt.Fprintf(&src, "big.n%d = %d;", i, i)
	}
	src.WriteString(`var p = {n598: 2, n599: 3}; function f(o) { return o.n599 + o.n598; }
		var r = 0; for (var i = 0; i < 60; i++) r += f(p); r`)
	p := compileProgram(t, src.String())
	want := runGetPropProgram(t, p, false)
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpGetProp {
			n++
		}
	}
	got := runGetPropProgram(t, p, true)
	ZZBaselineStepHook = nil
	if got != want {
		t.Fatalf("native %q, bytecode %q", got, want)
	}
	if n > 0 {
		t.Fatalf("%d GETPROP handoffs, want none", n)
	}
}
