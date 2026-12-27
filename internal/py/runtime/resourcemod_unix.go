//go:build linux || darwin

package runtime

import (
	"math"
	goruntime "runtime"
	"syscall"
	"time"

	"github.com/samyfodil/warp/hostos"
	"golang.org/x/sys/unix"
)

// resource is Modules/resource.c at v3.12.3 over hostos.Limiter (docs/56 §7.84).

var rusageFields = []string{"ru_utime", "ru_stime", "ru_maxrss", "ru_ixrss", "ru_idrss", "ru_isrss", "ru_minflt", "ru_majflt",
	"ru_nswap", "ru_inblock", "ru_oublock", "ru_msgsnd", "ru_msgrcv", "ru_nsignals", "ru_nvcsw", "ru_nivcsw"}

// rlimInfinity is RLIM_INFINITY as rlim_t; rlimits the number of limits (RLIM_NLIMITS).
var rlimInfinity, rlimits = func() (uint64, int) {
	if goruntime.GOOS == "darwin" {
		return 1<<63 - 1, 9
	}
	return math.MaxUint64, 16
}()

func lazyInit80() {
	limiter := func(r *Runtime) (hostos.Limiter, error) {
		l, ok := r.hostOS().Proc.(hostos.Limiter)
		if !ok {
			return nil, r.osErr(syscall.ENOSYS)
		}
		return l, nil
	}
	resourceArg := func(r *Runtime, v Value) (int, error) {
		n, err := r.clinicInt(v)
		if err == nil && (n < 0 || n >= rlimits) {
			err = raise("ValueError", "invalid resource specified")
		}
		return n, err
	}
	rlimit2py := func(r *Runtime, cur, max uint64) (Value, error) {
		c, err := r.newBigInt64(int64(cur))
		if err != nil {
			return Value{}, err
		}
		r.hold(c)
		m, err := r.newBigInt64(int64(max))
		if err != nil {
			return Value{}, err
		}
		r.hold(m)
		return r.newTuple([]Value{c, m})
	}
	py2rlimit := func(r *Runtime, v Value) (uint64, uint64, error) {
		items, err := r.items(v)
		if err != nil {
			return 0, 0, err
		}
		if len(items) != 2 {
			return 0, 0, raise("ValueError", "expected a tuple of 2 integers")
		}
		var out [2]uint64
		for i, it := range items {
			iv, err := r.toIndex(it)
			if err != nil {
				return 0, 0, err
			}
			n := r.bigOf(iv)
			if !n.IsInt64() {
				// rlim_t is a long on 64-bit Linux and macOS, so resource.c reads it with PyLong_AsLong.
				return 0, 0, raise("OverflowError", "Python int too large to convert to C long")
			}
			out[i] = uint64(n.Int64()) & rlimInfinity
		}
		return out[0], out[1], nil
	}
	modFn("resource", "getrusage", func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 1 {
			return Value{}, raise("TypeError", "getrusage() takes exactly one argument (%d given)", len(args))
		}
		who, err := r.clinicInt(args[0])
		if err != nil {
			return Value{}, err
		}
		l, err := limiter(r)
		if err != nil {
			return Value{}, err
		}
		ru, err := l.Getrusage(who)
		if err == syscall.EINVAL {
			return Value{}, raise("ValueError", "invalid who parameter")
		}
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return r.structRusage(ru)
	})
	modFn("resource", "getrlimit", func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 1 {
			return Value{}, raise("TypeError", "getrlimit() takes exactly one argument (%d given)", len(args))
		}
		res, err := resourceArg(r, args[0])
		if err != nil {
			return Value{}, err
		}
		l, err := limiter(r)
		if err != nil {
			return Value{}, err
		}
		cur, max, err := l.Getrlimit(res)
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return rlimit2py(r, cur, max)
	})
	modFn("resource", "setrlimit", func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 2 {
			return Value{}, checkPositional("setrlimit", len(args), 2, 2)
		}
		res, err := resourceArg(r, args[0])
		if err != nil {
			return Value{}, err
		}
		if err := r.audit("resource.setrlimit", []Value{Int(int64(res)), args[1]}); err != nil {
			return Value{}, err
		}
		cur, max, err := py2rlimit(r, args[1])
		if err != nil {
			return Value{}, err
		}
		l, err := limiter(r)
		if err != nil {
			return Value{}, err
		}
		switch err := l.Setrlimit(res, cur, max); err {
		case nil:
			return None, nil
		case syscall.EINVAL:
			return Value{}, raise("ValueError", "current limit exceeds maximum limit")
		case syscall.EPERM:
			return Value{}, raise("ValueError", "not allowed to raise maximum limit")
		default:
			return Value{}, r.osErr(err)
		}
	})
	if goruntime.GOOS == "linux" {
		modFn("resource", "prlimit", func(r *Runtime, args []Value) (Value, error) {
			if len(args) < 2 || len(args) > 3 {
				return Value{}, checkPositional("prlimit", len(args), 2, 3)
			}
			pid, err := r.clinicPid(args[0])
			if err != nil {
				return Value{}, err
			}
			res, err := resourceArg(r, args[1])
			if err != nil {
				return Value{}, err
			}
			limits := None
			if len(args) == 3 {
				limits = args[2]
			}
			if err := r.audit("resource.prlimit", []Value{Int(int64(pid)), Int(int64(res)), limits}); err != nil {
				return Value{}, err
			}
			set := limits.Kind != None.Kind
			var cur, max uint64
			if set {
				if cur, max, err = py2rlimit(r, limits); err != nil {
					return Value{}, err
				}
			}
			l, err := limiter(r)
			if err != nil {
				return Value{}, err
			}
			oc, om, err := l.Prlimit(pid, res, set, cur, max)
			if err == syscall.EINVAL {
				return Value{}, raise("ValueError", "current limit exceeds maximum limit")
			}
			if err != nil {
				return Value{}, r.osErr(err)
			}
			return rlimit2py(r, oc, om)
		})
	}
	modFn("resource", "getpagesize", func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 0 {
			return Value{}, raise("TypeError", "resource.getpagesize() takes no arguments (%d given)", len(args))
		}
		l, err := limiter(r)
		if err != nil {
			return Value{}, err
		}
		return Int(int64(l.Getpagesize())), nil
	})
	spec("resource").consts = func(r *Runtime) ([]moduleConst, error) {
		t, err := r.structSeqType("resource", "struct_rusage", rusageFields)
		if err != nil {
			return nil, err
		}
		inf, err := r.newBigInt64(int64(rlimInfinity))
		if err != nil {
			return nil, err
		}
		out := []moduleConst{{"error", typeValue(typeIDs["OSError"])}, {"struct_rusage", t}, {"RLIM_INFINITY", inf},
			{"RUSAGE_SELF", Int(unix.RUSAGE_SELF)}, {"RUSAGE_CHILDREN", Int(unix.RUSAGE_CHILDREN)}}
		for k, v := range rlimitConsts {
			out = append(out, moduleConst{k, Int(v)})
		}
		return out, nil
	}
}

