package runtime

import (
	"fmt"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// The _overlapped module (Modules/overlapped.c): I/O completion ports, events and waits, and the
// overlapped operations asyncio's IocpProactor starts on sockets and pipes, over the host's
// WinIOCP. A program whose platform is Windows has it. An Overlapped's OVERLAPPED is the host's, so
// its address is the one the port's packets give back. A read into a buffer the program gives goes
// into the buffer's own memory, as CPython's does, where the arena does not move
// (mem.Memory.Fixed); elsewhere the host reads into a copy of its own, which getresult writes into
// the buffer.

const iocpOverlappedCls = "_overlapped.Overlapped"

// An Overlapped's operation, overlapped.c's TYPE_*.
const (
	ovNone = iota
	ovNotStarted
	ovRead
	ovReadInto
	ovWrite
	ovAccept
	ovConnect
	ovDisconnect
	ovConnectNamedPipe
	ovWaitNamedPipeAndConnect
	ovTransmitFile
	ovReadFrom
	ovWriteTo
	ovReadFromInto
)

// The system's numbers overlapped.c tests (winerror.h, winsock2.h).
const (
	winErrBrokenPipe        = 109
	winErrConnectionRefused = 1225
	winErrConnectionAborted = 1236
	winWaitTimeout          = 258
	winAFInet               = 2
	winAFInet6              = 23
)

// The fields of an Overlapped's record: a read's bytes once getresult has made them, and the
// program's buffer the operation reads into or writes from.
const (
	ovfBytes = iota
	ovfUser
)

// iocpOverlapped is the rest of an Overlapped (OverlappedObject): the host's OVERLAPPED, the
// operation, the last call's error, the bytes the host reads into where they are not the program's
// buffer's own, and the export of the program's buffer the operation holds.
type iocpOverlapped struct {
	op  hostos.IOOverlapped
	typ int
	err uint32
	// buf is what an allocating read reads into, or the copy an Into read reads into on an arena
	// that moves (copy), which getresult writes into the program's buffer once.
	buf      []byte
	copy     bool
	unexport func()
}

func (o *iocpOverlapped) release(r *Runtime, obj mem.Ref) {
	if err := o.op.Close(o.typ != ovNotStarted); err != nil {
		r.unraisable(None, raise("RuntimeError", "<_overlapped.Overlapped object at %s> still has pending operation at deallocation, the process may crash", pointerHex(uint64(obj))))
	}
	o.letGo()
}

// letGo releases the export of the program's buffer.
func (o *iocpOverlapped) letGo() {
	if o.unexport != nil {
		o.unexport()
		o.unexport = nil
	}
}

// clear is Overlapped_clear: the operation lets its buffers go and counts as not started.
func (o *iocpOverlapped) clear(r *Runtime, st mem.Ref) {
	o.letGo()
	o.buf, o.copy = nil, false
	r.ioSetField(st, ovfBytes, None)
	r.ioSetField(st, ovfUser, None)
	o.typ = ovNotStarted
}

func lazyInit50() {
	spec("_overlapped").present = func(r *Runtime) bool { return r.platform() == "windows" }

	modFn("_overlapped", "CreateIoCompletionPort", func(r *Runtime, args []Value) (Value, error) {
		io, h, err := r.iocpHandleArg(args[0])
		if err != nil {
			return Value{}, err
		}
		port, err := r.voidPtr(args[1])
		if err != nil {
			return Value{}, err
		}
		key, err := r.voidPtr(args[2])
		if err != nil {
			return Value{}, err
		}
		n, err := r.clinicULong(args[3])
		if err != nil {
			return Value{}, err
		}
		var p uintptr
		var herr error
		if err := r.allowThreads(func() error { p, herr = io.CreateIoCompletionPort(h, port, key, uint32(n)); return nil }); err != nil {
			return Value{}, err
		}
		if herr != nil {
			return Value{}, r.ovFail(herr)
		}
		return r.newUint64(uint64(p))
	})
	modFn("_overlapped", "GetQueuedCompletionStatus", func(r *Runtime, args []Value) (Value, error) {
		io, port, err := r.iocpHandleArg(args[0])
		if err != nil {
			return Value{}, err
		}
		ms, err := r.clinicULong(args[1])
		if err != nil {
			return Value{}, err
		}
		var address, key uintptr
		var n uint32
		var herr error
		if err := r.allowThreads(func() error {
			address, n, key, herr = io.GetQueuedCompletionStatus(port, uint32(ms))
			return nil
		}); err != nil {
			return Value{}, err
		}
		code := winCode(herr)
		if address == 0 {
			if code == winWaitTimeout {
				return None, nil
			}
			return Value{}, r.ovFail(herr)
		}
		k, err := r.newUint64(uint64(key))
		if err != nil {
			return Value{}, err
		}
		r.hold(k)
		a, err := r.newUint64(uint64(address))
		if err != nil {
			return Value{}, err
		}
		r.hold(a)
		return r.newTuple([]Value{Int(int64(code)), Int(int64(n)), k, a})
	})
	modFn("_overlapped", "PostQueuedCompletionStatus", func(r *Runtime, args []Value) (Value, error) {
		io, port, err := r.iocpHandleArg(args[0])
		if err != nil {
			return Value{}, err
		}
		n, err := r.clinicULong(args[1])
		if err != nil {
			return Value{}, err
		}
		key, err := r.voidPtr(args[2])
		if err != nil {
			return Value{}, err
		}
		address, err := r.voidPtr(args[3])
		if err != nil {
			return Value{}, err
		}
		var herr error
		if err := r.allowThreads(func() error { herr = io.PostQueuedCompletionStatus(port, uint32(n), key, address); return nil }); err != nil {
			return Value{}, err
		}
		if herr != nil {
			return Value{}, r.ovFail(herr)
		}
		return None, nil
	})
	modFn("_overlapped", "FormatMessage", func(r *Runtime, args []Value) (Value, error) {
		code, err := r.clinicULong(args[0])
		if err != nil {
			return Value{}, err
		}
		text, ok := "", false
		if sm, has := hostCap[hostos.SystemMessages](r); has {
			text, ok = sm.SystemMessage(uint32(code))
		}
		if !ok {
			return r.newStr(fmt.Sprintf("unknown error code %d", uint32(code)))
		}
		end := len(text)
		for end > 0 && isWinSpace(text[end-1]) {
			end--
		}
		return r.newStr(text[:end])
	})
	modFn("_overlapped", "BindLocal", func(r *Runtime, args []Value) (Value, error) {
		h, err := r.voidPtr(args[0])
		if err != nil {
			return Value{}, err
		}
		family, err := r.clinicInt(args[1])
		if err != nil {
			return Value{}, err
		}
		var sa hostos.Sockaddr
		switch family {
		case winAFInet:
			sa = &hostos.SockaddrInet4{}
		case winAFInet6:
			sa = &hostos.SockaddrInet6{}
		default:
			return Value{}, raise("ValueError", "expected tuple of length 2 or 4")
		}
		n, err := r.netHost()
		if err != nil {
			return Value{}, err
		}
		if err := n.Bind(int(h), sa); err != nil {
			return Value{}, r.ovFail(err)
		}
		return None, nil
	})
	modFn("_overlapped", "RegisterWaitWithQueue", func(r *Runtime, args []Value) (Value, error) {
		io, object, err := r.iocpHandleArg(args[0])
		if err != nil {
			return Value{}, err
		}
		port, err := r.voidPtr(args[1])
		if err != nil {
			return Value{}, err
		}
		address, err := r.voidPtr(args[2])
		if err != nil {
			return Value{}, err
		}
		ms, err := r.clinicULong(args[3])
		if err != nil {
			return Value{}, err
		}
		wait, herr := io.RegisterWaitWithQueue(object, port, address, uint32(ms))
		if herr != nil {
			return Value{}, r.ovFail(herr)
		}
		return r.newUint64(uint64(wait))
	})
	modFn("_overlapped", "UnregisterWait", func(r *Runtime, args []Value) (Value, error) {
		io, h, err := r.iocpHandleArg(args[0])
		if err != nil {
			return Value{}, err
		}
		var herr error
		if err := r.allowThreads(func() error { herr = io.UnregisterWait(h); return nil }); err != nil {
			return Value{}, err
		}
		if herr != nil {
			return Value{}, r.ovFail(herr)
		}
		return None, nil
	})
	modFn("_overlapped", "UnregisterWaitEx", func(r *Runtime, args []Value) (Value, error) {
		io, h, err := r.iocpHandleArg(args[0])
		if err != nil {
			return Value{}, err
		}
		ev, err := r.voidPtr(args[1])
		if err != nil {
			return Value{}, err
		}
		var herr error
		if err := r.allowThreads(func() error { herr = io.UnregisterWaitEx(h, ev); return nil }); err != nil {
			return Value{}, err
		}
		if herr != nil {
			return Value{}, r.ovFail(herr)
		}
		return None, nil
	})
	modFn("_overlapped", "CreateEvent", func(r *Runtime, args []Value) (Value, error) {
		manual, err := r.clinicInt(args[1])
		if err != nil {
			return Value{}, err
		}
		initial, err := r.clinicInt(args[2])
		if err != nil {
			return Value{}, err
		}
		name, err := r.ovWide(args[3], "CreateEvent", "argument 4", true)
		if err != nil {
			return Value{}, err
		}
		if args[0].Kind != model.KNone {
			return Value{}, raise("ValueError", "EventAttributes must be None")
		}
		io, err := winCap[hostos.WinIOCP](r)
		if err != nil {
			return Value{}, err
		}
		var ev uintptr
		var herr error
		if err := r.allowThreads(func() error { ev, herr = io.CreateEvent(manual != 0, initial != 0, name); return nil }); err != nil {
			return Value{}, err
		}
		if herr != nil {
			return Value{}, r.ovFail(herr)
		}
		return r.newUint64(uint64(ev))
	})
	for _, name := range []string{"SetEvent", "ResetEvent"} {
		modFn("_overlapped", name, func(r *Runtime, args []Value) (Value, error) {
			io, h, err := r.iocpHandleArg(args[0])
			if err != nil {
				return Value{}, err
			}
			call := io.SetEvent
			if name == "ResetEvent" {
				call = io.ResetEvent
			}
			var herr error
			if err := r.allowThreads(func() error { herr = call(h); return nil }); err != nil {
				return Value{}, err
			}
			if herr != nil {
				return Value{}, r.ovFail(herr)
			}
			return None, nil
		})
	}
	modFn("_overlapped", "ConnectPipe", func(r *Runtime, args []Value) (Value, error) {
		addr, err := r.ovWide(args[0], "ConnectPipe", "argument", false)
		if err != nil {
			return Value{}, err
		}
		pipes, err := winCap[hostos.WinPipes](r)
		if err != nil {
			return Value{}, err
		}
		const genericRW, openExisting, fileFlagOverlapped = 0x80000000 | 0x40000000, 3, 0x40000000
		var h uintptr
		var herr error
		if err := r.allowThreads(func() error {
			h, herr = pipes.CreateFile(*addr, genericRW, 0, openExisting, fileFlagOverlapped, 0)
			return nil
		}); err != nil {
			return Value{}, err
		}
		if herr != nil {
			return Value{}, r.ovFail(herr)
		}
		return r.newUint64(uint64(h))
	})
	modFn("_overlapped", "WSAConnect", func(r *Runtime, args []Value) (Value, error) {
		h, err := r.voidPtr(args[0])
		if err != nil {
			return Value{}, err
		}
		if !r.isTupleArg(args[1]) {
			return Value{}, raise("TypeError", "WSAConnect() argument 2 must be tuple, not %s", r.argTypeName(args[1]))
		}
		sa, err := r.ovParseAddress(args[1])
		if err != nil {
			return Value{}, err
		}
		n, err := r.netHost()
		if err != nil {
			return Value{}, err
		}
		var herr error
		if err := r.allowThreads(func() error { herr = n.Connect(int(h), sa); return nil }); err != nil {
			return Value{}, err
		}
		if herr != nil {
			return Value{}, r.ovFail(herr)
		}
		return None, nil
	})

	cls := iocpOverlappedCls
	ovNewParser := &clinicParser{"Overlapped", 0, []string{"event"}}
	ioKw(cls, "__new__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) == 0 {
			return Value{}, raise("TypeError", "Overlapped.__new__(): not enough arguments")
		}
		a, err := ovNewParser.unpack(args[1:], kwn, kwv, 0, 1)
		if err != nil {
			return Value{}, err
		}
		io, err := winCap[hostos.WinIOCP](r)
		if err != nil {
			return Value{}, err
		}
		ev := ^uintptr(0)
		if a[0].Kind != 0 {
			if ev, err = r.voidPtr(a[0]); err != nil {
				return Value{}, err
			}
		}
		if ev == ^uintptr(0) {
			var herr error
			if ev, herr = io.CreateEvent(true, false, nil); herr != nil {
				return Value{}, r.ovFail(herr)
			}
		}
		o := &iocpOverlapped{op: io.NewIOOverlapped(ev)}
		obj, err := r.ioNew(args[0], ioIOCPOverlapped, None, None)
		if err != nil {
			o.op.Close(false)
			return Value{}, err
		}
		r.holdHost(mem.Ref(obj.Payload), o)
		return obj, nil
	})
	ioDef(cls, "getresult", func(r *Runtime, args []Value) (Value, error) {
		o, st, a, err := r.ovSelf(args, "getresult", 0, 1)
		if err != nil {
			return Value{}, err
		}
		wait := 0
		if len(a) == 1 {
			if wait, err = r.clinicInt(a[0]); err != nil {
				return Value{}, err
			}
		}
		switch o.typ {
		case ovNone:
			return Value{}, raise("ValueError", "operation not yet attempted")
		case ovNotStarted:
			return Value{}, raise("ValueError", "operation failed to start")
		}
		var n uint32
		var herr error
		if err := r.allowThreads(func() error { n, herr = o.op.Result(wait != 0); return nil }); err != nil {
			return Value{}, err
		}
		code := winCode(herr)
		o.err = code
		switch {
		case code == winErrSuccess, code == winErrMoreData:
		case code == winErrBrokenPipe && (o.typ == ovRead || o.typ == ovReadInto || o.typ == ovReadFrom):
		case code == winErrBrokenPipe && o.typ == ovReadFromInto && r.ioField(st, ovfBytes).Kind != model.KNone:
		default:
			return Value{}, r.ovFail(herr)
		}
		switch o.typ {
		case ovRead:
			return r.ovReadBytes(o, st, n)
		case ovReadFrom:
			b, err := r.ovReadBytes(o, st, n)
			if err != nil {
				return Value{}, err
			}
			r.hold(b)
			addr, err := r.ovUnparseAddress(o.op.From())
			if err != nil {
				return Value{}, err
			}
			r.hold(addr)
			return r.newTuple([]Value{b, addr})
		case ovReadInto, ovReadFromInto:
			if err := r.ovCopyIn(o, st, n); err != nil {
				return Value{}, err
			}
			if o.typ == ovReadInto {
				return Int(int64(n)), nil
			}
			addr, err := r.ovUnparseAddress(o.op.From())
			if err != nil {
				return Value{}, err
			}
			r.hold(addr)
			t, err := r.newTuple([]Value{Int(int64(n)), addr})
			if err == nil {
				r.ioSetField(st, ovfBytes, t)
			}
			return t, err
		}
		return Int(int64(n)), nil
	})
	ioDef(cls, "cancel", func(r *Runtime, args []Value) (Value, error) {
		o, _, _, err := r.ovSelf(args, "cancel", 0, 0)
		if err != nil {
			return Value{}, err
		}
		if o.typ == ovNotStarted || o.typ == ovWaitNamedPipeAndConnect || o.op.Completed() {
			return None, nil
		}
		var herr error
		if err := r.allowThreads(func() error { herr = o.op.Cancel(); return nil }); err != nil {
			return Value{}, err
		}
		if herr != nil && winCode(herr) != winErrNotFound {
			return Value{}, r.ovFail(herr)
		}
		return None, nil
	})
	ioDef(cls, "ReadFile", func(r *Runtime, args []Value) (Value, error) {
		return r.ovStartRead(args, "ReadFile", ovRead)
	})
	ioDef(cls, "ReadFileInto", func(r *Runtime, args []Value) (Value, error) {
		return r.ovStartRead(args, "ReadFileInto", ovReadInto)
	})
	ioDef(cls, "WSARecv", func(r *Runtime, args []Value) (Value, error) {
		return r.ovStartRead(args, "WSARecv", ovRead)
	})
	ioDef(cls, "WSARecvInto", func(r *Runtime, args []Value) (Value, error) {
		return r.ovStartRead(args, "WSARecvInto", ovReadInto)
	})
	ioDef(cls, "WSARecvFrom", func(r *Runtime, args []Value) (Value, error) {
		return r.ovStartRead(args, "WSARecvFrom", ovReadFrom)
	})
	ioDef(cls, "WSARecvFromInto", func(r *Runtime, args []Value) (Value, error) {
		return r.ovStartRead(args, "WSARecvFromInto", ovReadFromInto)
	})
	ioDef(cls, "WriteFile", func(r *Runtime, args []Value) (Value, error) {
		return r.ovStartWrite(args, "WriteFile")
	})
	ioDef(cls, "WSASend", func(r *Runtime, args []Value) (Value, error) {
		return r.ovStartWrite(args, "WSASend")
	})
	ioDef(cls, "AcceptEx", func(r *Runtime, args []Value) (Value, error) {
		o, st, a, err := r.ovSelf(args, "AcceptEx", 2, 2)
		if err != nil {
			return Value{}, err
		}
		listen, err := r.voidPtr(a[0])
		if err != nil {
			return Value{}, err
		}
		accept, err := r.voidPtr(a[1])
		if err != nil {
			return Value{}, err
		}
		if err := ovUnattempted(o); err != nil {
			return Value{}, err
		}
		o.typ = ovAccept
		return r.ovStarted(o, st, func() error { return o.op.AcceptEx(listen, accept) }, false)
	})
	ioDef(cls, "ConnectEx", func(r *Runtime, args []Value) (Value, error) {
		o, st, a, err := r.ovSelf(args, "ConnectEx", 2, 2)
		if err != nil {
			return Value{}, err
		}
		h, err := r.voidPtr(a[0])
		if err != nil {
			return Value{}, err
		}
		if !r.isTupleArg(a[1]) {
			return Value{}, raise("TypeError", "ConnectEx() argument 2 must be tuple, not %s", r.argTypeName(a[1]))
		}
		if err := ovUnattempted(o); err != nil {
			return Value{}, err
		}
		sa, err := r.ovParseAddress(a[1])
		if err != nil {
			return Value{}, err
		}
		o.typ = ovConnect
		return r.ovStarted(o, st, func() error { return o.op.ConnectEx(h, sa) }, false)
	})
	ioDef(cls, "DisconnectEx", func(r *Runtime, args []Value) (Value, error) {
		o, st, a, err := r.ovSelf(args, "DisconnectEx", 2, 2)
		if err != nil {
			return Value{}, err
		}
		h, err := r.voidPtr(a[0])
		if err != nil {
			return Value{}, err
		}
		flags, err := r.clinicULong(a[1])
		if err != nil {
			return Value{}, err
		}
		if err := ovUnattempted(o); err != nil {
			return Value{}, err
		}
		o.typ = ovDisconnect
		return r.ovStarted(o, st, func() error { return o.op.DisconnectEx(h, uint32(flags)) }, false)
	})
	ioDef(cls, "TransmitFile", func(r *Runtime, args []Value) (Value, error) {
		o, st, a, err := r.ovSelf(args, "TransmitFile", 7, 7)
		if err != nil {
			return Value{}, err
		}
		sock, err := r.voidPtr(a[0])
		if err != nil {
			return Value{}, err
		}
		file, err := r.voidPtr(a[1])
		if err != nil {
			return Value{}, err
		}
		var dw [5]uint32
		for i := range dw {
			v, err := r.clinicULong(a[2+i])
			if err != nil {
				return Value{}, err
			}
			dw[i] = uint32(v)
		}
		if err := ovUnattempted(o); err != nil {
			return Value{}, err
		}
		o.typ = ovTransmitFile
		return r.ovStarted(o, st, func() error { return o.op.TransmitFile(sock, file, dw[0], dw[1], dw[2], dw[3], dw[4]) }, false)
	})
	ioDef(cls, "ConnectNamedPipe", func(r *Runtime, args []Value) (Value, error) {
		o, st, a, err := r.ovSelf(args, "ConnectNamedPipe", 1, 1)
		if err != nil {
			return Value{}, err
		}
		h, err := r.voidPtr(a[0])
		if err != nil {
			return Value{}, err
		}
		if err := ovUnattempted(o); err != nil {
			return Value{}, err
		}
		o.typ = ovConnectNamedPipe
		var herr error
		if err := r.allowThreads(func() error { herr = o.op.ConnectNamedPipe(h); return nil }); err != nil {
			return Value{}, err
		}
		o.err = winCode(herr)
		switch o.err {
		case winErrPipeConnected:
			o.op.MarkCompleted()
			return Bool(true), nil
		case winErrSuccess, winErrIOPending:
			return Bool(false), nil
		}
		o.clear(r, st)
		return Value{}, r.ovFail(herr)
	})
	ioDef(cls, "WSASendTo", func(r *Runtime, args []Value) (Value, error) {
		o, st, a, err := r.ovSelf(args, "WSASendTo", 4, 4)
		if err != nil {
			return Value{}, err
		}
		h, err := r.voidPtr(a[0])
		if err != nil {
			return Value{}, err
		}
		p, err := r.bufferMem(a[1])
		if err != nil {
			return Value{}, err
		}
		flags, err := r.clinicULong(a[2])
		if err != nil {
			return Value{}, err
		}
		if !r.isTupleArg(a[3]) {
			return Value{}, raise("TypeError", "WSASendTo() argument 4 must be tuple, not %s", r.argTypeName(a[3]))
		}
		sa, err := r.ovParseAddress(a[3])
		if err != nil {
			return Value{}, err
		}
		if err := ovUnattempted(o); err != nil {
			return Value{}, err
		}
		if err := ovBufferSize(len(p)); err != nil {
			return Value{}, err
		}
		o.unexport = r.bufferExport(a[1])
		r.ioSetField(st, ovfUser, a[1])
		o.typ = ovWriteTo
		p = r.ovWriteMem(o, p)
		return r.ovStarted(o, st, func() error { return o.op.WSASendTo(h, p, uint32(flags), sa) }, true)
	})

	spec("_overlapped").consts = func(r *Runtime) ([]moduleConst, error) {
		if _, err := r.importModule("_socket"); err != nil {
			return nil, err
		}
		io, err := winCap[hostos.WinIOCP](r)
		if err != nil {
			return nil, err
		}
		if err := io.LoadExtensions(); err != nil {
			return nil, r.ovFail(err)
		}
		doc, err := r.newStr("OVERLAPPED structure wrapper.")
		if err != nil {
			return nil, err
		}
		r.hold(doc)
		k, err := r.goClass("_overlapped", "Overlapped", typeValue(tyObject), ioMembers[iocpOverlappedCls], moduleConst{"__doc__", doc})
		if err != nil {
			return nil, err
		}
		r.hold(k)
		if err := r.addNativeAttrs(k, ioPropIDs[iocpOverlappedCls]); err != nil {
			return nil, err
		}
		r.forever(k)
		if r.hostClasses == nil {
			r.hostClasses = map[string]Value{}
		}
		r.hostClasses[iocpOverlappedCls] = k
		r.markFinal(k, iocpOverlappedCls)
		if err := r.markNative(k); err != nil {
			return nil, err
		}
		if err := r.markNoDict(k); err != nil {
			return nil, err
		}
		out := []moduleConst{{"Overlapped", k}}
		for _, c := range []struct {
			name string
			v    uint64
		}{
			{"ERROR_IO_PENDING", winErrIOPending}, {"ERROR_NETNAME_DELETED", 64}, {"ERROR_OPERATION_ABORTED", winErrOperationAborted},
			{"ERROR_SEM_TIMEOUT", 121}, {"ERROR_PIPE_BUSY", 231}, {"ERROR_PORT_UNREACHABLE", 1234}, {"INFINITE", 0xFFFFFFFF},
			{"INVALID_HANDLE_VALUE", winInvalidHandle}, {"NULL", 0}, {"SO_UPDATE_ACCEPT_CONTEXT", 0x700B},
			{"SO_UPDATE_CONNECT_CONTEXT", 0x7010}, {"TF_REUSE_SOCKET", 0x02},
		} {
			v, err := r.newUint64(c.v)
			if err != nil {
				return nil, err
			}
			r.hold(v)
			out = append(out, moduleConst{c.name, v})
		}
		return out, nil
	}
	ioMember(cls, "error", func(r *Runtime, self Value) (Value, error) {
		o, err := r.ovOf(self, "error")
		if err != nil {
			return Value{}, err
		}
		return Int(int64(o.err)), nil
	})
	ioMember(cls, "event", func(r *Runtime, self Value) (Value, error) {
		o, err := r.ovOf(self, "event")
		if err != nil {
			return Value{}, err
		}
		return r.newUint64(uint64(o.op.Event()))
	})
	ioProp(cls, "address", func(r *Runtime, self Value) (Value, error) {
		o, err := r.ovOf(self, "address")
		if err != nil {
			return Value{}, err
		}
		return r.newUint64(uint64(o.op.Address()))
	})
	ioProp(cls, "pending", func(r *Runtime, self Value) (Value, error) {
		o, err := r.ovOf(self, "pending")
		if err != nil {
			return Value{}, err
		}
		return Bool(!o.op.Completed() && o.typ != ovNotStarted), nil
	})
}

