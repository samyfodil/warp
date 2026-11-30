package runtime

const (
	clockRealtime   = 0
	clockMonotonic  = 6
	clockProcessCPU = 12
	clockThreadCPU  = 16
)

// clockIDs are the clocks warp reads on macOS; CPython's CLOCK_MONOTONIC_RAW and CLOCK_UPTIME_RAW
// need libc's clock_gettime, which a pure-Go build does not call.
var clockIDs = []struct {
	name string
	id   int64
}{{"CLOCK_MONOTONIC", 6}, {"CLOCK_PROCESS_CPUTIME_ID", 12}, {"CLOCK_REALTIME", 0}, {"CLOCK_THREAD_CPUTIME_ID", 16}}
