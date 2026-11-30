package hostos

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// SchedGetaffinity asks with a mask that doubles while the kernel's is wider (EINVAL), as CPython
// sizes its CPU set.
func (realProc) SchedGetaffinity(pid int) ([]int, error) {
	for n := 64; ; n *= 2 {
		mask := make([]byte, n/8)
		_, _, e := unix.RawSyscall(unix.SYS_SCHED_GETAFFINITY, uintptr(pid), uintptr(len(mask)), uintptr(unsafe.Pointer(&mask[0])))
		if e == syscall.EINVAL && n < 1<<30 {
			continue
		}
		if e != 0 {
			return nil, e
		}
		var cpus []int
		for i, b := range mask {
			for j := 0; j < 8; j++ {
				if b&(1<<j) != 0 {
					cpus = append(cpus, 8*i+j)
				}
			}
		}
		return cpus, nil
	}
}

func (realProc) SchedSetaffinity(pid int, cpus []int) error {
	size := 64
	for _, c := range cpus {
		for c >= size {
			size *= 2
		}
	}
	mask := make([]byte, size/8)
	for _, c := range cpus {
		mask[c/8] |= 1 << (c % 8)
	}
	if _, _, e := unix.RawSyscall(unix.SYS_SCHED_SETAFFINITY, uintptr(pid), uintptr(len(mask)), uintptr(unsafe.Pointer(&mask[0]))); e != 0 {
		return e
	}
	return nil
}
