//go:build arm64 || amd64

package runtime

import (
	"fmt"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestDefinePropExtension: an object literal past its direct block fills its extension cells in
// machine code, and reads, enumerates and serializes as the bytecode tier's does; its hash index is
// left to the bytecode tier.
func TestDefinePropExtension(t *testing.T) {
	lit := func(n int) string {
		var b strings.Builder
		b.WriteString("{")
		for i := range n {
			fmt.Fprintf(&b, "k%d: i + %d, ", i, i)
		}
		b.WriteString("}")
		return b.String()
	}
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"nine", `function f(i) { return ` + lit(9) + `; } var r = ""; for (var i = 0; i < 50; i++) { var o = f(i); r = Object.keys(o).join() + o.k8 + o.k0; } r`, 0},
		{"twenty five", `function f(i) { return ` + lit(25) + `; } var r = ""; for (var i = 0; i < 50; i++) { var o = f(i); r = JSON.stringify(o) + o.k24 + o.k17; } r`, 1}, // an extension cell past the allocation buffer's end
		{"thirty one", `function f(i) { return ` + lit(31) + `; } var r = 0; for (var i = 0; i < 50; i++) { var o = f(i); r += o.k30 + Object.keys(o).length; } r`, 1},      // the same
		{"past the index", `function f(i) { return ` + lit(40) + `; } var r = 0; for (var i = 0; i < 50; i++) { var o = f(i); r += o.k39 + o.k31; } r`, 450},
		{"then change", `function f(i) { return ` + lit(12) + `; } var r = ""; for (var i = 0; i < 50; i++) { var o = f(i); o.k10 = "x"; delete o.k3; o.z = 1; r = Object.entries(o).join(";"); } r`, 0},
		{"nested values", `function f(i) { return {a: 1, b: 2, c: 3, d: 4, e: 5, f: 6, g: 7, h: 8, i: {i: i}, j: [i], k: "s" + i}; } var r = 0; for (var i = 0; i < 50; i++) { var o = f(i); r += o.i.i + o.j[0] + o.k.length; } r`, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpDefineProp {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d DEFINEPROP handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
