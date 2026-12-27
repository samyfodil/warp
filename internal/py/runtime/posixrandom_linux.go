package runtime

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
)

// os.getrandom (Linux): getrandom(2) into a bytes of size, retried after a signal.
func lazyInit65() {
	parser := &clinicParser{"getrandom", 0, []string{"size", "flags"}}
	posixClinic("getrandom", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		a, err := parser.unpack(args, kwn, kwv, 1, 2)
		if err != nil {
			return Value{}, err
		}
		size, err := r.clinicSsize(a[0])
		if err != nil {
			return Value{}, err
		}
		flags := 0
		if a[1].Kind != 0 {
			if flags, err = r.clinicInt(a[1]); err != nil {
				return Value{}, err
			}
		}
		if size < 0 {
			return Value{}, r.osErr(syscall.EINVAL)
		}
		if err := r.sizeLimit(int64(size)); err != nil {
			return Value{}, err
		}
		g, ok := r.hostOS().Proc.(hostos.Randomer)
		if !ok {
			return Value{}, r.osErr(syscall.ENOSYS)
		}
		buf := make([]byte, size)
		for {
			n, err := g.Getrandom(buf, flags)
			if err == syscall.EINTR {
				if err := r.sigDispatch(); err != nil {
					return Value{}, err
				}
				continue
			}
			if err != nil {
				return Value{}, r.osErr(err)
			}
			return r.newBytes(string(buf[:n]))
		}
	})
}

func init() { lazyInits = append(lazyInits, lazyInit65) }
