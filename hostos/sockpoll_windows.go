package hostos

import (
	"math"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A Windows host's SocketPoll is the AFD driver's poll, as wepoll and libuv's uv_poll wait: each
// armed socket has one IOCTL_AFD_POLL under way on a handle of \Device\Afd, and the poll's end
// reaches the set's completion port with the poll's IO_STATUS_BLOCK as its OVERLAPPED. A handle
// serves up to afdGroupSize polls: cancelling one looks through all of its handle's. A pipe of the
// host's (PipeStreams) posts a note to the port instead (pipestream_windows.go).

var (
	procNtDeviceIoControlFile       = ntdll.NewProc("NtDeviceIoControlFile")
	procGetQueuedCompletionStatusEx = kernel32.NewProc("GetQueuedCompletionStatusEx")
	procCancelIoEx                  = kernel32.NewProc("CancelIoEx")
)

const (
	ioctlAFDPoll       = 0x00012024
	sioBaseHandle      = 0x48000022
	sioBSPHandle       = 0x4800001b
	sioBSPHandleSelect = 0x4800001c
	sioBSPHandlePoll   = 0x4800001d
	afdGroupSize       = 32

	afdPollReceive          = 0x0001
	afdPollReceiveExpedited = 0x0002
	afdPollSend             = 0x0004
	afdPollDisconnect       = 0x0008
	afdPollAbort            = 0x0010
	afdPollLocalClose       = 0x0020
	afdPollAccept           = 0x0080
	afdPollConnectFail      = 0x0100
)

// afdPollInfo is AFD_POLL_INFO with one AFD_POLL_HANDLE_INFO.
type afdPollInfo struct {
	timeout   int64
	n         uint32
	exclusive uint32
	handle    uintptr
	events    uint32
	status    uint32
}

// overlappedEntry is OVERLAPPED_ENTRY.
type overlappedEntry struct {
	key, overlapped, internal uintptr
	n                         uint32
}

// afdGroup is a handle of \Device\Afd and how many polls are under way on it.
type afdGroup struct {
	h windows.Handle
	n int
}

// afdOp is one poll under way. The system writes its iosb and info until the poll ends, so the op
// stays in the set's ops until the port has given its completion back.
type afdOp struct {
	iosb   windows.IO_STATUS_BLOCK
	info   afdPollInfo
	group  *afdGroup
	sock   int
	base   windows.Handle
	events int16
	dead   bool // disarmed: its end reports nothing
}

type afdSet struct {
	mu      sync.Mutex
	port    windows.Handle
	groups  []*afdGroup
	armed   map[int]*afdOp
	ops     map[uintptr]*afdOp
	entries []overlappedEntry
	closed  bool
}

// strandedOps holds the polls a closed set could not see end, whose memory the system may still
// write.
var strandedOps struct {
	sync.Mutex
	ops []*afdOp
}

func (realProc) NewSocketPoll() (SocketPoll, error) {
	if err := wsaStart(); err != nil {
		return nil, err
	}
	port, err := windows.CreateIoCompletionPort(windows.InvalidHandle, 0, 0, 1)
	if err != nil {
		return nil, err
	}
	return &afdSet{port: port, armed: map[int]*afdOp{}, ops: map[uintptr]*afdOp{}, entries: make([]overlappedEntry, 128)}, nil
}

func (s *afdSet) group() (*afdGroup, error) {
	for _, g := range s.groups {
		if g.n < afdGroupSize {
			return g, nil
		}
	}
	name, err := windows.NewNTUnicodeString(`\Device\Afd\Warp`)
	if err != nil {
		return nil, err
	}
	oa := windows.OBJECT_ATTRIBUTES{Length: uint32(unsafe.Sizeof(windows.OBJECT_ATTRIBUTES{})), ObjectName: name}
	var h windows.Handle
	var iosb windows.IO_STATUS_BLOCK
	if err := windows.NtCreateFile(&h, windows.SYNCHRONIZE, &oa, &iosb, nil, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, windows.FILE_OPEN, 0, 0, 0); err != nil {
		if st, ok := err.(windows.NTStatus); ok {
			return nil, st.Errno()
		}
		return nil, err
	}
	if _, err := windows.CreateIoCompletionPort(h, s.port, 0, 0); err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	if err := windows.SetFileCompletionNotificationModes(h, windows.FILE_SKIP_SET_EVENT_ON_HANDLE); err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	g := &afdGroup{h: h}
	s.groups = append(s.groups, g)
	return g, nil
}

// baseSocket is the base service provider's socket under sock, which AFD polls. A layered provider
// may intercept SIO_BASE_HANDLE; the BSP ioctls then answer, and only an answer other than sock
// itself is the base.
func baseSocket(sock windows.Handle) (windows.Handle, error) {
	get := func(code uint32) (windows.Handle, error) {
		var base windows.Handle
		var n uint32
		err := windows.WSAIoctl(sock, code, nil, 0, (*byte)(unsafe.Pointer(&base)), uint32(unsafe.Sizeof(base)), &n, nil, 0)
		return base, err
	}
	base, err := get(sioBaseHandle)
	if err == nil {
		return base, nil
	}
	for _, code := range []uint32{sioBSPHandleSelect, sioBSPHandlePoll, sioBSPHandle} {
		if b, e := get(code); e == nil && b != sock {
			return b, nil
		}
	}
	return 0, err
}

// afdEvents is what a poll for events asks AFD for: always a close, an abort and a failed connect,
// which epoll reports whatever was asked.
func afdEvents(events int16) uint32 {
	e := uint32(afdPollLocalClose | afdPollAbort | afdPollConnectFail)
	if events&PollIn != 0 {
		e |= afdPollReceive | afdPollAccept | afdPollDisconnect
	}
	if events&PollPri != 0 {
		e |= afdPollReceiveExpedited
	}
	if events&PollOut != 0 {
		e |= afdPollSend
	}
	return e
}

// pollEvents is what epoll reports for the events AFD gave, as wepoll maps them: a failed connect
// is readable, writable and in error, as Linux reports it.
func pollEvents(e uint32) int16 {
	var rev int16
	if e&(afdPollReceive|afdPollAccept|afdPollDisconnect) != 0 {
		rev |= PollIn
	}
	if e&afdPollReceiveExpedited != 0 {
		rev |= PollPri
	}
	if e&afdPollSend != 0 {
		rev |= PollOut
	}
	if e&afdPollAbort != 0 {
		rev |= PollHup
	}
	if e&afdPollConnectFail != 0 {
		rev |= PollIn | PollOut | PollErr
	}
	return rev
}

func (s *afdSet) submit(op *afdOp) error {
	if op.group == nil {
		g, err := s.group()
		if err != nil {
			return err
		}
		op.group = g
		g.n++
	}
	op.info = afdPollInfo{timeout: math.MaxInt64, n: 1, handle: uintptr(op.base), events: afdEvents(op.events)}
	op.iosb.Status = windows.STATUS_PENDING
	addr := uintptr(unsafe.Pointer(&op.iosb))
	info, size := uintptr(unsafe.Pointer(&op.info)), unsafe.Sizeof(op.info)
	r, _, _ := procNtDeviceIoControlFile.Call(uintptr(op.group.h), 0, 0, addr, addr, ioctlAFDPoll, info, size, info, size)
	if st := windows.NTStatus(r); st != windows.STATUS_SUCCESS && st != windows.STATUS_PENDING {
		op.group.n--
		op.group = nil
		return st.Errno()
	}
	s.ops[addr] = op
	return nil
}

func (s *afdSet) cancel(op *afdOp) {
	op.dead = true
	delete(s.armed, op.sock)
	// ERROR_NOT_FOUND: the poll has ended already, and the port holds its end.
	procCancelIoEx.Call(uintptr(op.group.h), uintptr(unsafe.Pointer(&op.iosb)))
}

func (s *afdSet) Arm(sock int, events int16) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return syscall.Errno(windows.ERROR_INVALID_HANDLE)
	}
	if p := lookupPipe(sock); p != nil {
		return p.arm(s, events)
	}
	if op := s.armed[sock]; op != nil {
		if op.events == events {
			return nil
		}
		s.cancel(op)
	}
	base, err := baseSocket(windows.Handle(sock))
	if err != nil {
		return err
	}
	op := &afdOp{sock: sock, base: base, events: events}
	if err := s.submit(op); err != nil {
		return err
	}
	s.armed[sock] = op
	return nil
}

