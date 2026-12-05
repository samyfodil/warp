//go:build unix && !linux

package mem

import (
	"unsafe"

	"golang.org/x/sys/unix"
)

// decommit gives r's pages back to the system and leaves r mapped, reading zero: a fresh anonymous
// mapping takes its place, which these systems swap in whole or not at all.
func decommit(r []byte) error {
	if len(r) == 0 {
		return nil
	}
	_, err := unix.MmapPtr(-1, 0, unsafe.Pointer(unsafe.SliceData(r)), uintptr(len(r)),
		unix.PROT_READ|unix.PROT_WRITE, unix.MAP_ANON|unix.MAP_PRIVATE|unix.MAP_FIXED)
	return err
}
