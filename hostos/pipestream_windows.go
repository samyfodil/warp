package hostos

import (
	"io"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A Windows host's PipeStreams are overlapped named pipes, as libuv's uv_pipe_t uses them. Every
// pipe handle is on one completion port, which a goroutine of the host's waits on: a client
// connecting to a server instance (ConnectNamedPipe), data or the end arriving (a zero-byte
// ReadFile, as libuv waits for it) and a write that had to wait (WriteFile) each change what the
// pipe is ready for, and the SocketPoll the pipe is armed in hears of it as a note posted to its
// own port. Calls that complete at once post nothing (FILE_SKIP_COMPLETION_PORT_ON_SUCCESS).

const (
	// pipeInstances is libuv's default number of server instances waiting for a client.
	pipeInstances = 4
	// pipeEOFTimeout is libuv's eof_timeout: how long a pipe shut down waits for its reader to send
	// something before it closes.
	pipeEOFTimeout = 50 * time.Millisecond

	filePipeLocalInformation = 24
	fileAccessInformation    = 8
	fileModeInformation      = 16

	fileSynchronousIOAlert    = 0x10
	fileSynchronousIONonalert = 0x20
)

var procCancelSynchronousIo = kernel32.NewProc("CancelSynchronousIo")

// filePipeLocalInfo is FILE_PIPE_LOCAL_INFORMATION.
type filePipeLocalInfo struct {
	pipeType, configuration, maxInstances, curInstances, inboundQuota, readAvailable uint32
	outboundQuota, writeQuotaAvailable, state, end                                   uint32
}

type pipeOpKind int

const (
	pipeConnect pipeOpKind = iota // ConnectNamedPipe on a server instance
	pipePeek                      // a zero-byte ReadFile
	pipeWrite
	pipeExit // a child's end, which the goroutine waiting for it posts (WatchProcess)
)

// pipeOp is a call under way. The system writes its OVERLAPPED until the port gives it back, so
// pipes.ops holds it until then.
type pipeOp struct {
	o    windows.Overlapped
	kind pipeOpKind
	p    *pipeStream
	inst *pipeInstance
	zero [1]byte
	done chan struct{} // a write a blocking pipe waits for
}

type pipeInstance struct {
	h  windows.Handle
	op *pipeOp
}

// pipeServer is a bound pipe's instances: those waiting for a client, and those a client has
// connected to, which PipeAccept gives out.
type pipeServer struct {
	name      *uint16
	instances int
	pending   []*pipeInstance
	connected []windows.Handle
	listening bool
}

// pipeStream is a pipe descriptor: a connected end, or a server, whose descriptor is an event's
// handle so that it is no instance's.
type pipeStream struct {
	fd     int
	h      windows.Handle
	ev     windows.Handle // a stream's reads wait on it
	server *pipeServer

	peek, write *pipeOp
	wbuf        []byte
	werr, rerr  error
	readable    bool
	ended       bool
	closed      bool

	canRead  bool // the end was opened to read
	sync     bool // opened without FILE_FLAG_OVERLAPPED: calls block, and run on goroutines
	blocking bool // uv_stream_set_blocking: a write completes before the call returns

	peekThread windows.Handle // the thread a sync pipe's blocking read is on
	peekDone   chan struct{}
	shut       bool   // shut down (uv_shutdown)
	gone       bool   // its handle closed by the shutdown, the descriptor still open
	activity   uint64 // reads that took data, which an EOF timer waits for to stop
	eofTimer   *time.Timer

	set     *afdSet // where it is armed
	events  int16
	note    windows.Overlapped
	noteSet *afdSet // where its note is posted and not yet taken

	// A child's watch (WatchProcess), whose h is the child's handle: readable once the child has
	// ended. A close before the wait ended sets ev, and the goroutine waiting closes both.
	child, exited, waited bool
}

var pipes struct {
	sync.Mutex
	port  windows.Handle
	err   error
	once  sync.Once
	byFd  map[int]*pipeStream
	ops   map[uintptr]*pipeOp
	notes map[uintptr]*pipeStream
}

func pipePort() (windows.Handle, error) {
	pipes.once.Do(func() {
		pipes.port, pipes.err = windows.CreateIoCompletionPort(windows.InvalidHandle, 0, 0, 1)
		if pipes.err != nil {
			return
		}
		pipes.byFd = map[int]*pipeStream{}
		pipes.ops = map[uintptr]*pipeOp{}
		pipes.notes = map[uintptr]*pipeStream{}
		go pipeCompletions()
	})
	return pipes.port, pipes.err
}

// pipeCompletions takes the ends of the pipes' calls that had to wait.
func pipeCompletions() {
	entries := make([]overlappedEntry, 64)
	for {
		var n uint32
		r, _, _ := procGetQueuedCompletionStatusEx.Call(uintptr(pipes.port), uintptr(unsafe.Pointer(&entries[0])), uintptr(len(entries)), uintptr(unsafe.Pointer(&n)), uintptr(windows.INFINITE), 0)
		if r == 0 {
			continue
		}
		pipes.Lock()
		for _, e := range entries[:n] {
			op := pipes.ops[e.overlapped]
			if op == nil {
				continue
			}
			delete(pipes.ops, e.overlapped)
			op.ended()
		}
		pipes.Unlock()
	}
}

// opErr is the error a call that had to wait ended with, nil for success.
func opErr(o *windows.Overlapped) error {
	if st := windows.NTStatus(o.Internal); st != windows.STATUS_SUCCESS {
		return st.Errno()
	}
	return nil
}

func (op *pipeOp) ended() { op.finish(opErr(&op.o)) }

// finish is the end of op with err, with pipes held.
func (op *pipeOp) finish(err error) {
	p := op.p
	aborted := err == windows.ERROR_OPERATION_ABORTED
	switch op.kind {
	case pipePeek:
		p.peek = nil
		switch {
		case err == nil:
			p.readable = true
			p.activity++
		case err == windows.ERROR_BROKEN_PIPE:
			p.ended = true
		case !aborted:
			p.rerr = err
		}
	case pipeWrite:
		p.write, p.wbuf = nil, nil
		if err != nil && !aborted {
			p.werr = writeErr(err)
		}
		if op.done != nil {
			close(op.done)
		}
		if p.shut {
			p.finishShutdown()
		}
	case pipeExit:
		p.exited = true
	case pipeConnect:
		op.inst.op = nil
		if p.closed {
			return
		}
		if err == nil || err == windows.ERROR_PIPE_CONNECTED {
			p.server.connectedTo(op.inst)
		} else if !aborted {
			p.server.renew(op.inst)
			p.startConnects()
		}
	}
	p.ensure()
	p.notify()
}

// writeErr is libuv's error for a write to a pipe whose reader has gone.
func writeErr(err error) error {
	if err == windows.ERROR_BROKEN_PIPE || err == windows.ERROR_NO_DATA {
		return syscall.EPIPE
	}
	return err
}

func pipeAssociate(h windows.Handle) error {
	port, err := pipePort()
	if err != nil {
		return err
	}
	if _, err := windows.CreateIoCompletionPort(h, port, 0, 0); err != nil {
		return err
	}
	return windows.SetFileCompletionNotificationModes(h, windows.FILE_SKIP_COMPLETION_PORT_ON_SUCCESS|windows.FILE_SKIP_SET_EVENT_ON_HANDLE)
}

func createInstance(name *uint16, first bool) (windows.Handle, error) {
	mode := uint32(windows.PIPE_ACCESS_DUPLEX | windows.FILE_FLAG_OVERLAPPED | windows.WRITE_DAC)
	if first {
		mode |= windows.FILE_FLAG_FIRST_PIPE_INSTANCE
	}
	h, err := windows.CreateNamedPipe(name, mode, windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT,
		windows.PIPE_UNLIMITED_INSTANCES, 65536, 65536, 0, nil)
	if err != nil {
		return 0, err
	}
	if err := pipeAssociate(h); err != nil {
		windows.CloseHandle(h)
		return 0, err
	}
	return h, nil
}

func lookupPipe(fd int) *pipeStream {
	pipes.Lock()
	defer pipes.Unlock()
	return pipes.byFd[fd]
}

// newPipe registers p under its descriptor, with pipes held.
func newPipe(p *pipeStream) int {
	pipes.byFd[p.fd] = p
	return p.fd
}

func (winNet) PipeBind(name string, instances int) (int, error) {
	if instances < 1 {
		instances = pipeInstances
	}
	n, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	h, err := createInstance(n, true)
	switch err {
	case nil:
	case windows.ERROR_ACCESS_DENIED:
		return 0, syscall.EADDRINUSE
	case windows.ERROR_PATH_NOT_FOUND, windows.ERROR_INVALID_NAME:
		return 0, syscall.EACCES
	default:
		return 0, err
	}
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		windows.CloseHandle(h)
		return 0, err
	}
	pipes.Lock()
	defer pipes.Unlock()
	return newPipe(&pipeStream{fd: int(ev), h: ev, server: &pipeServer{name: n, instances: instances, pending: []*pipeInstance{{h: h}}}}), nil
}

