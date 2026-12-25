//go:build !darwin

package hostos

import "time"

// ThreadTicker ticks every d for the thread that waits on it.
type ThreadTicker struct {
	d time.Duration
}

// NewThreadTicker is a ticker whose Wait sleeps the calling thread for d.
func NewThreadTicker(d time.Duration) *ThreadTicker { return &ThreadTicker{d: d} }

// Wait blocks the calling thread for d.
func (t *ThreadTicker) Wait() { SleepThread(t.d) }

// Stop ends the ticks.
func (t *ThreadTicker) Stop() {}
