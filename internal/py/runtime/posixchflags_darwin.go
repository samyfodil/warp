package runtime

import (
	"math"
	"math/big"
	"syscall"

	"github.com/samyfodil/warp/hostos"
)

// os.chflags and lchflags (os_chflags_impl), which macOS has, over hostos.Flagser.

// chflags sets p's flags, following a last link when follow.
func (r *Runtime) chflags(p *pathT, fv Value, follow bool) error {
	// unsigned_long(bitwise=True): an int, PyLong_AsUnsignedLongMask.
	iv := r.unwrap(fv)
	if !isIntLike(iv) {
		return raise("TypeError", "%s() argument 'flags' must be int, not %s", p.fn, r.typeName(fv))
	}
	flags := new(big.Int).And(r.bigOf(iv), new(big.Int).SetUint64(math.MaxUint64)).Uint64()
	fl, err := r.newUint64(flags)
	if err != nil {
		return err
	}
	if err := r.audit("os.chflags", []Value{p.obj, fl}); err != nil {
		return err
	}
	host, err := r.at(p, defaultDirFd)
	if err == nil {
		if f, ok := r.hostOS().FS.(hostos.Flagser); ok {
			err = f.Chflags(host, uint32(flags), follow)
		} else {
			err = syscall.ENOSYS
		}
	}
	if err != nil {
		return r.osErr(err, p.obj)
	}
	return nil
}

func lazyInit53() {
	posixKw("chflags", []string{"path", "flags", "follow_symlinks"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		p := newPathT("chflags", "path", false, false)
		if err := r.pathArgs(args, kw, p); err != nil {
			return Value{}, err
		}
		fv, err := required("chflags", kw, args, 1, "flags")
		if err != nil {
			return Value{}, err
		}
		follow, err := r.followSymlinks(kwOr(kw, args, 2, "follow_symlinks", Value{}))
		if err != nil {
			return Value{}, err
		}
		return None, r.chflags(p, fv, follow)
	})
	posixKw("lchflags", []string{"path", "flags"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		p := newPathT("lchflags", "path", false, false)
		if err := r.pathArgs(args, kw, p); err != nil {
			return Value{}, err
		}
		fv, err := required("lchflags", kw, args, 1, "flags")
		if err != nil {
			return Value{}, err
		}
		return None, r.chflags(p, fv, false)
	})
}

func init() { lazyInits = append(lazyInits, lazyInit53) }
