//go:build linux || darwin || windows

package runtime

import (
	"math"
	"syscall"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
)

// select is Modules/selectmodule.c at v3.12.3 (docs/56 §7.84): select() and poll objects over poll(2)
// on the host descriptors behind the program's; on Windows select() alone, of sockets (the host's
// handles), over Winsock's select. The host call runs with the GIL released, in slices short enough
// that the program's signal handlers and an interrupt are seen between them (PEP 475).

// The fields of a poll object's record.
const (
	plDict    = iota // fd -> event mask, in registration order
	plRunning        // a poll() is in progress
)

func lazyInit83() {
	modFn("select", "select", func(r *Runtime, args []Value) (Value, error) {
		if len(args) < 3 || len(args) > 4 {
			return Value{}, checkPositional("select", len(args), 3, 4)
		}
		timeout := None
		if len(args) == 4 {
			timeout = args[3]
		}
		return r.selectSelect(args[0], args[1], args[2], timeout)
	})
	notOn("select", "poll", "windows")
	modFn("select", "poll", func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 0 {
			return Value{}, raise("TypeError", "select.poll() takes no arguments (%d given)", len(args))
		}
		cls, err := r.selectClass("poll")
		if err != nil {
			return Value{}, err
		}
		d, err := r.newDict()
		if err != nil {
			return Value{}, err
		}
		r.hold(d)
		return r.ioNew(cls, ioPoll, d, rawInt(0))
	})
	pl := "select.poll"
	self := func(r *Runtime, args []Value, name string) (mem.Ref, error) {
		if len(args) == 0 {
			return 0, raise("TypeError", "unbound method poll.%s() needs an argument", name)
		}
		if st, k, ok := r.ioKind(args[0]); ok && k == ioPoll {
			return st, nil
		}
		return 0, raise("TypeError", "descriptor '%s' for 'select.poll' objects doesn't apply to a '%s' object", name, r.typeName(args[0]))
	}
	ioDef(pl, "register", func(r *Runtime, args []Value) (Value, error) {
		st, err := self(r, args, "register")
		if err != nil {
			return Value{}, err
		}
		if len(args) < 2 || len(args) > 3 {
			return Value{}, checkPositional("register", len(args)-1, 1, 2)
		}
		fd, err := r.asFileDescriptor(args[1])
		if err != nil {
			return Value{}, err
		}
		mask := hostos.PollIn | hostos.PollPri | hostos.PollOut
		if len(args) == 3 {
			if mask, err = r.unsignedShort(args[2]); err != nil {
				return Value{}, err
			}
		}
		return None, r.dictSet(mem.Ref(r.ioField(st, plDict).Payload), Int(int64(fd)), Int(int64(mask)))
	})
	ioDef(pl, "modify", func(r *Runtime, args []Value) (Value, error) {
		st, err := self(r, args, "modify")
		if err != nil {
			return Value{}, err
		}
		if len(args) != 3 {
			return Value{}, checkPositional("modify", len(args)-1, 2, 2)
		}
		fd, err := r.asFileDescriptor(args[1])
		if err != nil {
			return Value{}, err
		}
		mask, err := r.unsignedShort(args[2])
		if err != nil {
			return Value{}, err
		}
		d := mem.Ref(r.ioField(st, plDict).Payload)
		if _, ok, err := r.dictGet(d, Int(int64(fd))); err != nil || !ok {
			if err == nil {
				err = r.osErr(syscall.ENOENT)
			}
			return Value{}, err
		}
		return None, r.dictSet(d, Int(int64(fd)), Int(int64(mask)))
	})
	ioDef(pl, "unregister", func(r *Runtime, args []Value) (Value, error) {
		st, err := self(r, args, "unregister")
		if err != nil {
			return Value{}, err
		}
		if len(args) != 2 {
			return Value{}, raise("TypeError", "poll.unregister() takes exactly one argument (%d given)", len(args)-1)
		}
		fd, err := r.asFileDescriptor(args[1])
		if err != nil {
			return Value{}, err
		}
		ok, err := r.dictDelete(mem.Ref(r.ioField(st, plDict).Payload), Int(int64(fd)))
		if err == nil && !ok {
			err = r.keyError(Int(int64(fd)))
		}
		return None, err
	})
	ioDef(pl, "poll", func(r *Runtime, args []Value) (Value, error) {
		st, err := self(r, args, "poll")
		if err != nil {
			return Value{}, err
		}
		if len(args) > 2 {
			return Value{}, checkPositional("poll", len(args)-1, 0, 1)
		}
		ms := -1
		var deadline time.Time
		if len(args) == 2 && args[1].Kind != model.KNone {
			ns, err := r.pyTimeFromObject(args[1], time.Millisecond)
			if err != nil {
				if r.errIs(err, "TypeError") {
					return Value{}, raise("TypeError", "timeout must be an integer or None")
				}
				return Value{}, err
			}
			m := ceilDiv(ns, int64(time.Millisecond))
			if m < math.MinInt32 || m > math.MaxInt32 {
				return Value{}, raise("OverflowError", "timeout is too large")
			}
			ms = int(m)
			if ns >= 0 {
				deadline = time.Now().Add(time.Duration(ns))
			}
		}
		if r.ioInt(st, plRunning) != 0 {
			return Value{}, raise("RuntimeError", "concurrent poll() invocation")
		}
		keys, vals := r.dictRecords(mem.Ref(r.ioField(st, plDict).Payload))
		fds := make([]int, len(keys))
		events := make([]int16, len(keys))
		for i := range keys {
			fds[i] = int(int64(keys[i].Payload))
			events[i] = int16(uint16(int64(vals[i].Payload)))
		}
		r.ioSetInt(st, plRunning, 1)
		revents, err := r.hostPoll(fds, events, ms, deadline)
		r.ioSetInt(st, plRunning, 0)
		if err != nil {
			return Value{}, err
		}
		var out []Value
		for i, rv := range revents {
			if rv == 0 {
				continue
			}
			t, err := r.newTuple([]Value{Int(int64(fds[i])), Int(int64(uint16(rv)))})
			if err != nil {
				return Value{}, err
			}
			r.hold(t)
			out = append(out, t)
		}
		return r.newList(out)
	})
	spec("select").consts = func(r *Runtime) ([]moduleConst, error) {
		out := []moduleConst{{"error", typeValue(typeIDs["OSError"])}}
		for k, v := range selectConsts {
			out = append(out, moduleConst{k, Int(v)})
		}
		for _, f := range selectExtra {
			c, err := f(r)
			if err != nil {
				return nil, err
			}
			out = append(out, c...)
		}
		return out, nil
	}
}

