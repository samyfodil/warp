package runtime

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/py/model"
)

// os.posix_fallocate, posix_fadvise, copy_file_range and splice (Linux) on the host descriptors.

// hostFd is the host descriptor under program descriptor v (a C int).
func (r *Runtime) hostFd(v Value) (int, error) {
	fd, err := r.clinicInt(v)
	if err != nil {
		return 0, err
	}
	h, ok := r.hostFdOf(fd)
	if !ok {
		return -1, nil
	}
	return h, nil
}

// optOffset is copy_file_range's and splice's offset: None for the descriptor's position.
func (r *Runtime) optOffset(v Value) (*int64, error) {
	if v.Kind == 0 || v.Kind == model.KNone {
		return nil, nil
	}
	n, err := r.clinicLong(v)
	return &n, err
}

func lazyInit68() {
	posixFn("posix_fallocate", 3, 3, func(r *Runtime, args []Value) (Value, error) {
		h, err := r.hostFd(args[0])
		if err != nil {
			return Value{}, err
		}
		off, err := r.clinicLong(args[1])
		if err != nil {
			return Value{}, err
		}
		n, err := r.clinicLong(args[2])
		if err != nil {
			return Value{}, err
		}
		xfer, xerr := r.fdTransfer()
		_, err = r.fdCall(func(int) (int, error) {
			switch {
			case h < 0:
				return 0, syscall.EBADF
			case xerr != nil:
				return 0, xerr
			}
			return 0, xfer.PosixFallocate(h, off, n)
		}, -1)
		return None, r.fdCallErr(err)
	})
	posixFn("posix_fadvise", 4, 4, func(r *Runtime, args []Value) (Value, error) {
		h, err := r.hostFd(args[0])
		if err != nil {
			return Value{}, err
		}
		off, err := r.clinicLong(args[1])
		if err != nil {
			return Value{}, err
		}
		n, err := r.clinicLong(args[2])
		if err != nil {
			return Value{}, err
		}
		advice, err := r.clinicInt(args[3])
		if err != nil {
			return Value{}, err
		}
		if h < 0 {
			return Value{}, r.osErr(syscall.EBADF)
		}
		xfer, err := r.fdTransfer()
		if err != nil {
			return Value{}, r.osErr(err)
		}
		if err := xfer.PosixFadvise(h, off, n, advice); err != nil {
			return Value{}, r.osErr(err)
		}
		return None, nil
	})
	// count is a Py_ssize_t, never negative; the offsets are positions, None for the descriptor's.
	ranged := func(name string, call func(x hostos.FdTransfer, src int, so *int64, dst int, do *int64, count int, flags int) (int, error), withFlags bool) {
		names := []string{"src", "dst", "count", "offset_src", "offset_dst"}
		if withFlags {
			names = append(names, "flags")
		}
		posixKw(name, names, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
			src, err := r.hostFd(kwOr(kw, args, 0, "src", Value{}))
			if err != nil {
				return Value{}, err
			}
			dst, err := r.hostFd(kwOr(kw, args, 1, "dst", Value{}))
			if err != nil {
				return Value{}, err
			}
			count, err := r.clinicSsize(kwOr(kw, args, 2, "count", Value{}))
			if err != nil {
				return Value{}, err
			}
			ov, dv := kwOr(kw, args, 3, "offset_src", None), kwOr(kw, args, 4, "offset_dst", None)
			var flags uint64
			if fv := kwOr(kw, args, 5, "flags", Value{}); withFlags && fv.Kind != 0 {
				if flags, err = r.clinicUnsigned(fv, 32); err != nil {
					return Value{}, err
				}
			}
			if count < 0 {
				return Value{}, raise("ValueError", "negative value for 'count' not allowed")
			}
			so, err := r.optOffset(ov)
			if err != nil {
				return Value{}, err
			}
			do, err := r.optOffset(dv)
			if err != nil {
				return Value{}, err
			}
			xfer, xerr := r.fdTransfer()
			n, err := r.fdCall(func(int) (int, error) {
				switch {
				case src < 0 || dst < 0:
					return 0, syscall.EBADF
				case xerr != nil:
					return 0, xerr
				}
				return call(xfer, src, so, dst, do, count, int(flags))
			}, -1)
			if err != nil {
				return Value{}, r.fdCallErr(err)
			}
			return Int(int64(n)), nil
		})
	}
	ranged("copy_file_range", func(x hostos.FdTransfer, src int, so *int64, dst int, do *int64, count, _ int) (int, error) {
		return x.CopyFileRange(src, so, dst, do, count, 0)
	}, false)
	ranged("splice", func(x hostos.FdTransfer, src int, so *int64, dst int, do *int64, count, flags int) (int, error) {
		return x.Splice(src, so, dst, do, count, flags)
	}, true)
}

func init() { lazyInits = append(lazyInits, lazyInit68) }
