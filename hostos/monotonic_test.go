package hostos

import (
	"slices"
	"testing"
)

// TestMonotonicResolution: the clock moves forward in steps of microseconds at most, which the
// engine's timings of short work (the heap controller's collections) need.
func TestMonotonicResolution(t *testing.T) {
	steps := make([]int64, 201)
	for i := range steps {
		t0 := Monotonic()
		t1 := t0
		for t1 == t0 {
			t1 = Monotonic()
		}
		if t1 < t0 {
			t.Fatalf("the clock went back from %d to %d", t0, t1)
		}
		steps[i] = t1 - t0
	}
	slices.Sort(steps)
	if median := steps[len(steps)/2]; median > 10_000 {
		t.Errorf("median step %dns, want under 10us", median)
	}
}
