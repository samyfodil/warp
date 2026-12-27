package runtime

import (
	"math"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// os.sendfile on macOS (os_sendfile_impl): sendfile(2) with its headers and trailers, waiting as a
// write to out_fd would (fdIO); what went out before EAGAIN is the result.
func lazyInit66() {
	p := &clinicParser{"sendfile", 0, []string{"out_fd", "in_fd", "offset", "count", "headers", "trailers", "flags"}}
	posixClinic("sendfile", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		a, err := p.unpack(args, kwn, kwv, 4, 7)
		if err != nil {
			return Value{}, err
		}
		out, err := r.clinicInt(a[0])
		if err != nil {
			return Value{}, err
		}
		in, err := r.clinicInt(a[1])
		if err != nil {
			return Value{}, err
		}
		offset, err := r.clinicLong(a[2])
		if err != nil {
			return Value{}, err
		}
		sbytes, err := r.clinicLong(a[3])
		if err != nil {
			return Value{}, err
		}
		iovs := func(v Value, what string) ([][]byte, error) {
			if v.Kind == 0 {
				return nil, nil
			}
			if !r.sequenceCheck(v) {
				return nil, raise("TypeError", "sendfile() %ss must be a sequence", what)
			}
			items, err := r.items(v)
			if err != nil {
				return nil, err
			}
			if len(items) > math.MaxInt32 {
				return nil, raise("OverflowError", "sendfile() %s is too large", what)
			}
			bufs := make([][]byte, len(items))
			for i, it := range items {
				u := r.unwrap(it)
				if u.Kind == value.KindString || !isBytesLike(u) && u.Kind != model.KMemView && !r.isBuffer(u) {
					return nil, raise("TypeError", "a bytes-like object is required, not '%s'", r.typeName(it))
				}
				b, err := r.ioBuffer(it, "")
				if err != nil {
					return nil, err
				}
				bufs[i] = append([]byte(nil), b...)
			}
			return bufs, nil
		}
		hbufs, err := iovs(a[4], "header")
		if err != nil {
			return Value{}, err
		}
		for _, b := range hbufs {
			if sbytes >= math.MaxInt64-int64(len(b)) {
				return Value{}, raise("OverflowError", "sendfile() header is too large")
			}
			sbytes += int64(len(b))
		}
		tbufs, err := iovs(a[5], "trailer")
		if err != nil {
			return Value{}, err
		}
		flags := 0
		if a[6].Kind != 0 {
			if flags, err = r.clinicInt(a[6]); err != nil {
				return Value{}, err
			}
		}
		od, ok := r.fdTable()[out]
		oh, ohok := r.hostFdOf(out)
		ih, ihok := r.hostFdOf(in)
		if !ok || !ohok || !ihok {
			return Value{}, r.osErr(syscall.EBADF)
		}
		hs, hsok := hostCap[hostos.HeaderSendfiler](r)
		n, err := r.fdIO(od, true, func(int) (int, error) {
			if !hsok {
				return 0, syscall.ENOSYS
			}
			length, err := hs.SendfileHeaders(ih, oh, offset, sbytes, hbufs, tbufs, flags)
			if err != nil && !((err == syscall.EAGAIN || err == syscall.EBUSY) && length != 0) {
				return 0, err
			}
			return int(length), nil
		})
		if err == syscall.EAGAIN {
			return Value{}, r.osErr(err)
		}
		if err != nil {
			return Value{}, err
		}
		return Int(int64(n)), nil
	})
}

func init() { lazyInits = append(lazyInits, lazyInit66) }