// iocpHandleArg is the host's WinIOCP and a HANDLE argument (PyLong_AsVoidPtr).
func (r *Runtime) iocpHandleArg(v Value) (hostos.WinIOCP, uintptr, error) {
	h, err := r.voidPtr(v)
	if err != nil {
		return nil, 0, err
	}
	io, err := winCap[hostos.WinIOCP](r)
	return io, h, err
}

// ovFail is SetFromWindowsErr: ConnectionRefusedError or ConnectionAbortedError for those codes,
// else the OSError the code maps to.
func (r *Runtime) ovFail(err error) error {
	code, ok := hostos.WinError(err)
	if !ok && err != nil {
		return r.osErr(err)
	}
	r.winLastError = code
	switch code {
	case winErrConnectionRefused:
		return r.winErrAs(typeIDs["ConnectionRefusedError"], code)
	case winErrConnectionAborted:
		return r.winErrAs(typeIDs["ConnectionAbortedError"], code)
	}
	return r.winErr(code)
}

// isWinSpace is iswspace of the ASCII characters FormatMessage ends its text with.
func isWinSpace(c byte) bool { return c == ' ' || c >= '\t' && c <= '\r' }

// ovWide is a Py_UNICODE argument (PyUnicode_AsWideCharString): a str without NUL, or None where
// noneOK, as nil.
func (r *Runtime) ovWide(v Value, fname, arg string, noneOK bool) (*string, error) {
	if v.Kind == model.KNone && noneOK {
		return nil, nil
	}
	s, ok := r.strValue(v)
	if !ok {
		want := "str"
		if noneOK {
			want = "str or None"
		}
		return nil, raise("TypeError", "%s() %s must be %s, not %s", fname, arg, want, r.argTypeName(v))
	}
	if containsNUL(s) {
		return nil, raise("ValueError", "embedded null character")
	}
	return &s, nil
}

