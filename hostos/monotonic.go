//go:build !windows

package hostos

import "time"

var monotonicStart = time.Now()

// Monotonic is the process's monotonic clock in nanoseconds from an arbitrary start, for the
// engine's own measurements, which no host answers for.
func Monotonic() int64 { return int64(time.Since(monotonicStart)) }
