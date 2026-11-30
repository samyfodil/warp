//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestBaselineKernelJumps: baseline code is placed in a direct jump's reach of the kernels where the
// platform allows and jumps to them so, and code linked to enter them through the kernel table
// instead (what code placed out of that reach gets) gives the same.
func TestBaselineKernelJumps(t *testing.T) {
	p := compileProgram(t, `class P { constructor(x) { this.x = x; } get y() { return this.x * 2; } }
		function f(o, i) { return o.y + (i & 7) + (i | 1) + (o instanceof P ? 1 : 0) + [i, i + 1][1]; }
		var s = 0; for (let i = 0; i < 200; i++) { const o = new P(i); s += f(o, i) + (o.x === i ? 1 : 0); } s`)
	want := runGetPropProgram(t, p, false)
	for _, indirect := range []bool{!kernelsNear(), true} {
		v := New(mem.New(1<<24, 1<<18), boolOpt(true)...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		if indirect {
			v.base = &baselineState{refused: map[int]bool{}}
			v.base.linker.SetIndirect(true)
		}
		r, err := v.Run()
		if err != nil {
			t.Fatal(err)
		}
		if got := v.ToString(value.Value(r)); got != want || v.base == nil || v.base.linker.Indirect() != indirect {
			t.Fatalf("indirect %v: native %q, bytecode %q, linked indirect %v", indirect, got, want, v.base != nil && v.base.linker.Indirect())
		}
	}
}
