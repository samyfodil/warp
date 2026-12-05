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
// that knows no MAP_FIXED_NOREPLACE takes it as a hint), else anywhere. A hint is an integer all the
// way into the system call: it may lie in Go memory, which a pointer made from it would not be allowed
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
	p, err := unix.MmapPtr(fd, 0, nil, size, prot, unix.MAP_SHARED)
	if err != nil {
		return nil, err
	}
	return unsafe.Slice((*byte)(p), size), nil
}

func (c *chunk) release() {
	unix.MunmapPtr(unsafe.Pointer(unsafe.SliceData(c.rx)), uintptr(len(c.rx)))
	unix.Munmap(c.rw)
}

func (c *chunk) write(off int, code []byte) {
	copy(c.rw[off:], code)
	flushICache(&c.rw[off], &c.rx[off], len(code))
}
