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
			if n > c.handoffs && boundsHold() {
				t.Fatalf("%d DEFINEPROP handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}

// TestDefinePropOverwrite: a define of a name the object holds as a plain data entry writes the value
// over the entry's in machine code, in the direct block, an extension cell or through the hash index,
// shaped or not, and keeps the entry's place; other entries of the name are left to the bytecode tier.
func TestDefinePropOverwrite(t *testing.T) {
	lit := func(n int, extra string) string {
		var b strings.Builder
		b.WriteString("{")
		for i := range n {
			fmt.Fprintf(&b, "k%d: i + %d, ", i, i)
		}
		b.WriteString(extra + "}")
		return b.String()
	}
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"direct", `function f(i) { return {a: i, b: 2, a: i + 1, c: 3, b: "x" + i}; } var r = ""; for (var i = 0; i < 50; i++) { var o = f(i); r = JSON.stringify(o) + Object.keys(o).join(); } r`, 0},
		{"computed", `var k = "a"; function f(i) { return {a: i, b: 2, [k]: i + 1}; } var r = ""; for (var i = 0; i < 50; i++) { var o = f(i); r = JSON.stringify(o); } r`, 0},
		{"extension", `function f(i) { return ` + lit(12, `k10: "x" + i, k0: [i]`) + `; } var r = ""; for (var i = 0; i < 50; i++) { var o = f(i); r = Object.entries(o).join(";"); } r`, 0},
		{"hash index", `function f(i) { return ` + lit(40, `k35: "x" + i, k2: {i: i}`) + `; } var r = ""; for (var i = 0; i < 50; i++) { var o = f(i); r = JSON.stringify(o); } r`, 50}, // the append that makes the index
		{"spread", `var base = {a: 0, b: 1, c: 2}; function f(i) { return {...base, b: i}; } var r = ""; for (var i = 0; i < 50; i++) { var o = f(i); r = JSON.stringify(o) + Object.keys(o).join(); } r`, 0},
		{"accessor", `function f(i) { return {get a() { return 1; }, a: i}; } var r = ""; for (var i = 0; i < 50; i++) { var o = f(i); r = JSON.stringify(Object.getOwnPropertyDescriptor(o, "a")); } r`, 50},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpDefineProp || op == bytecode.OpDefineIndex {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs && boundsHold() {
				t.Fatalf("%d DEFINEPROP handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