// PipeListen is uv_pipe_listen: the server's instances wait for clients.
func (winNet) PipeListen(fd int) error {
	pipes.Lock()
	defer pipes.Unlock()
	p := pipes.byFd[fd]
	if p == nil || p.server == nil {
		return syscall.EINVAL
	}
	s := p.server
	if s.listening {
		return nil
	}
	s.listening = true
	for len(s.pending)+len(s.connected) < s.instances {
		h, err := createInstance(s.name, false)
		if err != nil {
			break
		}
		s.pending = append(s.pending, &pipeInstance{h: h})
	}
	p.startConnects()
	return nil
}

// startConnects waits for a client on each instance not waiting yet, with pipes held.
func (p *pipeStream) startConnects() {
	s := p.server
	retries := 0
	for i := 0; i < len(s.pending); i++ {
		inst := s.pending[i]
		if inst.op != nil {
			continue
		}
		op := &pipeOp{kind: pipeConnect, p: p, inst: inst}
		switch err := windows.ConnectNamedPipe(inst.h, &op.o); err {
		case nil, windows.ERROR_PIPE_CONNECTED:
			s.connectedTo(inst)
			i--
		case windows.ERROR_IO_PENDING:
			inst.op = op
			pipes.ops[uintptr(unsafe.Pointer(&op.o))] = op
		default:
			// ERROR_NO_DATA: a client came and went. The instance is made again, as libuv makes it,
			// and waits once more; one that keeps failing waits at the next call.
			retries++
			if !s.renew(inst) || retries <= s.instances {
				i--
			}
		}
	}
}

