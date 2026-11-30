package hostos

import (
	"os"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// Killpg is glibc's: a negative group is EINVAL, the rest kill(-pgid, sig).
func (realProc) Killpg(pgid, sig int) error {
	if pgid < 0 {
		return syscall.EINVAL
	}
	return syscall.Kill(-pgid, syscall.Signal(sig))
}

// Getpriority is glibc's: the syscall returns 20 less the priority, so that it is never negative.
func (realProc) Getpriority(which, who int) (int, error) {
	raw, err := unix.Getpriority(which, who)
	if err != nil {
		return -1, err
	}
	return 20 - raw, nil
}

// Getloadavg is glibc's: the first three fields of /proc/loadavg.
func (realProc) Getloadavg() ([3]float64, error) {
	var out [3]float64
	data, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return out, err
	}
	f := strings.Fields(string(data))
	if len(f) < 3 {
		return out, syscall.EINVAL
	}
	for i := range out {
		if out[i], err = strconv.ParseFloat(f[i], 64); err != nil {
			return out, err
		}
	}
	return out, nil
}

func (p realProc) Times() (Times, error) {
	var t unix.Tms
	c, err := unix.Times(&t)
	if err != nil {
		return Times{}, err
	}
	hz, err := p.Sysconf(scClkTck)
	if err != nil || hz <= 0 {
		return Times{}, syscall.EINVAL
	}
	f := float64(hz)
	return Times{float64(t.Utime) / f, float64(t.Stime) / f, float64(t.Cutime) / f, float64(t.Cstime) / f, float64(c) / f}, nil
}

func (realProc) SchedYield() error {
	if _, _, e := unix.RawSyscall(unix.SYS_SCHED_YIELD, 0, 0, 0); e != 0 {
		return e
	}
	return nil
}

func (realProc) Getrandom(buf []byte, flags int) (int, error) { return unix.Getrandom(buf, flags) }