// selectExtra make select's per-system classes (epoll, kqueue) when the module loads.
var selectExtra []func(r *Runtime) ([]moduleConst, error)

func ceilDiv(a, b int64) int64 {
	q := a / b
	if a%b != 0 && (a < 0) == (b < 0) {
		q++
	}
	return q
}

// selectClass is one of select's native classes, made on first use.
func (r *Runtime) selectClass(name string) (Value, error) {
	full := "select." + name
	if c, ok := r.hostClasses[full]; ok {
		return c, nil
	}
	if r.hostClasses == nil {
		r.hostClasses = map[string]Value{}
	}
	c, err := r.goClass("select", name, typeValue(tyObject), ioMembers[full])
	if err != nil {
		return Value{}, err
	}
	r.hold(c)
	r.forever(c)
	r.hostClasses[full] = c
	r.markFinal(c, full)
	r.markNoNew(c)
	if err := r.markNative(c); err != nil {
		return Value{}, err
	}
	if err := r.markNoDict(c); err != nil {
		return Value{}, err
	}
	return c, nil
}

// asFileDescriptor is PyObject_AsFileDescriptor: an int, or what fileno() returns.
func (r *Runtime) asFileDescriptor(v Value) (int, error) {
	u := r.unwrap(v)
	if !isIntLike(u) {
		fn, err := r.getAttr(v, "fileno")
		if err != nil {
			if !r.errIs(err, "AttributeError") {
				return 0, err
			}
			return 0, raise("TypeError", "argument must be an int, or have a fileno() method.")
		}
		res, err := r.call(fn, nil)
		if err != nil {
			return 0, err
		}
		if u = r.unwrap(res); !isIntLike(u) {
			return 0, raise("TypeError", "fileno() returned a non-integer")
		}
	}
	fd, err := r.clinicInt(u)
	if err != nil {
		return 0, err
	}
	if fd < 0 {
		return 0, raise("ValueError", "file descriptor cannot be a negative integer (%d)", fd)
	}
	return fd, nil
}

