//go:build arm64 || amd64

package runtime

import (
	"fmt"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestLoadConstFar: a constant far into a big unit's pool loads in machine code.
func TestLoadConstFar(t *testing.T) {
	var b strings.Builder
	b.WriteString("function g() { var x;")
	for i := range 6000 {
		fmt.Fprintf(&b, " x = 's%d';", i)
	}
	b.WriteString(` return x; } function f(i) { return "late" + i; } var r = ""; for (var i = 0; i < 50; i++) r = f(i) + g(); r`)
	p := compileProgram(t, b.String())
	want := runGetPropProgram(t, p, false)
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpLoadConst {
			n++
		}
	}
	got := runGetPropProgram(t, p, true)
	ZZBaselineStepHook = nil
	if got != want {
		t.Fatalf("native %q, bytecode %q", got, want)
	}
	if n > 0 {
		t.Fatalf("%d LOADCONST handoffs", n)
	}
}