// isTupleArg is PyTuple_Check.
func (r *Runtime) isTupleArg(v Value) bool { return r.unwrap(v).Kind == model.KTuple }

// ovParseAddress is parse_address: (host, port) of AF_INET, or (host, port, flowinfo, scope_id) of
// AF_INET6, the host a numeric string the system reads (WSAStringToAddressW).
func (r *Runtime) ovParseAddress(v Value) (hostos.Sockaddr, error) {
	items := r.tupleItems(r.unwrap(v))
	var host Value
	var port, flow, scope uint64
	family := winAFInet
	switch len(items) {
	case 2:
		if err := r.parseTuple(items, "UH", &host, &port); err != nil {
			return nil, err
		}
	case 4:
		if err := r.parseTuple(items, "UHkk;ConnectEx(): illegal address_as_bytes argument", &host, &port, &flow, &scope); err != nil {
			return nil, err
		}
		family = winAFInet6
	default:
		return nil, raise("ValueError", "illegal address_as_bytes argument")
	}
	s, _ := r.strValue(host)
	if containsNUL(s) {
		return nil, raise("ValueError", "embedded null character")
	}
	n, err := r.netHost()
	if err != nil {
		return nil, err
	}
	ws, ok := n.(hostos.WinSockets)
	if !ok {
		return nil, r.osErr(syscall.ENOSYS)
	}
	sa, err := ws.StringToAddress(s, family)
	if err != nil {
		return nil, r.ovFail(err)
	}
	switch a := sa.(type) {
	case *hostos.SockaddrInet4:
		a.Port = int(port)
	case *hostos.SockaddrInet6:
		a.Port, a.Flowinfo, a.ScopeID = int(port), uint32(flow), uint32(scope)
	}
	return sa, nil
}

