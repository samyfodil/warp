package hostos

import (
	"encoding/binary"
	"syscall"

	"golang.org/x/sys/unix"
)

var warpLibcSchedYieldAddr uintptr

//go:cgo_import_dynamic warp_libc_sched_yield sched_yield "/usr/lib/libSystem.B.dylib"

func (realProc) Getpriority(which, who int) (int, error) { return unix.Getpriority(which, who) }

// Killpg is Apple's: group 1 is ESRCH, the rest kill(-pgid, sig).
func (realProc) Killpg(pgid, sig int) error {
	if pgid == 1 {
		return syscall.ESRCH
	}
	return syscall.Kill(-pgid, syscall.Signal(sig))
}

// Getloadavg is sysctl vm.loadavg's struct loadavg: three fixed-point averages over fscale.
func (realProc) Getloadavg() ([3]float64, error) {
	var out [3]float64
	b, err := unix.SysctlRaw("vm.loadavg")
	if err != nil {
		return out, err
	}
	if len(b) < 24 {
		return out, syscall.EINVAL
	}
	scale := float64(int64(binary.NativeEndian.Uint64(b[16:])))
	if scale == 0 {
		return out, syscall.EINVAL
	}
	for i := range out {
		out[i] = float64(binary.NativeEndian.Uint32(b[4*i:])) / scale
	}
	return out, nil
}

// Times is Apple's times(3): getrusage for the process and its children and gettimeofday for the
// clock, each in CLK_TCK (100) ticks.
func (realProc) Times() (Times, error) {
	const tck = 100
	ticks := func(t unix.Timeval) float64 { return float64(int64(t.Sec)*tck+int64(t.Usec)/(1000000/tck)) / tck }
	var self, kids unix.Rusage
	if err := unix.Getrusage(unix.RUSAGE_SELF, &self); err != nil {
		return Times{}, err
	}
	if err := unix.Getrusage(unix.RUSAGE_CHILDREN, &kids); err != nil {
		return Times{}, err
	}
	var now unix.Timeval
	if err := unix.Gettimeofday(&now); err != nil {
		return Times{}, err
	}
	return Times{ticks(self.Utime), ticks(self.Stime), ticks(kids.Utime), ticks(kids.Stime), ticks(now)}, nil
}

func (realProc) SchedYield() error {
	syscall_syscall(warpLibcSchedYieldAddr, 0, 0, 0)
	return nil
}
