//go:build linux || darwin

package runtime

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
)

// os.statvfs and fstatvfs (posixmodule.c) over hostos.StatFSer and FdStatFSer.

func (r *Runtime) statvfsValue(st hostos.FSStat) (Value, error) {
	t, err := r.statvfsResult()
	if err != nil {
		return Value{}, err
	}
	items := make([]Value, 11)
	for i, n := range []uint64{st.Bsize, st.Frsize, st.Blocks, st.Bfree, st.Bavail, st.Files, st.Ffree, st.Favail, st.Flag, st.Namemax, st.Fsid} {
		v, err := r.newUint64(n)
		if err != nil {
			return Value{}, err
		}
		items[i] = v
	}
	r.hold(items...)
	return r.newStructSeq(t, items)
}

// fdStatFS is fstatvfs(3) of program descriptor fd.
func (r *Runtime) fdStatFS(fd int) (hostos.FSStat, error) {
	h, ok := r.hostFdOf(fd)
	if !ok {
		return hostos.FSStat{}, syscall.EBADF
	}
	s, ok := r.hostOS().Proc.(hostos.FdStatFSer)
	if !ok {
		return hostos.FSStat{}, syscall.ENOSYS
	}
	return s.FstatFS(h)
}

func lazyInit69() {
	posixKw("statvfs", []string{"path"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		p := newPathT("statvfs", "path", false, have("HAVE_FSTATVFS"))
		if err := r.pathArgs(args, kw, p); err != nil {
			return Value{}, err
		}
		var st hostos.FSStat
		var err error
		switch {
		case p.fd != -1:
			st, err = r.fdStatFS(p.fd)
		case !p.given:
			err = syscall.EFAULT
		default:
			var host string
			if host, err = r.at(p, defaultDirFd); err == nil {
				if sf, ok := r.hostOS().FS.(hostos.StatFSer); ok {
					st, err = sf.StatFS(host)
				} else {
					err = syscall.ENOSYS
				}
			}
		}
		if err != nil {
			return Value{}, r.osErr(err, p.obj)
		}
		return r.statvfsValue(st)
	})
	posixFn("fstatvfs", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		fd, err := r.clinicInt(args[0])
		if err != nil {
			return Value{}, err
		}
		st, err := r.fdStatFS(fd)
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return r.statvfsValue(st)
	})
}

func init() { lazyInits = append(lazyInits, lazyInit69) }
