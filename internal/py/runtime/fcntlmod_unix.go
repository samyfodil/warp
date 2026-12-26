//go:build linux || darwin

package runtime

import (
	"encoding/binary"
	"syscall"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
	"golang.org/x/sys/unix"
)

// The fcntl module (Modules/fcntlmodule.c) over hostos.FileControl. A descriptor's close-on-exec
// flag and O_NONBLOCK are the program's own (the inheritable and blocking flags os reports), so
// F_GETFD, F_SETFD, F_GETFL, F_SETFL, F_DUPFD and FIONBIO read and set those; the rest reach the
// host descriptor. A lock that would block is polled for, the GIL released, so signal handlers and
// an interrupt still run.

const fcntlBufSize = 1024

func (r *Runtime) fileControl() (hostos.FileControl, error) {
	if fc, ok := r.hostOS().Proc.(hostos.FileControl); ok {
		return fc, nil
	}
	return nil, r.osErr(syscall.ENOSYS)
}

// fcntlHost is the host descriptor behind program descriptor fd, and the file control.
func (r *Runtime) fcntlHost(fd int) (int, hostos.FileControl, error) {
	h, ok := r.hostFdOf(fd)
	if !ok {
		return 0, nil, r.osErr(syscall.EBADF)
	}
	fc, err := r.fileControl()
	return h, fc, err
}

// hostCall runs a host call with the GIL released, retrying it on EINTR after the signal handlers.
func (r *Runtime) hostCall(fn func() error) error {
	for {
		t := r.cur
		r.releaseGIL()
		err := fn()
		if terr := r.takeGIL(t); terr != nil {
			return terr
		}
		if err != syscall.EINTR {
			return err
		}
		if err := r.sigDispatch(); err != nil {
			return err
		}
	}
}

// hostPollLock retries a non-blocking lock attempt until it is granted, as the blocking call would
// wait, sleeping with backoff between attempts with the GIL released.
func (r *Runtime) hostPollLock(try func() error) error {
	backoff := time.Millisecond
	for {
		err := r.hostCall(try)
		if err != syscall.EAGAIN && err != syscall.EWOULDBLOCK && err != syscall.EACCES {
			return err
		}
		if _, err := r.block(nil, time.Now().Add(backoff)); err != nil {
			return err
		}
		if err := r.sigDispatch(); err != nil {
			return err
		}
		backoff = min(2*backoff, 50*time.Millisecond)
	}
}

// dupFrom is F_DUPFD: a descriptor sharing d's open file description, the lowest free from min.
func (r *Runtime) dupFrom(d *pyFD, minFD int, inheritable bool) int {
	t := r.fdTable()
	n := max(minFD, r.fdLow)
	for ; ; n++ {
		if _, used := t[n]; !used {
			break
		}
	}
	*d.refs++
	c := *d
	c.inheritable = inheritable
	t[n] = &c
	if minFD <= r.fdLow {
		r.fdLow = n + 1
	}
	return n
}

// fcntlInt is fcntl(fd, cmd, arg) with an integer argument.
func (r *Runtime) fcntlInt(fd, cmd, arg int) (int, error) {
	d, ok := r.fdTable()[fd]
	if !ok {
		return 0, r.osErr(syscall.EBADF)
	}
	switch cmd {
	case unix.F_GETFD:
		if d.inheritable {
			return 0, nil
		}
		return unix.FD_CLOEXEC, nil
	case unix.F_SETFD:
		d.inheritable = arg&unix.FD_CLOEXEC == 0
		return 0, nil
	case unix.F_DUPFD, unix.F_DUPFD_CLOEXEC:
		if arg < 0 {
			return 0, r.osErr(syscall.EINVAL)
		}
		return r.dupFrom(d, arg, cmd == unix.F_DUPFD), nil
	}
	h, fc, err := r.fcntlHost(fd)
	if err != nil {
		return 0, err
	}
	var ret int
	switch cmd {
	case unix.F_GETFL:
		err = r.hostCall(func() (err error) { ret, err = fc.Fcntl(h, cmd, 0); return })
		if err == nil {
			ret &^= unix.O_NONBLOCK
			if !d.blocking() {
				ret |= unix.O_NONBLOCK
			}
		}
	case unix.F_SETFL:
		err = r.hostCall(func() error {
			cur, err := fc.Fcntl(h, unix.F_GETFL, 0)
			if err != nil {
				return err
			}
			_, err = fc.Fcntl(h, cmd, arg&^unix.O_NONBLOCK|cur&unix.O_NONBLOCK)
			return err
		})
		if err == nil {
			*d.nonblock = arg&unix.O_NONBLOCK != 0
		}
	default:
		err = r.hostCall(func() (err error) { ret, err = fc.Fcntl(h, cmd, arg); return })
	}
	if err != nil {
		return 0, r.osErr(err)
	}
	return ret, nil
}

