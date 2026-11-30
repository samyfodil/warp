package execmem

import (
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// NearPlacement reports whether SetNear can place chunks: not on macOS, which takes no hint for where
// a mapping goes.
const NearPlacement = false

// newChunk maps a MAP_JIT region: executable for every thread but the one writing it, which
// switches its own mode around the copy (pthread_jit_write_protect_np).
func newChunk(size int) (*chunk, error) {
	m, err := unix.Mmap(-1, 0, size, unix.PROT_READ|unix.PROT_WRITE|unix.PROT_EXEC, unix.MAP_PRIVATE|unix.MAP_ANON|unix.MAP_JIT)
	if err != nil {
		return nil, err
	}
	return &chunk{rx: m, rw: m, holes: []span{{0, size}}}, nil
}

func (c *chunk) release() { unix.Munmap(c.rx) }

// write copies code in with this thread's MAP_JIT memory writable, then makes instruction fetch see
// it. The goroutine stays on the thread whose mode it switched.
func (c *chunk) write(off int, code []byte) {
	runtime.LockOSThread()
	libcCall(jitWriteProtectAddr, 0, 0)
	copy(c.rw[off:], code)
	libcCall(jitWriteProtectAddr, 1, 0)
	runtime.UnlockOSThread()
	libcCall(icacheInvalidateAddr, uintptr(unsafe.Pointer(&c.rx[off])), uintptr(len(code)))
}

// libcCall calls a libSystem function the way golang.org/x/sys/unix does, through the syscall
// package's trampoline. Both functions here return nothing.
func libcCall(fn, a1, a2 uintptr) { syscall_rawSyscall(fn, a1, a2, 0) }

//go:linkname syscall_rawSyscall syscall.rawSyscall
func syscall_rawSyscall(fn, a1, a2, a3 uintptr) (r1, r2 uintptr, err syscall.Errno)

var jitWriteProtectAddr, icacheInvalidateAddr uintptr

//go:cgo_import_dynamic execmem_pthread_jit_write_protect_np pthread_jit_write_protect_np "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic execmem_sys_icache_invalidate sys_icache_invalidate "/usr/lib/libSystem.B.dylib"
