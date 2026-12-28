//go:build linux || darwin

package runtime

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
)

// os.chown, lchown, fchown, fchmod, mkfifo, mknod and sync (posixmodule.c) over hostos.Chowner,
// NodeMaker and DataSyncer, and a descriptor's own file.

// required is a clinic argument that must be given: positional i, or keyword name.
func required(fn string, kw map[string]Value, args []Value, i int, name string) (Value, error) {
	v := kwOr(kw, args, i, name, Value{})
	if v.Kind == 0 {
		return Value{}, raise("TypeError", "%s() missing required argument '%s' (pos %d)", fn, name, i+1)
	}
	return v, nil
}

// owners are a chown's uid and gid, from positions 1 and 2.
func (r *Runtime) owners(fn string, args []Value, kw map[string]Value) (int, int, error) {
	uv, err := required(fn, kw, args, 1, "uid")
	if err != nil {
		return 0, 0, err
	}
	gv, err := required(fn, kw, args, 2, "gid")
	if err != nil {
		return 0, 0, err
	}
	uid, err := r.idConverter(uv, "uid")
	if err != nil {
		return 0, 0, err
	}
	gid, err := r.idConverter(gv, "gid")
	return uid, gid, err
}

// fdOwner runs fchown or fchmod on the host descriptor behind program descriptor fd; named, its
// error names the descriptor, as path_error does for a path given as one.
func (r *Runtime) fdOwner(fd Value, named bool, call func(hostos.FdOwner, int) error) error {
	n, err := r.asFileDescriptor(fd)
	if err != nil {
		return err
	}
	fail := func(err error) error {
		if named {
			return r.osErr(err, fd)
		}
		return r.osErr(err)
	}
	h, ok := r.hostFdOf(n)
	if !ok {
		return fail(syscall.EBADF)
	}
	o, ok := r.hostOS().Proc.(hostos.FdOwner)
	if !ok {
		return fail(syscall.ENOSYS)
	}
	if err := call(o, h); err != nil {
		return fail(err)
	}
	return nil
}

func (r *Runtime) fdChown(fd Value, uid, gid int, named bool) error {
	return r.fdOwner(fd, named, func(o hostos.FdOwner, h int) error { return o.Fchown(h, uid, gid) })
}

// fdChmod is fchmod(2) and fdUtimes futimens(3) of program descriptor fd.
func (r *Runtime) fdChmod(fd int, mode uint32) error {
	h, ok := r.hostFdOf(fd)
	if !ok {
		return syscall.EBADF
	}
	o, ok := r.hostOS().Proc.(hostos.FdOwner)
	if !ok {
		return syscall.ENOSYS
	}
	return o.Fchmod(h, mode)
}

func (r *Runtime) fdUtimes(fd int, ts *[2]hostos.Timespec) error {
	h, ok := r.hostFdOf(fd)
	if !ok {
		return syscall.EBADF
	}
	t, ok := r.hostOS().Proc.(hostos.FdTimer)
	if !ok {
		return syscall.ENOSYS
	}
	return t.Futimens(h, ts)
}

func (r *Runtime) chowner() (hostos.Chowner, bool) {
	c, ok := r.hostOS().FS.(hostos.Chowner)
	return c, ok
}

