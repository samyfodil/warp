package runtime

import "time"

// Wall clock — Windows has no Getrusage. Use GetProcessTimes if a Windows timing ever
// has to arbitrate a small delta.
func cpuMicros() int64 { return time.Now().UnixMicro() }
