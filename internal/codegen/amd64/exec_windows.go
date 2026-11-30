//go:build amd64 && windows

package amd64

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The Windows half of the W^X page dance: mapping the page is the only thing that differs between
// hosts (the encoder emits raw bytes, and trampoline_amd64.s hands the code its context through
// Go's own ABI0).

// mapExec maps code into a fresh executable region using the same W^X sequence as the unix build:
// allocate read+write, show place the address (ErrFar when it refuses it), copy the bytes in, then flip the whole region to read+execute, so it is
// never simultaneously writable and executable.
//
// The returned slice is NOT Go-managed memory: it aliases the VirtualAlloc region, exactly as the
// unix build's slice aliases the mmap region. The GC neither scans nor frees it; CompiledFn.Free
// (and its finalizer) is what releases it, so the handle must outlive every call into the code.
// KernelsNear reports whether code is placed where its jumps reach the kernels: not on Windows.
func KernelsNear() bool { return false }

func mapExec(code []byte, place func(at, carried uintptr) bool) ([]byte, *byte, error) {
	if len(code) == 0 {
		return nil, nil, ErrEmptyCode
	}
	addr, err := windows.VirtualAlloc(0, uintptr(len(code)), windows.MEM_COMMIT, windows.PAGE_READWRITE)
	if err != nil {
		return nil, nil, fmt.Errorf("VirtualAlloc: %w", err)
	}
	if !place(addr, 0) {
		windows.VirtualFree(addr, 0, windows.MEM_RELEASE)
		return nil, nil, ErrFar
	}
	page := unsafe.Slice((*byte)(unsafe.Add(nil, addr)), len(code))
	copy(page, code)
	// A LOCAL old-protection word, deliberately not a package-level one (which is what the reference
	// implementation uses): VirtualProtect writes through this pointer, so sharing it would be a data
	// race between two goroutines compiling functions concurrently.
	var old uint32
	if err := windows.VirtualProtect(addr, uintptr(len(code)), windows.PAGE_EXECUTE_READ, &old); err != nil {
		windows.VirtualFree(addr, 0, windows.MEM_RELEASE)
		return nil, nil, fmt.Errorf("VirtualProtect: %w", err)
	}
	return page, &page[0], nil
}

// munmap releases a region returned by mapExec. MEM_RELEASE requires a size of 0 and the exact base
// address VirtualAlloc handed back.
func munmap(page []byte) error {
	if len(page) == 0 {
		return nil
	}
	return windows.VirtualFree(uintptr(unsafe.Pointer(&page[0])), 0, windows.MEM_RELEASE)
}
