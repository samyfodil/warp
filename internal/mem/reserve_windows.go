//go:build windows

package mem

import (
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// reserve reserves capBytes of address space up front (VirtualAlloc MEM_RESERVE), as reserve_unix.go
// maps it, so the arena grows in a region that never moves and the cap bounds the process. Windows
// gives a reserved page no memory until it is committed, so the arena commits its backing as it
// grows (commit), which is what the cap charges.
func reserve(capBytes uintptr) []byte {
	if capBytes == 0 {
		return nil
	}
	p, err := windows.VirtualAlloc(0, capBytes, windows.MEM_RESERVE, windows.PAGE_READWRITE)
	if err != nil {
		return nil
	}
	return unsafe.Slice(*(**byte)(unsafe.Pointer(&p)), capBytes)
}

// commit commits the first n bytes of reservation r, false where the system has no memory to commit.
func commit(r []byte, n uintptr) bool {
	_, err := windows.VirtualAlloc(uintptr(unsafe.Pointer(unsafe.SliceData(r))), n, windows.MEM_COMMIT, windows.PAGE_READWRITE)
	return err == nil
}

// unreserve gives reservation r back.
func unreserve(r []byte) {
	windows.VirtualFree(uintptr(unsafe.Pointer(unsafe.SliceData(r))), 0, windows.MEM_RELEASE)
}

// decommit gives r's pages back to the system and leaves r reserved.
func decommit(r []byte) error {
	if len(r) == 0 {
		return nil
	}
	return windows.VirtualFree(uintptr(unsafe.Pointer(unsafe.SliceData(r))), uintptr(len(r)), windows.MEM_DECOMMIT)
}

// releaseWith arranges for r to be given back once m is unreachable. The reservation is invisible to
// the Go collector, so nothing else would ever return it.
func releaseWith(m *Memory, r []byte) {
	if r == nil {
		return
	}
	runtime.AddCleanup(m, unreserve, r)
}

// release gives pages b of a reservation back to the system: they stay committed, but their contents
// are discarded rather than paged, and they read as zero, or as they were, when next touched.
func release(b []byte) {
	windows.VirtualAlloc(uintptr(unsafe.Pointer(unsafe.SliceData(b))), uintptr(len(b)), windows.MEM_RESET, windows.PAGE_READWRITE)
}
