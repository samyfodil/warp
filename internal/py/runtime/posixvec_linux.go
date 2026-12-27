package runtime

import (
	"github.com/samyfodil/warp/hostos"
	"golang.org/x/sys/unix"
)

func vecFlagsCheck(string, int) func() error { return nil }

func lazyInit72() {
	// os.pipe2 (os_pipe2_impl): the kernel checks the flags. Host descriptors stay close-on-exec
	// and blocking; O_CLOEXEC and O_NONBLOCK become each end's inheritable and nonblock.
	posixFn("pipe2", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		flags, err := r.clinicInt(args[0])
		if err != nil {
			return Value{}, err
		}
		rd, wr, err := r.hostPipe(flags &^ unix.O_NONBLOCK)
		if err != nil {
			return Value{}, r.osErr(err)
		}
		fds := make([]Value, 2)
		for i, f := range []hostos.File{rd, wr} {
			refs, nb := 1, flags&unix.O_NONBLOCK != 0
			fds[i] = Int(int64(r.newFD(&pyFD{f: f, std: -1, refs: &refs, nonblock: &nb, inheritable: flags&unix.O_CLOEXEC == 0})))
		}
		return r.newTuple(fds)
	})
}

func init() { lazyInits = append(lazyInits, lazyInit72) }
