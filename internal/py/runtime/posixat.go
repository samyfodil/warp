package runtime

import (
	"os"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/py/model"
)

// os.mkdir, rmdir, unlink, remove, rename, replace, readlink and symlink (posixmodule.c) with
// their dir_fd arguments, which resolve as the *at() calls do (pathT.at), and their audit events.

// auditDirFd is a dir_fd as an audit event carries it: -1 for the default.
func auditDirFd(fd int) Value {
	if fd == defaultDirFd {
		return Int(-1)
	}
	return Int(int64(fd))
}

// pathArgs converts the path arguments of a call: each pathT from its position or keyword.
func (r *Runtime) pathArgs(args []Value, kw map[string]Value, ps ...*pathT) error {
	for i, p := range ps {
		if err := r.convertPath(p, kwOr(kw, args, i, p.argName(), Value{})); err != nil {
			return err
		}
	}
	return nil
}

func lazyInit52() {
	posixKw("listdir", []string{"path"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		p, err := r.dirArg("listdir", args, kw)
		if err != nil {
			return Value{}, err
		}
		_, ents, err := r.readDirOf(p)
		if err != nil {
			return Value{}, err
		}
		names := make([]Value, len(ents))
		for i, e := range ents {
			if names[i], err = r.fsName(e.Name, p.bytes); err != nil {
				return Value{}, err
			}
		}
		r.hold(names...)
		return r.newList(names)
	})
	posixKw("scandir", []string{"path"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		p, err := r.dirArg("scandir", args, kw)
		if err != nil {
			return Value{}, err
		}
		dir, ents, err := r.readDirOf(p)
		if err != nil {
			return Value{}, err
		}
		// An entry's path is its name alone under a descriptor, and its stat is relative to it.
		dirFd, prefix := defaultDirFd, dir
		switch {
		case p.fd != -1:
			dirFd, prefix = p.fd, ""
		case !p.given:
			prefix = "."
		default:
			prefix = p.narrow
		}
		return r.scandirIter(prefix, p.bytes, ents, dirFd)
	})
	posixKw("open", []string{"path", "flags", "mode", "dir_fd"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		p := newPathT("open", "path", false, false)
		if err := r.pathArgs(args, kw, p); err != nil {
			return Value{}, err
		}
		flags, err := r.clinicInt(kwOr(kw, args, 1, "flags", Value{}))
		if err != nil {
			return Value{}, err
		}
		mode := 0o777
		if mv := kwOr(kw, args, 2, "mode", Value{}); mv.Kind != 0 {
			if mode, err = r.clinicInt(mv); err != nil {
				return Value{}, err
			}
		}
		dirFd, err := r.dirFd(kwOr(kw, args, 3, "dir_fd", Value{}), have("HAVE_OPENAT"))
		if err != nil {
			return Value{}, err
		}
		// The descriptor is not inheritable, which the flags the event reports say.
		if err := r.audit("open", []Value{p.obj, None, Int(int64(flags | openNoInherit))}); err != nil {
			return Value{}, err
		}
		host, err := r.at(p, dirFd)
		if err != nil {
			return Value{}, r.osErr(err, p.obj)
		}
		if r.platform() == "windows" {
			d, err := r.crtOpen(host, flags|hostos.CRTNoinherit, mode)
			if err != nil {
				return Value{}, r.osErrno(err, p.obj)
			}
			return Int(int64(r.newFD(d))), nil
		}
		f, err := r.hostOS().FS.OpenFile(host, flags, goMode(uint32(mode)))
		if err != nil {
			return Value{}, r.osErr(err, p.obj)
		}
		one := 1
		return Int(int64(r.newFD(&pyFD{f: f, std: -1, refs: &one}))), nil
	})
	// truncate takes a descriptor everywhere: PATH_HAVE_FTRUNCATE, which Windows sets too.
	posixKw("truncate", []string{"path", "length"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		p := newPathT("truncate", "path", false, true)
		if err := r.pathArgs(args, kw, p); err != nil {
			return Value{}, err
		}
		n, err := r.clinicOffT(kwOr(kw, args, 1, "length", Value{}))
		if err != nil {
			return Value{}, err
		}
		if err := r.audit("os.truncate", []Value{p.obj, Int(n)}); err != nil {
			return Value{}, err
		}
		switch {
		case p.fd != -1:
			// os_ftruncate_impl, whose errors name no file.
			if err := r.ftruncateFd(p.fd, n); err != nil {
				return Value{}, r.osErr(err)
			}
			return None, nil
		case !p.given:
			return Value{}, r.osErr(syscall.EFAULT, p.obj)
		}
		host, err := r.at(p, defaultDirFd)
		if err == nil {
			if t, ok := r.hostOS().FS.(hostos.Truncater); ok {
				err = t.Truncate(host, n)
			} else {
				var f hostos.File
				if f, err = r.hostOS().FS.OpenFile(host, os.O_WRONLY, 0); err == nil {
					err = f.Truncate(n)
					f.Close()
				}
			}
		}
		if err != nil {
			return Value{}, r.osErr(err, p.obj)
		}
		return None, nil
	})
	posixFn("ftruncate", 2, 2, func(r *Runtime, args []Value) (Value, error) {
		fd, err := r.clinicInt(args[0])
		if err != nil {
			return Value{}, err
		}
		n, err := r.clinicOffT(args[1])
		if err != nil {
			return Value{}, err
		}
		if err := r.audit("os.truncate", []Value{Int(int64(fd)), Int(n)}); err != nil {
			return Value{}, err
		}
		if err := r.ftruncateFd(fd, n); err != nil {
			return Value{}, r.osErr(err)
		}
		return None, nil
	})
	posixKw("mkdir", []string{"path", "mode", "dir_fd"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		p := newPathT("mkdir", "path", false, false)
		if err := r.pathArgs(args, kw, p); err != nil {
			return Value{}, err
		}
		mode := 0o777
		if mv := kwOr(kw, args, 1, "mode", Value{}); mv.Kind != 0 {
			var err error
			if mode, err = r.clinicInt(mv); err != nil {
				return Value{}, err
			}
		}
		dirFd, err := r.dirFd(kwOr(kw, args, 2, "dir_fd", Value{}), have("HAVE_MKDIRAT"))
		if err != nil {
			return Value{}, err
		}
		if err := r.audit("os.mkdir", []Value{p.obj, Int(int64(mode)), auditDirFd(dirFd)}); err != nil {
			return Value{}, err
		}
		host, err := r.at(p, dirFd)
		if err == nil {
			err = r.hostOS().FS.Mkdir(host, goMode(uint32(mode)))
		}
		if err != nil {
			return Value{}, r.osErr(err, p.obj)
		}
		return None, nil
	})
	posixKw("rmdir", []string{"path", "dir_fd"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		p := newPathT("rmdir", "path", false, false)
		if err := r.pathArgs(args, kw, p); err != nil {
			return Value{}, err
		}
		dirFd, err := r.dirFd(kwOr(kw, args, 1, "dir_fd", Value{}), have("HAVE_UNLINKAT"))
		if err != nil {
			return Value{}, err
		}
		if err := r.audit("os.rmdir", []Value{p.obj, auditDirFd(dirFd)}); err != nil {
			return Value{}, err
		}
		if err := r.removeAt(p, dirFd, true); err != nil {
			return Value{}, r.osErr(err, p.obj)
		}
		return None, nil
	})
	for _, name := range []string{"unlink", "remove"} {
		posixKw(name, []string{"path", "dir_fd"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
			p := newPathT(name, "path", false, false)
			if err := r.pathArgs(args, kw, p); err != nil {
				return Value{}, err
			}
			dirFd, err := r.dirFd(kwOr(kw, args, 1, "dir_fd", Value{}), have("HAVE_UNLINKAT"))
			if err != nil {
				return Value{}, err
			}
			if err := r.audit("os.remove", []Value{p.obj, auditDirFd(dirFd)}); err != nil {
				return Value{}, err
			}
			if err := r.removeAt(p, dirFd, false); err != nil {
				return Value{}, r.osErr(err, p.obj)
			}
			return None, nil
		})
	}
	for _, name := range []string{"rename", "replace"} {
		posixKw(name, []string{"src", "dst", "src_dir_fd", "dst_dir_fd"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
			src, dst := newPathT(name, "src", false, false), newPathT(name, "dst", false, false)
			if err := r.pathArgs(args, kw, src, dst); err != nil {
				return Value{}, err
			}
			srcFd, err := r.dirFd(kwOr(kw, args, 2, "src_dir_fd", Value{}), true)
			if err != nil {
				return Value{}, err
			}
			dstFd, err := r.dirFd(kwOr(kw, args, 3, "dst_dir_fd", Value{}), true)
			if err != nil {
				return Value{}, err
			}
			if !have("HAVE_RENAMEAT") && (srcFd != defaultDirFd || dstFd != defaultDirFd) {
				return Value{}, unavailableArg(name, "src_dir_fd and dst_dir_fd")
			}
			if err := r.audit("os.rename", []Value{src.obj, dst.obj, auditDirFd(srcFd), auditDirFd(dstFd)}); err != nil {
				return Value{}, err
			}
			from, err := r.at(src, srcFd)
			if err == nil {
				var to string
				if to, err = r.at(dst, dstFd); err == nil {
					err = r.hostOS().FS.Rename(from, to)
				}
			}
			if err != nil {
				return Value{}, r.osErr(err, src.obj, dst.obj)
			}
			return None, nil
		})
	}
	posixKw("readlink", []string{"path", "dir_fd"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		p := newPathT("readlink", "path", false, false)
		if err := r.pathArgs(args, kw, p); err != nil {
			return Value{}, err
		}
		dirFd, err := r.dirFd(kwOr(kw, args, 1, "dir_fd", Value{}), have("HAVE_READLINKAT"))
		if err != nil {
			return Value{}, err
		}
		sl, ok := r.hostOS().FS.(hostos.Symlinker)
		if !ok {
			return Value{}, r.osErr(syscall.ENOSYS, p.obj)
		}
		host, err := r.at(p, dirFd)
		var t string
		if err == nil {
			t, err = sl.Readlink(host)
		}
		if err != nil {
			return Value{}, r.osErr(err, p.obj)
		}
		return r.fsName(t, p.bytes)
	})
	posixKw("symlink", []string{"src", "dst", "target_is_directory", "dir_fd"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		src, dst := newPathT("symlink", "src", false, false), newPathT("symlink", "dst", false, false)
		if err := r.pathArgs(args, kw, src, dst); err != nil {
			return Value{}, err
		}
		if tv := kwOr(kw, args, 2, "target_is_directory", Value{}); tv.Kind != 0 {
			if _, err := r.truth(tv); err != nil {
				return Value{}, err
			}
		}
		dirFd, err := r.dirFd(kwOr(kw, args, 3, "dir_fd", Value{}), have("HAVE_SYMLINKAT"))
		if err != nil {
			return Value{}, err
		}
		if err := r.audit("os.symlink", []Value{src.obj, dst.obj, auditDirFd(dirFd)}); err != nil {
			return Value{}, err
		}
		sl, ok := r.hostOS().FS.(hostos.Symlinker)
		if !ok {
			return Value{}, r.osErr(syscall.ENOSYS, src.obj, dst.obj)
		}
		// The link holds src as given; dir_fd places dst only.
		host, err := r.at(dst, dirFd)
		if err == nil {
			err = sl.Symlink(src.narrow, host)
		}
		if err != nil {
			return Value{}, r.osErr(err, src.obj, dst.obj)
		}
		return None, nil
	})
}

