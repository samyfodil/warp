package runtime

// Does the for-of fast-path guard pass for the benchmark shape? Either the guard fails and the slow
// protocol runs, or the fast path is itself much worse than a hand-written indexed loop; this
// distinguishes the two.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func TestZZForOfFastGuardFires(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"plain array literal", `(function(){var a=[1,2,3,4,5,6,7,8]; return a;})()`},
		{"the xbench array", `(function(){var a=[1,2,3,4,5,6,7,8]; var s=0; for(const x of a){s+=x;} return a;})()`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			v := New(mem.New(1<<22, 1<<16))
			if err := v.LoadProgram(p); err != nil {
				t.Fatal(err)
			}
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if got.Kind != value.KindObject {
				t.Fatalf("expected an array back, kind=%d", got.Kind)
			}
			t.Logf("  forOfArrayFastEligible = %v", v.forOfArrayFastEligible(got))
		})
	}
}
