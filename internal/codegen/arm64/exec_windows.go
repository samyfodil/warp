//go:build arm64 && windows

package arm64

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The Windows half of the W^X page dance, the arm64 twin of amd64/exec_windows.go: mapping the page
// is the only OS-specific part of this backend.
//
// The returned slice aliases the VirtualAlloc region, not Go-managed memory; CompiledFn releases it.

var procFlushInstructionCache = windows.NewLazySystemDLL("kernel32.dll").NewProc("FlushInstructionCache")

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
	var old uint32 // local: VirtualProtect writes through it, so a shared one would race
	if err := windows.VirtualProtect(addr, uintptr(len(code)), windows.PAGE_EXECUTE_READ, &old); err != nil {
		windows.VirtualFree(addr, 0, windows.MEM_RELEASE)
		return nil, nil, fmt.Errorf("VirtualProtect: %w", err)
	}
	// arm64 splits instruction and data caches; Windows requires this after writing code, or a
	// reused address can run stale instructions.
	if r, _, err := procFlushInstructionCache.Call(uintptr(windows.CurrentProcess()), addr, uintptr(len(code))); r == 0 {
		windows.VirtualFree(addr, 0, windows.MEM_RELEASE)
		return nil, nil, fmt.Errorf("FlushInstructionCache: %w", err)
	}
	return page, &page[0], nil
}

// munmap releases a region returned by mapExec (MEM_RELEASE takes size 0 and the base address).
func munmap(page []byte) error {
	if len(page) == 0 {
		return nil
	}
	return windows.VirtualFree(uintptr(unsafe.Pointer(&page[0])), 0, windows.MEM_RELEASE)
}
