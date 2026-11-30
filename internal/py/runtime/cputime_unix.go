//go:build unix

package runtime

// processCPUClockName is time.get_clock_info("process_time").implementation.
const processCPUClockName = "getrusage(RUSAGE_SELF)"
