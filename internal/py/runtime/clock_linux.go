package runtime

const (
	clockRealtime   = 0
	clockMonotonic  = 1
	clockProcessCPU = 2
	clockThreadCPU  = 3
)

var clockIDs = []struct {
	name string
	id   int64
}{{"CLOCK_BOOTTIME", 7}, {"CLOCK_MONOTONIC", 1}, {"CLOCK_MONOTONIC_RAW", 4}, {"CLOCK_PROCESS_CPUTIME_ID", 2},
	{"CLOCK_REALTIME", 0}, {"CLOCK_TAI", 11}, {"CLOCK_THREAD_CPUTIME_ID", 3}}