func (s *afdSet) Disarm(sock int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := lookupPipe(sock); p != nil {
		p.disarm(s)
		return
	}
	if op := s.armed[sock]; op != nil {
		s.cancel(op)
	}
}

func (s *afdSet) Wait(ready []PollFd, ms int) ([]PollFd, bool, error) {
	timeout := uint32(windows.INFINITE)
	if ms >= 0 {
		timeout = uint32(ms)
	}
	var n uint32
	r, _, err := procGetQueuedCompletionStatusEx.Call(uintptr(s.port), uintptr(unsafe.Pointer(&s.entries[0])), uintptr(len(s.entries)), uintptr(unsafe.Pointer(&n)), uintptr(timeout), 0)
	if r == 0 {
		if err == windows.WAIT_TIMEOUT {
			err = nil
		}
		return ready, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	woken := false
	for _, e := range s.entries[:n] {
		if e.overlapped == 0 {
			woken = true
			continue
		}
		op := s.ops[e.overlapped]
		if op == nil {
			if fd, rev, ok := takePipeNote(s, e.overlapped); ok && rev != 0 {
				ready = append(ready, PollFd{Fd: fd, Revents: rev})
			}
			continue
		}
		delete(s.ops, e.overlapped)
		op.group.n--
		op.group = nil
		if op.dead {
			continue
		}
		var rev int16
		switch st := op.iosb.Status; {
		case st == windows.STATUS_CANCELLED || st == windows.STATUS_SUCCESS && op.info.n < 1:
			// Not disarmed, and nothing to report: it waits on.
			if err := s.submit(op); err == nil {
				continue
			}
			rev = PollErr
		case st != windows.STATUS_SUCCESS:
			rev = PollErr
		case op.info.events&afdPollLocalClose != 0:
			if s.armed[op.sock] == op {
				delete(s.armed, op.sock)
			}
			continue
		default:
			rev = pollEvents(op.info.events) & (op.events | PollErr | PollHup)
		}
		if s.armed[op.sock] == op {
			delete(s.armed, op.sock)
		}
		ready = append(ready, PollFd{Fd: op.sock, Revents: rev})
	}
	return ready, woken, nil
}

func (s *afdSet) Wake() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	return windows.PostQueuedCompletionStatus(s.port, 0, 0, nil)
}

// Close cancels the polls under way and waits for their ends, after which the system no longer
// writes their memory.
func (s *afdSet) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	forgetSet(s)
	for _, g := range s.groups {
		procCancelIoEx.Call(uintptr(g.h), 0)
	}
	for len(s.ops) > 0 {
		var n uint32
		if r, _, _ := procGetQueuedCompletionStatusEx.Call(uintptr(s.port), uintptr(unsafe.Pointer(&s.entries[0])), uintptr(len(s.entries)), uintptr(unsafe.Pointer(&n)), 1000, 0); r == 0 {
			break
		}
		for _, e := range s.entries[:n] {
			delete(s.ops, e.overlapped)
		}
	}
	if len(s.ops) > 0 {
		strandedOps.Lock()
		for _, op := range s.ops {
			strandedOps.ops = append(strandedOps.ops, op)
		}
		strandedOps.Unlock()
	}
	for _, g := range s.groups {
		windows.CloseHandle(g.h)
	}
	return windows.CloseHandle(s.port)
}
