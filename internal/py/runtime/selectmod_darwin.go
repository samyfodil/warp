package runtime

import (
	"fmt"
	"math"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"golang.org/x/sys/unix"
)

// select.kqueue and select.kevent (selectmodule.c's kqueue interface). A kevent watching a
// descriptor names the program's descriptor; control() hands the kernel the host's and maps what
// comes back. struct kevent's udata is a pointer the kernel only carries, so the arrays passed to
// kevent(2) live in memory the Go collector does not scan, where any integer may sit in it.

// The fields of a kevent's record, and of a kqueue's.
const (
	keIdent = iota
	keFilter
	keFlags
	keFflags
	keData
	keUdata
)

const (
	kqFd  = iota // the control descriptor, -1 once closed
	kqMap        // host descriptor -> program descriptor, for the events that come back
)

func lazyInit84() {
	for k, v := range map[string]int64{
		"KQ_FILTER_READ": unix.EVFILT_READ, "KQ_FILTER_WRITE": unix.EVFILT_WRITE, "KQ_FILTER_AIO": unix.EVFILT_AIO,
		"KQ_FILTER_VNODE": unix.EVFILT_VNODE, "KQ_FILTER_PROC": unix.EVFILT_PROC, "KQ_FILTER_SIGNAL": unix.EVFILT_SIGNAL,
		"KQ_FILTER_TIMER": unix.EVFILT_TIMER,
		"KQ_EV_ADD":       unix.EV_ADD, "KQ_EV_DELETE": unix.EV_DELETE, "KQ_EV_ENABLE": unix.EV_ENABLE, "KQ_EV_DISABLE": unix.EV_DISABLE,
		"KQ_EV_ONESHOT": unix.EV_ONESHOT, "KQ_EV_CLEAR": unix.EV_CLEAR, "KQ_EV_SYSFLAGS": unix.EV_SYSFLAGS, "KQ_EV_FLAG1": unix.EV_FLAG1,
		"KQ_EV_EOF": unix.EV_EOF, "KQ_EV_ERROR": unix.EV_ERROR,
		"KQ_NOTE_LOWAT": unix.NOTE_LOWAT, "KQ_NOTE_DELETE": unix.NOTE_DELETE, "KQ_NOTE_WRITE": unix.NOTE_WRITE,
		"KQ_NOTE_EXTEND": unix.NOTE_EXTEND, "KQ_NOTE_ATTRIB": unix.NOTE_ATTRIB, "KQ_NOTE_LINK": unix.NOTE_LINK,
		"KQ_NOTE_RENAME": unix.NOTE_RENAME, "KQ_NOTE_REVOKE": unix.NOTE_REVOKE, "KQ_NOTE_EXIT": unix.NOTE_EXIT,
		"KQ_NOTE_FORK": unix.NOTE_FORK, "KQ_NOTE_EXEC": unix.NOTE_EXEC, "KQ_NOTE_PCTRLMASK": unix.NOTE_PCTRLMASK,
		"KQ_NOTE_PDATAMASK": unix.NOTE_PDATAMASK, "KQ_NOTE_TRACK": 0x1, "KQ_NOTE_CHILD": 0x4, "KQ_NOTE_TRACKERR": 0x2,
	} {
		selectConsts[k] = v
	}
	keventInit()
	kqueueInit()
	selectExtra = append(selectExtra, func(r *Runtime) ([]moduleConst, error) {
		if r.hostClasses == nil {
			r.hostClasses = map[string]Value{}
		}
		ke, err := r.goClass("select", "kevent", typeValue(tyObject), ioMembers["select.kevent"], moduleConst{"__hash__", None})
		if err != nil {
			return nil, err
		}
		r.hold(ke)
		if err := r.addNativeAttrs(ke, ioPropIDs["select.kevent"]); err != nil {
			return nil, err
		}
		r.forever(ke)
		r.hostClasses["select.kevent"] = ke
		r.markFinal(ke, "select.kevent")
		members := ioMembers["select.kqueue"]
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
		kq, err := r.goClass("select", "kqueue", typeValue(tyObject), members, extra...)
		if err != nil {
			return nil, err
		}
		r.hold(kq)
		if err := r.addNativeAttrs(kq, ioPropIDs["select.kqueue"]); err != nil {
			return nil, err
		}
		r.forever(kq)
		r.hostClasses["select.kqueue"] = kq
		r.markFinal(kq, "select.kqueue")
		for _, c := range []Value{ke, kq} {
			if err := r.markNative(c); err != nil {
				return nil, err
			}
			if err := r.markNoDict(c); err != nil {
				return nil, err
			}
		}
		return []moduleConst{{"kevent", ke}, {"kqueue", kq}}, nil
	})
}