// ovUnparseAddress is unparse_address: (host, port) of an AF_INET address, (host, port, flowinfo,
// scope_id) of an AF_INET6 one, the host as inet_ntop writes it.
func (r *Runtime) ovUnparseAddress(sa hostos.Sockaddr) (Value, error) {
	switch a := sa.(type) {
	case *hostos.SockaddrInet4:
		h, err := r.newStr(inetNtop(a.Addr[:]))
		if err != nil {
			return Value{}, err
		}
		r.hold(h)
		return r.newTuple([]Value{h, Int(int64(a.Port))})
	case *hostos.SockaddrInet6:
		h, err := r.newStr(inetNtop(a.Addr[:]))
		if err != nil {
			return Value{}, err
		}
		r.hold(h)
		return r.newTuple([]Value{h, Int(int64(a.Port)), Int(int64(a.Flowinfo)), Int(int64(a.ScopeID))})
	}
	return Value{}, raise("ValueError", "recvfrom returned unsupported address family")
}

// ovOf is the rest of Overlapped self, for its member or getset name.
func (r *Runtime) ovOf(self Value, name string) (*iocpOverlapped, error) {
	if _, k, ok := r.ioKind(self); ok && k == ioIOCPOverlapped {
		if o, ok := r.hostHeld[mem.Ref(self.Payload)].(*iocpOverlapped); ok {
			return o, nil
		}
	}
	return nil, raise("TypeError", "descriptor '%s' for '_overlapped.Overlapped' objects doesn't apply to a '%s' object", name, r.typeName(self))
}

