package runtime

import (
	"syscall"

	"github.com/samyfodil/warp/internal/py/model"
)

// os.sendfile on Linux (os_sendfile_impl): count bytes of in_fd from offset, or from and moving its
// position when offset is None, to out_fd, waiting as a write to out_fd would (fdIO).
func lazyInit67() {
	p := &clinicParser{"sendfile", 0, []string{"out_fd", "in_fd", "offset", "count"}}
	posixClinic("sendfile", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		a, err := p.unpack(args, kwn, kwv, 4, 4)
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
		count, err := r.clinicSsize(a[3])
		if err != nil {
			return Value{}, err
		}
		var off *int64
		if a[2].Kind != model.KNone {
			o, err := r.clinicLong(a[2])
			if err != nil {
				return Value{}, err
			}
			off = &o
		}
		od, ok := r.fdTable()[out]
		oh, ohok := r.hostFdOf(out)
		ih, ihok := r.hostFdOf(in)
		if !ok || !ohok || !ihok {
			return Value{}, r.osErr(syscall.EBADF)
		}
		xfer, xerr := r.fdTransfer()
		n, err := r.fdIO(od, true, func(limit int) (int, error) {
			if xerr != nil {
				return 0, xerr
			}
			c := count
			if limit >= 0 && c > limit {
				c = limit
			}
			return xfer.Sendfile(oh, ih, off, c)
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

func init() { lazyInits = append(lazyInits, lazyInit67) }
