//go:build unix

package runtime

import "syscall"

func cpuMicros() int64 {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return 0
	}
	u := int64(ru.Utime.Sec)*1e6 + int64(ru.Utime.Usec)
	s := int64(ru.Stime.Sec)*1e6 + int64(ru.Stime.Usec)
	return u + s
}
