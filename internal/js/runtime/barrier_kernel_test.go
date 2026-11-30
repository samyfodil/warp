//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestRememberedStores: a reference stored into a builtin (tenured) object takes mem.Barrier on the
// bytecode tier once; with the object in the remembered set, later stores stay in machine code.
func TestRememberedStores(t *testing.T) {
	for _, c := range []struct {
		name, src string
		ops       []bytecode.Op
		handoffs  int
	}{
		{"setprop", `function f(o, v) { o.zzk = v; } var O = WeakRef.prototype; O.zzk = 0; var r = 0; for (var i = 0; i < 50; i++) { f(O, {i: i}); r += O.zzk.i; } r`,
			[]bytecode.Op{bytecode.OpSetProp}, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				for _, o := range c.ops {
					if op == o {
						n++
					}
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
