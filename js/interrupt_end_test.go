package js

import (
	"errors"
	"testing"
)

// An Interrupt made after a call's last check of the interrupt word, as the call finishes, fails that
// call: the end of the call withdraws the request, which then stopped neither it nor the next.
//
// Ablate: make endInterrupts in runtime.go only disarmLimits, and the first call returns nil.
func TestInterruptAsACallEnds(t *testing.T) {
	for _, tier := range pollTiers {
		t.Run(tier.name, func(t *testing.T) {
			r := newRT(t, tier.opts...)
			defer r.Close()
			if err := r.Set("interrupt", func() { r.Interrupt() }); err != nil {
				t.Fatal(err)
			}
			if _, err := r.RunString(`interrupt()`); !errors.Is(err, ErrInterrupted) {
				t.Fatalf("the call that interrupted itself: %v, want ErrInterrupted", err)
			}
			if _, err := r.RunString(`0`); err != nil {
				t.Fatalf("the next call: %v, want nil", err)
			}
		})
	}
}