// unsignedShort is _PyLong_UnsignedShort_Converter.
func (r *Runtime) unsignedShort(v Value) (int, error) {
	u := r.unwrap(v)
	if !isIntLike(u) {
		return 0, raise("TypeError", "an integer is required")
	}
	n := r.bigOf(u)
	if n.Sign() < 0 {
		return 0, raise("ValueError", "value must be positive")
	}
	if !n.IsInt64() || n.Int64() > math.MaxUint16 {
		return 0, raise("OverflowError", "Python int too large for C unsigned short")
	}
	return int(n.Int64()), nil
}

// pyTimeFromObject is _PyTime_FromSecondsObject (unit a second) or _PyTime_FromMillisecondsObject
// rounded as _PyTime_ROUND_TIMEOUT: nanoseconds from a float or an int.
func (r *Runtime) pyTimeFromObject(v Value, unit time.Duration) (int64, error) {
	u := r.unwrap(v)
	if u.Kind == model.KFloat {
		d := math.Float64frombits(u.Payload)
		if math.IsNaN(d) {
			return 0, raise("ValueError", "Invalid value NaN (not a number)")
		}
		d *= float64(unit)
		if d >= 0 {
			d = math.Ceil(d)
		} else {
			d = math.Floor(d)
		}
		if d < math.MinInt64 || d >= math.MaxInt64 {
			return 0, raise("OverflowError", "timestamp too large to convert to C _PyTime_t")
		}
		return int64(d), nil
	}
	iv, err := r.toIndex(v)
	if err != nil {
		return 0, err
	}
	n := r.bigOf(iv)
	if !n.IsInt64() || n.Int64() > math.MaxInt64/int64(unit) || n.Int64() < math.MinInt64/int64(unit) {
		return 0, raise("OverflowError", "timestamp too large to convert to C _PyTime_t")
	}
	return n.Int64() * int64(unit), nil
}

// hostFdOf is the host descriptor behind program descriptor fd, false for none (closed, or a
// stream that is no host file).
func (r *Runtime) hostFdOf(fd int) (int, bool) {
	d, ok := r.fdTable()[fd]
	if !ok {
		return 0, false
	}
	if d.f != nil {
		if f, ok := d.f.(hostos.Fder); ok {
			return int(f.Fd()), true
		}
		return 0, false
	}
	if f, ok := r.stdStream(d.std).(interface{ Fd() uintptr }); ok {
		return int(f.Fd()), true
	}
	return 0, false
}

// hostPoll is poll(2) of program descriptors: a descriptor with no host file comes back POLLNVAL,
// as a closed one does. On Windows the descriptors are the host's sockets. ms < 0 waits without end;
// deadline bounds the retries.
func (r *Runtime) hostPoll(fds []int, events []int16, ms int, deadline time.Time) ([]int16, error) {
	poller, err := r.poller()
	if err != nil {
		return nil, r.osErr(err)
	}
	revents := make([]int16, len(fds))
	pfds := make([]hostos.PollFd, 0, len(fds))
	idx := make([]int, 0, len(fds))
	for i, fd := range fds {
		h, ok := fd, true
		if !r.handleSockets() {
			h, ok = r.hostFdOf(fd)
		}
		if !ok {
			revents[i] = hostos.PollNval
			continue
		}
		pfds = append(pfds, hostos.PollFd{Fd: h, Events: events[i]})
		idx = append(idx, i)
	}
	if len(pfds) < len(fds) {
		ms = 0
	}
	if _, err := r.hostWaitSliced(ms, deadline, func(wait int) (int, error) { return poller.Poll(pfds, wait) }); err != nil {
		return nil, err
	}
	for k, p := range pfds {
		revents[idx[k]] = p.Revents
	}
	return revents, nil
}