// structRusage is resource.struct_rusage of ru, as getrusage and wait3 and wait4 make it.
func (r *Runtime) structRusage(ru hostos.Rusage) (Value, error) {
	m, err := r.importModule("resource")
	if err != nil {
		return Value{}, err
	}
	t, err := r.getAttr(m, "struct_rusage")
	if err != nil {
		return Value{}, err
	}
	r.hold(t)
	// doubletime: the seconds plus the microseconds times 0.000001, as resource.c computes them.
	doubletime := func(d time.Duration) float64 {
		return float64(d/time.Second) + float64(d%time.Second/time.Microsecond)*0.000001
	}
	items := []Value{Float(doubletime(ru.Utime)), Float(doubletime(ru.Stime))}
	for _, n := range []int64{ru.Maxrss, ru.Ixrss, ru.Idrss, ru.Isrss, ru.Minflt, ru.Majflt, ru.Nswap, ru.Inblock, ru.Oublock,
		ru.Msgsnd, ru.Msgrcv, ru.Nsignals, ru.Nvcsw, ru.Nivcsw} {
		v, err := r.newBigInt64(n)
		if err != nil {
			return Value{}, err
		}
		items = append(items, v)
	}
	r.hold(items...)
	return r.newStructSeq(t, items)
}

func init() { lazyInits = append(lazyInits, lazyInit80) }
