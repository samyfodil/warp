//go:build linux || darwin

package runtime

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
)

// The process's group, session, groups, priority, load and times (posixmodule.c) over
// hostos.ProcControl.

func (r *Runtime) procControl() (hostos.ProcControl, error) {
	if p, ok := r.hostOS().Proc.(hostos.ProcControl); ok {
		return p, nil
	}
	return nil, r.osErr(syscall.ENOSYS)
}

// intsArgs converts a call's arguments with the C int converter, n of them.
func (r *Runtime) intsArgs(args []Value) ([]int, error) {
	out := make([]int, len(args))
	for i, a := range args {
		n, err := r.clinicInt(a)
		if err != nil {
			return nil, err
		}
		out[i] = n
	}
	return out, nil
}

func lazyInit63() {
	// pidCall registers a function of n C ints giving an int result or an error.
	pidCall := func(name string, n int, fn func(r *Runtime, p hostos.ProcControl, a []int) (Value, error)) {
		posixFn(name, n, n, func(r *Runtime, args []Value) (Value, error) {
			a, err := r.intsArgs(args)
			if err != nil {
				return Value{}, err
			}
			p, err := r.procControl()
			if err != nil {
				return Value{}, err
			}
			return fn(r, p, a)
		})
	}
	result := func(r *Runtime, n int, err error) (Value, error) {
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return Int(int64(n)), nil
	}
	none := func(r *Runtime, err error) (Value, error) {
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return None, nil
	}
	pidCall("getpgrp", 0, func(r *Runtime, p hostos.ProcControl, a []int) (Value, error) {
		return Int(int64(p.Getpgrp())), nil
	})
	pidCall("getpgid", 1, func(r *Runtime, p hostos.ProcControl, a []int) (Value, error) {
		n, err := p.Getpgid(a[0])
		return result(r, n, err)
	})
	pidCall("getsid", 1, func(r *Runtime, p hostos.ProcControl, a []int) (Value, error) {
		n, err := p.Getsid(a[0])
		return result(r, n, err)
	})
	pidCall("setsid", 0, func(r *Runtime, p hostos.ProcControl, a []int) (Value, error) {
		_, err := p.Setsid()
		return none(r, err)
	})
	pidCall("setpgid", 2, func(r *Runtime, p hostos.ProcControl, a []int) (Value, error) {
		return none(r, p.Setpgid(a[0], a[1]))
	})
	pidCall("setpgrp", 0, func(r *Runtime, p hostos.ProcControl, a []int) (Value, error) {
		return none(r, p.Setpgid(0, 0))
	})
	pidCall("killpg", 2, func(r *Runtime, p hostos.ProcControl, a []int) (Value, error) {
		if err := r.audit("os.killpg", []Value{Int(int64(a[0])), Int(int64(a[1]))}); err != nil {
			return Value{}, err
		}
		return none(r, p.Killpg(a[0], a[1]))
	})
	pidCall("getpriority", 2, func(r *Runtime, p hostos.ProcControl, a []int) (Value, error) {
		n, err := p.Getpriority(a[0], a[1])
		return result(r, n, err)
	})
	pidCall("setpriority", 3, func(r *Runtime, p hostos.ProcControl, a []int) (Value, error) {
		return none(r, p.Setpriority(a[0], a[1], a[2]))
	})
	pidCall("nice", 1, func(r *Runtime, p hostos.ProcControl, a []int) (Value, error) {
		n, err := p.Nice(a[0])
		return result(r, n, err)
	})
	pidCall("sched_yield", 0, func(r *Runtime, p hostos.ProcControl, a []int) (Value, error) {
		return none(r, r.allowThreads(p.SchedYield))
	})
	pidCall("getgroups", 0, func(r *Runtime, p hostos.ProcControl, a []int) (Value, error) {
		gs, err := p.Getgroups()
		if err != nil {
			return Value{}, r.osErr(err)
		}
		vals := make([]Value, len(gs))
		for i, g := range gs {
			vals[i] = r.idValue(uint32(g))
		}
		return r.newList(vals)
	})
	pidCall("getloadavg", 0, func(r *Runtime, p hostos.ProcControl, a []int) (Value, error) {
		l, err := p.Getloadavg()
		if err != nil {
			return Value{}, raise("OSError", "Load averages are unobtainable")
		}
		return r.newTuple([]Value{Float(l[0]), Float(l[1]), Float(l[2])})
	})
	pidCall("times", 0, func(r *Runtime, p hostos.ProcControl, a []int) (Value, error) {
		t, err := p.Times()
		if err != nil {
			return Value{}, r.osErr(err)
		}
		typ, err := r.timesResult()
		if err != nil {
			return Value{}, err
		}
		return r.newStructSeq(typ, []Value{Float(t.User), Float(t.System), Float(t.ChildUser), Float(t.ChildSystem), Float(t.Elapsed)})
	})
	// The process's terminal foreground group (tcgetpgrp(3), tcsetpgrp(3)) of a descriptor.
	posixFn("tcgetpgrp", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		h, p, err := r.procFd(args[0])
		if err != nil {
			return Value{}, err
		}
		n, err := p.Tcgetpgrp(h)
		return result(r, n, err)
	})
	posixFn("tcsetpgrp", 2, 2, func(r *Runtime, args []Value) (Value, error) {
		h, p, err := r.procFd(args[0])
		if err != nil {
			return Value{}, err
		}
		pgid, err := r.clinicInt(args[1])
		if err != nil {
			return Value{}, err
		}
		return none(r, p.Tcsetpgrp(h, pgid))
	})
}

// procFd is a C int descriptor argument as the host descriptor behind it.
func (r *Runtime) procFd(v Value) (int, hostos.ProcControl, error) {
	fd, err := r.clinicInt(v)
	if err != nil {
		return 0, nil, err
	}
	p, err := r.procControl()
	if err != nil {
		return 0, nil, err
	}
	h, ok := r.hostFdOf(fd)
	if !ok {
		return 0, nil, r.osErr(syscall.EBADF)
	}
	return h, p, nil
}

func init() { lazyInits = append(lazyInits, lazyInit63) }
