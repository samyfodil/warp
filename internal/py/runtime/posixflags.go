package runtime

import (
	"math"
	"syscall"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
)

// os.access, chmod, link and utime (posixmodule.c): their dir_fd, effective_ids and
// follow_symlinks go to the host as the *at() calls' flags (hostos.AtFS), and a descriptor in
// place of the path to its f*() call.

func (r *Runtime) atFS() (hostos.AtFS, bool) {
	a, ok := r.hostOS().FS.(hostos.AtFS)
	return a, ok
}

func lazyInit59() {
	posixKw("access", []string{"path", "mode", "dir_fd", "effective_ids", "follow_symlinks"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		p := newPathT("access", "path", false, false)
		if err := r.pathArgs(args, kw, p); err != nil {
			return Value{}, err
		}
		mode, err := r.clinicInt(kwOr(kw, args, 1, "mode", Value{}))
		if err != nil {
			return Value{}, err
		}
		dirFd, err := r.dirFd(kw["dir_fd"], have("HAVE_FACCESSAT"))
		if err != nil {
			return Value{}, err
		}
		effective := false
		if v := kw["effective_ids"]; v.Kind != 0 {
			if effective, err = r.truth(v); err != nil {
				return Value{}, err
			}
		}
		follow, err := r.followSymlinks(kw["follow_symlinks"])
		if err != nil {
			return Value{}, err
		}
		if !have("HAVE_FACCESSAT") {
			if !follow {
				return Value{}, unavailableArg("access", "follow_symlinks")
			}
			if effective {
				return Value{}, unavailableArg("access", "effective_ids")
			}
		}
		host, err := r.at(p, dirFd)
		if err != nil {
			return Bool(false), nil
		}
		if dirFd != defaultDirFd || effective || !follow {
			a, ok := r.atFS()
			switch {
			case ok:
				return Bool(a.AccessAt(host, uint32(mode), effective, follow) == nil), nil
			case dirFd != defaultDirFd:
				return Value{}, unavailableArg("access", "dir_fd")
			case !follow:
				return Value{}, unavailableArg("access", "follow_symlinks")
			}
			return Value{}, unavailableArg("access", "effective_ids")
		}
		h := r.hostOS()
		if a, ok := h.FS.(hostos.Accesser); ok {
			return Bool(a.Access(host, uint32(mode)) == nil), nil
		}
		fi, err := h.FS.Stat(host)
		if err != nil {
			return Bool(false), nil
		}
		perm := uint32(fi.Mode().Perm())
		return Bool((mode&4 == 0 || perm&0o444 != 0) && (mode&2 == 0 || perm&0o222 != 0) && (mode&1 == 0 || perm&0o111 != 0)), nil
	})
	posixKw("chmod", []string{"path", "mode", "dir_fd", "follow_symlinks"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		p := newPathT("chmod", "path", false, have("HAVE_FCHMOD"))
		if err := r.pathArgs(args, kw, p); err != nil {
			return Value{}, err
		}
		mode, err := r.clinicInt(kwOr(kw, args, 1, "mode", Value{}))
		if err != nil {
			return Value{}, err
		}
		dirFd, err := r.dirFd(kw["dir_fd"], have("HAVE_FCHMODAT"))
		if err != nil {
			return Value{}, err
		}
		follow, err := r.followSymlinks(kw["follow_symlinks"])
		if err != nil {
			return Value{}, err
		}
		if !follow && !have("HAVE_FCHMODAT") && !have("HAVE_LCHMOD") {
			return Value{}, unavailableArg("chmod", "follow_symlinks")
		}
		if err := r.audit("os.chmod", []Value{p.obj, Int(int64(mode)), auditDirFd(dirFd)}); err != nil {
			return Value{}, err
		}
		if p.fd != -1 {
			if err := r.fdChmod(p.fd, uint32(mode)); err != nil {
				return Value{}, r.osErr(err, p.obj)
			}
			return None, nil
		}
		if !p.given {
			return Value{}, r.osErr(syscall.EFAULT, p.obj)
		}
		host, err := r.at(p, dirFd)
		if err == nil {
			if dirFd != defaultDirFd || !follow {
				a, ok := r.atFS()
				if !ok {
					return Value{}, unavailableArg("chmod", "follow_symlinks")
				}
				err = a.ChmodAt(host, uint32(mode), follow)
				if !follow && (err == syscall.EOPNOTSUPP || err == syscall.ENOTSUP) {
					// fchmodat_nofollow_unsupported: the system cannot leave the link alone.
					if err := dirFdFollowInvalid("chmod", dirFd, follow); err != nil {
						return Value{}, err
					}
					return Value{}, unavailableArg("chmod", "follow_symlinks")
				}
			} else {
				err = r.hostOS().FS.Chmod(host, goMode(uint32(mode)))
			}
		}
		if err != nil {
			return Value{}, r.osErr(err, p.obj)
		}
		return None, nil
	})
	posixKw("link", []string{"src", "dst", "src_dir_fd", "dst_dir_fd", "follow_symlinks"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		src, dst := newPathT("link", "src", false, false), newPathT("link", "dst", false, false)
		if err := r.pathArgs(args, kw, src, dst); err != nil {
			return Value{}, err
		}
		srcFd, err := r.dirFd(kw["src_dir_fd"], true)
		if err != nil {
			return Value{}, err
		}
		dstFd, err := r.dirFd(kw["dst_dir_fd"], true)
		if err != nil {
			return Value{}, err
		}
		follow, err := r.followSymlinks(kw["follow_symlinks"])
		if err != nil {
			return Value{}, err
		}
		if !have("HAVE_LINKAT") && (srcFd != defaultDirFd || dstFd != defaultDirFd) {
			return Value{}, unavailableArg("link", "src_dir_fd and dst_dir_fd")
		}
		if err := r.audit("os.link", []Value{src.obj, dst.obj, auditDirFd(srcFd), auditDirFd(dstFd)}); err != nil {
			return Value{}, err
		}
		from, err := r.at(src, srcFd)
		if err == nil {
			var to string
			if to, err = r.at(dst, dstFd); err == nil {
				if srcFd != defaultDirFd || dstFd != defaultDirFd || !follow {
					a, ok := r.atFS()
					if !ok {
						return Value{}, unavailableArg("link", "src_dir_fd and dst_dir_fd")
					}
					err = a.LinkAt(from, to, follow)
				} else if sl, ok := r.hostOS().FS.(hostos.Symlinker); ok {
					err = sl.Link(from, to)
				} else {
					err = syscall.ENOSYS
				}
			}
		}
		if err != nil {
			return Value{}, r.osErr(err, src.obj, dst.obj)
		}
		return None, nil
	})
	posixKw("utime", []string{"path", "times", "ns", "dir_fd", "follow_symlinks"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		p := newPathT("utime", "path", false, have("HAVE_FUTIMENS") || have("HAVE_FUTIMES"))
		if err := r.pathArgs(args, kw, p); err != nil {
			return Value{}, err
		}
		times := kwOr(kw, args, 1, "times", None)
		ns, nsGiven := kw["ns"]
		dirFd, err := r.dirFd(kw["dir_fd"], have("HAVE_FUTIMESAT") || have("HAVE_UTIMENSAT"))
		if err != nil {
			return Value{}, err
		}
		follow, err := r.followSymlinks(kw["follow_symlinks"])
		if err != nil {
			return Value{}, err
		}
		ts, err := r.utimeTimes(times, ns, nsGiven)
		if err != nil {
			return Value{}, err
		}
		if !follow && !have("HAVE_UTIMENSAT") && !have("HAVE_LUTIMES") {
			return Value{}, unavailableArg("utime", "follow_symlinks")
		}
		if err := pathDirFdInvalid("utime", p, dirFd); err != nil {
			return Value{}, err
		}
		if err := dirFdFdInvalid("utime", dirFd, p.fd); err != nil {
			return Value{}, err
		}
		if err := fdFollowInvalid("utime", p.fd, follow); err != nil {
			return Value{}, err
		}
		nsv := None
		if nsGiven {
			nsv = ns
		}
		if err := r.audit("os.utime", []Value{p.obj, times, nsv, auditDirFd(dirFd)}); err != nil {
			return Value{}, err
		}
		if p.fd != -1 {
			err = r.fdUtimes(p.fd, ts)
		} else if !p.given {
			err = syscall.EFAULT
		} else {
			var host string
			if host, err = r.at(p, dirFd); err == nil {
				if a, ok := r.atFS(); ok {
					err = a.UtimesAt(host, ts, follow)
				} else if !follow {
					return Value{}, unavailableArg("utime", "follow_symlinks")
				} else {
					at, mt := time.Now(), time.Now()
					if ts != nil {
						at, mt = time.Unix(ts[0].Sec, ts[0].Nsec), time.Unix(ts[1].Sec, ts[1].Nsec)
					}
					err = r.hostOS().FS.Chtimes(host, at, mt)
				}
			}
		}
		if err != nil {
			// posix_error: the time stamps could be the problem as much as the file. Windows
			// names the file it could not open.
			if r.platform() == "windows" {
				return Value{}, r.osErr(err, p.obj)
			}
			return Value{}, r.osErr(err)
		}
		return None, nil
	})
}

