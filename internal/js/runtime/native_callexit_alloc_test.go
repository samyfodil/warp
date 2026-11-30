//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// A native function's call of a host builtin allocates nothing in Go: the driver takes the call's
// operand region, its carried values and its argument vector from the VM's scratch, which each call
// exit leaves as it found it once the call is dispatched. Both tiers: optimized code and baseline code.
//
// Ablate: allocate the region, the carried values and the argument vector with make again; each host
// call allocates 2.
func TestNativeCallExitAllocatesNothing(t *testing.T) {
	const src = `function f(n) { var s = 0; for (var i = 0; i < n; i++) s += Math.clz32(i); return s } f(10); f(10); f(10); f(10); f`
	for _, baseline := range []bool{false, true} {
		name := "optimized"
		if baseline {
			name = "baseline"
		}
		t.Run(name, func(t *testing.T) {
			defer SetBaselineForTest(baseline)()
			p := compileProgram(t, src)
			v := New(mem.New(1<<24, 1<<18), WithNative())
			if baseline {
				if err := v.LoadProgram(p); err != nil {
					t.Fatal(err)
				}
			} else if err := v.LoadProgram(p); err != nil {
				t.Fatal(err)
			}
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			f, err := v.Run()
			if err != nil {
				t.Fatal(err)
			}
			const n = 1000
			arg := []value.Value{value.Number(n)}
			var got value.Value
			allocs := testing.AllocsPerRun(20, func() {
				got, err = v.Call(f, value.Undefined, arg)
			})
			if err != nil {
				t.Fatal(err)
			}
			if !got.IsNumber() || got.Number() != 23023 {
				t.Fatalf("f(%d) = %v, want 23023", n, got)
			}
			if perCall := allocs / n; perCall > 0.01 {
				t.Fatalf("%.2f allocations per host call (%.0f per run of %d), want none", perCall, allocs, n)
			}
		})
	}
}