// fcntlEmulated are the commands fcntlInt answers from the program's own flags.
var fcntlEmulated = map[int]bool{unix.F_GETFD: true, unix.F_SETFD: true, unix.F_GETFL: true, unix.F_SETFL: true,
	unix.F_DUPFD: true, unix.F_DUPFD_CLOEXEC: true}

// fcntlBuf is fcntl(fd, cmd, buf): a lock that would wait is polled for.
func (r *Runtime) fcntlBuf(fd, cmd int, buf []byte) error {
	if _, ok := r.fdTable()[fd]; !ok {
		return r.osErr(syscall.EBADF)
	}
	if fcntlEmulated[cmd] {
		return r.osErr(syscall.EINVAL)
	}
	h, fc, err := r.fcntlHost(fd)
	if err != nil {
		return err
	}
	if try, ok := fcntlNoWait[cmd]; ok {
		err = r.hostPollLock(func() error { _, err := fc.FcntlBuf(h, try, buf); return err })
	} else {
		err = r.hostCall(func() error { _, err := fc.FcntlBuf(h, cmd, buf); return err })
	}
	if err != nil {
		return r.osErr(err)
	}
	return nil
}

func lazyInit20() {
	fn := func(name string, lo, hi int, f func(r *Runtime, args []Value) (Value, error)) {
		modFn("fcntl", name, func(r *Runtime, args []Value) (Value, error) {
			if len(args) < lo || len(args) > hi {
				return Value{}, checkPositional(name, len(args), lo, hi)
			}
			return f(r, args)
		})
	}
	optional := func(args []Value, i int) Value {
		if i < len(args) {
			return args[i]
		}
		return None
	}
	fn("fcntl", 2, 3, func(r *Runtime, args []Value) (Value, error) {
		fd, err := r.asFileDescriptor(args[0])
		if err != nil {
			return Value{}, err
		}
		code, err := r.clinicInt(args[1])
		if err != nil {
			return Value{}, err
		}
		if err := r.audit("fcntl.fcntl", []Value{Int(int64(fd)), Int(int64(code)), optional(args, 2)}); err != nil {
			return Value{}, err
		}
		arg := 0
		if len(args) > 2 {
			if s, ok, err := r.readonlyStr(args[2]); err != nil {
				return Value{}, err
			} else if ok {
				if len(s) > fcntlBufSize {
					return Value{}, raise("ValueError", "fcntl string arg too long")
				}
				buf := []byte(s)
				if err := r.fcntlBuf(fd, code, buf); err != nil {
					return Value{}, err
				}
				return r.newBytes(string(buf))
			}
			n, err := r.longMask(args[2])
			if err != nil {
				return Value{}, err
			}
			arg = int(int32(uint32(n)))
		}
		ret, err := r.fcntlInt(fd, code, arg)
		if err != nil {
			return Value{}, err
		}
		return Int(int64(ret)), nil
	})
	fn("ioctl", 2, 4, func(r *Runtime, args []Value) (Value, error) {
		fd, err := r.asFileDescriptor(args[0])
		if err != nil {
			return Value{}, err
		}
		n, err := r.longMask(args[1])
		if err != nil {
			return Value{}, err
		}
		code := uint(uint32(n))
		mutate := true
		if len(args) > 3 {
			if mutate, err = r.truth(args[3]); err != nil {
				return Value{}, err
			}
		}
		if err := r.audit("fcntl.ioctl", []Value{Int(int64(fd)), Int(int64(code)), optional(args, 2)}); err != nil {
			return Value{}, err
		}
		if len(args) > 2 {
			if size, werr := r.structWritable(args[2]); werr == nil {
				b, err := r.ioBuffer(args[2], "")
				if err != nil {
					return Value{}, err
				}
				buf := append([]byte(nil), b[:size]...)
				if !mutate && len(buf) > fcntlBufSize {
					return Value{}, raise("ValueError", "ioctl string arg too long")
				}
				ret, err := r.ioctlBuf(fd, code, buf)
				if mutate {
					if werr := r.structWriteAt(args[2], 0, buf); werr != nil {
						return Value{}, werr
					}
				}
				if err != nil {
					return Value{}, err
				}
				if mutate {
					return Int(int64(ret)), nil
				}
				return r.newBytes(string(buf))
			}
			if s, ok, err := r.strOrBuffer(args[2]); err != nil {
				return Value{}, err
			} else if ok {
				if len(s) > fcntlBufSize {
					return Value{}, raise("ValueError", "ioctl string arg too long")
				}
				buf := []byte(s)
				if _, err := r.ioctlBuf(fd, code, buf); err != nil {
					return Value{}, err
				}
				return r.newBytes(string(buf))
			}
			arg, err := r.clinicLong(args[2])
			if err == nil && (arg > 1<<31-1 || arg < -1<<31) {
				err = raise("OverflowError", "signed integer is greater than maximum")
				if arg < 0 {
					err = raise("OverflowError", "signed integer is less than minimum")
				}
			}
			if err != nil {
				return Value{}, err
			}
			ret, err := r.ioctlInt(fd, code, int(arg))
			if err != nil {
				return Value{}, err
			}
			return Int(int64(ret)), nil
		}
		ret, err := r.ioctlInt(fd, code, 0)
		if err != nil {
			return Value{}, err
		}
		return Int(int64(ret)), nil
	})
	fn("flock", 2, 2, func(r *Runtime, args []Value) (Value, error) {
		fd, err := r.asFileDescriptor(args[0])
		if err != nil {
			return Value{}, err
		}
		code, err := r.clinicInt(args[1])
		if err != nil {
			return Value{}, err
		}
		if err := r.audit("fcntl.flock", []Value{Int(int64(fd)), Int(int64(code))}); err != nil {
			return Value{}, err
		}
		h, fc, err := r.fcntlHost(fd)
		if err != nil {
			return Value{}, err
		}
		if code&unix.LOCK_NB == 0 && code&(unix.LOCK_SH|unix.LOCK_EX) != 0 {
			err = r.hostPollLock(func() error { return fc.Flock(h, code|unix.LOCK_NB) })
		} else {
			err = r.hostCall(func() error { return fc.Flock(h, code) })
		}
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return None, nil
	})
	fn("lockf", 2, 5, func(r *Runtime, args []Value) (Value, error) {
		fd, err := r.asFileDescriptor(args[0])
		if err != nil {
			return Value{}, err
		}
		code, err := r.clinicInt(args[1])
		if err != nil {
			return Value{}, err
		}
		whence := 0
		if len(args) > 4 {
			if whence, err = r.clinicInt(args[4]); err != nil {
				return Value{}, err
			}
		}
		if err := r.audit("fcntl.lockf", []Value{Int(int64(fd)), Int(int64(code)), optional(args, 2), optional(args, 3), Int(int64(whence))}); err != nil {
			return Value{}, err
		}
		var lk hostos.Flock
		switch {
		case code == unix.LOCK_UN:
			lk.Type = unix.F_UNLCK
		case code&unix.LOCK_SH != 0:
			lk.Type = unix.F_RDLCK
		case code&unix.LOCK_EX != 0:
			lk.Type = unix.F_WRLCK
		default:
			return Value{}, raise("ValueError", "unrecognized lockf argument")
		}
		if len(args) > 3 {
			if lk.Start, err = r.clinicLong(args[3]); err != nil {
				return Value{}, err
			}
		}
		if len(args) > 2 {
			if lk.Len, err = r.clinicLong(args[2]); err != nil {
				return Value{}, err
			}
		}
		lk.Whence = int16(whence)
		h, fc, err := r.fcntlHost(fd)
		if err != nil {
			return Value{}, err
		}
		if code&unix.LOCK_NB == 0 {
			err = r.hostPollLock(func() error { l := lk; return fc.Lock(h, unix.F_SETLK, &l) })
		} else {
			err = r.hostCall(func() error { l := lk; return fc.Lock(h, unix.F_SETLK, &l) })
		}
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return None, nil
	})
	spec("fcntl").consts = func(r *Runtime) ([]moduleConst, error) {
		out := make([]moduleConst, 0, len(fcntlConsts))
		for k, v := range fcntlConsts {
			out = append(out, moduleConst{k, Int(v)})
		}
		return out, nil
	}
}