// hostWaitSliced runs a host wait (poll, epoll_wait, kevent) with the GIL released, in slices of at
// most 50ms: between them an interrupt ends it and the program's signal handlers run, and EINTR
// retries with what is left of the timeout (PEP 475). ms < 0 waits without end.
func (r *Runtime) hostWaitSliced(ms int, deadline time.Time, wait func(ms int) (int, error)) (int, error) {
	const slice = 50
	for {
		w := ms
		if ms < 0 || ms > slice {
			w = slice
		}
		t := r.cur
		r.releaseGIL()
		n, err := wait(w)
		if terr := r.takeGIL(t); terr != nil {
			return 0, terr
		}
		if err != nil && err != syscall.EINTR {
			return 0, r.osErr(err)
		}
		if n > 0 || err == nil && w == ms {
			return n, nil
		}
		if r.m.InterruptRequested() {
			return 0, ErrInterrupted
		}
		if err := r.sigDispatch(); err != nil {
			return 0, err
		}
		if ms >= 0 {
			left := time.Until(deadline)
			if left <= 0 {
				return 0, nil
			}
			ms = int(ceilDiv(int64(left), int64(time.Millisecond)))
		}
	}
}

// selectSelect is select_select_impl, over hostPoll: readable is POLLIN, POLLHUP or POLLERR,
// writable POLLOUT, POLLERR or the system's selectWritableHup, exceptional POLLPRI, as the kernel
// maps select onto poll. Windows' select takes up to FD_SETSIZE (512) sockets a set, of any number.
func (r *Runtime) selectSelect(rl, wl, xl, timeout Value) (Value, error) {
	ms := -1
	var deadline time.Time
	if timeout.Kind != model.KNone {
		ns, err := r.pyTimeFromObject(timeout, time.Second)
		if err != nil {
			if r.errIs(err, "TypeError") {
				return Value{}, raise("TypeError", "timeout must be a float or None")
			}
			return Value{}, err
		}
		if ns < 0 {
			return Value{}, raise("ValueError", "timeout must be non-negative")
		}
		ms = int(min(ceilDiv(ns, int64(time.Millisecond)), math.MaxInt32))
		deadline = time.Now().Add(time.Duration(ns))
	}
	lists := [3]Value{rl, wl, xl}
	var objs [3][]Value
	var fds [3][]int
	for k, l := range lists {
		u := r.unwrap(l)
		if u.Kind != model.KList && u.Kind != model.KTuple {
			if _, err := r.getIter(l); err != nil {
				if r.errIs(err, "TypeError") {
					return Value{}, raise("TypeError", "arguments 1-3 must be sequences")
				}
				return Value{}, err
			}
		}
		items, err := r.items(l)
		if err != nil {
			return Value{}, err
		}
		for _, o := range items {
			fd, err := r.asFileDescriptor(o)
			if err != nil {
				return Value{}, err
			}
			if r.handleSockets() {
				if len(fds[k]) >= 512 {
					return Value{}, raise("ValueError", "too many file descriptors in select()")
				}
			} else if fd >= 1024 {
				return Value{}, raise("ValueError", "filedescriptor out of range in select()")
			}
			objs[k] = append(objs[k], o)
			fds[k] = append(fds[k], fd)
		}
		r.hold(items...)
	}
	masks := map[int]int16{}
	var order []int
	for k, mask := range [3]int16{hostos.PollIn, hostos.PollOut, hostos.PollPri} {
		for _, fd := range fds[k] {
			if _, ok := masks[fd]; !ok {
				order = append(order, fd)
			}
			masks[fd] |= mask
		}
	}
	events := make([]int16, len(order))
	for i, fd := range order {
		events[i] = masks[fd]
	}
	revents, err := r.hostPoll(order, events, ms, deadline)
	if err != nil {
		return Value{}, err
	}
	got := map[int]int16{}
	for i, fd := range order {
		if revents[i]&hostos.PollNval != 0 {
			return Value{}, r.osErr(syscall.EBADF)
		}
		got[fd] = revents[i]
	}
	var res [3]Value
	for k, want := range [3]int16{hostos.PollIn | hostos.PollHup | hostos.PollErr, hostos.PollOut | hostos.PollErr | selectWritableHup, hostos.PollPri} {
		var ready []Value
		for i, fd := range fds[k] {
			if got[fd]&want != 0 {
				ready = append(ready, objs[k][i])
			}
		}
		l, err := r.newList(ready)
		if err != nil {
			return Value{}, err
		}
		r.hold(l)
		res[k] = l
	}
	return r.newTuple(res[:])
}

func init() { lazyInits = append(lazyInits, lazyInit83) }
