package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// A generator's HEAP frame must be walked by its exit map while its entry segment runs lowered.
// markRoots applies exit maps inside mem.WalkFrames (STACK only); a generator's TagFrame is reached
// through markGeneratorFrame, which reads slots as {kind, payload} pairs. While the entry segment
// runs lowered the kind lanes are STALE, so that walk would FORGE refs. Reachable only when the entry
// segment is non-trivial (destructuring params compile an IteratorClose region with service exits).
func TestGeneratorEntryLoweredHeapFrameGC(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		want      value.Value
	}{
		// Destructured params: the entry segment runs the iterator protocol, so it has exits
		// BEFORE the park — the only window in which the frame is both lowered and scanned.
		{"destructured params", `(function(){ function* g([a, b], [c, d]) { yield a + b + c + d }
			return g([1,2],[3,4]).next().value })()`, value.Number(10)},
		// Nested pattern: a deeper IteratorClose region, more exits in the entry segment.
		{"nested pattern", `(function(){ function* g([[a, b], c]) { yield a + b + c }
			return g([[1,2],3]).next().value })()`, value.Number(6)},
		// Objects flowing through the destructuring, so a forged or dropped ref has something
		// live to corrupt rather than only numbers.
		{"object elements", `(function(){ function* g([o, p]) { yield o.v + p.v }
			return g([{v:5},{v:6}]).next().value })()`, value.Number(11)},
		// Drive the generator to completion after the park, so a frame corrupted during the entry
		// segment is actually observed by the body rather than dying with it.
		{"resumed after park", `(function(){ function* g([a, b]) { var s = a + b; yield s; yield s * 2 }
			var it = g([3,4]); var x = it.next().value; var y = it.next().value; return x + y })()`, value.Number(21)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			var want value.Value
			for i, opts := range [][]Option{nil, {WithNative()}} {
				m := mem.New(1<<22, 1<<16)
				m.SetGCStress(true) // collect at EVERY safe point, including the entry segment's exits
				v := New(m, opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatalf("InstallBuiltins: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("tier %d: %v", i, err)
				}
				if i == 0 {
					want = got
					if got != tc.want {
						t.Fatalf("bytecode oracle got %v, want %v", got, tc.want)
					}
					continue
				}
				if got != want {
					t.Fatalf("tier %d: %v, want %v", i, got, want)
				}
				// Tri-tier agreement is satisfied by a silent fallback to runEntry's BYTECODE arm; entryLoweredRuns
				// is the positive signal the lowered arm drove it. Asserted on NATIVE only: loweredEntryProg admits a
				// handler-bearing entry segment on the native tier alone (the catch is driver-local in driveNative).
				if i == 1 && v.entryLoweredRuns == 0 {
					t.Fatalf("native: the entry segment never took the LOWERED arm (entryLoweredRuns=0) — " +
						"loweredEntryProg refused it, so the heap frame was never walked while lowered")
				}
			}
		})
	}
}