// ioctlInt is ioctl(fd, code, arg) with an integer argument; FIONBIO is not one (it takes a
// pointer), FIOCLEX and FIONCLEX set the program's close-on-exec flag.
func (r *Runtime) ioctlInt(fd int, code uint, arg int) (int, error) {
	d, ok := r.fdTable()[fd]
	if !ok {
		return 0, r.osErr(syscall.EBADF)
	}
	switch code {
	case fioclex, fionclex:
		d.inheritable = code == fionclex
		return 0, nil
	}
	h, fc, err := r.fcntlHost(fd)
	if err != nil {
		return 0, err
	}
	var ret int
	if err := r.hostCall(func() (err error) { ret, err = fc.Ioctl(h, code, arg); return }); err != nil {
		return 0, r.osErr(err)
	}
	return ret, nil
}

// ioctlBuf is ioctl(fd, code, buf); FIONBIO sets the program's O_NONBLOCK from the int in buf.
func (r *Runtime) ioctlBuf(fd int, code uint, buf []byte) (int, error) {
	d, ok := r.fdTable()[fd]
	if !ok {
		return 0, r.osErr(syscall.EBADF)
	}
	if code == fionbio {
		if len(buf) < 4 {
			return 0, r.osErr(syscall.EFAULT)
		}
		*d.nonblock = binary.NativeEndian.Uint32(buf) != 0
		return 0, nil
	}
	h, fc, err := r.fcntlHost(fd)
	if err != nil {
		return 0, err
	}
	var ret int
	if err := r.hostCall(func() (err error) { ret, err = fc.IoctlBuf(h, code, buf); return }); err != nil {
		return 0, r.osErr(err)
	}
	return ret, nil
}

// readonlyStr is the "s#" converter: a str's UTF-8 or a bytes object's contents; false for another
// object (a buffer that must be released, as a bytearray's, is not read-only).
func (r *Runtime) readonlyStr(v Value) (string, bool, error) {
	u := r.unwrap(v)
	switch u.Kind {
	case value.KindString:
		s, err := r.utf8Arg(u)
		return s, err == nil, err
	case model.KBytes:
		return r.bytesOf(u), true, nil
	}
	return "", false, nil
}

// strOrBuffer is the "s*" converter: a str's UTF-8 or any bytes-like object's contents.
func (r *Runtime) strOrBuffer(v Value) (string, bool, error) {
	u := r.unwrap(v)
	if u.Kind == value.KindString {
		s, err := r.utf8Arg(u)
		return s, err == nil, err
	}
	if !isBytesLike(u) && u.Kind != model.KMemView && !r.isBuffer(u) {
		return "", false, nil
	}
	b, err := r.ioBuffer(v, "")
	return string(b), err == nil, err
}

func init() { lazyInits = append(lazyInits, lazyInit20) }
