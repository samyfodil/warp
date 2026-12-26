//go:build linux || darwin

package runtime

import (
	"encoding/binary"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"golang.org/x/sys/unix"
)

// The termios module (Modules/termios.c) over hostos.FileControl's ioctls: tcgetattr and tcsetattr
// convert between the C library's struct termios and the kernel's as the C library does, and the
// other calls are the ioctls it makes (termios_{linux,darwin}.go). termios.error carries (errno,
// strerror), as PyErr_SetFromErrno makes it.

// tcsetattr's when, as the system's termios.h numbers them.
var tcsaNow, tcsaDrain, tcsaFlush = int(termiosConsts["TCSANOW"]), int(termiosConsts["TCSADRAIN"]), int(termiosConsts["TCSAFLUSH"])

// termiosAttr is the C library's struct termios.
type termiosAttr struct {
	iflag, oflag, cflag, lflag uint64
	line                       byte
	cc                         [termiosNCCS]byte
	ispeed, ospeed             uint64
}

func (r *Runtime) termiosErr(err error) error {
	no := r.guestErrno(err)
	msg, merr := r.newStr(r.strerror(no))
	if merr != nil {
		return merr
	}
	exc, xerr := r.call(r.hostClasses["termios.error"], []Value{Int(no), msg})
	if xerr != nil {
		return xerr
	}
	return r.excError(exc)
}

// termiosFd is a termios call's fd argument (PyObject_AsFileDescriptor): the program descriptor and
// the host one behind it.
func (r *Runtime) termiosFd(v Value) (int, int, hostos.FileControl, error) {
	fd, err := r.asFileDescriptor(v)
	if err != nil {
		return 0, 0, nil, err
	}
	h, ok := r.hostFdOf(fd)
	if !ok {
		return 0, 0, nil, r.termiosErr(syscall.EBADF)
	}
	fc, ok := r.hostOS().Proc.(hostos.FileControl)
	if !ok {
		return 0, 0, nil, r.termiosErr(syscall.ENOSYS)
	}
	return fd, h, fc, nil
}

// termiosCall runs a host call with the GIL released, its failure a termios.error.
func (r *Runtime) termiosCall(fn func() error) error {
	var herr error
	if err := r.allowThreads(func() error { herr = fn(); return nil }); err != nil {
		return err
	}
	if herr != nil {
		return r.termiosErr(herr)
	}
	return nil
}

func termiosArgs(name string, args []Value, n int) error {
	if len(args) == n {
		return nil
	}
	if n == 1 {
		return raise("TypeError", "termios.%s() takes exactly one argument (%d given)", name, len(args))
	}
	return raise("TypeError", "%s expected %d arguments, got %d", name, n, len(args))
}

