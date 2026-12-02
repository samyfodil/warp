package runtime

import (
	"testing"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/py/compiler"
)

// TestSigTimerLateGoroutine: an ITIMER_REAL timer whose deadline passed while the goroutine that waits
// for it has not run (a loaded box) has fired for whoever looks: getitimer, setitimer replacing it, and a
// sleep that ends after it, as the kernel's timer fires at its deadline.
func TestSigTimerLateGoroutine(t *testing.T) {
	art, err := compiler.Compile("pass", "t.py")
	if err != nil {
		t.Fatal(err)
	}
	r, err := New(art, Options{Host: hostos.Real()})
	if err != nil {
		t.Fatal(err)
	}
	if r.sigNum("SIGALRM") == 0 {
		t.Skipf("%s has no SIGALRM and no interval timers", r.platform())
	}
	alrm := uint64(1) << uint(r.sigNum("SIGALRM")-1)
	late := func() {
		r.sigPending.And(^alrm)
		r.sigs().timers[0] = &sigTimer{stop: make(chan struct{}), deadline: time.Now().Add(-time.Millisecond)}
	}
	for _, c := range []struct {
		name string
		look func()
	}{
		{"getitimer", func() {
			if left, ival := r.sigTimerRemaining(0); left != 0 || ival != 0 {
				t.Errorf("getitimer: (%v, %v), want (0, 0)", left, ival)
			}
		}},
		{"setitimer", func() { r.sigSetTimer(0, 0, 0) }},
		{"sleep", func() {
			if _, err := r.block(nil, time.Now().Add(time.Millisecond)); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		late()
		c.look()
		if r.sigPending.Load()&alrm == 0 {
			t.Errorf("%s: SIGALRM not raised by a timer past its deadline", c.name)
		}
		if r.sigs().timers[0] != nil {
			t.Errorf("%s: the fired timer is still set", c.name)
		}
	}
}
