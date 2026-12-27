//go:build linux || darwin

package runtime

import (
	"syscall"
	"time"

	"github.com/samyfodil/warp/hostos"
	"golang.org/x/sys/unix"
)

// The wait family of posixmodule.c (docs/56 §7.84), over hostos.Spawner. A blocking wait polls
// wait4 with WNOHANG while the GIL is released, so the program's signal handlers run between polls
// (PEP 475) and an interrupted wait leaves the child for the next one, as waitpid(2) does.

func lazyInit74() {
	statusFn := func(name string, fn func(s int) Value) {
		p := &clinicParser{name, 0, []string{"status"}}
		posixClinic(name, func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			a, err := p.unpack(args, kwn, kwv, 1, 1)
			if err != nil {
				return Value{}, err
			}
			n, err := r.clinicInt(a[0])
			if err != nil {
				return Value{}, err
			}
			return fn(n), nil
		})
	}
	statusFn("WCOREDUMP", func(s int) Value { return Bool(s&0x80 != 0) })
	statusFn("WIFCONTINUED", func(s int) Value { return Bool(wifcontinued(s)) })
	statusFn("WIFSTOPPED", func(s int) Value { return Bool(wifstopped(s)) })
	statusFn("WIFSIGNALED", func(s int) Value { return Bool(wifsignaled(s)) })
	statusFn("WIFEXITED", func(s int) Value { return Bool(s&0x7f == 0) })
	statusFn("WEXITSTATUS", func(s int) Value { return Int(int64(s>>8) & 0xff) })
	statusFn("WTERMSIG", func(s int) Value { return Int(int64(s & 0x7f)) })
	statusFn("WSTOPSIG", func(s int) Value { return Int(int64(wstopsig(s))) })

	wsParser := &clinicParser{"waitstatus_to_exitcode", 0, []string{"status"}}
	posixClinic("waitstatus_to_exitcode", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		a, err := wsParser.unpack(args, kwn, kwv, 1, 1)
		if err != nil {
			return Value{}, err
		}
		n, err := r.clinicInt(a[0])
		if err != nil {
			return Value{}, err
		}
		switch {
		case n&0x7f == 0:
			return Int(int64(n>>8) & 0xff), nil
		case wifsignaled(n):
			if n&0x7f <= 0 {
				return Value{}, raise("ValueError", "invalid WTERMSIG: %d", n&0x7f)
			}
			return Int(-int64(n & 0x7f)), nil
		case wifstopped(n):
			return Value{}, raise("ValueError", "process stopped by delivery of signal %d", wstopsig(n))
		}
		return Value{}, raise("ValueError", "invalid wait status: %d", n)
	})
	posixFn("waitpid", 2, 2, func(r *Runtime, args []Value) (Value, error) {
		pid, err := r.clinicPid(args[0])
		if err != nil {
			return Value{}, err
		}
		options, err := r.clinicInt(args[1])
		if err != nil {
			return Value{}, err
		}
		wpid, status, _, err := r.wait4(pid, options)
		if err != nil {
			return Value{}, err
		}
		return r.newTuple([]Value{Int(int64(wpid)), Int(int64(status))})
	})
	waitRusage := func(r *Runtime, pid, options int) (Value, error) {
		wpid, status, ru, err := r.wait4(pid, options)
		if err != nil {
			return Value{}, err
		}
		if wpid == 0 {
			ru = hostos.Rusage{}
		}
		rv, err := r.structRusage(ru)
		if err != nil {
			return Value{}, err
		}
		r.hold(rv)
		return r.newTuple([]Value{Int(int64(wpid)), Int(int64(status)), rv})
	}
	posixClinic("wait3", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		a, err := (&clinicParser{"wait3", 0, []string{"options"}}).unpack(args, kwn, kwv, 1, 1)
		if err != nil {
			return Value{}, err
		}
		options, err := r.clinicInt(a[0])
		if err != nil {
			return Value{}, err
		}
		return waitRusage(r, -1, options)
	})
	posixClinic("wait4", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		a, err := (&clinicParser{"wait4", 0, []string{"pid", "options"}}).unpack(args, kwn, kwv, 2, 2)
		if err != nil {
			return Value{}, err
		}
		pid, err := r.clinicPid(a[0])
		if err != nil {
			return Value{}, err
		}
		options, err := r.clinicInt(a[1])
		if err != nil {
			return Value{}, err
		}
		return waitRusage(r, pid, options)
	})
	modFn("posix", "wait", func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 0 {
			return Value{}, raise("TypeError", "posix.wait() takes no arguments (%d given)", len(args))
		}
		wpid, status, _, err := r.wait4(-1, 0)
		if err != nil {
			return Value{}, err
		}
		return r.newTuple([]Value{Int(int64(wpid)), Int(int64(status))})
	})
}

// wait4 is wait4(2) for the program: a child whose spawn failed answers first with the status its
// child would have left, then the host is polled.
func (r *Runtime) wait4(pid, options int) (int, int, hostos.Rusage, error) {
	if wpid, status, ok := r.reapFailedSpawn(pid); ok {
		return wpid, status, hostos.Rusage{}, nil
	}
	sp, ok := r.hostOS().Proc.(hostos.Spawner)
	if !ok {
		return 0, 0, hostos.Rusage{}, r.osErr(syscall.ENOSYS)
	}
	backoff := time.Millisecond
	for {
		wpid, status, ru, err := sp.Wait4(pid, options|unix.WNOHANG)
		switch {
		case err == syscall.EINTR:
			continue
		case err != nil:
			return 0, 0, ru, r.osErr(err)
		case wpid != 0 || options&unix.WNOHANG != 0:
			return wpid, status, ru, nil
		}
		if _, err := r.block(nil, time.Now().Add(backoff)); err != nil {
			return 0, 0, ru, err
		}
		if err := r.sigDispatch(); err != nil {
			return 0, 0, ru, err
		}
		backoff = min(2*backoff, 50*time.Millisecond)
	}
}

func init() { lazyInits = append(lazyInits, lazyInit74) }
