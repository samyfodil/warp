package runtime

import (
	"strings"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/py/model"
)

// os.getxattr, setxattr, listxattr and removexattr (Linux) over hostos.Xattrs, sized as
// posixmodule.c sizes their buffers and reporting errors against the path given.

// xattrTarget is the path argument pv (a path or a descriptor) and follow_symlinks.
func (r *Runtime) xattrTarget(fn string, pv Value, kw map[string]Value) (hostos.XattrTarget, error) {
	follow := true
	if f, ok := kw["follow_symlinks"]; ok {
		t, err := r.truth(f)
		if err != nil {
			return hostos.XattrTarget{}, err
		}
		follow = t
	}
	if isIntLike(r.unwrap(pv)) {
		fd, err := r.clinicInt(pv)
		if err != nil {
			return hostos.XattrTarget{}, err
		}
		if fd > 0 && !follow {
			return hostos.XattrTarget{}, raise("ValueError", "%s: cannot use fd and follow_symlinks together", fn)
		}
		h, ok := r.hostFdOf(fd)
		if !ok {
			return hostos.XattrTarget{}, r.osErr(syscall.EBADF, pv)
		}
		return hostos.XattrTarget{Fd: h, Follow: follow}, nil
	}
	p, _, err := r.fsPath(pv, fn)
	if err != nil {
		return hostos.XattrTarget{}, err
	}
	return hostos.XattrTarget{Path: r.resolve(p), Fd: -1, Follow: follow}, nil
}

func (r *Runtime) xattrs(pv Value) (hostos.Xattrs, error) {
	if x, ok := r.hostOS().Proc.(hostos.Xattrs); ok {
		return x, nil
	}
	return nil, r.osErr(syscall.ENOSYS, pv)
}

// xattrSized calls fill with buffers of each size until one holds the answer; ERANGE past the last
// is the error.
func xattrSized(sizes []int, fill func([]byte) (int, error)) ([]byte, error) {
	var err error
	for _, n := range sizes {
		buf := make([]byte, n)
		var k int
		if k, err = fill(buf); err == nil {
			return buf[:k], nil
		}
		if err != syscall.ERANGE {
			return nil, err
		}
	}
	return nil, err
}

const xattrSizeMax = 65536 // XATTR_SIZE_MAX and XATTR_LIST_MAX

func lazyInit75() {
	posixKw("getxattr", []string{"path", "attribute", "follow_symlinks"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		pv, err := required("getxattr", kw, args, 0, "path")
		if err != nil {
			return Value{}, err
		}
		av, err := required("getxattr", kw, args, 1, "attribute")
		if err != nil {
			return Value{}, err
		}
		t, err := r.xattrTarget("getxattr", pv, kw)
		if err != nil {
			return Value{}, err
		}
		name, _, err := r.fsPath(av, "getxattr")
		if err != nil {
			return Value{}, err
		}
		x, err := r.xattrs(pv)
		if err != nil {
			return Value{}, err
		}
		b, err := xattrSized([]int{128, xattrSizeMax}, func(buf []byte) (int, error) { return x.Getxattr(t, name, buf) })
		if err != nil {
			return Value{}, r.osErr(err, pv)
		}
		return r.newBytes(string(b))
	})
	posixKw("setxattr", []string{"path", "attribute", "value", "flags", "follow_symlinks"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		pv, err := required("setxattr", kw, args, 0, "path")
		if err != nil {
			return Value{}, err
		}
		av, err := required("setxattr", kw, args, 1, "attribute")
		if err != nil {
			return Value{}, err
		}
		vv, err := required("setxattr", kw, args, 2, "value")
		if err != nil {
			return Value{}, err
		}
		t, err := r.xattrTarget("setxattr", pv, kw)
		if err != nil {
			return Value{}, err
		}
		name, _, err := r.fsPath(av, "setxattr")
		if err != nil {
			return Value{}, err
		}
		value, err := r.bytesArg(vv)
		if err != nil {
			return Value{}, err
		}
		flags := 0
		if fv := kwOr(kw, args, 3, "flags", Value{}); fv.Kind != 0 {
			if flags, err = r.clinicInt(fv); err != nil {
				return Value{}, err
			}
		}
		x, err := r.xattrs(pv)
		if err != nil {
			return Value{}, err
		}
		if err := x.Setxattr(t, name, []byte(value), flags); err != nil {
			return Value{}, r.osErr(err, pv)
		}
		return None, nil
	})
	posixKw("removexattr", []string{"path", "attribute", "follow_symlinks"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		pv, err := required("removexattr", kw, args, 0, "path")
		if err != nil {
			return Value{}, err
		}
		av, err := required("removexattr", kw, args, 1, "attribute")
		if err != nil {
			return Value{}, err
		}
		t, err := r.xattrTarget("removexattr", pv, kw)
		if err != nil {
			return Value{}, err
		}
		name, _, err := r.fsPath(av, "removexattr")
		if err != nil {
			return Value{}, err
		}
		x, err := r.xattrs(pv)
		if err != nil {
			return Value{}, err
		}
		if err := x.Removexattr(t, name); err != nil {
			return Value{}, r.osErr(err, pv)
		}
		return None, nil
	})
	posixKw("listxattr", []string{"path", "follow_symlinks"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		pv := kwOr(kw, args, 0, "path", None)
		if pv.Kind == model.KNone {
			// The working directory, which a missing path means.
			dot, err := r.newStr(".")
			if err != nil {
				return Value{}, err
			}
			pv = dot
		}
		t, err := r.xattrTarget("listxattr", pv, kw)
		if err != nil {
			return Value{}, err
		}
		x, err := r.xattrs(pv)
		if err != nil {
			return Value{}, err
		}
		b, err := xattrSized([]int{256, xattrSizeMax}, func(buf []byte) (int, error) { return x.Listxattr(t, buf) })
		if err != nil {
			return Value{}, r.osErr(err, pv)
		}
		var names []Value
		for _, n := range strings.Split(string(b), "\x00") {
			if n == "" {
				continue
			}
			v, err := r.newStr(r.fsDecode(n))
			if err != nil {
				return Value{}, err
			}
			names = append(names, r.held(v))
		}
		return r.newList(names)
	})
}

func init() { lazyInits = append(lazyInits, lazyInit75) }