func (s *pipeServer) remove(inst *pipeInstance) {
	for i, x := range s.pending {
		if x == inst {
			s.pending = append(s.pending[:i], s.pending[i+1:]...)
			return
		}
	}
}

func (s *pipeServer) connectedTo(inst *pipeInstance) {
	s.remove(inst)
	s.connected = append(s.connected, inst.h)
}

// renew replaces a failed instance with a new one, false when none could be made.
func (s *pipeServer) renew(inst *pipeInstance) bool {
	windows.CloseHandle(inst.h)
	h, err := createInstance(s.name, false)
	if err != nil {
		s.remove(inst)
		return false
	}
	inst.h = h
	return true
}

func (winNet) PipeAccept(fd int) (int, error) {
	pipes.Lock()
	defer pipes.Unlock()
	p := pipes.byFd[fd]
	if p == nil || p.server == nil {
		return 0, syscall.EINVAL
	}
	s := p.server
	if len(s.connected) == 0 {
		return 0, syscall.Errno(wsaEWouldBlock)
	}
	h := s.connected[0]
	s.connected = s.connected[1:]
	if nh, err := createInstance(s.name, false); err == nil {
		s.pending = append(s.pending, &pipeInstance{h: nh})
		p.startConnects()
	}
	return newPipe(&pipeStream{fd: int(h), h: h, canRead: true}), nil
}

