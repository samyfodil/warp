//go:build linux || darwin

package runtime

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
)

// chdir takes a descriptor too where the system has fchdir (path_t's allow_fd).
const chdirTakesFd = true

// fdChdir makes the directory descriptor fd refers to the working directory, by the path the host
// names for it now. A named error names the descriptor, as chdir's path_error does; fchdir's
// posix_error does not.
func (r *Runtime) fdChdir(fd int, named Value) error {
	fail := func(err error) error {
		if named.Kind != 0 {
			return r.osErr(err, named)
		}
		return r.osErr(err)
	}
	d, ok := r.fdTable()[fd]
	h, hok := r.hostFdOf(fd)
	if !ok || !hok || d.f == nil {
		return fail(syscall.EBADF)
	}
	fi, err := d.f.Stat()
	if err != nil {
		return fail(err)
	}
	if !fi.IsDir() {
		return fail(syscall.ENOTDIR)
	}
	p, ok := r.hostOS().Proc.(hostos.FdPather)
	if !ok {
		return fail(syscall.ENOSYS)
	}
	path, err := p.FdPath(h)
	if err != nil {
		return fail(err)
	}
	r.cwd = path
	return nil
}

func lazyInit57() {
	posixKw("fchdir", []string{"fd"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		fd, err := r.asFileDescriptor(kwOr(kw, args, 0, "fd", Value{}))
		if err != nil {
			return Value{}, err
		}
		if err := r.audit("os.chdir", []Value{Int(int64(fd))}); err != nil {
			return Value{}, err
		}
		return None, r.fdChdir(fd, Value{})
	})
}

func init() { lazyInits = append(lazyInits, lazyInit57) }