// ovSelf is the rest and record of an Overlapped method's self and its lo to hi positional
// arguments (_PyArg_CheckPositional).
func (r *Runtime) ovSelf(args []Value, method string, lo, hi int) (*iocpOverlapped, mem.Ref, []Value, error) {
	if len(args) == 0 {
		return nil, 0, nil, raise("TypeError", "unbound method Overlapped.%s() needs an argument", method)
	}
	st, k, ok := r.ioKind(args[0])
	o, held := r.hostHeld[mem.Ref(args[0].Payload)].(*iocpOverlapped)
	if !ok || k != ioIOCPOverlapped || !held {
		return nil, 0, nil, raise("TypeError", "descriptor '%s' for '_overlapped.Overlapped' objects doesn't apply to a '%s' object", method, r.typeName(args[0]))
	}
	if n := len(args) - 1; n < lo || n > hi {
		if lo == 0 && hi == 0 {
			return nil, 0, nil, raise("TypeError", "%s() takes no arguments (%d given)", method, n)
		}
		return nil, 0, nil, checkPositional(method, n, lo, hi)
	}
	return o, st, args[1:], nil
}

func ovUnattempted(o *iocpOverlapped) error {
	if o.typ != ovNone {
		return raise("ValueError", "operation already attempted")
	}
	return nil
}

