package runtime

import (
	"math"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"golang.org/x/sys/unix"
)

// select.epoll (selectmodule.c's epoll interface). The control descriptor is one of the program's
// descriptors over the host's epoll file, and an event carries the program's number for the
// descriptor it watches, so poll() reports what register() was given.

// epFd is an epoll object's record field: its descriptor, -1 once closed.
const epFd = 0

func lazyInit85() {
	for k, v := range map[string]int64{
		"EPOLLIN": unix.EPOLLIN, "EPOLLOUT": unix.EPOLLOUT, "EPOLLPRI": unix.EPOLLPRI, "EPOLLERR": unix.EPOLLERR,
		"EPOLLHUP": unix.EPOLLHUP, "EPOLLET": unix.EPOLLET & 0xffffffff, "EPOLLONESHOT": unix.EPOLLONESHOT,
		"EPOLLEXCLUSIVE": unix.EPOLLEXCLUSIVE, "EPOLLRDHUP": unix.EPOLLRDHUP, "EPOLLRDNORM": unix.EPOLLRDNORM,
		"EPOLLRDBAND": unix.EPOLLRDBAND, "EPOLLWRNORM": unix.EPOLLWRNORM, "EPOLLWRBAND": unix.EPOLLWRBAND,
		"EPOLLMSG": unix.EPOLLMSG, "EPOLL_CLOEXEC": unix.EPOLL_CLOEXEC,
	} {
		selectConsts[k] = v
	}
	cls := "select.epoll"
	newParser := &clinicParser{"epoll", 0, []string{"sizehint", "flags"}}
	ioKw(cls, "__new__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		a, err := newParser.unpack(args[1:], kwn, kwv, 0, 2)
		if err != nil {
			return Value{}, err
		}
		sizehint, flags := -1, 0
		if a[0].Kind != 0 {
			if sizehint, err = r.clinicInt(a[0]); err != nil {
				return Value{}, err
			}
		}
		if a[1].Kind != 0 {
			if flags, err = r.clinicInt(a[1]); err != nil {
				return Value{}, err
			}
		}
		if sizehint != -1 && sizehint <= 0 {
			return Value{}, raise("ValueError", "negative sizehint")
		}
		if flags != 0 && flags != unix.EPOLL_CLOEXEC {
			return Value{}, raise("OSError", "invalid flags")
		}
		e, ok := hostCap[hostos.Epoller](r)
		if !ok {
			return Value{}, r.osErr(unix.ENOSYS)
		}
		f, err := e.EpollCreate(unix.EPOLL_CLOEXEC)
		if err != nil {
			return Value{}, r.osErr(err)
		}
		one := 1
		fd := r.newFD(&pyFD{f: f, std: -1, refs: &one})
		return r.ioNew(args[0], ioEpoll, rawInt(int64(fd)))
	})
	self := func(r *Runtime, args []Value, name string) (mem.Ref, error) {
		if len(args) == 0 {
			return 0, raise("TypeError", "unbound method epoll.%s() needs an argument", name)
		}
		if st, k, ok := r.ioKind(args[0]); ok && k == ioEpoll {
			return st, nil
		}
		return 0, raise("TypeError", "descriptor '%s' for 'select.epoll' objects doesn't apply to a '%s' object", name, r.typeName(args[0]))
	}
	open := func(r *Runtime, st mem.Ref) (int, error) {
		fd := r.ioInt(st, epFd)
		if fd < 0 {
			return 0, raise("ValueError", "I/O operation on closed epoll object")
		}
		return fd, nil
	}
	ctl := func(r *Runtime, st mem.Ref, op, fd int, mask uint32) (Value, error) {
		efd, err := open(r, st)
		if err != nil {
			return Value{}, err
		}
		ep, ok := r.hostFdOf(efd)
		if !ok {
			return Value{}, r.osErr(unix.EBADF)
		}
		h, ok := r.hostFdOf(fd)
		if !ok {
			return Value{}, r.osErr(unix.EBADF)
		}
		e, ok := hostCap[hostos.Epoller](r)
		if !ok {
			return Value{}, r.osErr(unix.ENOSYS)
		}
		ev := hostos.EpollEvent{Events: mask, Fd: int32(fd)}
		if err := e.EpollCtl(ep, op, h, &ev); err != nil {
			return Value{}, r.osErr(err)
		}
		return None, nil
	}
	ioDef(cls, "close", func(r *Runtime, args []Value) (Value, error) {
		st, err := self(r, args, "close")
		if err != nil {
			return Value{}, err
		}
		if fd := r.ioInt(st, epFd); fd >= 0 {
			r.ioSetInt(st, epFd, -1)
			if err := r.closeFD(fd); err != nil {
				return Value{}, r.osErr(err)
			}
		}
		return None, nil
	})
	ioProp(cls, "closed", func(r *Runtime, self Value) (Value, error) {
		st, k, ok := r.ioKind(self)
		if !ok || k != ioEpoll {
			return Value{}, raise("TypeError", "descriptor 'closed' for 'select.epoll' objects doesn't apply to a '%s' object", r.typeName(self))
		}
		return Bool(r.ioInt(st, epFd) < 0), nil
	})
	ioDef(cls, "fileno", func(r *Runtime, args []Value) (Value, error) {
		st, err := self(r, args, "fileno")
		if err != nil {
			return Value{}, err
		}
		fd, err := open(r, st)
		return Int(int64(fd)), err
	})
	ioDef(cls, "fromfd", func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 2 {
			return Value{}, raise("TypeError", "epoll.fromfd() takes exactly one argument (%d given)", max(len(args)-1, 0))
		}
		fd, err := r.clinicInt(args[1])
		if err != nil {
			return Value{}, err
		}
		if fd < 0 {
			return Value{}, r.osErr(unix.EBADF)
		}
		return r.ioNew(args[0], ioEpoll, rawInt(int64(fd)))
	})
	regParser := &clinicParser{"register", 0, []string{"fd", "eventmask"}}
	ioKw(cls, "register", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		st, err := self(r, args, "register")
		if err != nil {
			return Value{}, err
		}
		a, err := regParser.unpack(args[1:], kwn, kwv, 1, 2)
		if err != nil {
			return Value{}, err
		}
		fd, err := r.asFileDescriptor(a[0])
		if err != nil {
			return Value{}, err
		}
		mask := uint32(unix.EPOLLIN | unix.EPOLLPRI | unix.EPOLLOUT)
		if a[1].Kind != 0 {
			m, err := r.clinicUintMask(a[1])
			if err != nil {
				return Value{}, err
			}
			mask = uint32(m)
		}
		return ctl(r, st, unix.EPOLL_CTL_ADD, fd, mask)
	})
	modParser := &clinicParser{"modify", 0, []string{"fd", "eventmask"}}
	ioKw(cls, "modify", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		st, err := self(r, args, "modify")
		if err != nil {
			return Value{}, err
		}
		a, err := modParser.unpack(args[1:], kwn, kwv, 2, 2)
		if err != nil {
			return Value{}, err
		}
		fd, err := r.asFileDescriptor(a[0])
		if err != nil {
			return Value{}, err
		}
		m, err := r.clinicUintMask(a[1])
		if err != nil {
			return Value{}, err
		}
		return ctl(r, st, unix.EPOLL_CTL_MOD, fd, uint32(m))
	})
	unregParser := &clinicParser{"unregister", 0, []string{"fd"}}
	ioKw(cls, "unregister", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		st, err := self(r, args, "unregister")
		if err != nil {
			return Value{}, err
		}
		a, err := unregParser.unpack(args[1:], kwn, kwv, 1, 1)
		if err != nil {
			return Value{}, err
		}
		fd, err := r.asFileDescriptor(a[0])
		if err != nil {
			return Value{}, err
		}
		return ctl(r, st, unix.EPOLL_CTL_DEL, fd, 0)
	})
	pollParser := &clinicParser{"poll", 0, []string{"timeout", "maxevents"}}
	ioKw(cls, "poll", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		st, err := self(r, args, "poll")
		if err != nil {
			return Value{}, err
		}
		a, err := pollParser.unpack(args[1:], kwn, kwv, 0, 2)
		if err != nil {
			return Value{}, err
		}
		efd, err := open(r, st)
		if err != nil {
			return Value{}, err
		}
		ms := -1
		var deadline time.Time
		if a[0].Kind != 0 && a[0].Kind != model.KNone {
			ns, err := r.pyTimeFromObject(a[0], time.Second)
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
			if m >= 0 {
				ms = int(m)
			}
			if ns >= 0 {
				deadline = time.Now().Add(time.Duration(ns))
			}
		}
		maxevents := -1
		if a[1].Kind != 0 {
			if maxevents, err = r.clinicInt(a[1]); err != nil {
				return Value{}, err
			}
		}
		if maxevents == -1 {
			maxevents = 1023
		} else if maxevents < 1 {
			return Value{}, raise("ValueError", "maxevents must be greater than 0, got %d", maxevents)
		}
		ep, ok := r.hostFdOf(efd)
		if !ok {
			return Value{}, r.osErr(unix.EBADF)
		}
		e, ok := hostCap[hostos.Epoller](r)
		if !ok {
			return Value{}, r.osErr(unix.ENOSYS)
		}
		evs := make([]hostos.EpollEvent, maxevents)
		n, err := r.hostWaitSliced(ms, deadline, func(wait int) (int, error) { return e.EpollWait(ep, evs, wait) })
		if err != nil {
			return Value{}, err
		}
		out := make([]Value, n)
		for i := range out {
			t, err := r.newTuple([]Value{Int(int64(evs[i].Fd)), Int(int64(evs[i].Events))})
			if err != nil {
				return Value{}, err
			}
			r.hold(t)
			out[i] = t
		}
		return r.newList(out)
	})
	ioDef(cls, "__enter__", func(r *Runtime, args []Value) (Value, error) {
		st, err := self(r, args, "__enter__")
		if err != nil {
			return Value{}, err
		}
		if _, err := open(r, st); err != nil {
			return Value{}, err
		}
		return args[0], nil
	})
	ioDef(cls, "__exit__", func(r *Runtime, args []Value) (Value, error) {
		if _, err := self(r, args, "__exit__"); err != nil {
			return Value{}, err
		}
		if len(args) > 4 {
			return Value{}, checkPositional("__exit__", len(args)-1, 0, 3)
		}
		return r.callMethod(args[0], "close")
	})
	selectExtra = append(selectExtra, func(r *Runtime) ([]moduleConst, error) {
		if r.hostClasses == nil {
			r.hostClasses = map[string]Value{}
		}
		members := ioMembers[cls]
		var extra []moduleConst
		for i := 0; i < len(members); i++ {
			if members[i].name == "fromfd" {
				cm, err := r.newDesc(descClass, Value{Kind: model.KBuiltin, Payload: uint64(members[i].id)}, None, None)
				if err != nil {
					return nil, err
				}
				r.hold(cm)
				extra = append(extra, moduleConst{"fromfd", cm})
				members = append(members[:i:i], members[i+1:]...)
				i--
			}
		}
		c, err := r.goClass("select", "epoll", typeValue(tyObject), members, extra...)
		if err != nil {
			return nil, err
		}
		r.hold(c)
		if err := r.addNativeAttrs(c, ioPropIDs[cls]); err != nil {
			return nil, err
		}
		r.forever(c)
		r.hostClasses[cls] = c
		r.markFinal(c, cls)
		if err := r.markNative(c); err != nil {
			return nil, err
		}
		if err := r.markNoDict(c); err != nil {
			return nil, err
		}
		return []moduleConst{{"epoll", c}}, nil
	})
}

func init() { lazyInits = append(lazyInits, lazyInit85) }
