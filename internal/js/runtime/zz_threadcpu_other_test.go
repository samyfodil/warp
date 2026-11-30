//go:build !linux

package runtime

import "time"

// Wall clock, not thread CPU time — the probes compile and run off Linux, but their
// timings include time spent descheduled. Swap in GetThreadTimes/thread_info if a Windows or macOS
// timing ever has to arbitrate a small delta.
func threadCPUNanos() int64 { return time.Now().UnixNano() }
