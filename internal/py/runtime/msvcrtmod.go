package runtime

import (
	"errors"
	"io"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// The msvcrt module (PC/msvcrtmodule.c): the C runtime's calls a Windows program makes of its own,
// over the host's (hostos.WinCRT, hostos.WinErrorMode, hostos.WinFileLocks) and the program's
// descriptors, whose translation mode the runtime keeps as the C runtime does.

// The C runtime's numbers (fcntl.h, sys/locking.h).
const (
	crtOText    = 0x4000
	crtOBinary  = 0x8000
	crtOWText   = 0x10000
	crtOU16Text = 0x20000
	crtOU8Text  = 0x40000
	crtOAppend  = 0x8
	crtLKUnlck  = 0
	crtLKLock   = 1
	crtLKRlck   = 3
)

var msvcrtConsts = []struct {
	name string
	v    int64
}{{"LK_LOCK", 1}, {"LK_NBLCK", 2}, {"LK_NBRLCK", 4}, {"LK_RLCK", 3}, {"LK_UNLCK", 0},
	{"SEM_FAILCRITICALERRORS", 1}, {"SEM_NOALIGNMENTFAULTEXCEPT", 4}, {"SEM_NOGPFAULTERRORBOX", 2},
	{"SEM_NOOPENFILEERRORBOX", 0x8000}}

// msvcrtCRTVersion is the C runtime CPython 3.12.3's Windows build names (_VC_CRT_*), as
// sys.version names its compiler.
const msvcrtCRTVersion = "14.38.33134.0"

// crtErr is the OSError of the C runtime's errno for a host error: the one the call set, else the
// one an earlier call left.
func (r *Runtime) crtErr(err error) error {
	var e hostos.CRTErrno
	if errors.As(err, &e) {
		if e == 0 {
			return r.errnoErr(r.crtLastErrno)
		}
		return r.errnoErr(int64(e))
	}
	return r.osErrno(err)
}

// crtErrno is OSError(errno) for the C runtime's errno name.
func (r *Runtime) crtErrno(name string) error {
	no, _ := r.errnoValue(name)
	return r.errnoErr(no)
}

// fdHandle is _get_osfhandle: the host handle under descriptor fd, false for none.
func (r *Runtime) fdHandle(d *pyFD) (uintptr, bool) {
	var f any = d.f
	if d.f == nil {
		f = r.stdStream(d.std)
	}
	if h, ok := f.(hostos.Fder); ok {
		return h.Fd(), true
	}
	return 0, false
}

// crtChar is the "char" converter: bytes or bytearray of length 1.
func (r *Runtime) crtChar(fn string, v Value) (byte, error) {
	u := r.unwrap(v)
	if (u.Kind == model.KBytes || u.Kind == model.KByteArray) && len(r.bytesOf(u)) == 1 {
		return r.bytesOf(u)[0], nil
	}
	return 0, raise("TypeError", "%s() argument must be a byte string of length 1, not %s", fn, r.argTypeName(v))
}

// crtWChar is the "int(accept={str})" converter: a str of one character, as a wchar_t.
func (r *Runtime) crtWChar(fn string, v Value) (uint16, error) {
	if u := r.unwrap(v); u.Kind == value.KindString {
		if s, _ := r.strValue(v); len([]rune(s)) == 1 {
			return uint16([]rune(s)[0]), nil
		}
	}
	return 0, raise("TypeError", "%s() argument must be a unicode character, not %s", fn, r.argTypeName(v))
}

func lazyInit45() {
	spec("msvcrt").present = func(r *Runtime) bool { return r.platform() == "windows" }

	modFn("msvcrt", "heapmin", func(r *Runtime, args []Value) (Value, error) {
		crt, err := winCap[hostos.WinCRT](r)
		if err != nil {
			return Value{}, err
		}
		if herr := crt.HeapMin(); herr != nil {
			return Value{}, r.crtErr(herr)
		}
		return None, nil
	})
	modFn("msvcrt", "locking", func(r *Runtime, args []Value) (Value, error) {
		fd, err := r.clinicInt(args[0])
		if err != nil {
			return Value{}, err
		}
		mode, err := r.clinicInt(args[1])
		if err != nil {
			return Value{}, err
		}
		n, err := r.clinicLong(args[2])
		if err != nil {
			return Value{}, err
		}
		if len(r.auditHooks) != 0 {
			if err := r.audit("msvcrt.locking", []Value{Int(int64(fd)), Int(int64(mode)), Int(n)}); err != nil {
				return Value{}, err
			}
		}
		return None, r.crtLocking(fd, mode, n)
	})
	modFn("msvcrt", "setmode", func(r *Runtime, args []Value) (Value, error) {
		fd, err := r.clinicInt(args[0])
		if err != nil {
			return Value{}, err
		}
		flags, err := r.clinicInt(args[1])
		if err != nil {
			return Value{}, err
		}
		d, ok := r.fdTable()[fd]
		if !ok {
			return Value{}, r.crtErrno("EBADF")
		}
		switch flags {
		case crtOText, crtOBinary, crtOWText, crtOU16Text, crtOU8Text:
		default:
			return Value{}, r.crtErrno("EINVAL")
		}
		prev := d.crtMode
		if prev == 0 {
			prev = crtOBinary
		}
		d.crtMode = flags
		if flags == crtOBinary {
			d.crtMode = 0
		}
		return Int(int64(prev)), nil
	})
	modFn("msvcrt", "open_osfhandle", func(r *Runtime, args []Value) (Value, error) {
		h, err := r.voidPtr(args[0])
		if err != nil {
			return Value{}, err
		}
		flags, err := r.clinicInt(args[1])
		if err != nil {
			return Value{}, err
		}
		if len(r.auditHooks) != 0 {
			hv, err := r.newUint64(uint64(h))
			if err != nil {
				return Value{}, err
			}
			if err := r.audit("msvcrt.open_osfhandle", []Value{hv, Int(int64(flags))}); err != nil {
				return Value{}, err
			}
		}
		wh, err := winCap[hostos.WinHandles](r)
		if err != nil {
			return Value{}, err
		}
		// _open_osfhandle: a handle whose type the system cannot tell is refused.
		if _, herr := wh.FileType(h); herr != nil {
			return Value{}, r.osErrno(herr)
		}
		one := 1
		d := &pyFD{f: wh.NewFile(h), std: -1, refs: &one, crtAppend: flags&crtOAppend != 0}
		if flags&crtOText != 0 {
			d.crtMode = crtOText
		}
		return Int(int64(r.newFD(d))), nil
	})
	modFn("msvcrt", "get_osfhandle", func(r *Runtime, args []Value) (Value, error) {
		fd, err := r.clinicInt(args[0])
		if err != nil {
			return Value{}, err
		}
		if len(r.auditHooks) != 0 {
			if err := r.audit("msvcrt.get_osfhandle", []Value{Int(int64(fd))}); err != nil {
				return Value{}, err
			}
		}
		d, ok := r.fdTable()[fd]
		if !ok {
			return Value{}, r.crtErrno("EBADF")
		}
		h, ok := r.fdHandle(d)
		if !ok {
			return Value{}, r.crtErrno("EBADF")
		}
		return r.newUint64(uint64(h))
	})
	modFn("msvcrt", "kbhit", func(r *Runtime, args []Value) (Value, error) {
		crt, err := winCap[hostos.WinCRT](r)
		if err != nil {
			return Value{}, err
		}
		return Int(int64(crt.Kbhit())), nil
	})
	getch := func(name string, call func(hostos.WinCRT) int32) {
		modFn("msvcrt", name, func(r *Runtime, args []Value) (Value, error) {
			crt, err := winCap[hostos.WinCRT](r)
			if err != nil {
				return Value{}, err
			}
			var c int32
			if err := r.allowThreads(func() error { c = call(crt); return nil }); err != nil {
				return Value{}, err
			}
			return r.newBytes(string([]byte{byte(c)}))
		})
	}
	getch("getch", hostos.WinCRT.Getch)
	getch("getche", hostos.WinCRT.Getche)
	modFn("msvcrt", "putch", func(r *Runtime, args []Value) (Value, error) {
		c, err := r.crtChar("putch", args[0])
		if err != nil {
			return Value{}, err
		}
		crt, err := winCap[hostos.WinCRT](r)
		if err != nil {
			return Value{}, err
		}
		crt.Putch(c)
		return None, nil
	})
	modFn("msvcrt", "ungetch", func(r *Runtime, args []Value) (Value, error) {
		c, err := r.crtChar("ungetch", args[0])
		if err != nil {
			return Value{}, err
		}
		crt, err := winCap[hostos.WinCRT](r)
		if err != nil {
			return Value{}, err
		}
		if herr := crt.Ungetch(c); herr != nil {
			return Value{}, r.crtErr(herr)
		}
		return None, nil
	})
	modFn("msvcrt", "GetErrorMode", func(r *Runtime, args []Value) (Value, error) {
		em, err := winCap[hostos.WinErrorMode](r)
		if err != nil {
			return Value{}, err
		}
		return Int(int64(em.ErrorMode())), nil
	})
	modFn("msvcrt", "SetErrorMode", func(r *Runtime, args []Value) (Value, error) {
		mode, err := r.clinicUintMask(args[0])
		if err != nil {
			return Value{}, err
		}
		em, err := winCap[hostos.WinErrorMode](r)
		if err != nil {
			return Value{}, err
		}
		return Int(int64(em.SetErrorMode(mode))), nil
	})
	getwch := func(name string, call func(hostos.WinCRT) uint16) {
		modFn("msvcrt", name, func(r *Runtime, args []Value) (Value, error) {
			crt, err := winCap[hostos.WinCRT](r)
			if err != nil {
				return Value{}, err
			}
			var c uint16
			if err := r.allowThreads(func() error { c = call(crt); return nil }); err != nil {
				return Value{}, err
			}
			return r.newStr(string(rune(c)))
		})
	}
	getwch("getwch", hostos.WinCRT.Getwch)
	getwch("getwche", hostos.WinCRT.Getwche)
	modFn("msvcrt", "putwch", func(r *Runtime, args []Value) (Value, error) {
		c, err := r.crtWChar("putwch", args[0])
		if err != nil {
			return Value{}, err
		}
		crt, err := winCap[hostos.WinCRT](r)
		if err != nil {
			return Value{}, err
		}
		crt.Putwch(c)
		return None, nil
	})
	modFn("msvcrt", "ungetwch", func(r *Runtime, args []Value) (Value, error) {
		c, err := r.crtWChar("ungetwch", args[0])
		if err != nil {
			return Value{}, err
		}
		crt, err := winCap[hostos.WinCRT](r)
		if err != nil {
			return Value{}, err
		}
		if herr := crt.Ungetwch(c); herr != nil {
			return Value{}, r.crtErr(herr)
		}
		return None, nil
	})

	spec("msvcrt").consts = func(r *Runtime) ([]moduleConst, error) {
		out := make([]moduleConst, 0, len(msvcrtConsts)+1)
		for _, c := range msvcrtConsts {
			out = append(out, moduleConst{c.name, Int(c.v)})
		}
		v, err := r.newStr(msvcrtCRTVersion)
		if err != nil {
			return nil, err
		}
		r.hold(v)
		return append(out, moduleConst{"CRT_ASSEMBLY_VERSION", v}), nil
	}
}

// crtLocking is _locking: a lock of n bytes from the descriptor's position, tried ten times a
// second apart for LK_LOCK and LK_RLCK, once for the others; a failure is EDEADLOCK after the
// retries, EACCES after one try.
func (r *Runtime) crtLocking(fd, mode int, n int64) error {
	d, ok := r.fdTable()[fd]
	if !ok {
		return r.crtErrno("EBADF")
	}
	if n < 0 {
		return r.crtErrno("EINVAL")
	}
	h, ok := r.fdHandle(d)
	if !ok {
		return r.crtErrno("EBADF")
	}
	var f any = d.f
	if d.f == nil {
		f = r.stdStream(d.std)
	}
	sk, ok := f.(io.Seeker)
	if !ok {
		return r.crtErrno("EBADF")
	}
	pos, err := sk.Seek(0, io.SeekCurrent)
	if err != nil {
		return r.osErrno(err)
	}
	fl, err := winCap[hostos.WinFileLocks](r)
	if err != nil {
		return err
	}
	retry := mode == crtLKLock || mode == crtLKRlck
	tries := 1
	if retry {
		tries = 10
	}
	for i := 0; i < tries; i++ {
		var herr error
		if mode == crtLKUnlck {
			herr = fl.UnlockFile(h, uint64(pos), uint32(n))
		} else {
			herr = fl.LockFile(h, uint64(pos), uint32(n))
		}
		if herr == nil {
			return nil
		}
		if i != tries-1 {
			if err := r.allowThreads(func() error { time.Sleep(time.Second); return nil }); err != nil {
				return err
			}
		}
	}
	if retry {
		return r.crtErrno("EDEADLOCK")
	}
	return r.crtErrno("EACCES")
}

// voidPtr is PyLong_AsVoidPtr: a negative int as a long long, another as an unsigned long long.
func (r *Runtime) voidPtr(v Value) (uintptr, error) {
	u := r.unwrap(v)
	if !isIntLike(u) {
		return 0, raise("TypeError", "an integer is required")
	}
	n := r.bigOf(u)
	switch {
	case n.Sign() < 0 && !n.IsInt64():
		return 0, raise("OverflowError", "int too big to convert")
	case n.Sign() < 0:
		return uintptr(n.Int64()), nil
	case !n.IsUint64():
		return 0, raise("OverflowError", "int too big to convert")
	}
	return uintptr(n.Uint64()), nil
}

func init() { lazyInits = append(lazyInits, lazyInit45) }
