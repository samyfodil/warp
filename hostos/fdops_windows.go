package hostos

import (
	"os"
	"syscall"
	"time"
)

// Pipe is an anonymous pipe, never inherited: Windows takes no other flag.
func (realProc) Pipe(flags int) (File, File, error) {
	if flags&^syscall.O_CLOEXEC != 0 {
		return nil, nil, syscall.EINVAL
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	return r, w, nil
}

// ClockGettime: Windows has no clock_gettime.
func (realProc) ClockGettime(int) (Timespec, error) { return Timespec{}, syscall.ENOSYS }

func (realProc) CPUTime() (time.Duration, time.Duration, error) {
	h, err := syscall.GetCurrentProcess()
	if err != nil {
		return 0, 0, err
	}
	var created, exited, kernel, user syscall.Filetime
	if err := syscall.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return 0, 0, err
	}
	ticks := func(f syscall.Filetime) time.Duration {
		return time.Duration((int64(f.HighDateTime)<<32 | int64(f.LowDateTime)) * 100)
	}
	return ticks(user), ticks(kernel), nil
}
