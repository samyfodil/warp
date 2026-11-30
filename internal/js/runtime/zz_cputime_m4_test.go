//go:build arm64

package runtime

// The CPU-time harness, ported to arm64/darwin. Wall clock is too noisy to arbitrate small A/Bs on
// byte-identical code, so:
//
//   1. CPU time instead of wall clock (contention adds descheduled time)
//   2. build ONCE: a fresh parse/compile/arena inside every sample is the biggest source of noise
//   3. measure ONE shape at a time: holding many VMs live puts GBs of arenas in the comparison
//
// Darwin has no raw SYS_CLOCK_GETTIME through Go's syscall package, so this uses Getrusage (process
// user+sys, microsecond resolution), ample for a 3000-run block; the test is single-threaded while
// timing.

import (
	"runtime"
	"testing"
)

// cpuMicros lives in zz_cpumicros_unix_test.go (Getrusage) and zz_cpumicros_windows_test.go.

// m4BlockCPU times ONE block on an already-built VM, in CPU nanoseconds.
func m4BlockCPU(t *testing.T, v *VM) float64 {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	v.collect()
	st := cpuMicros()
	for i := 0; i < 3000; i++ {
		if _, err := v.Run(); err != nil {
			t.Fatal(err)
		}
	}
	d := cpuMicros() - st
	if d <= 0 {
		return 1e18
	}
	return float64(d) * 1000 / 3000
}
