//go:build (linux || darwin) && (amd64 || arm64)

package execmem

import "golang.org/x/sys/unix"

// mapOwn gives code pages of its own: mapped writable, the bytes copied in (once place, as MapAt's,
// takes the address), then made executable, so they are never both.
func mapOwn(code []byte, place func(at, carried uintptr) bool) ([]byte, error) {
	page, err := unix.Mmap(-1, 0, len(code), unix.PROT_READ|unix.PROT_WRITE, unix.MAP_PRIVATE|unix.MAP_ANON)
	if err != nil {
		return nil, err
	}
	if place != nil && !place(base(page), 0) {
		unix.Munmap(page)
		return nil, ErrFar
	}
	copy(page, code)
	if err := unix.Mprotect(page, unix.PROT_READ|unix.PROT_EXEC); err != nil {
		unix.Munmap(page)
		return nil, err
	}
	return page, nil
}

func unmapOwn(code []byte) { unix.Munmap(code) }
