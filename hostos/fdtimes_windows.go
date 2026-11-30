package hostos

import (
	"syscall"
	"time"
)

// Futimens sets a descriptor's times with SetFileTime, as libuv's fs__futime does on Windows (a
// descriptor there is the file's handle); times nil sets both to now.
func (realProc) Futimens(fd int, times *[2]Timespec) error {
	at, mt := time.Now(), time.Now()
	if times != nil {
		at, mt = time.Unix(times[0].Sec, times[0].Nsec), time.Unix(times[1].Sec, times[1].Nsec)
	}
	a, m := syscall.NsecToFiletime(at.UnixNano()), syscall.NsecToFiletime(mt.UnixNano())
	return syscall.SetFileTime(syscall.Handle(fd), nil, &a, &m)
}
