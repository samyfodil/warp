//go:build linux || darwin

package runtime

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"golang.org/x/sys/unix"
)

// lockf(3)'s commands, the same on Linux and macOS.
const (
	lockfUnlock = iota
	lockfLock
	lockfTryLock
	lockfTest
)

// os.lockf (os_lockf_impl) as the C library implements lockf(3): an fcntl record lock from the
// descriptor's position for length bytes (to the end for 0), through the host's FileControl,
// F_TEST failing while another process holds one (lockfTestType and lockfTestErr are glibc's or
// the BSD libc's).
func lockf(fc hostos.FileControl, pid, h, cmd int, n int64) error {
	lk := hostos.Flock{Whence: 1, Len: n} // SEEK_CUR
	switch cmd {
	case lockfUnlock:
		lk.Type = unix.F_UNLCK
		return fc.Lock(h, unix.F_SETLK, &lk)
	case lockfLock:
		lk.Type = unix.F_WRLCK
		return fc.Lock(h, unix.F_SETLKW, &lk)
	case lockfTryLock:
		lk.Type = unix.F_WRLCK
		return fc.Lock(h, unix.F_SETLK, &lk)
	case lockfTest:
		lk.Type = lockfTestType
		if err := fc.Lock(h, unix.F_GETLK, &lk); err != nil {
			return err
		}
		if lk.Type == unix.F_UNLCK || int(lk.Pid) == pid {
			return nil
		}
		return lockfTestErr
	}
	return syscall.EINVAL
}

func lazyInit61() {
	posixFn("lockf", 3, 3, func(r *Runtime, args []Value) (Value, error) {
		fd, err := r.clinicInt(args[0])
		if err != nil {
			return Value{}, err
		}
		cmd, err := r.clinicInt(args[1])
		if err != nil {
			return Value{}, err
		}
		n, err := r.clinicLong(args[2])
		if err != nil {
			return Value{}, err
		}
		if err := r.audit("os.lockf", []Value{Int(int64(fd)), Int(int64(cmd)), Int(n)}); err != nil {
			return Value{}, err
		}
		h, ok := r.hostFdOf(fd)
		fc, fcok := hostCap[hostos.FileControl](r)
		pid := r.hostOS().Proc.Getpid()
		_, err = r.fdCall(func(int) (int, error) {
			switch {
			case !ok:
				return 0, syscall.EBADF
			case !fcok:
				return 0, syscall.ENOSYS
			}
			return 0, lockf(fc, pid, h, cmd, n)
		}, -1)
		return None, r.fdCallErr(err)
	})
}

func init() { lazyInits = append(lazyInits, lazyInit61) }