// PipeConnect is uv_pipe_connect's open_named_pipe: the pipe read and written, else only read, else
// only written, as the server's access allows. A server whose instances are all taken is waited for.
func (winNet) PipeConnect(name string) (int, error) {
	n, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	var canRead bool
	open := func() (windows.Handle, error) {
		var h windows.Handle
		var err error
		for _, access := range []uint32{windows.GENERIC_READ | windows.GENERIC_WRITE, windows.GENERIC_READ | windows.FILE_WRITE_ATTRIBUTES, windows.GENERIC_WRITE | windows.FILE_READ_ATTRIBUTES} {
			h, err = windows.CreateFile(n, access, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
			canRead = access&windows.GENERIC_READ != 0
			if err != windows.ERROR_ACCESS_DENIED {
				break
			}
		}
		return h, err
	}
	h, err := open()
	if err == windows.ERROR_PIPE_BUSY {
		if r, _, e := procWaitNamedPipeW.Call(uintptr(unsafe.Pointer(n)), 30000); r == 0 {
			return 0, e
		}
		h, err = open()
	}
	if err != nil {
		return 0, err
	}
	if err := pipeAssociate(h); err != nil {
		windows.CloseHandle(h)
		return 0, err
	}
	pipes.Lock()
	defer pipes.Unlock()
	return newPipe(&pipeStream{fd: int(h), h: h, canRead: canRead}), nil
}

// PipeOpen is uv_pipe_open: a pipe over a duplicate of the handle h (a standard stream's, so that
// closing the pipe never closes the stream's own). What the end allows, read and write, is the
// handle's access; a handle made without FILE_FLAG_OVERLAPPED is served by threads, as libuv does.
// ENOTSOCK when h is no pipe.
func (winNet) PipeOpen(h uintptr) (int, error) {
	if _, err := pipePort(); err != nil {
		return 0, err
	}
	cur := windows.CurrentProcess()
	var dup windows.Handle
	if err := windows.DuplicateHandle(cur, windows.Handle(h), cur, &dup, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
		return 0, err
	}
	fail := func(err error) (int, error) {
		windows.CloseHandle(dup)
		return 0, err
	}
	var iosb windows.IO_STATUS_BLOCK
	var access uint32
	if windows.NtQueryInformationFile(dup, &iosb, (*byte)(unsafe.Pointer(&access)), 4, fileAccessInformation) != nil {
		return fail(syscall.EINVAL)
	}
	mode := uint32(windows.PIPE_READMODE_BYTE | windows.PIPE_WAIT)
	if err := windows.SetNamedPipeHandleState(dup, &mode, nil, nil); err != nil {
		switch err {
		case windows.ERROR_ACCESS_DENIED:
			// A handle without write access cannot be set; it is fine when it waits already.
			var state uint32
			if err := windows.GetNamedPipeHandleState(dup, &state, nil, nil, nil, nil, 0); err != nil {
				return fail(err)
			}
			if state&windows.PIPE_NOWAIT != 0 {
				return fail(syscall.EACCES)
			}
		case windows.ERROR_INVALID_PARAMETER:
			return fail(syscall.ENOTSOCK)
		default:
			return fail(err)
		}
	}
	var fmode uint32
	if windows.NtQueryInformationFile(dup, &iosb, (*byte)(unsafe.Pointer(&fmode)), 4, fileModeInformation) != nil {
		return fail(syscall.EINVAL)
	}
	p := &pipeStream{fd: int(dup), h: dup, canRead: access&windows.FILE_READ_DATA != 0}
	if fmode&(fileSynchronousIOAlert|fileSynchronousIONonalert) != 0 {
		p.sync = true
	} else if err := pipeAssociate(dup); err != nil {
		return fail(err)
	}
	pipes.Lock()
	defer pipes.Unlock()
	return newPipe(p), nil
}

// PipeSetBlocking is uv_stream_set_blocking: a write on the pipe completes before the call returns.
func (winNet) PipeSetBlocking(fd int, blocking bool) error {
	pipes.Lock()
	defer pipes.Unlock()
	p := pipes.byFd[fd]
	if p == nil || p.server != nil || p.closed {
		return syscall.EINVAL
	}
	p.blocking = blocking
	return nil
}

func (winNet) PipeWriting(fd int) (int, error) {
	pipes.Lock()
	defer pipes.Unlock()
	p := pipes.byFd[fd]
	if p == nil || p.server != nil {
		return 0, nil
	}
	if p.write != nil {
		return len(p.wbuf), nil
	}
	err := p.werr
	p.werr = nil
	return 0, err
}

// ready is what p is ready for now, with pipes held.
func (p *pipeStream) ready() int16 {
	if p.child {
		if p.exited {
			return PollIn
		}
		return 0
	}
	if p.server != nil {
		if len(p.server.connected) > 0 {
			return PollIn
		}
		return 0
	}
	var rev int16
	if p.readable || p.ended || p.rerr != nil {
		rev |= PollIn
	}
	if p.write == nil {
		rev |= PollOut
	}
	if p.rerr != nil || p.werr != nil {
		rev |= PollErr
	}
	return rev
}

// ensure starts what p waits on for the events it is armed for, with pipes held.
func (p *pipeStream) ensure() {
	if p.closed || p.gone || p.server != nil || p.child || p.events&PollIn == 0 {
		return
	}
	if p.shut && p.write == nil && p.eofTimer == nil {
		p.startEOFTimer()
	}
	if p.readable || p.ended || p.rerr != nil || p.peek != nil {
		return
	}
	op := &pipeOp{kind: pipePeek, p: p}
	if p.sync {
		p.peek = op
		p.peekDone = make(chan struct{})
		go p.syncPeek(op, p.peekDone)
		return
	}
	var n uint32
	switch err := fileCall(procReadFile, uintptr(p.h), op.zero[:0], &n, &op.o); err {
	case nil:
		p.readable = true
	case windows.ERROR_IO_PENDING:
		p.peek = op
		pipes.ops[uintptr(unsafe.Pointer(&op.o))] = op
	case windows.ERROR_BROKEN_PIPE:
		p.ended = true
	default:
		p.rerr = err
	}
}

// syncPeek is libuv's uv_pipe_zero_readfile_thread_proc: a zero-byte ReadFile that blocks its
// thread until the pipe has data or its end, for a pipe whose calls cannot be overlapped.
// CancelSynchronousIo interrupts it (closePipe).
func (p *pipeStream) syncPeek(op *pipeOp, done chan struct{}) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var th windows.Handle
	cur := windows.CurrentProcess()
	err := windows.DuplicateHandle(cur, windows.CurrentThread(), cur, &th, 0, false, windows.DUPLICATE_SAME_ACCESS)
	pipes.Lock()
	switch {
	case err != nil:
	case p.closed:
		err = windows.ERROR_OPERATION_ABORTED
	default:
		p.peekThread = th
	}
	pipes.Unlock()
	if err == nil {
		var n uint32
		err = windows.ReadFile(p.h, nil, &n, nil)
	}
	pipes.Lock()
	p.peekThread = 0
	if th != 0 {
		windows.CloseHandle(th)
	}
	close(done)
	op.finish(err)
	pipes.Unlock()
}

