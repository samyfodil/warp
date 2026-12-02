package hostos

import (
	"errors"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procGetQueuedCompletionStatus   = kernel32.NewProc("GetQueuedCompletionStatus")
	procPostQueuedCompletionStatus  = kernel32.NewProc("PostQueuedCompletionStatus")
	procRegisterWaitForSingleObject = kernel32.NewProc("RegisterWaitForSingleObject")
	procUnregisterWait              = kernel32.NewProc("UnregisterWait")
	procUnregisterWaitEx            = kernel32.NewProc("UnregisterWaitEx")
	procWSAStringToAddressW         = ws2.NewProc("WSAStringToAddressW")
	procReadFile                    = kernel32.NewProc("ReadFile")
	procWriteFile                   = kernel32.NewProc("WriteFile")
)

// The Winsock extension calls, loaded once (LoadExtensions).
var wsaExt struct {
	once                                          sync.Once
	err                                           error
	acceptEx, connectEx, disconnectEx, transmitFn uintptr
}

func (realProc) LoadExtensions() error {
	wsaExt.once.Do(func() {
		if wsaExt.err = wsaStart(); wsaExt.err != nil {
			return
		}
		s, err := windows.Socket(winAFInet, windows.SOCK_STREAM, windows.IPPROTO_TCP)
		if err != nil {
			wsaExt.err = err
			return
		}
		defer windows.Closesocket(s)
		for _, f := range []struct {
			guid windows.GUID
			fn   *uintptr
		}{
			{windows.GUID{Data1: 0xb5367df1, Data2: 0xcbac, Data3: 0x11cf, Data4: [8]byte{0x95, 0xca, 0x00, 0x80, 0x5f, 0x48, 0xa1, 0x92}}, &wsaExt.acceptEx},
			{windows.GUID{Data1: 0x25a207b9, Data2: 0xddf3, Data3: 0x4660, Data4: [8]byte{0x8e, 0xe9, 0x76, 0xe5, 0x8c, 0x74, 0x06, 0x3e}}, &wsaExt.connectEx},
			{windows.GUID{Data1: 0x7fda2e11, Data2: 0x8630, Data3: 0x436f, Data4: [8]byte{0xa0, 0x31, 0xf5, 0x36, 0xa6, 0xee, 0xc1, 0x57}}, &wsaExt.disconnectEx},
			{windows.GUID{Data1: 0xb5367df0, Data2: 0xcbac, Data3: 0x11cf, Data4: [8]byte{0x95, 0xca, 0x00, 0x80, 0x5f, 0x48, 0xa1, 0x92}}, &wsaExt.transmitFn},
		} {
			var n uint32
			if err := windows.WSAIoctl(s, windows.SIO_GET_EXTENSION_FUNCTION_POINTER, (*byte)(unsafe.Pointer(&f.guid)), uint32(unsafe.Sizeof(f.guid)),
				(*byte)(unsafe.Pointer(f.fn)), uint32(unsafe.Sizeof(*f.fn)), &n, nil, 0); err != nil {
				wsaExt.err = err
				return
			}
		}
	})
	return wsaExt.err
}

func (realProc) CreateIoCompletionPort(h, port, key uintptr, concurrency uint32) (uintptr, error) {
	p, err := windows.CreateIoCompletionPort(windows.Handle(h), windows.Handle(port), key, concurrency)
	return uintptr(p), err
}

func (realProc) GetQueuedCompletionStatus(port uintptr, ms uint32) (uintptr, uint32, uintptr, error) {
	var n uint32
	var key, address uintptr
	r, _, err := procGetQueuedCompletionStatus.Call(port, uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&address)), uintptr(ms))
	if r != 0 {
		err = nil
	}
	return address, n, key, err
}

func (realProc) PostQueuedCompletionStatus(port uintptr, n uint32, key, address uintptr) error {
	if r, _, err := procPostQueuedCompletionStatus.Call(port, uintptr(n), key, address); r == 0 {
		return err
	}
	return nil
}

// A wait RegisterWaitWithQueue registered posts to its port from postToQueue, which the system's wait
// thread calls with the wait's number; the wait is gone from waitPosts once it has posted.
var (
	waitCallback = sync.OnceValue(func() uintptr { return windows.NewCallback(postToQueue) })
	waitPosts    sync.Map
	waitNext     atomic.Uintptr
)

type waitPost struct{ port, address uintptr }

func postToQueue(id, timedOut uintptr) uintptr {
	if p, ok := waitPosts.LoadAndDelete(id); ok {
		w := p.(waitPost)
		procPostQueuedCompletionStatus.Call(w.port, timedOut&0xff, 0, w.address)
	}
	return 0
}

