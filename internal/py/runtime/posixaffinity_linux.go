package runtime

import (
	"math"
	"syscall"

	"github.com/samyfodil/warp/hostos"
)

// os.sched_getaffinity and os.sched_setaffinity (Linux) over hostos.Affinity.
func lazyInit51() {
	affinity := func(r *Runtime) (hostos.Affinity, error) {
		if a, ok := r.hostOS().Proc.(hostos.Affinity); ok {
			return a, nil
		}
		return nil, r.osErr(syscall.ENOSYS)
	}
	posixFn("sched_getaffinity", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		pid, err := r.clinicInt(args[0])
		if err != nil {
			return Value{}, err
		}
		a, err := affinity(r)
		if err != nil {
			return Value{}, err
		}
		cpus, err := a.SchedGetaffinity(pid)
		if err != nil {
			return Value{}, r.osErr(err)
		}
		vals := make([]Value, len(cpus))
		for i, c := range cpus {
			vals[i] = Int(int64(c))
		}
		t, err := r.newTuple(vals)
		if err != nil {
			return Value{}, err
		}
		r.hold(t)
		return r.call(typeValue(tySet), []Value{t})
	})
	posixFn("sched_setaffinity", 2, 2, func(r *Runtime, args []Value) (Value, error) {
		pid, err := r.clinicInt(args[0])
		if err != nil {
			return Value{}, err
		}
		it, err := r.getIter(args[1])
		if err != nil {
			return Value{}, err
		}
		var cpus []int
		for {
			v, ok, err := r.next(it)
			if err != nil {
				return Value{}, err
			}
			if !ok {
				break
			}
			if !isIntLike(r.unwrap(v)) {
				return Value{}, raise("TypeError", "expected an iterator of ints, but iterator yielded %s", r.repr(r.classOf(v)))
			}
			n, err := r.clinicLong(v)
			if err != nil {
				return Value{}, err
			}
			switch {
			case n < 0:
				return Value{}, raise("ValueError", "negative CPU number")
			case n > math.MaxInt32-1:
				return Value{}, raise("OverflowError", "CPU number too large")
			}
			cpus = append(cpus, int(n))
		}
		a, err := affinity(r)
		if err != nil {
			return Value{}, err
		}
		if err := a.SchedSetaffinity(pid, cpus); err != nil {
			return Value{}, r.osErr(err)
		}
		return None, nil
	})
}

func init() { lazyInits = append(lazyInits, lazyInit51) }