// utimeTimes is utime's times or ns as the two times to set, nil for now.
func (r *Runtime) utimeTimes(times, ns Value, nsGiven bool) (*[2]hostos.Timespec, error) {
	if times.Kind != model.KNone && nsGiven {
		return nil, raise("ValueError", "utime: you may specify either 'times' or 'ns' but not both")
	}
	var out [2]hostos.Timespec
	switch {
	case times.Kind != model.KNone:
		if times.Kind != model.KTuple || r.tupleLen(mem.Ref(times.Payload)) != 2 {
			return nil, raise("TypeError", "utime: 'times' must be either a tuple of two ints or None")
		}
		for i, v := range r.tupleItems(times) {
			s, n, err := r.objectToTimespec(v)
			if err != nil {
				return nil, err
			}
			out[i] = hostos.Timespec{Sec: s, Nsec: n}
		}
	case nsGiven:
		if ns.Kind != model.KTuple || r.tupleLen(mem.Ref(ns.Payload)) != 2 {
			return nil, raise("TypeError", "utime: 'ns' must be a tuple of two ints")
		}
		for i, v := range r.tupleItems(ns) {
			// split_py_long_to_s_and_ns: divmod by a billion, each part a time_t.
			q, err := r.call(Value{Kind: model.KBuiltin, Payload: uint64(globalBuiltins["divmod"])}, []Value{v, Int(1e9)})
			if err != nil {
				return nil, err
			}
			parts := r.tupleItems(q)
			s, err := r.asTimeT(parts[0])
			if err != nil {
				return nil, err
			}
			n, err := r.asTimeT(parts[1])
			if err != nil {
				return nil, err
			}
			out[i] = hostos.Timespec{Sec: s, Nsec: n}
		}
	default:
		return nil, nil
	}
	return &out, nil
}

