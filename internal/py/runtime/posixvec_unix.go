//go:build linux || darwin

package runtime

import (
	"io"
	"syscall"

	"github.com/samyfodil/warp/internal/py/model"
)

// os.readv, writev, preadv and pwritev (posixmodule.c): the buffers of a sequence in one vectored
// call on the host descriptor. The bytes move through Go buffers, since an arena buffer cannot be
// held while the GIL is released; the views iov_setup requested keep each exporter from resizing
// meanwhile.

// iovec is one buffer of a vectored call: the view requested and the extent of its bytes.
type iovec struct {
	view   Value
	off, n int
}

// contiguousView is PyObject_GetBuffer(v, PyBUF_SIMPLE), or PyBUF_WRITABLE when writable: a view
// of v's bytes, refused for a read-only exporter and for a view that is not C-contiguous.
func (r *Runtime) contiguousView(v Value, writable bool) (Value, error) {
	u, err := r.bufferOf(v)
	if err != nil {
		return Value{}, err
	}
	switch r.unwrap(u).Kind {
	case model.KBytes, model.KByteArray, model.KMemView:
	default:
		return Value{}, raise("TypeError", "a bytes-like object is required, not '%s'", r.typeName(v))
	}
	flags := 0
	if writable {
		flags = pyBufWritable
	}
	return r.exporterView(u, flags)
}

// iovSetup is iov_setup over the cnt items of the sequence buffers.
func (r *Runtime) iovSetup(buffers Value, cnt int, writable bool) ([]iovec, error) {
	iov := make([]iovec, 0, cnt)
	for i := range cnt {
		item, err := r.getItem(buffers, Int(int64(i)))
		if err != nil {
			r.iovCleanup(iov)
			return nil, err
		}
		v, err := r.contiguousView(item, writable)
		if err != nil {
			r.iovCleanup(iov)
			return nil, err
		}
		ref := r.mvRef(v)
		n := int(r.intField(ref, mvItem))
		for _, s := range r.mvInts(r.field(ref, mvShape)) {
			n *= s
		}
		iov = append(iov, iovec{r.held(v), int(r.intField(ref, mvOff)), n})
	}
	return iov, nil
}

func (r *Runtime) iovCleanup(iov []iovec) {
	for _, b := range iov {
		r.mvRelease(b.view)
	}
}

// iovGather is a copy of each buffer's bytes; iovSized is an empty buffer the size of each.
func (r *Runtime) iovGather(iov []iovec) [][]byte {
	out := make([][]byte, len(iov))
	for i, b := range iov {
		out[i] = append([]byte(nil), r.mvBytes(b.view)[b.off:b.off+b.n]...)
	}
	return out
}

func iovSized(iov []iovec) [][]byte {
	out := make([][]byte, len(iov))
	for i, b := range iov {
		out[i] = make([]byte, b.n)
	}
	return out
}

// iovScatter copies the first n bytes read, in bufs, into the buffers.
func (r *Runtime) iovScatter(iov []iovec, bufs [][]byte, n int) {
	for i, b := range iov {
		if n <= 0 {
			return
		}
		k := min(n, b.n)
		copy(r.mvBytes(b.view)[b.off:b.off+k], bufs[i][:k])
		n -= k
	}
}

// iovCap is bufs cut to at most limit bytes in all, the whole of them for a negative limit.
func iovCap(bufs [][]byte, limit int) [][]byte {
	if limit < 0 {
		return bufs
	}
	var out [][]byte
	for _, b := range bufs {
		if limit <= 0 {
			break
		}
		k := min(limit, len(b))
		out = append(out, b[:k])
		limit -= k
	}
	return out
}

// vecCall runs a vectored call over bufs on program descriptor fd: host on its host descriptor,
// waiting as fdIO does when wait, or file over the buffers joined for a descriptor with none. A
// call moving no bytes does not wait, as readv(2) and writev(2) of nothing return at once; nor does
// one at an offset, which a descriptor that could block refuses (ESPIPE).
func (r *Runtime) vecCall(fd int, write, wait bool, bufs [][]byte, host func(h int, bufs [][]byte) (int, error), file func(d *pyFD, flat []byte) (int, error)) (int, error) {
	d, ok := r.fdTable()[fd]
	if !ok {
		return 0, r.osErr(syscall.EBADF)
	}
	total := 0
	for _, b := range bufs {
		total += len(b)
	}
	var fn func(limit int) (int, error)
	h, hosted := r.descHost(d)
	var flat []byte
	if hosted {
		fn = func(limit int) (int, error) { return host(h, iovCap(bufs, limit)) }
	} else {
		flat = make([]byte, 0, total)
		if write {
			for _, b := range bufs {
				flat = append(flat, b...)
			}
		} else {
			flat = flat[:total]
		}
		fn = func(limit int) (int, error) {
			if limit >= 0 && limit < len(flat) {
				return file(d, flat[:limit])
			}
			return file(d, flat)
		}
	}
	var n int
	var err error
	if total == 0 || !wait {
		n, err = r.fdCall(fn, -1)
		if fe, ok := err.(fnErr); ok {
			err = r.osErr(fe.err)
		}
	} else {
		n, err = r.fdIO(d, write, fn)
	}
	if err == syscall.EAGAIN {
		return 0, r.osErr(err)
	}
	if err != nil && err != io.EOF {
		return 0, err
	}
	if !hosted && !write {
		rest := flat[:n]
		for _, b := range bufs {
			rest = rest[copy(b, rest):]
		}
	}
	return n, nil
}

