package runtime

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
)

// os.fdatasync, which Linux has and macOS has not.
func lazyInit56() {
	posixFn("fdatasync", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		fd, err := r.asFileDescriptor(args[0])
		if err != nil {
			return Value{}, err
		}
		h, ok := r.hostFdOf(fd)
		if !ok {
			return Value{}, r.osErr(syscall.EBADF)
		}
		s, ok := r.hostOS().Proc.(hostos.DataSyncer)
		if !ok {
			return Value{}, r.osErr(syscall.ENOSYS)
		}
		var herr error
		if err := r.allowThreads(func() error { herr = s.Fdatasync(h); return nil }); err != nil {
			return Value{}, err
		}
		if herr != nil {
			return Value{}, r.osErr(herr)
		}
		return None, nil
	})
}

func init() { lazyInits = append(lazyInits, lazyInit56) }