// syncWrite is libuv's uv_pipe_writefile_thread_proc: the write of a pipe whose calls block.
func (p *pipeStream) syncWrite(op *pipeOp, buf []byte) {
	var n uint32
	err := windows.WriteFile(p.h, buf, &n, nil)
	pipes.Lock()
	op.finish(err)
	pipes.Unlock()
}

// watchChild is a descriptor that owns process handle h and is readable once the process has ended.
// The goroutine waiting on h posts the end to the pipes' port, behind the completions the end queued
// first, the breaks of the process's pipes, as libuv's wait posts a process's end to the loop's port.
func watchChild(h windows.Handle) (int, error) {
	if _, err := pipePort(); err != nil {
		return 0, err
	}
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	p := &pipeStream{fd: int(ev), h: h, ev: ev, child: true}
	pipes.Lock()
	fd := newPipe(p)
	pipes.Unlock()
	go p.waitExit()
	return fd, nil
}

func (p *pipeStream) waitExit() {
	windows.WaitForMultipleObjects([]windows.Handle{p.h, p.ev}, false, windows.INFINITE)
	pipes.Lock()
	defer pipes.Unlock()
	p.waited = true
	if p.closed {
		windows.CloseHandle(p.ev)
		windows.CloseHandle(p.h)
		return
	}
	op := &pipeOp{kind: pipeExit, p: p}
	pipes.ops[uintptr(unsafe.Pointer(&op.o))] = op
	if windows.PostQueuedCompletionStatus(pipes.port, 0, 0, &op.o) != nil {
		delete(pipes.ops, uintptr(unsafe.Pointer(&op.o)))
		op.finish(nil)
	}
}

// notify posts p's note to the set it is armed in when it is ready for what it waits on, with pipes
// held.
func (p *pipeStream) notify() {
	if p.closed || p.set == nil || p.events == 0 || p.noteSet != nil || p.ready()&(p.events|PollErr|PollHup) == 0 {
		return
	}
	if windows.PostQueuedCompletionStatus(p.set.port, 0, 0, &p.note) == nil {
		p.noteSet = p.set
		pipes.notes[uintptr(unsafe.Pointer(&p.note))] = p
	}
}

func (p *pipeStream) arm(s *afdSet, events int16) error {
	pipes.Lock()
	defer pipes.Unlock()
	if p.closed {
		return syscall.Errno(windows.ERROR_INVALID_HANDLE)
	}
	p.set, p.events = s, events
	p.ensure()
	p.notify()
	return nil
}

func (p *pipeStream) disarm(s *afdSet) {
	pipes.Lock()
	defer pipes.Unlock()
	if p.set == s {
		p.events = 0
	}
}