// vecOp is one of the four calls: a read fills the buffers from the descriptor, a write sends
// theirs.
func (r *Runtime) vecOp(fn string, fdv, buffers Value, write, wait bool, check func() error, host func(h int, bufs [][]byte) (int, error), file func(d *pyFD, flat []byte) (int, error)) (Value, error) {
	fd, err := r.clinicInt(fdv)
	if err != nil {
		return Value{}, err
	}
	if !r.sequenceCheck(buffers) {
		return Value{}, raise("TypeError", "%s() arg 2 must be a sequence", fn)
	}
	cnt, err := r.length(buffers)
	if err != nil {
		return Value{}, err
	}
	if check != nil {
		if err := check(); err != nil {
			return Value{}, err
		}
	}
	iov, err := r.iovSetup(buffers, cnt, !write)
	if err != nil {
		return Value{}, err
	}
	defer r.iovCleanup(iov)
	var bufs [][]byte
	if write {
		bufs = r.iovGather(iov)
	} else {
		bufs = iovSized(iov)
	}
	n, err := r.vecCall(fd, write, wait, bufs, host, file)
	if err != nil {
		return Value{}, err
	}
	if !write {
		r.iovScatter(iov, bufs, n)
	}
	return Int(int64(n)), nil
}

// vecAt is the offset and flags of preadv and pwritev, from positions 2 and 3.
func (r *Runtime) vecAt(args []Value) (int64, int, error) {
	off, err := r.clinicLong(args[2])
	if err != nil {
		return 0, 0, err
	}
	flags := 0
	if len(args) > 3 {
		if flags, err = r.clinicInt(args[3]); err != nil {
			return 0, 0, err
		}
	}
	return off, flags, nil
}

func lazyInit73() {
	posixFn("readv", 2, 2, func(r *Runtime, args []Value) (Value, error) {
		fio, fioErr := r.fdIOCap()
		return r.vecOp("readv", args[0], args[1], false, true, nil, func(h int, bufs [][]byte) (int, error) {
			if fioErr != nil {
				return 0, fioErr
			}
			return fio.Readv(h, bufs)
		}, func(d *pyFD, flat []byte) (int, error) {
			return r.fdReader(d).Read(flat)
		})
	})
	posixFn("writev", 2, 2, func(r *Runtime, args []Value) (Value, error) {
		fio, fioErr := r.fdIOCap()
		return r.vecOp("writev", args[0], args[1], true, true, nil, func(h int, bufs [][]byte) (int, error) {
			if fioErr != nil {
				return 0, fioErr
			}
			return fio.Writev(h, bufs)
		}, func(d *pyFD, flat []byte) (int, error) {
			return r.fdWriter(d).Write(flat)
		})
	})
	posixFn("preadv", 3, 4, func(r *Runtime, args []Value) (Value, error) {
		fio, fioErr := r.fdIOCap()
		off, flags, err := r.vecAt(args)
		if err != nil {
			return Value{}, err
		}
		return r.vecOp("preadv2", args[0], args[1], false, false, vecFlagsCheck("preadv2", flags), func(h int, bufs [][]byte) (int, error) {
			if fioErr != nil {
				return 0, fioErr
			}
			return fio.Preadv(h, bufs, off, flags)
		}, func(d *pyFD, flat []byte) (int, error) {
			if d.f == nil {
				return 0, syscall.ESPIPE
			}
			if flags != 0 {
				return 0, syscall.EOPNOTSUPP
			}
			return d.f.ReadAt(flat, off)
		})
	})
	posixFn("pwritev", 3, 4, func(r *Runtime, args []Value) (Value, error) {
		fio, fioErr := r.fdIOCap()
		off, flags, err := r.vecAt(args)
		if err != nil {
			return Value{}, err
		}
		return r.vecOp("pwritev", args[0], args[1], true, false, vecFlagsCheck("pwritev2", flags), func(h int, bufs [][]byte) (int, error) {
			if fioErr != nil {
				return 0, fioErr
			}
			return fio.Pwritev(h, bufs, off, flags)
		}, func(d *pyFD, flat []byte) (int, error) {
			if d.f == nil {
				return 0, syscall.ESPIPE
			}
			if flags != 0 {
				return 0, syscall.EOPNOTSUPP
			}
			return d.f.WriteAt(flat, off)
		})
	})
}

func init() { lazyInits = append(lazyInits, lazyInit73) }