// dirArg is listdir's and scandir's path: nullable, a descriptor where the system has fdopendir,
// with the audit event fn raises.
func (r *Runtime) dirArg(fn string, args []Value, kw map[string]Value) (*pathT, error) {
	p := newPathT(fn, "path", true, have("HAVE_FDOPENDIR"))
	p.obj = None
	if v := kwOr(kw, args, 0, "path", Value{}); v.Kind != 0 {
		if err := r.convertPath(p, v); err != nil {
			return nil, err
		}
	}
	return p, r.audit("os."+fn, []Value{p.obj})
}

// readDirOf reads the directory p names: by the descriptor, whose names come back as str, or the
// path, -1 and None being the working directory as path_t has them. An error names the path
// given, not the working directory a missing one stands for.
func (r *Runtime) readDirOf(p *pathT) (string, []hostos.Dirent, error) {
	dir, err := r.listedDir(p)
	if err != nil {
		return "", nil, err
	}
	ents, err := r.readDir(dir)
	if err != nil {
		return "", nil, r.dirErr(p, err)
	}
	return dir, ents, nil
}

// listedDir is the host path of the directory listdir or scandir lists: p, or the one its descriptor names.
func (r *Runtime) listedDir(p *pathT) (string, error) {
	if p.fd != -1 {
		if _, ok := r.fdTable()[p.fd]; !ok {
			// _Py_dup's error, before fdopendir's.
			return "", r.osErr(syscall.EBADF)
		}
		dir, err := r.at(&pathT{narrow: ".", given: true}, p.fd)
		if err != nil {
			return "", r.dirErr(p, err)
		}
		return dir, nil
	}
	dir, err := r.at(p, defaultDirFd)
	if err != nil {
		return "", r.dirErr(p, err)
	}
	return dir, nil
}