func lazyInit97() {
	icanon, vmin, vtime := uint64(termiosConsts["ICANON"]), int(termiosConsts["VMIN"]), int(termiosConsts["VTIME"])
	modFn("termios", "tcgetattr", func(r *Runtime, args []Value) (Value, error) {
		if err := termiosArgs("tcgetattr", args, 1); err != nil {
			return Value{}, err
		}
		_, h, fc, err := r.termiosFd(args[0])
		if err != nil {
			return Value{}, err
		}
		var a termiosAttr
		if err := r.termiosCall(func() (err error) { a, err = tcGetattr(fc, h); return }); err != nil {
			return Value{}, err
		}
		cc := make([]Value, termiosNCCS)
		for i, c := range a.cc {
			if cc[i], err = r.newBytes(string([]byte{c})); err != nil {
				return Value{}, err
			}
		}
		// MIN and TIME share slots with EOF and EOL on some systems: ints only in noncanonical mode.
		if a.lflag&icanon == 0 {
			cc[vmin], cc[vtime] = Int(int64(a.cc[vmin])), Int(int64(a.cc[vtime]))
		}
		ccList, err := r.newList(cc)
		if err != nil {
			return Value{}, err
		}
		r.hold(ccList)
		out := make([]Value, 0, 7)
		for _, n := range []uint64{a.iflag, a.oflag, a.cflag, a.lflag, cfGetispeed(&a), cfGetospeed(&a)} {
			v, err := r.newBigInt64(int64(n))
			if err != nil {
				return Value{}, err
			}
			out = append(out, r.held(v))
		}
		return r.newList(append(out, ccList))
	})
	modFn("termios", "tcsetattr", func(r *Runtime, args []Value) (Value, error) {
		if err := termiosArgs("tcsetattr", args, 3); err != nil {
			return Value{}, err
		}
		_, h, fc, err := r.termiosFd(args[0])
		if err != nil {
			return Value{}, err
		}
		when, err := r.clinicInt(args[1])
		if err != nil {
			return Value{}, err
		}
		term := r.unwrap(args[2])
		if term.Kind != model.KList || r.listLen(mem.Ref(term.Payload)) != 7 {
			return Value{}, raise("TypeError", "tcsetattr, arg 3: must be 7 element list")
		}
		// The old mode first, for the fields the list does not carry.
		var a termiosAttr
		if err := r.termiosCall(func() (err error) { a, err = tcGetattr(fc, h); return }); err != nil {
			return Value{}, err
		}
		items := make([]Value, 7)
		for i := range items {
			items[i] = r.listAt(mem.Ref(term.Payload), i)
		}
		var nums [6]uint64
		for i := range nums {
			n, err := r.clinicLong(items[i])
			if err != nil {
				return Value{}, err
			}
			nums[i] = termiosWord(n)
		}
		a.iflag, a.oflag, a.cflag, a.lflag = nums[0], nums[1], nums[2], nums[3]
		cc := r.unwrap(items[6])
		if cc.Kind != model.KList || r.listLen(mem.Ref(cc.Payload)) != termiosNCCS {
			return Value{}, raise("TypeError", "tcsetattr: attributes[6] must be %d element list", termiosNCCS)
		}
		for i := range a.cc {
			v := r.unwrap(r.listAt(mem.Ref(cc.Payload), i))
			switch {
			case v.Kind == model.KBytes && len(r.bytesOf(v)) == 1:
				a.cc[i] = r.bytesOf(v)[0]
			case isIntLike(v):
				n, err := r.clinicLong(v)
				if err != nil {
					return Value{}, err
				}
				a.cc[i] = byte(n)
			default:
				return Value{}, raise("TypeError", "tcsetattr: elements of attributes must be characters or integers")
			}
		}
		if err := cfSetispeed(&a, nums[4]); err != nil {
			return Value{}, r.termiosErr(err)
		}
		if err := cfSetospeed(&a, nums[5]); err != nil {
			return Value{}, r.termiosErr(err)
		}
		return None, r.termiosCall(func() error { return tcSetattr(fc, h, when, &a) })
	})
	intCall := func(name string, fn func(r *Runtime, fd, h int, fc hostos.FileControl, n int) error) {
		modFn("termios", name, func(r *Runtime, args []Value) (Value, error) {
			if err := termiosArgs(name, args, 2); err != nil {
				return Value{}, err
			}
			fd, h, fc, err := r.termiosFd(args[0])
			if err != nil {
				return Value{}, err
			}
			n, err := r.clinicInt(args[1])
			if err != nil {
				return Value{}, err
			}
			return None, fn(r, fd, h, fc, n)
		})
	}
	intCall("tcsendbreak", func(r *Runtime, fd, h int, fc hostos.FileControl, n int) error {
		return r.termiosCall(func() error { return tcSendbreak(fc, h, n) })
	})
	intCall("tcflush", func(r *Runtime, fd, h int, fc hostos.FileControl, n int) error {
		return r.termiosCall(func() error { return tcFlush(fc, h, n) })
	})
	intCall("tcflow", func(r *Runtime, fd, h int, fc hostos.FileControl, n int) error {
		return r.tcFlow(fd, h, fc, n)
	})
	modFn("termios", "tcdrain", func(r *Runtime, args []Value) (Value, error) {
		if err := termiosArgs("tcdrain", args, 1); err != nil {
			return Value{}, err
		}
		_, h, fc, err := r.termiosFd(args[0])
		if err != nil {
			return Value{}, err
		}
		return None, r.termiosCall(func() error { return tcDrain(fc, h) })
	})
	getWinsize := func(r *Runtime, fc hostos.FileControl, h int) ([]byte, error) {
		w := make([]byte, 8)
		err := r.termiosCall(func() error {
			_, err := fc.IoctlBuf(h, uint(unix.TIOCGWINSZ), w)
			return err
		})
		return w, err
	}
	modFn("termios", "tcgetwinsize", func(r *Runtime, args []Value) (Value, error) {
		if err := termiosArgs("tcgetwinsize", args, 1); err != nil {
			return Value{}, err
		}
		_, h, fc, err := r.termiosFd(args[0])
		if err != nil {
			return Value{}, err
		}
		w, err := getWinsize(r, fc, h)
		if err != nil {
			return Value{}, err
		}
		return r.newTuple([]Value{Int(int64(binary.NativeEndian.Uint16(w[0:]))), Int(int64(binary.NativeEndian.Uint16(w[2:])))})
	})
	modFn("termios", "tcsetwinsize", func(r *Runtime, args []Value) (Value, error) {
		if err := termiosArgs("tcsetwinsize", args, 2); err != nil {
			return Value{}, err
		}
		_, h, fc, err := r.termiosFd(args[0])
		if err != nil {
			return Value{}, err
		}
		if !r.sequenceCheck(args[1]) {
			return Value{}, raise("TypeError", "tcsetwinsize, arg 2: must be a two-item sequence")
		}
		if n, err := r.length(args[1]); err != nil || n != 2 {
			if err != nil {
				return Value{}, err
			}
			return Value{}, raise("TypeError", "tcsetwinsize, arg 2: must be a two-item sequence")
		}
		var size [2]int64
		for i := range size {
			item, err := r.getItem(args[1], Int(int64(i)))
			if err != nil {
				return Value{}, err
			}
			if size[i], err = r.clinicLong(item); err != nil {
				return Value{}, err
			}
		}
		// The old size first, for its pixel fields.
		w, err := getWinsize(r, fc, h)
		if err != nil {
			return Value{}, err
		}
		if size[0] != int64(uint16(size[0])) || size[1] != int64(uint16(size[1])) {
			return Value{}, raise("OverflowError", "winsize value(s) out of range.")
		}
		binary.NativeEndian.PutUint16(w[0:], uint16(size[0]))
		binary.NativeEndian.PutUint16(w[2:], uint16(size[1]))
		return None, r.termiosCall(func() error {
			_, err := fc.IoctlBuf(h, uint(unix.TIOCSWINSZ), w)
			return err
		})
	})
	spec("termios").consts = func(r *Runtime) ([]moduleConst, error) {
		bases, err := r.newTuple([]Value{typeValue(typeIDs["Exception"])})
		if err != nil {
			return nil, err
		}
		errCls, err := r.goClassBases("termios", "error", bases, nil)
		if err != nil {
			return nil, err
		}
		r.hold(errCls)
		if r.hostClasses == nil {
			r.hostClasses = map[string]Value{}
		}
		r.forever(errCls)
		r.hostClasses["termios.error"] = errCls
		out := []moduleConst{{"error", errCls}}
		for k, v := range termiosConsts {
			out = append(out, moduleConst{k, Int(v)})
		}
		return out, nil
	}
}

func init() { lazyInits = append(lazyInits, lazyInit97) }
