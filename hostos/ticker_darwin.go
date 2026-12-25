package hostos

import (
	"time"

	"golang.org/x/sys/unix"
)

// ThreadTicker ticks every d for the thread that waits on it.
type ThreadTicker struct {
	kq int
	d  time.Duration
}

// NewThreadTicker is a periodic kqueue timer marked critical: the kernel coalesces a background
// process's sleeps into a few wakeups a second, as it would a plain timer, but not this one.
func NewThreadTicker(d time.Duration) *ThreadTicker {
	t := &ThreadTicker{kq: -1, d: d}
	kq, err := unix.Kqueue()
	if err != nil {
		return t
	}
	ev := []unix.Kevent_t{{Ident: 1, Filter: unix.EVFILT_TIMER, Flags: unix.EV_ADD | unix.EV_ENABLE,
		Fflags: unix.NOTE_USECONDS | unix.NOTE_CRITICAL, Data: max(d.Microseconds(), 1)}}
	if _, err := unix.Kevent(kq, ev, nil, nil); err != nil {
		unix.Close(kq)
		return t
	}
	t.kq = kq
	return t
}

// Wait blocks the calling thread until the next tick.
func (t *ThreadTicker) Wait() {
	if t.kq < 0 {
		SleepThread(t.d)
		return
	}
	var ev [1]unix.Kevent_t
	for {
		if _, err := unix.Kevent(t.kq, nil, ev[:], nil); err != unix.EINTR {
			return
		}
	}
}

// Stop ends the ticks.
func (t *ThreadTicker) Stop() {
	if t.kq >= 0 {
		unix.Close(t.kq)
		t.kq = -1
	}
}