// takePipeNote is the readiness a note s's port gave back reports, false for an address that is no
// pipe's note. A pipe reported is disarmed.
func takePipeNote(s *afdSet, addr uintptr) (int, int16, bool) {
	pipes.Lock()
	defer pipes.Unlock()
	p := pipes.notes[addr]
	if p == nil || p.noteSet != s {
		return 0, 0, false
	}
	delete(pipes.notes, addr)
	p.noteSet = nil
	if p.closed || p.set != s || p.events == 0 {
		return p.fd, 0, true
	}
	p.ensure()
	rev := p.ready() & (p.events | PollErr | PollHup)
	if rev != 0 {
		p.events = 0
	}
	return p.fd, rev, true
}

// forgetSet drops what a closing set had of the pipes: their arming and their notes in its port.
func forgetSet(s *afdSet) {
	pipes.Lock()
	defer pipes.Unlock()
	for addr, p := range pipes.notes {
		if p.noteSet == s {
			delete(pipes.notes, addr)
			p.noteSet = nil
		}
	}
	for _, p := range pipes.byFd {
		if p.set == s {
			p.set, p.events = nil, 0
		}
	}
}

func (p *pipeStream) read(b []byte) (int, error) {
	pipes.Lock()
	defer pipes.Unlock()
	if p.closed || p.server != nil {
		return 0, syscall.Errno(windows.ERROR_INVALID_HANDLE)
	}
	if err := p.rerr; err != nil {
		p.rerr = nil
		return 0, err
	}
	if p.gone {
		return 0, io.EOF
	}
	if p.sync && p.peek != nil {
		// The thread waiting for data holds the handle: a peek would wait for it too.
		return 0, syscall.Errno(wsaEWouldBlock)
	}
	var avail uint32
	if r, _, err := procPeekNamedPipe.Call(uintptr(p.h), 0, 0, 0, uintptr(unsafe.Pointer(&avail)), 0); r == 0 {
		if err == windows.ERROR_BROKEN_PIPE || err == windows.ERROR_PIPE_NOT_CONNECTED {
			p.ended, p.readable = true, false
			return 0, io.EOF
		}
		return 0, err
	}
	if avail == 0 {
		p.readable = false
		if p.ended {
			return 0, io.EOF
		}
		return 0, syscall.Errno(wsaEWouldBlock)
	}
	if len(b) == 0 {
		return 0, nil
	}
	if uint32(len(b)) > avail {
		b = b[:avail]
	}
	if p.ev == 0 {
		ev, err := windows.CreateEvent(nil, 1, 0, nil)
		if err != nil {
			return 0, err
		}
		p.ev = ev
	}
	// The event's low bit keeps the read's end off the port, as the data it reads is there already.
	o := windows.Overlapped{HEvent: p.ev | 1}
	var n uint32
	err := windows.ReadFile(p.h, b, &n, &o)
	if err == windows.ERROR_IO_PENDING {
		err = windows.GetOverlappedResult(p.h, &o, &n, true)
	}
	if err != nil {
		return 0, err
	}
	if n >= avail {
		p.readable = false
	}
	p.activity++
	return int(n), nil
}

// writeTo is uv_write on a pipe: a write the pipe cannot take at once goes on, and the next waits
// for it (WSAEWOULDBLOCK, then PollOut); PipeWriting tells when it is done. An error the write met
// that PipeWriting did not take is the next write's.
func (p *pipeStream) writeTo(b []byte) (int, error) {
	pipes.Lock()
	defer pipes.Unlock()
	for {
		if p.closed || p.server != nil {
			return 0, syscall.Errno(windows.ERROR_INVALID_HANDLE)
		}
		if err := p.werr; err != nil {
			p.werr = nil
			return 0, err
		}
		if p.shut || p.gone {
			return 0, syscall.EPIPE
		}
		if p.write == nil {
			break
		}
		if !p.blocking {
			return 0, syscall.Errno(wsaEWouldBlock)
		}
		// A blocking write never fails for the one under way (libuv calls WriteFile at once): it
		// waits for it, which keeps the bytes in order.
		w := p.write
		if w.done == nil {
			w.done = make(chan struct{})
		}
		pipes.Unlock()
		<-w.done
		pipes.Lock()
	}
	if len(b) == 0 {
		return 0, nil
	}
	op := &pipeOp{kind: pipeWrite, p: p}
	buf := append([]byte(nil), b...)
	if p.sync {
		p.write, p.wbuf = op, buf
		go p.syncWrite(op, buf)
	} else {
		switch err := windows.WriteFile(p.h, buf, nil, &op.o); err {
		case nil:
		case windows.ERROR_IO_PENDING:
			p.write, p.wbuf = op, buf
			pipes.ops[uintptr(unsafe.Pointer(&op.o))] = op
		default:
			return 0, writeErr(err)
		}
	}
	if p.blocking && p.write == op {
		op.done = make(chan struct{})
		pipes.Unlock()
		<-op.done
		pipes.Lock()
		if err := p.werr; err != nil {
			p.werr = nil
			return 0, err
		}
	}
	return len(b), nil
}