func (realProc) RegisterWaitWithQueue(object, port, address uintptr, ms uint32) (uintptr, error) {
	const wtExecuteInWaitThread, wtExecuteOnlyOnce = 0x4, 0x8
	id := waitNext.Add(1)
	waitPosts.Store(id, waitPost{port, address})
	var wait uintptr
	r, _, err := procRegisterWaitForSingleObject.Call(uintptr(unsafe.Pointer(&wait)), object, waitCallback(), id, uintptr(ms), wtExecuteInWaitThread|wtExecuteOnlyOnce)
	if r == 0 {
		waitPosts.Delete(id)
		return 0, err
	}
	return wait, nil
}

func (realProc) UnregisterWait(h uintptr) error {
	if r, _, err := procUnregisterWait.Call(h); r == 0 {
		return err
	}
	return nil
}

func (realProc) UnregisterWaitEx(h, event uintptr) error {
	if r, _, err := procUnregisterWaitEx.Call(h, event); r == 0 {
		return err
	}
	return nil
}

func (realProc) CreateEvent(manual, initial bool, name *string) (uintptr, error) {
	n16, err := utf16PtrOrNil(name)
	if err != nil {
		return 0, err
	}
	var m, i uint32
	if manual {
		m = 1
	}
	if initial {
		i = 1
	}
	ev, err := windows.CreateEvent(nil, m, i, n16)
	return uintptr(ev), err
}

func (realProc) SetEvent(h uintptr) error { return windows.SetEvent(windows.Handle(h)) }

func (realProc) ResetEvent(h uintptr) error { return windows.ResetEvent(windows.Handle(h)) }

func (realProc) NewIOOverlapped(ev uintptr) IOOverlapped {
	ov := &ioOverlapped{}
	ov.o.HEvent = windows.Handle(ev)
	return ov
}

// ioOverlapped is an IOOverlapped. Go's collector does not move it, and the IOOverlapped its owner
// holds keeps it alive until Close; an operation that could not be stopped keeps it in stranded.
type ioOverlapped struct {
	o       windows.Overlapped
	h       windows.Handle
	buf     []byte
	qty     uint32
	flags   uint32
	from    windows.RawSockaddrAny
	fromLen int32
	accept  [2 * (28 + 16)]byte
}

var stranded struct {
	sync.Mutex
	ovs []*ioOverlapped
}

const statusPending = 0x103

func (ov *ioOverlapped) Address() uintptr { return uintptr(unsafe.Pointer(&ov.o)) }

func (ov *ioOverlapped) Event() uintptr { return uintptr(ov.o.HEvent) }

// ReadFile and WriteFile give the system p's address even when p is empty, as overlapped.c does.
func (ov *ioOverlapped) ReadFile(h uintptr, p []byte) error {
	ov.h, ov.buf = windows.Handle(h), p
	return fileCall(procReadFile, h, p, &ov.qty, &ov.o)
}

func fileCall(proc *windows.LazyProc, h uintptr, p []byte, n *uint32, o *windows.Overlapped) error {
	if r, _, err := proc.Call(h, uintptr(unsafe.Pointer(unsafe.SliceData(p))), uintptr(len(p)), uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(o))); r == 0 {
		return err
	}
	return nil
}

func (ov *ioOverlapped) WSARecv(h uintptr, p []byte, flags uint32) error {
	ov.h, ov.buf, ov.flags = windows.Handle(h), p, flags
	b := windows.WSABuf{Len: uint32(len(p)), Buf: unsafe.SliceData(p)}
	return windows.WSARecv(ov.h, &b, 1, &ov.qty, &ov.flags, &ov.o, nil)
}

// WSARecvFrom has room for a sockaddr_in6, as overlapped.c gives it.
func (ov *ioOverlapped) WSARecvFrom(h uintptr, p []byte, flags uint32) error {
	ov.h, ov.buf, ov.flags, ov.fromLen = windows.Handle(h), p, flags, 28
	b := windows.WSABuf{Len: uint32(len(p)), Buf: unsafe.SliceData(p)}
	return windows.WSARecvFrom(ov.h, &b, 1, &ov.qty, &ov.flags, &ov.from, &ov.fromLen, &ov.o, nil)
}

func (ov *ioOverlapped) WriteFile(h uintptr, p []byte) error {
	ov.h, ov.buf = windows.Handle(h), p
	return fileCall(procWriteFile, h, p, &ov.qty, &ov.o)
}

func (ov *ioOverlapped) WSASend(h uintptr, p []byte, flags uint32) error {
	ov.h, ov.buf = windows.Handle(h), p
	b := windows.WSABuf{Len: uint32(len(p)), Buf: unsafe.SliceData(p)}
	return windows.WSASend(ov.h, &b, 1, &ov.qty, flags, &ov.o, nil)
}

