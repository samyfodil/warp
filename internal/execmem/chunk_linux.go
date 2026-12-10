//go:build linux && (amd64 || arm64)

package execmem

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/unix"
)

// NearPlacement reports whether SetNear can place chunks.
const NearPlacement = true

// newChunk maps one memory file twice: writable, and executable.
func newChunk(size int) (*chunk, error) {
	fd, err := unix.MemfdCreate("warp-code", unix.MFD_CLOEXEC|unix.MFD_EXEC)
	if errors.Is(err, unix.EINVAL) {
		// A kernel before 6.3, which has no MFD_EXEC: its memory files are all executable.
		fd, err = unix.MemfdCreate("warp-code", unix.MFD_CLOEXEC)
	}
	if err != nil {
		return nil, err
	}
	defer unix.Close(fd)
	if err := unix.Ftruncate(fd, int64(size)); err != nil {
		return nil, err
	}
	rw, err := unix.Mmap(fd, 0, size, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		return nil, err
	}
	rx, err := mapRx(fd, uintptr(size))
	if err != nil {
		unix.Munmap(rw)
		return nil, err
	}
	return &chunk{rx: rx, rw: rw, holes: []span{{0, size}}}, nil
}

// mapRx maps the memory file executable, where SetNear asks when one of its hints is free (a kernel
// that knows no MAP_FIXED_NOREPLACE takes it as a hint), else anywhere. Either way it starts on a
// 2 MiB boundary, as a span's huge page needs (collapseBefore). An address is an integer all the way
// into the system call: it may lie in Go memory, which a pointer made from it would not be allowed
// to.
func mapRx(fd int, size uintptr) ([]byte, error) {
	const prot = unix.PROT_READ | unix.PROT_EXEC
	for _, at := range nearHints(size) {
		r, _, errno := unix.Syscall6(unix.SYS_MMAP, at, size, prot, unix.MAP_SHARED|unix.MAP_FIXED_NOREPLACE, uintptr(fd), 0)
		if errno != 0 {
			continue
		}
		if r == at {
			return unsafe.Slice(*(**byte)(unsafe.Pointer(&r)), size), nil
		}
		unix.Syscall(unix.SYS_MUNMAP, r, size, 0)
	}
	// Anywhere: a reservation a huge page larger, the file mapped over it at its first boundary, and
	// what is left of it either side unmapped.
	r, _, errno := unix.Syscall6(unix.SYS_MMAP, 0, size+hugeSpan, unix.PROT_NONE, unix.MAP_PRIVATE|unix.MAP_ANONYMOUS, ^uintptr(0), 0)
	if errno != 0 {
		return nil, errno
	}
	at := (r + hugeSpan - 1) &^ (hugeSpan - 1)
	if _, _, errno := unix.Syscall6(unix.SYS_MMAP, at, size, prot, unix.MAP_SHARED|unix.MAP_FIXED, uintptr(fd), 0); errno != 0 {
		unix.Syscall(unix.SYS_MUNMAP, r, size+hugeSpan, 0)
		return nil, errno
	}
	if at > r {
		unix.Syscall(unix.SYS_MUNMAP, r, at-r, 0)
	}
	if end := r + size + hugeSpan; at+size < end {
		unix.Syscall(unix.SYS_MUNMAP, at+size, end-at-size, 0)
	}
	return unsafe.Slice(*(**byte)(unsafe.Pointer(&at)), size), nil
}

func (c *chunk) release() {
	unix.MunmapPtr(unsafe.Pointer(unsafe.SliceData(c.rx)), uintptr(len(c.rx)))
	unix.Munmap(c.rw)
}

func (c *chunk) write(off int, code []byte) {
	copy(c.rw[off:], code)
	flushICache(&c.rw[off], &c.rx[off], len(code))
	c.collapseBefore(off)
}

// hugeSpan is a huge page's size, with 4 KiB pages.
const hugeSpan = 2 << 20

// collapseBefore asks that the 2 MiB spans of the code wholly before off, which the allocator has
// filled and moved past, be huge pages, so the instruction TLB holds a chunk's code in a few entries
// instead of one per 4 KiB page. MADV_COLLAPSE (Linux 6.1) does it whatever the transparent huge page
// settings but "deny", for the memory file's pages both views map. A kernel without it, or without a
// huge page free, leaves the span in small pages. Each span is asked once.
func (c *chunk) collapseBefore(off int) {
	if pageSize != 4096 {
		return
	}
	b := base(c.rx)
	for {
		s := int((b+uintptr(c.huge)+hugeSpan-1)&^(hugeSpan-1) - b)
		if s+hugeSpan > off {
			return
		}
		unix.Madvise(c.rx[s:s+hugeSpan], unix.MADV_COLLAPSE)
		c.huge = s + hugeSpan
	}
}