// ovBufferSize refuses a buffer a DWORD cannot count.
func ovBufferSize(n int) error {
	if uint64(n) > 0xFFFFFFFF {
		return raise("ValueError", "buffer too large")
	}
	return nil
}

// ovStarted ends the start of an operation: its error is self.error; ERROR_BROKEN_PIPE marks a read
// completed and raises; success, ERROR_MORE_DATA (for a read) and ERROR_IO_PENDING leave it running;
// another error lets the buffers go (or, where keep, only marks the operation not started) and
// raises.
func (r *Runtime) ovStarted(o *iocpOverlapped, st mem.Ref, start func() error, keep bool) (Value, error) {
	var herr error
	if err := r.allowThreads(func() error { herr = start(); return nil }); err != nil {
		return Value{}, err
	}
	o.err = winCode(herr)
	read := o.typ == ovRead || o.typ == ovReadInto || o.typ == ovReadFrom || o.typ == ovReadFromInto
	switch {
	case o.err == winErrBrokenPipe && read:
		o.op.MarkCompleted()
		return Value{}, r.ovFail(herr)
	case o.err == winErrSuccess, o.err == winErrIOPending, o.err == winErrMoreData && read:
		return None, nil
	}
	if keep {
		o.typ = ovNotStarted
	} else {
		o.clear(r, st)
	}
	return Value{}, r.ovFail(herr)
}