// close closes p's handles. Calls under way end cancelled, and pipes.ops keeps them until then.
func (p *pipeStream) close() error {
	pipes.Lock()
	defer pipes.Unlock()
	if p.closed {
		return syscall.Errno(windows.ERROR_INVALID_HANDLE)
	}
	p.closed = true
	p.set, p.events = nil, 0
	delete(pipes.byFd, p.fd)
	if p.child {
		if !p.waited {
			return windows.SetEvent(p.ev)
		}
		windows.CloseHandle(p.ev)
		return windows.CloseHandle(p.h)
	}
	if s := p.server; s != nil {
		for _, inst := range s.pending {
			windows.CloseHandle(inst.h)
		}
		for _, h := range s.connected {
			windows.CloseHandle(h)
		}
		s.pending, s.connected = nil, nil
	}
	if p.eofTimer != nil {
		p.eofTimer.Stop()
	}
	if p.ev != 0 {
		windows.CloseHandle(p.ev)
	}
	if p.gone {
		return nil
	}
	if p.sync && (p.peek != nil || p.write != nil) {
		var done chan struct{}
		if p.peek != nil {
			done = p.peekDone
		}
		go p.closeSync(done)
		return nil
	}
	return windows.CloseHandle(p.h)
}

// closeSync closes the handle of a pipe whose calls block once its blocking read is interrupted, as
// libuv's uv__pipe_interrupt_read does; the thread may not have reached the read yet, so the
// cancellation is repeated.
func (p *pipeStream) closeSync(done chan struct{}) {
	if done != nil {
		tick := time.NewTicker(time.Millisecond)
		defer tick.Stop()
		for waiting := true; waiting; {
			select {
			case <-done:
				waiting = false
			case <-tick.C:
				pipes.Lock()
				if p.peekThread != 0 {
					procCancelSynchronousIo.Call(uintptr(p.peekThread))
				}
				pipes.Unlock()
			}
		}
	}
	windows.CloseHandle(p.h)
}

// shutdown is uv_shutdown on a pipe. Once the writes it took are written and read, an end that
// cannot read closes, which its reader sees as the end; one that reads closes once the other end
// has sent nothing for pipeEOFTimeout while it reads, as libuv's EOF timer closes it.
func (p *pipeStream) shutdown() error {
	pipes.Lock()
	defer pipes.Unlock()
	if p.closed || p.server != nil {
		return syscall.Errno(windows.ERROR_INVALID_HANDLE)
	}
	if p.shut || p.gone {
		return syscall.ENOTCONN
	}
	p.shut = true
	if p.write == nil {
		p.finishShutdown()
	}
	return nil
}

// finishShutdown goes on with a shutdown whose writes are done, with pipes held.
func (p *pipeStream) finishShutdown() {
	if p.closed || p.gone {
		return
	}
	if !p.canRead {
		p.closeWhenRead()
		return
	}
	p.ensure()
}

// closeWhenRead closes the handle once the reader has read all that was written to it, with pipes
// held.
func (p *pipeStream) closeWhenRead() {
	var info filePipeLocalInfo
	var iosb windows.IO_STATUS_BLOCK
	err := windows.NtQueryInformationFile(p.h, &iosb, (*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), filePipeLocalInformation)
	if err == nil && info.writeQuotaAvailable != info.outboundQuota {
		p.eofTimer = time.AfterFunc(pipeEOFTimeout, func() {
			pipes.Lock()
			defer pipes.Unlock()
			p.eofTimer = nil
			if !p.closed && !p.gone {
				p.closeWhenRead()
			}
		})
		return
	}
	p.goAway()
}

func (p *pipeStream) startEOFTimer() {
	seen := p.activity
	p.eofTimer = time.AfterFunc(pipeEOFTimeout, func() {
		pipes.Lock()
		defer pipes.Unlock()
		p.eofTimer = nil
		if p.closed || p.gone {
			return
		}
		if p.activity != seen || p.readable || p.events&PollIn == 0 {
			// The other end sent something, or nothing reads: the timer starts again when the pipe
			// is armed to read.
			p.ensure()
			return
		}
		p.closeWhenRead()
	})
}

