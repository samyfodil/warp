//go:build unix

package mem

import (
	"runtime"
	"syscall"
)

// reserve maps capBytes of anonymous address space up front, so the arena can grow by RESLICING a
// region that never moves instead of allocating a new backing and copying into it. That is what
// makes the cap bound the process: an anonymous mapping costs address space, and RSS follows only
// the pages actually written, whereas make+copy holds the old and new backings at once.
//
// Returns nil on failure — an arena that cannot be reserved falls back to make+copy growth, which
// is correct, just not RSS-bounded.
func reserve(capBytes uintptr) []byte {
	if capBytes == 0 {
		return nil
	}
	b, err := syscall.Mmap(-1, 0, int(capBytes),
		syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if err != nil {
		return nil
	}
	adviseHuge(b)
	return b
}

// commit makes the first n bytes of reservation r usable: the system gives a mapped page memory when
// it is first written, so there is nothing to do.
func commit([]byte, uintptr) bool { return true }

func unreserve(r []byte) { syscall.Munmap(r) }

// releaseWith arranges for r to be unmapped once m is unreachable. The reservation is invisible to
// the Go collector, so nothing else would ever return it.
func releaseWith(m *Memory, r []byte) {
	if r == nil {
		return
	}
	runtime.AddCleanup(m, unreserve, r)
}