// fieldU and setFieldU keep an unsigned 64-bit field in a record's int slot.
func (r *Runtime) fieldU(st mem.Ref, i int) uint64       { return uint64(r.ioInt(st, i)) }
func (r *Runtime) setFieldU(st mem.Ref, i int, v uint64) { r.ioSetInt(st, i, int(v)) }

func (r *Runtime) keventSelf(v Value, name string) (mem.Ref, error) {
	if st, k, ok := r.ioKind(v); ok && k == ioKevent {
		return st, nil
	}
	return 0, raise("TypeError", "descriptor '%s' for 'select.kevent' objects doesn't apply to a '%s' object", name, r.typeName(v))
}

func keventInit() {
	cls := "select.kevent"
	p := &clinicParser{"kevent", 0, []string{"ident", "filter", "flags", "fflags", "data", "udata"}}
	ioNewDef(cls, func(r *Runtime, args []Value) (Value, error) {
		return r.ioNew(args[0], ioKevent, rawInt(0), rawInt(0), rawInt(0), rawInt(0), rawInt(0), rawInt(0))
	})
	ioKw(cls, "__init__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		st, err := r.keventSelf(args[0], "__init__")
		if err != nil {
			return Value{}, err
		}
		a, err := p.unpack(args[1:], kwn, kwv, 1, 6)
		if err != nil {
			return Value{}, err
		}
		read := int16(unix.EVFILT_READ)
		vals := []uint64{0, uint64(read), unix.EV_ADD, 0, 0, 0}
		if a[1].Kind != 0 {
			iv, err := r.toIndex(a[1])
			if err != nil {
				return Value{}, err
			}
			n := r.bigOf(iv)
			switch {
			case !n.IsInt64() && n.Sign() < 0 || n.IsInt64() && n.Int64() < math.MinInt16:
				return Value{}, raise("OverflowError", "signed short integer is less than minimum")
			case !n.IsInt64() || n.Int64() > math.MaxInt16:
				return Value{}, raise("OverflowError", "signed short integer is greater than maximum")
			}
			vals[1] = uint64(n.Int64())
		}
		for i, mask := range [...]uint64{2: math.MaxUint16, 3: math.MaxUint32} {
			if mask != 0 && a[i].Kind != 0 {
				m, err := r.longMask(a[i])
				if err != nil {
					return Value{}, err
				}
				vals[i] = m & mask
			}
		}
		if a[4].Kind != 0 {
			iv, err := r.toIndex(a[4])
			if err != nil {
				return Value{}, err
			}
			n := r.bigOf(iv)
			if !n.IsInt64() {
				return Value{}, raise("OverflowError", "Python int too large to convert to C long")
			}
			vals[4] = uint64(n.Int64())
		}
		if a[5].Kind != 0 {
			if u := r.unwrap(a[5]); !isIntLike(u) {
				return Value{}, raise("TypeError", "kevent() argument 6 must be int, not %s", r.typeName(a[5]))
			}
			if vals[5], err = r.longMask(a[5]); err != nil {
				return Value{}, err
			}
		}
		if u := r.unwrap(a[0]); isIntLike(u) {
			n := r.bigOf(u)
			switch {
			case n.Sign() < 0:
				return Value{}, raise("OverflowError", "can't convert negative value to size_t")
			case !n.IsUint64():
				return Value{}, raise("OverflowError", "Python int too large to convert to C size_t")
			}
			vals[0] = n.Uint64()
		} else {
			fd, err := r.asFileDescriptor(a[0])
			if err != nil {
				return Value{}, err
			}
			vals[0] = uint64(fd)
		}
		for i, v := range vals {
			r.setFieldU(st, keIdent+i, v)
		}
		return None, nil
	})
	// The members follow PyMember_SetOne for their C types: the value is stored, then a truncation
	// warns.
	member := func(name string, i int, get func(r *Runtime, u uint64) (Value, error), set func(r *Runtime, v Value) (uint64, string, error)) {
		ioMemberSet(cls, name, func(r *Runtime, self Value) (Value, error) {
			st, err := r.keventSelf(self, name)
			if err != nil {
				return Value{}, err
			}
			return get(r, r.fieldU(st, i))
		}, func(r *Runtime, self, v Value) error {
			st, err := r.keventSelf(self, name)
			if err != nil {
				return err
			}
			u, warning, err := set(r, v)
			if err != nil {
				return err
			}
			r.setFieldU(st, i, u)
			if warning != "" {
				return r.warn("RuntimeWarning", warning)
			}
			return nil
		})
	}
	// T_ULONG: a negative int is accepted with a warning, as PyMember_SetOne does.
	ulong := func(r *Runtime, v Value) (uint64, string, error) {
		iv, err := r.toIndex(v)
		if err != nil {
			return 0, "", err
		}
		n := r.bigOf(iv)
		if n.IsUint64() {
			return n.Uint64(), "", nil
		}
		if n.Sign() < 0 && n.IsInt64() {
			return uint64(n.Int64()), "Writing negative value into unsigned field", nil
		}
		return 0, "", raise("OverflowError", "Python int too large to convert to C unsigned long")
	}
	long := func(r *Runtime, v Value) (int64, error) {
		iv, err := r.toIndex(v)
		if err != nil {
			return 0, err
		}
		n := r.bigOf(iv)
		if !n.IsInt64() {
			return 0, raise("OverflowError", "Python int too large to convert to C long")
		}
		return n.Int64(), nil
	}
	member("ident", keIdent, func(r *Runtime, u uint64) (Value, error) { return r.newUint64(u) }, ulong)
	member("filter", keFilter, func(r *Runtime, u uint64) (Value, error) { return Int(int64(int16(u))), nil }, func(r *Runtime, v Value) (uint64, string, error) {
		n, err := long(r, v)
		warning := ""
		if n > math.MaxInt16 || n < math.MinInt16 {
			warning = "Truncation of value to short"
		}
		return uint64(int64(int16(n))), warning, err
	})
	member("flags", keFlags, func(r *Runtime, u uint64) (Value, error) { return Int(int64(uint16(u))), nil }, func(r *Runtime, v Value) (uint64, string, error) {
		n, err := long(r, v)
		warning := ""
		if n > math.MaxUint16 || n < 0 {
			warning = "Truncation of value to unsigned short"
		}
		return uint64(uint16(n)), warning, err
	})
	member("fflags", keFflags, func(r *Runtime, u uint64) (Value, error) { return Int(int64(uint32(u))), nil }, func(r *Runtime, v Value) (uint64, string, error) {
		u, warning, err := ulong(r, v)
		if warning == "" && u > math.MaxUint32 {
			warning = "Truncation of value to unsigned int"
		}
		return uint64(uint32(u)), warning, err
	})
	member("data", keData, func(r *Runtime, u uint64) (Value, error) { return r.newBigInt64(int64(u)) }, func(r *Runtime, v Value) (uint64, string, error) {
		n, err := long(r, v)
		return uint64(n), "", err
	})
	member("udata", keUdata, func(r *Runtime, u uint64) (Value, error) { return r.newUint64(u) }, ulong)
	ioDef(cls, "__repr__", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.keventSelf(args[0], "__repr__")
		if err != nil {
			return Value{}, err
		}
		return r.newStr(fmt.Sprintf("<select.kevent ident=%d filter=%d flags=0x%x fflags=0x%x data=0x%x udata=0x%x>",
			r.fieldU(st, keIdent), int16(r.fieldU(st, keFilter)), uint16(r.fieldU(st, keFlags)), uint32(r.fieldU(st, keFflags)),
			r.fieldU(st, keData), r.fieldU(st, keUdata)))
	})
	for _, c := range []struct {
		name string
		ok   func(c int) bool
	}{{"__lt__", func(c int) bool { return c < 0 }}, {"__le__", func(c int) bool { return c <= 0 }}, {"__eq__", func(c int) bool { return c == 0 }},
		{"__ne__", func(c int) bool { return c != 0 }}, {"__gt__", func(c int) bool { return c > 0 }}, {"__ge__", func(c int) bool { return c >= 0 }}} {
		ioDef(cls, c.name, func(r *Runtime, args []Value) (Value, error) {
			if len(args) != 2 {
				return Value{}, raise("TypeError", "expected 1 argument, got %d", max(len(args)-1, 0))
			}
			s, err := r.keventSelf(args[0], c.name)
			if err != nil {
				return Value{}, err
			}
			o, err := r.keventSelf(args[1], c.name)
			if err != nil {
				return Value{Kind: model.KNotImplemented, Payload: 0}, nil
			}
			cmp := func(a, b int64) int {
				switch {
				case a < b:
					return -1
				case a > b:
					return 1
				}
				return 0
			}
			res := 0
			if a, b := r.fieldU(s, keIdent), r.fieldU(o, keIdent); a != b {
				res = map[bool]int{true: -1, false: 1}[a < b]
			}
			for _, f := range []struct {
				i    int
				conv func(u uint64) int64
			}{{keFilter, func(u uint64) int64 { return int64(int16(u)) }}, {keFlags, func(u uint64) int64 { return int64(uint16(u)) }},
				{keFflags, func(u uint64) int64 { return int64(uint32(u)) }}, {keData, func(u uint64) int64 { return int64(u) }},
				{keUdata, func(u uint64) int64 { return int64(u) }}} {
				if res != 0 {
					break
				}
				res = cmp(f.conv(r.fieldU(s, f.i)), f.conv(r.fieldU(o, f.i)))
			}
			return Bool(c.ok(res)), nil
		})
	}
}