func lazyInit62() {
	posixKw("chown", []string{"path", "uid", "gid", "dir_fd", "follow_symlinks"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		p := newPathT("chown", "path", false, have("HAVE_FCHOWN"))
		if err := r.pathArgs(args, kw, p); err != nil {
			return Value{}, err
		}
		uid, gid, err := r.owners("chown", args, kw)
		if err != nil {
			return Value{}, err
		}
		dirFd, err := r.dirFd(kw["dir_fd"], have("HAVE_FCHOWNAT"))
		if err != nil {
			return Value{}, err
		}
		follow, err := r.followSymlinks(kw["follow_symlinks"])
		if err != nil {
			return Value{}, err
		}
		if err := dirFdFdInvalid("chown", dirFd, p.fd); err != nil {
			return Value{}, err
		}
		if err := fdFollowInvalid("chown", p.fd, follow); err != nil {
			return Value{}, err
		}
		if err := r.audit("os.chown", []Value{p.obj, Int(int64(uint32(uid))), Int(int64(uint32(gid))), auditDirFd(dirFd)}); err != nil {
			return Value{}, err
		}
		if p.fd != -1 {
			return None, r.fdChown(p.obj, uid, gid, true)
		}
		if !p.given {
			return Value{}, r.osErr(syscall.EFAULT, p.obj)
		}
		c, ok := r.chowner()
		if !ok {
			return Value{}, r.osErr(syscall.ENOSYS, p.obj)
		}
		host, err := r.at(p, dirFd)
		if err == nil {
			if follow {
				err = c.Chown(host, uid, gid)
			} else {
				err = c.Lchown(host, uid, gid)
			}
		}
		if err != nil {
			return Value{}, r.osErr(err, p.obj)
		}
		return None, nil
	})
	posixKw("lchown", []string{"path", "uid", "gid"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		pv, err := required("lchown", kw, args, 0, "path")
		if err != nil {
			return Value{}, err
		}
		uid, gid, err := r.owners("lchown", args, kw)
		if err != nil {
			return Value{}, err
		}
		p, _, err := r.fsPath(pv, "lchown")
		if err != nil {
			return Value{}, err
		}
		if err := r.audit("os.chown", []Value{pv, Int(int64(uint32(uid))), Int(int64(uint32(gid))), Int(-1)}); err != nil {
			return Value{}, err
		}
		c, ok := r.chowner()
		if !ok {
			return Value{}, r.osErr(syscall.ENOSYS, pv)
		}
		if err := c.Lchown(r.resolve(p), uid, gid); err != nil {
			return Value{}, r.osErr(err, pv)
		}
		return None, nil
	})
	posixKw("fchown", []string{"fd", "uid", "gid"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		fv, err := required("fchown", kw, args, 0, "fd")
		if err != nil {
			return Value{}, err
		}
		fd, err := r.clinicInt(fv)
		if err != nil {
			return Value{}, err
		}
		uid, gid, err := r.owners("fchown", args, kw)
		if err != nil {
			return Value{}, err
		}
		if err := r.audit("os.chown", []Value{Int(int64(fd)), Int(int64(uint32(uid))), Int(int64(uint32(gid))), Int(-1)}); err != nil {
			return Value{}, err
		}
		return None, r.fdChown(Int(int64(fd)), uid, gid, false)
	})
	posixKw("fchmod", []string{"fd", "mode"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		fv, err := required("fchmod", kw, args, 0, "fd")
		if err != nil {
			return Value{}, err
		}
		mv, err := required("fchmod", kw, args, 1, "mode")
		if err != nil {
			return Value{}, err
		}
		fd, err := r.clinicInt(fv)
		if err != nil {
			return Value{}, err
		}
		mode, err := r.clinicInt(mv)
		if err != nil {
			return Value{}, err
		}
		if err := r.audit("os.chmod", []Value{Int(int64(fd)), Int(int64(mode)), Int(-1)}); err != nil {
			return Value{}, err
		}
		return None, r.fdOwner(Int(int64(fd)), false, func(o hostos.FdOwner, h int) error { return o.Fchmod(h, uint32(mode)) })
	})
	node := func(name string, dflt int, dev bool, avail string) {
		names := []string{"path", "mode", "dir_fd"}
		if dev {
			names = []string{"path", "mode", "device", "dir_fd"}
		}
		posixKw(name, names, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
			p := newPathT(name, "path", false, false)
			if err := r.pathArgs(args, kw, p); err != nil {
				return Value{}, err
			}
			mode := dflt
			var err error
			if mv := kwOr(kw, args, 1, "mode", Value{}); mv.Kind != 0 {
				if mode, err = r.clinicInt(mv); err != nil {
					return Value{}, err
				}
			}
			var device uint64
			if dv := kwOr(kw, args, 2, "device", Value{}); dev && dv.Kind != 0 {
				if device, err = r.devConverter(dv); err != nil {
					return Value{}, err
				}
			}
			dirFd, err := r.dirFd(kw["dir_fd"], have(avail))
			if err != nil {
				return Value{}, err
			}
			nm, ok := r.hostOS().FS.(hostos.NodeMaker)
			if !ok {
				return Value{}, r.osErr(syscall.ENOSYS)
			}
			host, err := r.at(p, dirFd)
			if err == nil {
				if dev {
					err = nm.Mknod(host, uint32(mode), device)
				} else {
					err = nm.Mkfifo(host, uint32(mode))
				}
			}
			if err != nil {
				// posix_error: no file name, as posixmodule.c reports these two.
				return Value{}, r.osErr(err)
			}
			return None, nil
		})
	}
	node("mkfifo", 0o666, false, "HAVE_MKFIFOAT")
	node("mknod", 0o600, true, "HAVE_MKNODAT")
	posixFn("sync", 0, 0, func(r *Runtime, args []Value) (Value, error) {
		if s, ok := r.hostOS().Proc.(hostos.DataSyncer); ok {
			return None, r.allowThreads(func() error { s.Sync(); return nil })
		}
		return None, nil
	})
}

func init() { lazyInits = append(lazyInits, lazyInit62) }
