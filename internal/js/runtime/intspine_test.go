//go:build amd64 || arm64

package runtime

// Tri-diff tests for the typed integer loop spines (internal/compile/intspine.go): each shape runs on all three tiers and must agree.
// The shapes pin the pass's boundary conditions — domain seams (a loop value observed
// after the loop, an index feeding a service argument), the sound fallbacks (a
// loop-invariant-but-not-const bound, a captured counter, fractional/negative values),
// range-proof edges around 2^31/2^32, and descending loops.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func TestRunNativeIntSpine(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// The headline shapes: int induction + int accumulator, loop-exit value observed.
		{"let loop sum", "(function(){ let s = 0; for (let i = 0; i < 1000; i = i + 1) { s = s + i; } return s })()", value.Number(499500)},
		{"exit value is the counter", "(function(){ var i = 0; while (i < 7) { i = i + 1; } return i })()", value.Number(7)},
		// Index math derived from the induction (band) feeding an element store, and the
		// stored VALUE being the int counter (the u32tof staging seam).
		{"index store", "(function(){ var a = [0,0,0,0,0,0,0,0]; for (var i = 0; i < 100; i = i + 1) { a[i & 7] = i; } return a[3] + a[7] })()", value.Number(194)},
		// The index feeding a SERVICE argument (a[i] on a sparse/miss path → SvcSetIndex).
		{"index to service arg", "(function(){ var a = []; for (var i = 0; i < 5; i = i + 1) { a[i] = i * 2; } return a[4] })()", value.Number(8)},
		// Loop-invariant but NOT const bound: the web is service-fed — stays f64, must
		// still run right on every tier.
		{"non-const bound", "(function(){ var o = {n: 6}; var s = 0; for (var i = 0; i < o.n; i = i + 1) { s = s + 1; } return s })()", value.Number(6)},
		// The counter leaks into a closure: the capture pre-pass boxes it, box ops demote
		// the web — sound fallback.
		{"captured counter", "(function(){ var s = 0; for (var i = 0; i < 4; i = i + 1) { var f = function(){ return i }; s = s + f(); } return s })()", value.Number(6)},
		// Negative step (descending induction, lower-bound guard).
		{"descending", "(function(){ var s = 0; for (var i = 10; i > 0; i = i - 1) { s = s + i; } return s })()", value.Number(55)},
		// Fractional step: not an integer — must stay f64 and stay exact.
		{"fractional step", "(function(){ var s = 0; for (var i = 0; i < 3; i = i + 0.5) { s = s + 1; } return s })()", value.Number(6)},
		// Negative seed: outside the proven domain (v1 is non-negative only).
		{"negative seed", "(function(){ var s = 0; for (var i = -3; i < 3; i = i + 1) { s = s + i; } return s })()", value.Number(-3)},
		// Range edges: a bound at 2^31 still compares correctly whether or not it proves;
		// an accumulator crossing 2^31 must not wrap.
		{"big bound early break", "(function(){ var i = 0; while (i < 2147483648) { i = i + 1; if (i > 3) { break; } } return i })()", value.Number(4)},
		{"accumulator past 2^31", "(function(){ var s = 2147483000; for (var i = 0; i < 1000; i = i + 1) { s = s + 1000000; } return s })()", value.Number(3147483000)},
		// The boolean of an int compare consumed as a VALUE (not just branched on).
		{"compare as value", "(function(){ var c = 0; for (var i = 0; i < 5; i = i + 1) { c = c + (i < 3 ? 1 : 0); } return c })()", value.Number(3)},
		// Equality guards on the int domain.
		{"eq guard", "(function(){ var hits = 0; for (var i = 0; i < 10; i = i + 1) { if (i == 7) { hits = hits + 1; } } return hits })()", value.Number(1)},
		// Nested counted loops: inner re-seeds per outer iteration (the accumulator rule's
		// seed-reachability check must reject bounding s by the INNER trip count alone).
		{"nested loops", "(function(){ var s = 0; for (var i = 0; i < 4; i = i + 1) { for (var j = 0; j < 4; j = j + 1) { s = s + 1; } } return s })()", value.Number(16)},
		// A seed INSIDE the loop that the latch increments before the clamp sees it: the counter
		// leaves at 101, past the clamp's 2 + 1, and a product after the loop that the stamp
		// [0, 100] kept under 2^32 must not wrap.
		{"seed inside the loop", "(function(){ var i; for (i = 0; i < 3; i = i + 1) { if (i == 1) { i = 100; } } return i * 42949672 })()", value.Number(4337916872)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<24, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			bc := run()
			nat := run(WithNative())
			if bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}