// dirErr is the OSError of listing p, naming it when it was given.
func (r *Runtime) dirErr(p *pathT, err error) error {
	if p.obj.Kind == model.KNone {
		return r.osErr(err)
	}
	return r.osErr(err, p.obj)
}

// ftruncateFd is ftruncate(2) of program descriptor fd.
func (r *Runtime) ftruncateFd(fd int, n int64) error {
	d, ok := r.fdTable()[fd]
	switch {
	case !ok:
		return syscall.EBADF
	case d.f != nil:
		return d.f.Truncate(n)
	}
	if f, ok := r.stdStream(d.std).(*os.File); ok {
		return f.Truncate(n)
	}
	return syscall.EINVAL
}

// removeAt is unlinkat(2): rmdir's AT_REMOVEDIR form when dir, unlink's otherwise. They are the
// host's own calls (hostos.Unlinker); a host without them has Remove, after the refusals the
// system makes: rmdir refuses anything but a directory, unlink a directory (EISDIR on Linux, EPERM
// on macOS).
func (r *Runtime) removeAt(p *pathT, dirFd int, dir bool) error {
	host, err := r.at(p, dirFd)
	if err != nil {
		return err
	}
	if u, ok := r.hostOS().FS.(hostos.Unlinker); ok {
		if dir {
			return u.Rmdir(host)
		}
		return u.Unlink(host)
	}
	fi, err := r.statPath(host, false)
	if err != nil {
		return err
	}
	switch {
	case dir && !fi.IsDir():
		return syscall.ENOTDIR
	case !dir && fi.IsDir():
		if r.platform() == "darwin" {
			return syscall.EPERM
		}
		return syscall.EISDIR
	}
	return r.hostOS().FS.Remove(host)
}

func init() { lazyInits = append(lazyInits, lazyInit52) }