// ovStartRead starts a read: ReadFile and WSARecv into bytes of their own, the Into reads into the
// program's buffer, WSARecvFrom and WSARecvFromInto with the sender's address.
func (r *Runtime) ovStartRead(args []Value, method string, typ int) (Value, error) {
	lo, hi := 2, 2
	switch method {
	case "WSARecv", "WSARecvFrom":
		hi = 3
	case "WSARecvInto":
		lo, hi = 3, 3
	case "WSARecvFromInto":
		lo, hi = 3, 4
	}
	o, st, a, err := r.ovSelf(args, method, lo, hi)
	if err != nil {
		return Value{}, err
	}
	h, err := r.voidPtr(a[0])
	if err != nil {
		return Value{}, err
	}
	into := typ == ovReadInto || typ == ovReadFromInto
	var user Value
	var p []byte
	size := uint64(0)
	if into {
		user = a[1]
		if p, err = r.bufferMem(user); err != nil {
			return Value{}, err
		}
		size = uint64(len(p))
	} else if size, err = r.clinicULong(a[1]); err != nil {
		return Value{}, err
	}
	if typ == ovReadFromInto {
		if size, err = r.clinicULong(a[2]); err != nil {
			return Value{}, err
		}
	}
	flags := uint64(0)
	if fi := map[string]int{"WSARecv": 2, "WSARecvInto": 2, "WSARecvFrom": 2, "WSARecvFromInto": 3}[method]; fi > 0 && len(a) > fi {
		if flags, err = r.clinicULong(a[fi]); err != nil {
			return Value{}, err
		}
	}
	if err := ovUnattempted(o); err != nil {
		return Value{}, err
	}
	if !into {
		if int64(size) > int64(r.opts.MemCap) {
			return Value{}, raise("MemoryError", "")
		}
		o.buf = make([]byte, max(size, 1))[:size]
		p = o.buf
	} else {
		if err := ovBufferSize(len(p)); err != nil {
			return Value{}, err
		}
		o.unexport = r.bufferExport(user)
		r.ioSetField(st, ovfUser, user)
		p = p[:min(uint64(len(p)), size)]
		if !r.m.Fixed() || len(p) == 0 {
			o.buf, o.copy = make([]byte, max(len(p), 1))[:len(p)], true
			p = o.buf
		}
	}
	o.typ = typ
	var start func() error
	switch method {
	case "ReadFile", "ReadFileInto":
		start = func() error { return o.op.ReadFile(h, p) }
	case "WSARecv", "WSARecvInto":
		start = func() error { return o.op.WSARecv(h, p, uint32(flags)) }
	default:
		start = func() error { return o.op.WSARecvFrom(h, p, uint32(flags)) }
	}
	return r.ovStarted(o, st, start, typ == ovReadFrom || typ == ovReadFromInto)
}

