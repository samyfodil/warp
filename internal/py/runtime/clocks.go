package runtime

type clockID struct {
	name string
	id   int64
}

// clockTable is a platform's clocks: the ids of the four the runtime reads itself, and the ones the
// time module names (CLOCK_*). Windows has no clock_gettime: CPython defines no clock functions
// there, and its ids are none a program can pass.
type clockTable struct {
	realtime, monotonic, processCPU, threadCPU int64
	ids                                        []clockID
	// processCPU is time.get_clock_info("process_time").implementation.
	processCPUName string
}

var platformClocks = map[string]clockTable{
	"linux": {0, 1, 2, 3, []clockID{{"CLOCK_BOOTTIME", 7}, {"CLOCK_MONOTONIC", 1}, {"CLOCK_MONOTONIC_RAW", 4},
		{"CLOCK_PROCESS_CPUTIME_ID", 2}, {"CLOCK_REALTIME", 0}, {"CLOCK_TAI", 11}, {"CLOCK_THREAD_CPUTIME_ID", 3}},
		"getrusage(RUSAGE_SELF)"},
	// CPython's CLOCK_MONOTONIC_RAW and CLOCK_UPTIME_RAW need libc's clock_gettime, which a pure-Go
	// build does not call.
	"darwin": {0, 6, 12, 16, []clockID{{"CLOCK_MONOTONIC", 6}, {"CLOCK_PROCESS_CPUTIME_ID", 12}, {"CLOCK_REALTIME", 0},
		{"CLOCK_THREAD_CPUTIME_ID", 16}}, "getrusage(RUSAGE_SELF)"},
	"windows": {-1, -2, -3, -4, nil, "GetProcessTimes()"},
}

// clocks is the platform's clock table.
func (r *Runtime) clocks() clockTable { return platformClocks[r.platform()] }