func (ov *ioOverlapped) WSASendTo(h uintptr, p []byte, flags uint32, to Sockaddr) error {
	ov.h, ov.buf = windows.Handle(h), p
	sa, err := encodeSockaddr(to)
	if err != nil {
		return err
	}
	var raw windows.RawSockaddrAny
	copy(unsafe.Slice((*byte)(unsafe.Pointer(&raw)), unsafe.Sizeof(raw)), sa)
	b := windows.WSABuf{Len: uint32(len(p)), Buf: unsafe.SliceData(p)}
	return windows.WSASendTo(ov.h, &b, 1, &ov.qty, flags, &raw, int32(len(sa)), &ov.o, nil)
}

// extCall is a Winsock extension call's error where it returned FALSE.
func extCall(fn uintptr, args ...uintptr) error {
	if fn == 0 {
		return syscall.Errno(windows.WSAEINVAL)
	}
	if r, _, err := syscall.SyscallN(fn, args...); r == 0 {
		return err
	}
	return nil
}

func (ov *ioOverlapped) AcceptEx(listen, accept uintptr) error {
	ov.h = windows.Handle(listen)
	const size = 28 + 16
	return extCall(wsaExt.acceptEx, listen, accept, uintptr(unsafe.Pointer(&ov.accept[0])), 0, size, size, uintptr(unsafe.Pointer(&ov.qty)), ov.Address())
}

func (ov *ioOverlapped) ConnectEx(h uintptr, to Sockaddr) error {
	ov.h = windows.Handle(h)
	sa, err := encodeSockaddr(to)
	if err != nil {
		return err
	}
	return extCall(wsaExt.connectEx, h, uintptr(unsafe.Pointer(&sa[0])), uintptr(len(sa)), 0, 0, 0, ov.Address())
}

func (ov *ioOverlapped) DisconnectEx(h uintptr, flags uint32) error {
	ov.h = windows.Handle(h)
	return extCall(wsaExt.disconnectEx, h, ov.Address(), uintptr(flags), 0)
}

func (ov *ioOverlapped) TransmitFile(sock, file uintptr, offset, offsetHigh, count, perSend, flags uint32) error {
	ov.h = windows.Handle(sock)
	ov.o.Offset, ov.o.OffsetHigh = offset, offsetHigh
	return extCall(wsaExt.transmitFn, sock, file, uintptr(count), uintptr(perSend), ov.Address(), 0, uintptr(flags))
}

func (ov *ioOverlapped) ConnectNamedPipe(h uintptr) error {
	ov.h = windows.Handle(h)
	return windows.ConnectNamedPipe(ov.h, &ov.o)
}

func (ov *ioOverlapped) Result(wait bool) (uint32, error) {
	var n uint32
	err := windows.GetOverlappedResult(ov.h, &ov.o, &n, wait)
	return n, err
}

func (ov *ioOverlapped) Completed() bool { return ov.o.Internal != statusPending }

func (ov *ioOverlapped) MarkCompleted() {
	ov.o.Internal = 0
	if ov.o.HEvent != 0 {
		windows.SetEvent(ov.o.HEvent)
	}
}

func (ov *ioOverlapped) Cancel() error { return windows.CancelIoEx(ov.h, &ov.o) }

func (ov *ioOverlapped) From() Sockaddr {
	return decodeSockaddr(unsafe.Slice((*byte)(unsafe.Pointer(&ov.from)), max(0, min(int(ov.fromLen), int(unsafe.Sizeof(ov.from))))))
}

func (ov *ioOverlapped) Close(started bool) error {
	var err error
	if started && !ov.Completed() {
		wait := windows.CancelIoEx(ov.h, &ov.o) == nil
		var n uint32
		err = windows.GetOverlappedResult(ov.h, &ov.o, &n, wait)
		if errors.Is(err, windows.ERROR_NOT_FOUND) || errors.Is(err, windows.ERROR_OPERATION_ABORTED) {
			err = nil
		}
		if !ov.Completed() {
			stranded.Lock()
			stranded.ovs = append(stranded.ovs, ov)
			stranded.Unlock()
		}
	}
	if ov.o.HEvent != 0 {
		windows.CloseHandle(ov.o.HEvent)
	}
	return err
}

func (winNet) StringToAddress(s string, family int) (Sockaddr, error) {
	if err := wsaStart(); err != nil {
		return nil, err
	}
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		return nil, err
	}
	var sa windows.RawSockaddrInet6
	n := int32(unsafe.Sizeof(sa))
	if err := sockFail(procWSAStringToAddressW.Call(uintptr(unsafe.Pointer(p)), uintptr(family), 0, uintptr(unsafe.Pointer(&sa)), uintptr(unsafe.Pointer(&n)))); err != nil {
		return nil, err
	}
	return decodeSockaddr(unsafe.Slice((*byte)(unsafe.Pointer(&sa)), n)), nil
}