// goAway closes the handle of a pipe shut down; its descriptor reads the end, with pipes held.
func (p *pipeStream) goAway() {
	windows.CloseHandle(p.h)
	p.gone, p.ended, p.readable = true, true, false
	p.notify()
}

// PipeChmod is uv_pipe_chmod: everyone may read (readable) and write (writable) the pipe of server
// fd, an entry for the world in the DACL its instances share.
func (winNet) PipeChmod(fd int, readable, writable bool) error {
	pipes.Lock()
	defer pipes.Unlock()
	p := pipes.byFd[fd]
	if p == nil || p.server == nil {
		return syscall.EBADF
	}
	var h windows.Handle
	switch s := p.server; {
	case len(s.pending) > 0:
		h = s.pending[0].h
	case len(s.connected) > 0:
		h = s.connected[0]
	default:
		return syscall.EBADF
	}
	everyone, err := windows.CreateWellKnownSid(windows.WinWorldSid)
	if err != nil {
		return err
	}
	sd, err := windows.GetSecurityInfo(h, windows.SE_KERNEL_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	old, _, err := sd.DACL()
	if err != nil {
		return err
	}
	access := windows.ACCESS_MASK(windows.SYNCHRONIZE)
	if readable {
		access |= windows.GENERIC_READ | windows.FILE_WRITE_ATTRIBUTES
	}
	if writable {
		access |= windows.GENERIC_WRITE | windows.FILE_READ_ATTRIBUTES
	}
	dacl, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{
		AccessPermissions: access,
		AccessMode:        windows.SET_ACCESS,
		Inheritance:       windows.NO_INHERITANCE,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  windows.TRUSTEE_IS_WELL_KNOWN_GROUP,
			TrusteeValue: windows.TrusteeValueFromSID(everyone),
		},
	}}, old)
	if err != nil {
		return err
	}
	return windows.SetSecurityInfo(h, windows.SE_KERNEL_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
}

// PipePeer is uv__pipe_get_ipc_remote_pid: the client's process, or the server's where the client
// is this process.
func (winNet) PipePeer(fd int) (uint32, error) {
	p := lookupPipe(fd)
	if p == nil || p.server != nil {
		return 0, syscall.EBADF
	}
	var pid uint32
	if err := windows.GetNamedPipeClientProcessId(p.h, &pid); err != nil {
		return 0, err
	}
	if pid == windows.GetCurrentProcessId() {
		if err := windows.GetNamedPipeServerProcessId(p.h, &pid); err != nil {
			return 0, err
		}
	}
	return pid, nil
}

var stdioPipeSeq atomic.Uint64

// StdioPipe is uv__create_stdio_pipe_pair: the one instance of a pipe of a name in libuv's form
// (\\?\pipe\uv\<n>-<pid>, the next n when one is taken), duplex as node asks for every stdio pipe,
// and the child's end connected to it, which the connect leaves the server's connected too.
func (winNet) StdioPipe(overlapped bool) (int, uintptr, error) {
	if _, err := pipePort(); err != nil {
		return 0, 0, err
	}
	var server windows.Handle
	var name *uint16
	for {
		var err error
		name, err = syscall.UTF16PtrFromString(`\\?\pipe\uv\` + strconv.FormatUint(stdioPipeSeq.Add(1), 10) + "-" +
			strconv.FormatUint(uint64(windows.GetCurrentProcessId()), 10))
		if err != nil {
			return 0, 0, err
		}
		server, err = windows.CreateNamedPipe(name, windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_OVERLAPPED|windows.WRITE_DAC|windows.FILE_FLAG_FIRST_PIPE_INSTANCE,
			windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT, 1, 65536, 65536, 0, nil)
		if err == nil {
			break
		}
		if err != windows.ERROR_PIPE_BUSY && err != windows.ERROR_ACCESS_DENIED {
			return 0, 0, err
		}
	}
	var flags uint32
	if overlapped {
		flags = windows.FILE_FLAG_OVERLAPPED
	}
	child, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE|windows.WRITE_DAC, 0, nil, windows.OPEN_EXISTING, flags, 0)
	if err != nil {
		windows.CloseHandle(server)
		return 0, 0, err
	}
	if err := pipeAssociate(server); err != nil {
		windows.CloseHandle(server)
		windows.CloseHandle(child)
		return 0, 0, err
	}
	pipes.Lock()
	defer pipes.Unlock()
	return newPipe(&pipeStream{fd: int(server), h: server, canRead: true}), uintptr(child), nil
}