// ovStartWrite starts WriteFile or WSASend from the program's buffer.
func (r *Runtime) ovStartWrite(args []Value, method string) (Value, error) {
	lo := 2
	if method == "WSASend" {
		lo = 3
	}
	o, st, a, err := r.ovSelf(args, method, lo, lo)
	if err != nil {
		return Value{}, err
	}
	h, err := r.voidPtr(a[0])
	if err != nil {
		return Value{}, err
	}
	p, err := r.bufferMem(a[1])
	if err != nil {
		return Value{}, err
	}
	flags := uint64(0)
	if method == "WSASend" {
		if flags, err = r.clinicULong(a[2]); err != nil {
			return Value{}, err
		}
	}
	if err := ovUnattempted(o); err != nil {
		return Value{}, err
	}
	if err := ovBufferSize(len(p)); err != nil {
		return Value{}, err
	}
	o.unexport = r.bufferExport(a[1])
	r.ioSetField(st, ovfUser, a[1])
	o.typ = ovWrite
	p = r.ovWriteMem(o, p)
	if method == "WriteFile" {
		return r.ovStarted(o, st, func() error { return o.op.WriteFile(h, p) }, false)
	}
	return r.ovStarted(o, st, func() error { return o.op.WSASend(h, p, uint32(flags)) }, false)
}

// ovWriteMem is what a write writes from: the program's buffer's own memory where the arena does
// not move, else a copy the operation keeps.
func (r *Runtime) ovWriteMem(o *iocpOverlapped, p []byte) []byte {
	if r.m.Fixed() && len(p) > 0 {
		return p
	}
	o.buf = append(make([]byte, 0, max(len(p), 1)), p...)
	return o.buf
}

// ovReadBytes is an allocating read's bytes, the first n of its buffer: the same object each time.
func (r *Runtime) ovReadBytes(o *iocpOverlapped, st mem.Ref, n uint32) (Value, error) {
	if b := r.ioField(st, ovfBytes); b.Kind == model.KBytes && len(r.m.StringBytes(mem.Ref(b.Payload))) == int(n) {
		return b, nil
	}
	b, err := r.newBytes(string(o.buf[:min(int(n), len(o.buf))]))
	if err != nil {
		return Value{}, err
	}
	r.ioSetField(st, ovfBytes, b)
	return b, nil
}

// ovCopyIn writes the bytes an Into read read into its copy into the program's buffer, once.
func (r *Runtime) ovCopyIn(o *iocpOverlapped, st mem.Ref, n uint32) error {
	if !o.copy {
		return nil
	}
	dst, err := r.bufferMem(r.ioField(st, ovfUser))
	if err != nil {
		return err
	}
	copy(dst, o.buf[:min(int(n), len(o.buf))])
	o.buf, o.copy = nil, false
	return nil
}

// bufferMem is the memory a Py_buffer of v (PyBUF_SIMPLE) points at, as it is now: a bytes or
// bytearray's own (an array's, a subclass instance's), or the span of a C-contiguous view.
func (r *Runtime) bufferMem(v Value) ([]byte, error) {
	u, err := r.bufferOf(v)
	if err != nil {
		return nil, err
	}
	if u.Kind == model.KMemView {
		if err := r.mvCheck(u); err != nil {
			return nil, err
		}
		ref := r.mvRef(u)
		item := int(r.intField(ref, mvItem))
		start := int(r.intField(ref, mvOff))
		offs := r.mvOffsets(u)
		for i, off := range offs {
			if off != start+i*item {
				return nil, raise("BufferError", "memoryview: underlying buffer is not C-contiguous")
			}
		}
		store := r.storeMem(r.mvStore(r.field(ref, mvObj)))
		end := start + len(offs)*item
		if start < 0 || end > len(store) {
			return nil, raise("IndexError", "index out of bounds on dimension 1")
		}
		return store[start:end:end], nil
	}
	u = r.unwrap(u)
	if !isBytesLike(u) {
		return nil, raise("TypeError", "a bytes-like object is required, not '%s'", r.typeName(v))
	}
	return r.storeMem(u), nil
}

// storeMem is the live memory of a bytes or bytearray.
func (r *Runtime) storeMem(u Value) []byte {
	if u.Kind == model.KByteArray {
		ab := r.baData(mem.Ref(u.Payload))
		if ab == 0 {
			return nil
		}
		n := int(r.m.ReadU32(ab, value.ABByteLenOff))
		return r.m.Body(ab)[value.ABDataOff : value.ABDataOff+n : value.ABDataOff+n]
	}
	return r.m.StringBytes(mem.Ref(u.Payload))
}

func init() { lazyInits = append(lazyInits, lazyInit50) }
