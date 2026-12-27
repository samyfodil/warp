package runtime

import "syscall"

// os.lchmod (os_lchmod_impl), which macOS has: chmod of a last symbolic link itself.
func lazyInit60() {
	posixKw("lchmod", []string{"path", "mode"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		p := newPathT("lchmod", "path", false, false)
		if err := r.pathArgs(args, kw, p); err != nil {
			return Value{}, err
		}
		mode, err := r.clinicInt(kwOr(kw, args, 1, "mode", Value{}))
		if err != nil {
			return Value{}, err
		}
		if err := r.audit("os.chmod", []Value{p.obj, Int(int64(mode)), Int(-1)}); err != nil {
			return Value{}, err
		}
		host, err := r.at(p, defaultDirFd)
		if err == nil {
			if a, ok := r.atFS(); ok {
				err = a.ChmodAt(host, uint32(mode), false)
			} else {
				err = syscall.ENOSYS
			}
		}
		if err != nil {
			return Value{}, r.osErr(err, p.obj)
		}
		return None, nil
	})
}

func init() { lazyInits = append(lazyInits, lazyInit60) }
