package js

import (
	"errors"
	"testing"
	"time"
)

// String.prototype.normalize's kernel polls in its passes over a run of non-starters, not once per
// run: over one run of 2^21 of them, a call stops within a fifth of its running time of an Interrupt
// that comes at any point of it.
//
// Ablate: drop the Polls from the canonical-order loops of internal/kbuild/defs/js_normalize.go (and
// go generate), and an Interrupt in that pass waits for its end, a third of the call.
func TestNormalizePollsEachPass(t *testing.T) {
	for _, tier := range pollTiers {
		t.Run(tier.name, func(t *testing.T) {
			r := newRT(t, append([]Option{WithMemoryLimit(1 << 30)}, tier.opts...)...)
			defer r.Close()
			if _, err := r.RunString(`function f(s) { return s.normalize("NFD") }
for (var k = 0; k < 3000; k++) f("é")
var big = "a" + "̣́".repeat(1 << 20)`); err != nil {
				t.Fatal(err)
			}
			var full time.Duration
			for i := range 3 {
				t0 := time.Now()
				if _, err := r.RunString(`f(big)`); err != nil {
					t.Fatal(err)
				}
				if d := time.Since(t0); i == 0 || d < full {
					full = d
				}
			}
			bound := full / 5
			for i := 1; i < 20; i++ {
				at := full * time.Duration(i) / 20
				lag := runOnAfterInterrupt(t, r, at)
				for range 2 {
					if lag <= bound {
						break
					}
					lag = min(lag, runOnAfterInterrupt(t, r, at))
				}
				if lag > bound {
					t.Errorf("an Interrupt %v into a %v call: it ran on for %v, want under %v", at, full, lag, bound)
				}
			}
		})
	}
}

// runOnAfterInterrupt runs f(big) with an Interrupt at about at into it and returns how long the call
// went on after the Interrupt: until it stopped, or returned.
func runOnAfterInterrupt(t *testing.T, r *Runtime, at time.Duration) time.Duration {
	t.Helper()
	sent := make(chan time.Time, 1)
	timer := time.AfterFunc(at, func() {
		when := time.Now()
		r.Interrupt()
		sent <- when
	})
	_, err := r.RunString(`f(big)`)
	end := time.Now()
	if timer.Stop() {
		return 0
	}
	when := <-sent
	if err == nil {
		// The Interrupt came after the call's last poll, or after it returned: it stops the next call.
		if _, err := r.RunString(`0`); !errors.Is(err, ErrInterrupted) {
			t.Fatalf("the call after a late Interrupt: %v, want ErrInterrupted", err)
		}
	} else if !errors.Is(err, ErrInterrupted) {
		t.Fatalf("err = %v, want ErrInterrupted", err)
	}
	return max(end.Sub(when), 0)
}
