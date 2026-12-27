//go:build linux || darwin

package runtime

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// os.sysconf, os.confstr, os.pathconf and os.fpathconf (posixmodule.c) over hostos.SysConf, with
// their names tables (sysconf_names, confstr_names, pathconf_names) generated from CPython's.

func (r *Runtime) sysConf() (hostos.SysConf, error) {
	if sc, ok := r.hostOS().Proc.(hostos.SysConf); ok {
		return sc, nil
	}
	return nil, r.osErr(syscall.ENOSYS)
}

// confName is conv_confname: an int as a C int, or a name the table has.
func (r *Runtime) confName(v Value, table map[string]int64) (int, error) {
	u := r.unwrap(v)
	if isIntLike(u) {
		return r.clinicInt(v)
	}
	if u.Kind != value.KindString {
		return 0, raise("TypeError", "configuration names must be strings or integers")
	}
	s, err := r.utf8Arg(u)
	if err != nil {
		return 0, err
	}
	n, ok := table[s]
	if !ok {
		return 0, raise("ValueError", "unrecognized configuration name")
	}
	return int(n), nil
}

func (r *Runtime) namesDict(table map[string]int64) (Value, error) {
	d, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	r.hold(d)
	for k, n := range table {
		if err := r.dictSetStr(mem.Ref(d.Payload), k, Int(n)); err != nil {
			return Value{}, err
		}
	}
	return d, nil
}

func lazyInit71() {
	posixFn("sysconf", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		name, err := r.confName(args[0], posixSysconfNames)
		if err != nil {
			return Value{}, err
		}
		sc, err := r.sysConf()
		if err != nil {
			return Value{}, err
		}
		v, err := sc.Sysconf(name)
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return Int(v), nil
	})
	posixFn("confstr", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		name, err := r.confName(args[0], posixConfstrNames)
		if err != nil {
			return Value{}, err
		}
		sc, err := r.sysConf()
		if err != nil {
			return Value{}, err
		}
		s, ok, err := sc.Confstr(name)
		switch {
		case err != nil:
			return Value{}, r.osErr(err)
		case !ok:
			return None, nil
		}
		return r.newStr(r.fsDecode(s))
	})
	posixFn("fpathconf", 2, 2, func(r *Runtime, args []Value) (Value, error) {
		fd, err := r.asFileDescriptor(args[0])
		if err != nil {
			return Value{}, err
		}
		name, err := r.confName(args[1], posixPathconfNames)
		if err != nil {
			return Value{}, err
		}
		return r.fpathconf(fd, name)
	})
	posixKw("pathconf", []string{"path", "name"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		p := newPathT("pathconf", "path", false, have("HAVE_FPATHCONF"))
		if err := r.pathArgs(args, kw, p); err != nil {
			return Value{}, err
		}
		name, err := r.confName(kwOr(kw, args, 1, "name", Value{}), posixPathconfNames)
		if err != nil {
			return Value{}, err
		}
		sc, err := r.sysConf()
		if err != nil {
			return Value{}, err
		}
		var v int64
		switch {
		case p.fd != -1:
			h, ok := r.hostFdOf(p.fd)
			if !ok {
				err = syscall.EBADF
			} else {
				v, err = sc.Fpathconf(h, name)
			}
		case !p.given:
			err = syscall.EFAULT
		default:
			var host string
			if host, err = r.at(p, defaultDirFd); err == nil {
				v, err = sc.Pathconf(host, name)
			}
		}
		if err != nil {
			// EINVAL could be the path or the name, so it names neither.
			if hostos.Errno(err) == syscall.EINVAL {
				return Value{}, r.osErr(err)
			}
			return Value{}, r.osErr(err, p.obj)
		}
		return Int(v), nil
	})
}

// posixNamesConsts are posix's sysconf_names, confstr_names and pathconf_names.
func (r *Runtime) posixNamesConsts() ([]moduleConst, error) {
	var out []moduleConst
	for _, t := range []struct {
		name  string
		table map[string]int64
	}{{"sysconf_names", posixSysconfNames}, {"confstr_names", posixConfstrNames}, {"pathconf_names", posixPathconfNames}} {
		d, err := r.namesDict(t.table)
		if err != nil {
			return nil, err
		}
		out = append(out, moduleConst{t.name, d})
	}
	return out, nil
}

// fpathconf is os.fpathconf of program descriptor fd.
func (r *Runtime) fpathconf(fd, name int) (Value, error) {
	h, ok := r.hostFdOf(fd)
	if !ok {
		return Value{}, r.osErr(syscall.EBADF)
	}
	sc, err := r.sysConf()
	if err != nil {
		return Value{}, err
	}
	v, err := sc.Fpathconf(h, name)
	if err != nil {
		return Value{}, r.osErr(err)
	}
	return Int(v), nil
}

// cpuCount is os.cpu_count: sysconf(_SC_NPROCESSORS_ONLN), the processors online whatever the
// process's affinity (os.process_cpu_count, from 3.13, is the affinity's), None when unknown.
func (r *Runtime) cpuCount() (Value, error) {
	sc, err := r.sysConf()
	if err != nil {
		return None, nil
	}
	n, err := sc.Sysconf(int(posixSysconfNames["SC_NPROCESSORS_ONLN"]))
	if err != nil || n < 1 {
		return None, nil
	}
	return Int(n), nil
}

func init() { lazyInits = append(lazyInits, lazyInit71) }
