package tls

import (
	"testing"
	"time"
)

// LateJobs makes each job of a session's goroutine wait d first, until t ends.
func LateJobs(t testing.TB, d time.Duration) {
	lateJobs.Store(int64(d))
	t.Cleanup(func() { lateJobs.Store(0) })
}