func kqueueInit() {
	cls := "select.kqueue"
	ioKw(cls, "__new__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		base := r.hostClasses[cls]
		ci, _ := r.lookup(args[0], "__init__")
		oi, _ := r.lookup(typeValue(tyObject), "__init__")
		if args[0] == base || ci == oi {
			if len(args) > 1 {
				return Value{}, raise("TypeError", "kqueue() takes no positional arguments")
			}
			if len(kwn) > 0 {
				return Value{}, raise("TypeError", "kqueue() takes no keyword arguments")
			}
		}
		kqr, ok := hostCap[hostos.Kqueuer](r)
		if !ok {
			return Value{}, r.osErr(unix.ENOSYS)
		}
		f, err := kqr.Kqueue()
		if err != nil {
			return Value{}, r.osErr(err)
		}
		one := 1
		fd := r.newFD(&pyFD{f: f, std: -1, refs: &one})
		m, err := r.newDict()
		if err != nil {
			return Value{}, err
		}
		r.hold(m)
		return r.ioNew(args[0], ioKqueue, rawInt(int64(fd)), m)
	})
	self := func(r *Runtime, args []Value, name string) (mem.Ref, error) {
		if len(args) == 0 {
			return 0, raise("TypeError", "unbound method kqueue.%s() needs an argument", name)
		}
		if st, k, ok := r.ioKind(args[0]); ok && k == ioKqueue {
			return st, nil
		}
		return 0, raise("TypeError", "descriptor '%s' for 'select.kqueue' objects doesn't apply to a '%s' object", name, r.typeName(args[0]))
	}
	open := func(r *Runtime, st mem.Ref) (int, error) {
		fd := r.ioInt(st, kqFd)
		if fd < 0 {
			return 0, raise("ValueError", "I/O operation on closed kqueue object")
		}
		return fd, nil
	}
	ioDef(cls, "close", func(r *Runtime, args []Value) (Value, error) {
		st, err := self(r, args, "close")
		if err != nil {
			return Value{}, err
		}
		if fd := r.ioInt(st, kqFd); fd >= 0 {
			r.ioSetInt(st, kqFd, -1)
			if err := r.closeFD(fd); err != nil {
				return Value{}, r.osErr(err)
			}
		}
		return None, nil
	})
	ioProp(cls, "closed", func(r *Runtime, self Value) (Value, error) {
		st, k, ok := r.ioKind(self)
		if !ok || k != ioKqueue {
			return Value{}, raise("TypeError", "descriptor 'closed' for 'select.kqueue' objects doesn't apply to a '%s' object", r.typeName(self))
		}
		return Bool(r.ioInt(st, kqFd) < 0), nil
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
			return Value{}, raise("TypeError", "kqueue.fromfd() takes exactly one argument (%d given)", max(len(args)-1, 0))
		}
		fd, err := r.clinicInt(args[1])
		if err != nil {
			return Value{}, err
		}
		if fd < 0 {
			return Value{}, r.osErr(unix.EBADF)
		}
		m, err := r.newDict()
		if err != nil {
			return Value{}, err
		}
		r.hold(m)
		return r.ioNew(args[0], ioKqueue, rawInt(int64(fd)), m)
	})
	ioDef(cls, "control", func(r *Runtime, args []Value) (Value, error) {
		st, err := self(r, args, "control")
		if err != nil {
			return Value{}, err
		}
		if len(args) < 3 || len(args) > 4 {
			return Value{}, checkPositional("control", len(args)-1, 2, 3)
		}
		maxevents, err := r.clinicInt(args[2])
		if err != nil {
			return Value{}, err
		}
		kfd, err := open(r, st)
		if err != nil {
			return Value{}, err
		}
		if maxevents < 0 {
			return Value{}, raise("ValueError", "Length of eventlist must be 0 or positive, got %d", maxevents)
		}
		ms := -1
		var deadline time.Time
		if maxevents == 0 {
			// No events to collect: kevent(2) applies the changes and returns at once.
			ms = 0
		} else if len(args) == 4 && args[3].Kind != model.KNone {
			ns, err := r.pyTimeFromObject(args[3], time.Second)
			if err != nil {
				return Value{}, raise("TypeError", "timeout argument must be a number or None, got %s", r.typeName(args[3]))
			}
			if ns < 0 {
				return Value{}, raise("ValueError", "timeout must be positive or None")
			}
			ms = int(min(ceilDiv(ns, int64(time.Millisecond)), math.MaxInt32))
			deadline = time.Now().Add(time.Duration(ns))
		}
		var changes []Value
		if args[1].Kind != model.KNone {
			u := r.unwrap(args[1])
			if u.Kind != model.KList && u.Kind != model.KTuple {
				if _, err := r.getIter(args[1]); err != nil {
					if r.errIs(err, "TypeError") {
						return Value{}, raise("TypeError", "changelist is not iterable")
					}
					return Value{}, err
				}
			}
			if changes, err = r.items(args[1]); err != nil {
				return Value{}, err
			}
			r.hold(changes...)
		}
		kh, ok := r.hostFdOf(kfd)
		if !ok {
			return Value{}, r.osErr(unix.EBADF)
		}
		kqr, ok := hostCap[hostos.Kqueuer](r)
		if !ok {
			return Value{}, r.osErr(unix.ENOSYS)
		}
		chl, evl := make([]hostos.Kevent, len(changes)), make([]hostos.Kevent, maxevents)
		hostToProg := mem.Ref(r.ioField(st, kqMap).Payload)
		for i, c := range changes {
			ce, err := r.keventSelf(c, "control")
			if err != nil {
				return Value{}, raise("TypeError", "changelist must be an iterable of select.kevent objects")
			}
			ident := r.fieldU(ce, keIdent)
			filter := int16(r.fieldU(ce, keFilter))
			if filter == unix.EVFILT_READ || filter == unix.EVFILT_WRITE || filter == unix.EVFILT_VNODE {
				h, ok := r.hostFdOf(int(ident))
				if !ok {
					return Value{}, r.osErr(unix.EBADF)
				}
				if err := r.dictSet(hostToProg, Int(int64(h)), Int(int64(ident))); err != nil {
					return Value{}, err
				}
				ident = uint64(h)
			}
			chl[i].Ident = ident
			chl[i].Filter = filter
			chl[i].Flags = uint16(r.fieldU(ce, keFlags))
			chl[i].Fflags = uint32(r.fieldU(ce, keFflags))
			chl[i].Data = int64(r.fieldU(ce, keData))
			chl[i].Udata = r.fieldU(ce, keUdata)
		}
		first := true
		n, err := r.hostWaitSliced(ms, deadline, func(wait int) (int, error) {
			d := time.Duration(wait) * time.Millisecond
			ts := hostos.Timespec{Sec: int64(d / time.Second), Nsec: int64(d % time.Second)}
			var c []hostos.Kevent
			if first {
				c, first = chl, false
			}
			return kqr.Kevent(kh, c, evl, &ts)
		})
		if err != nil {
			return Value{}, err
		}
		cls, ok := r.hostClasses["select.kevent"]
		if !ok {
			return Value{}, raise("SystemError", "select.kevent missing")
		}
		out := make([]Value, n)
		for i := range out {
			e := &evl[i]
			ident := e.Ident
			if e.Filter == unix.EVFILT_READ || e.Filter == unix.EVFILT_WRITE || e.Filter == unix.EVFILT_VNODE {
				if p, ok, err := r.dictGet(hostToProg, Int(int64(ident))); err == nil && ok {
					ident = uint64(int64(p.Payload))
				}
			}
			ev, err := r.ioNew(cls, ioKevent, rawInt(int64(ident)), rawInt(int64(e.Filter)), rawInt(int64(e.Flags)),
				rawInt(int64(e.Fflags)), rawInt(e.Data), rawInt(int64(e.Udata)))
			if err != nil {
				return Value{}, err
			}
			r.hold(ev)
			out[i] = ev
		}
		return r.newList(out)
	})
}

func init() { lazyInits = append(lazyInits, lazyInit84) }