// objectToTimespec is _PyTime_ObjectToTimespec with _PyTime_ROUND_FLOOR: a float's whole seconds
// and its nanoseconds floored, an integer's seconds.
func (r *Runtime) objectToTimespec(v Value) (int64, int64, error) {
	if v.Kind == model.KFloat {
		d := math.Float64frombits(v.Payload)
		if math.IsNaN(d) {
			return 0, 0, raise("ValueError", "Invalid value NaN (not a number)")
		}
		ip, fp := math.Modf(d)
		fp = math.Floor(fp * 1e9)
		if fp >= 1e9 {
			fp -= 1e9
			ip++
		} else if fp < 0 {
			fp += 1e9
			ip--
		}
		if ip < math.MinInt64 || ip >= math.MaxInt64 {
			return 0, 0, raise("OverflowError", "timestamp out of range for platform time_t")
		}
		return int64(ip), int64(fp), nil
	}
	s, err := r.asTimeT(v)
	return s, 0, err
}

// asTimeT is _PyLong_AsTime_t: an index that fits time_t.
func (r *Runtime) asTimeT(v Value) (int64, error) {
	iv, err := r.toIndex(v)
	if err != nil {
		return 0, err
	}
	n := r.bigOf(iv)
	if !n.IsInt64() {
		return 0, raise("OverflowError", "timestamp out of range for platform time_t")
	}
	return n.Int64(), nil
}

func init() { lazyInits = append(lazyInits, lazyInit59) }
