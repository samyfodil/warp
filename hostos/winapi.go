package hostos

import "strconv"

// A Windows host's kernel objects, which _winapi, msvcrt and _overlapped give a program as integer
// handles. A call's error is the system's (a WindowsError, or the syscall.Errno Go makes of one).

// WinHandles is a Windows host's handles and waits on them.
type WinHandles interface {
	CloseHandle(h uintptr) error
	DuplicateHandle(srcProc, src, dstProc uintptr, access uint32, inherit bool, options uint32) (uintptr, error)
	// CurrentProcess is GetCurrentProcess's pseudo handle.
	CurrentProcess() uintptr
	StdHandle(which uint32) (uintptr, error)
	FileType(h uintptr) (uint32, error)
	// WaitForObjects is WaitForMultipleObjects: WAIT_OBJECT_0 or WAIT_ABANDONED_0 plus an index,
	// or WAIT_TIMEOUT. Where wake is not nil and all is false, a value on wake ends the wait too,
	// with WAIT_OBJECT_0 plus len(hs).
	WaitForObjects(hs []uintptr, all bool, ms uint32, wake <-chan struct{}) (uint32, error)
	// NewFile is a File over handle h, which closing the File closes.
	NewFile(h uintptr) File
}

// WinProcesses is a Windows host's processes.
type WinProcesses interface {
	// CreateProcess is CreateProcessW: env nil inherits the host's environment, else it is the
	// child's whole one; a nil string is NULL.
	CreateProcess(app, cmdline *string, inherit bool, flags uint32, env []string, dir *string, si *StartupInfo) (ProcessInformation, error)
	OpenProcess(access uint32, inherit bool, pid uint32) (uintptr, error)
	TerminateProcessHandle(h uintptr, code uint32) error
	ExitCodeProcess(h uintptr) (uint32, error)
	// ModuleFileName is GetModuleFileNameW: 0 is the program's own executable.
	ModuleFileName(module uintptr) (string, error)
}

// StartupInfo is what CreateProcess takes of STARTUPINFOEXW. AttributeList gives it an attribute
// list, which has a PROC_THREAD_ATTRIBUTE_HANDLE_LIST where HandleList is not empty.
type StartupInfo struct {
	Flags                         uint32
	ShowWindow                    uint16
	StdInput, StdOutput, StdError uintptr
	AttributeList                 bool
	HandleList                    []uintptr
}

// ProcessInformation is PROCESS_INFORMATION.
type ProcessInformation struct {
	Process, Thread     uintptr
	ProcessID, ThreadID uint32
}

// WinPipes is a Windows host's pipes and files opened as handles, read and written whole calls at
// a time.
type WinPipes interface {
	CreatePipe(size uint32) (r, w uintptr, err error)
	CreateNamedPipe(name string, openMode, pipeMode, maxInstances, outSize, inSize, timeout uint32) (uintptr, error)
	ConnectNamedPipe(h uintptr) error
	WaitNamedPipe(name string, timeout uint32) error
	// SetNamedPipeHandleState leaves a nil setting as it is.
	SetNamedPipeHandleState(h uintptr, mode, maxCollection, timeout *uint32) error
	// PeekNamedPipe reads up to size bytes without taking them (none when size is 0), and says how
	// many the pipe holds and how many are left of the message.
	PeekNamedPipe(h uintptr, size int) (data []byte, avail, left uint32, err error)
	CreateFile(name string, access, share, creation, flags uint32, template uintptr) (uintptr, error)
	// ReadFile and WriteFile give the bytes moved with the error, ERROR_MORE_DATA's among them.
	ReadFile(h uintptr, p []byte) (uint32, error)
	WriteFile(h uintptr, p []byte) (uint32, error)
}

// WinOverlappedIO is a Windows host's overlapped I/O: an operation that runs while the program
// does other things, signalling its own manual-reset event when it ends. Start's error is the
// operation's at once, ERROR_IO_PENDING for one still running.
type WinOverlappedIO interface {
	ReadFileOverlapped(h uintptr, size int) (Overlapped, error)
	WriteFileOverlapped(h uintptr, p []byte) (Overlapped, error)
	// ConnectNamedPipeOverlapped's ERROR_PIPE_CONNECTED, a client there already, comes with the
	// event set.
	ConnectNamedPipeOverlapped(h uintptr) (Overlapped, error)
}

// Overlapped is one overlapped operation, its OVERLAPPED and buffer the host's until it ends.
type Overlapped interface {
	Event() uintptr
	// Result is GetOverlappedResult: the bytes moved, the operation's error (ERROR_IO_INCOMPLETE
	// while it runs and wait is false).
	Result(wait bool) (uint32, error)
	// Buffer is the bytes a read has read, of the n it moved.
	Buffer(n uint32) []byte
	// Cancel is CancelIoEx of the operation.
	Cancel() error
	// Close cancels an operation still running, waits for it to end, and closes its event.
	Close() error
}

// WinIOCP is a Windows host's I/O completion ports, its events and waits, and the overlapped
// operations _overlapped starts on handles and sockets. An OVERLAPPED is the host's, at an address
// that does not change while it lives: the address a port gives back, with the operation's bytes and
// key, when the operation ends. A port's packets carry an OVERLAPPED's address as the system does,
// an integer the program may give itself.
type WinIOCP interface {
	// LoadExtensions loads the Winsock extension calls (AcceptEx, ConnectEx, DisconnectEx,
	// TransmitFile) through a socket's SIO_GET_EXTENSION_FUNCTION_POINTER, as _overlapped does when
	// it is imported.
	LoadExtensions() error
	CreateIoCompletionPort(h, port, key uintptr, concurrency uint32) (uintptr, error)
	// GetQueuedCompletionStatus is the next packet of port, waiting up to ms: the address of its
	// OVERLAPPED (0 where the call gave none, WAIT_TIMEOUT's or a failure's), its bytes and key, and
	// the call's error, which for a packet is its operation's.
	GetQueuedCompletionStatus(port uintptr, ms uint32) (address uintptr, n uint32, key uintptr, err error)
	PostQueuedCompletionStatus(port uintptr, n uint32, key, address uintptr) error
	// RegisterWaitWithQueue posts address to port once object is signalled or ms passes (bytes 1
	// for the timeout, else 0), from a wait thread of the system's (RegisterWaitForSingleObject).
	RegisterWaitWithQueue(object, port, address uintptr, ms uint32) (uintptr, error)
	UnregisterWait(h uintptr) error
	UnregisterWaitEx(h, event uintptr) error
	CreateEvent(manual, initial bool, name *string) (uintptr, error)
	SetEvent(h uintptr) error
	ResetEvent(h uintptr) error
	// NewIOOverlapped is a zeroed OVERLAPPED whose event is ev, 0 for none.
	NewIOOverlapped(ev uintptr) IOOverlapped
}

// IOOverlapped is an OVERLAPPED of the host's and the one operation started with it. A start's
// error is the call's: nil, ERROR_IO_PENDING for an operation under way, or why it did not start. A
// read reads into p and a write writes from p, which is the operation's until it ends: memory that
// neither moves nor goes while the operation runs.
type IOOverlapped interface {
	Address() uintptr
	Event() uintptr
	ReadFile(h uintptr, p []byte) error
	WSARecv(h uintptr, p []byte, flags uint32) error
	WSARecvFrom(h uintptr, p []byte, flags uint32) error
	WriteFile(h uintptr, p []byte) error
	WSASend(h uintptr, p []byte, flags uint32) error
	WSASendTo(h uintptr, p []byte, flags uint32, to Sockaddr) error
	AcceptEx(listen, accept uintptr) error
	ConnectEx(h uintptr, to Sockaddr) error
	DisconnectEx(h uintptr, flags uint32) error
	TransmitFile(sock, file uintptr, offset, offsetHigh, count, perSend, flags uint32) error
	ConnectNamedPipe(h uintptr) error
	// Result is GetOverlappedResult: the bytes the operation moved and its error.
	Result(wait bool) (uint32, error)
	// Completed is HasOverlappedIoCompleted: the OVERLAPPED's status is not STATUS_PENDING.
	Completed() bool
	// MarkCompleted sets the status to success and sets the event, for an operation whose start
	// ended it.
	MarkCompleted()
	Cancel() error
	// From is the address WSARecvFrom's datagram came from.
	From() Sockaddr
	// Close is the end of the OVERLAPPED's owner: an operation started and still running is
	// cancelled and waited for, and the event closed. Its error is the wait's, other than a
	// cancelled or finished operation's.
	Close(started bool) error
}

// WinFileMapping is a Windows host's file mappings: shared memory a program names, and views of it
// in the host's address space.
type WinFileMapping interface {
	// CreateFileMapping's existed is a handle to a mapping the name already had
	// (ERROR_ALREADY_EXISTS).
	CreateFileMapping(file uintptr, protect, maxHigh, maxLow uint32, name *string) (h uintptr, existed bool, err error)
	OpenFileMapping(access uint32, inherit bool, name string) (uintptr, error)
	MapViewOfFile(h uintptr, access, offHigh, offLow uint32, size uintptr) (uintptr, error)
	// UnmapViewOfFile unmaps a view MapViewOfFile mapped, ERROR_INVALID_ADDRESS for any other
	// address.
	UnmapViewOfFile(addr uintptr) error
	VirtualQuerySize(addr uintptr) (uintptr, error)
}

// WinFiles is a Windows host's file system calls of its own.
type WinFiles interface {
	// CopyFile2 copies src's data, attributes and streams to dst.
	CopyFile2(src, dst string, flags uint32) error
	// CreateJunction makes dst a junction (a mount point) to the directory src.
	CreateJunction(src, dst string) error
	// DiskFreeSpace is GetDiskFreeSpaceExW of the directory dir: the bytes free to the caller, the
	// disk's bytes, and its bytes free.
	DiskFreeSpace(dir string) (avail, total, free uint64, err error)
}

// CodePages is a host's code pages: the ANSI one a program's narrow strings are in, the OEM one,
// and its console's input and output ones (0 without a console).
type CodePages interface {
	ACP() uint32
	OEMCP() uint32
	ConsoleCP() uint32
	ConsoleOutputCP() uint32
}

// WinLocales is a Windows host's locale information: GetLocaleInfoW of the user's default locale.
type WinLocales interface {
	UserLocaleInfo(lctype uint32) (string, error)
}

// WinSockets is a Windows host's socket calls beyond Net's, which its Net implements: closesocket,
// recv (which fails differently from recvfrom on a socket not connected), a socket made
// non-blocking (one Net did not make), a socket's description for process pid
// (WSADuplicateSocketW's WSAPROTOCOL_INFOW, ShareInfoSize bytes, the family, type and protocol of
// which ShareInfoKind reads) and the socket made from one, WSAIoctl with no output buffer (the count
// of bytes it returned), the address a numeric host string of a family names (WSAStringToAddressW),
// and the hostent lookups (gethostbyname, gethostbyaddr), whose error is WSAGetLastError's code.
type WinSockets interface {
	CloseSocket(h int) error
	Recv(h int, p []byte, flags int) (int, error)
	SetSocketNonblocking(h int) error
	ShareSocket(h int, pid uint32) ([]byte, error)
	SocketFromShare(info []byte) (int, error)
	ShareInfoSize() int
	ShareInfoKind(info []byte) (family, typ, proto int)
	SocketIoctl(h int, code uint32, in []byte) (uint32, error)
	StringToAddress(s string, family int) (Sockaddr, error)
	GetHostByName(name string) (Hostent, error)
	GetHostByAddr(addr []byte, family int) (Hostent, error)
}

// PipeStreams is a Windows host's named pipes as libuv's uv_pipe_t serves them: a server bound to a
// name accepts connections, and a client connects to one. The descriptors it gives out are streams
// (StreamIO), which a SocketPoll waits on as it does sockets; PollIn on a server is a connection to
// accept.
type PipeStreams interface {
	// PipeBind makes the first instance of the pipe named name, a server that keeps instances of
	// them waiting for clients once listening (libuv's default 4 when instances is not above 0):
	// EADDRINUSE when another server has the name, EACCES when it cannot be a pipe's.
	PipeBind(name string, instances int) (int, error)
	// PipeListen starts a bound server accepting connections.
	PipeListen(fd int) error
	// PipeAccept is a connection made to server fd, WSAEWOULDBLOCK while there is none.
	PipeAccept(fd int) (int, error)
	// PipeConnect connects to the server of the pipe named name.
	PipeConnect(name string) (int, error)
	// PipeOpen is a pipe over a duplicate of the pipe handle h, a standard stream's: ENOTSOCK when h
	// is no pipe.
	PipeOpen(h uintptr) (int, error)
	// PipeSetBlocking makes a write on the pipe complete before the call returns.
	PipeSetBlocking(fd int, blocking bool) error
	// PipeWriting is the bytes of the write pipe fd took that it still writes, which wait for its
	// reader; once none is under way, it takes the error the last one met. libuv completes a pipe's
	// write request only then. A descriptor that is no pipe's has none.
	PipeWriting(fd int) (int, error)
	// PipeChmod lets everyone read (readable) and write (writable) the pipe of server fd.
	PipeChmod(fd int, readable, writable bool) error
	// PipePeer is the process at the other end of pipe fd: the client's, or the server's for an end
	// the process opened as the client (libuv's uv__pipe_get_ipc_remote_pid).
	PipePeer(fd int) (uint32, error)
	// StdioPipe is a pipe for a child's stdio as libuv makes one (uv__create_stdio_pipe_pair): a
	// duplex named pipe whose server end is the parent's, a descriptor of these pipes, and whose
	// client end is a handle for the child, overlapped when asked, which the caller closes.
	StdioPipe(overlapped bool) (fd int, child uintptr, err error)
}

// SocketPoller is a Windows host's readiness of its sockets, waited on all at once as Linux's epoll
// waits (Poller's select takes the whole set each call).
type SocketPoller interface {
	NewSocketPoll() (SocketPoll, error)
}

// SocketPoll is a set of sockets armed one-shot: once Wait has reported one ready, it waits again
// only when armed again. Arm, Disarm, Wait and Close are one goroutine's; Wake is any goroutine's.
type SocketPoll interface {
	// Arm waits for sock to be ready for events (PollIn, PollPri, PollOut), and for an error or a
	// hangup, which Wait reports as PollErr and PollHup whatever was asked. Arming an armed socket
	// replaces what it waits for.
	Arm(sock int, events int16) error
	Disarm(sock int)
	// Wait appends the sockets that became ready, with poll(2)'s revents, waiting up to ms (-1: until
	// one is). A Wake ends it, or the next one, with woken true.
	Wait(ready []PollFd, ms int) (_ []PollFd, woken bool, err error)
	Wake() error
	Close() error
}

// Hostent is a struct hostent: the official name, the aliases, and the addresses, each of the
// entry's family.
type Hostent struct {
	Name    string
	Aliases []string
	Family  int
	Addrs   [][]byte
}

// WinStrings is a Windows host's string calls.
type WinStrings interface {
	LCMapStringEx(locale string, flags uint32, src string) (string, error)
	// CompareStringOrdinal is CSTR_LESS_THAN, CSTR_EQUAL or CSTR_GREATER_THAN.
	CompareStringOrdinal(a, b string, ignoreCase bool) (int, error)
}

// WinCRT is the C runtime of a Windows host: its console calls (conio), with the character they
// push back, and _heapmin. A call that fails gives the errno it set as a CRTErrno, 0 where it set
// none.
type WinCRT interface {
	Kbhit() int32
	Getch() int32
	Getwch() uint16
	Getche() int32
	Getwche() uint16
	Putch(c byte)
	Putwch(c uint16)
	Ungetch(c byte) error
	Ungetwch(c uint16) error
	HeapMin() error
}

// CRTErrno is a C runtime's errno.
type CRTErrno int

func (e CRTErrno) Error() string { return "C runtime errno " + strconv.Itoa(int(e)) }

// WinErrorMode is a Windows host process's error mode (GetErrorMode, SetErrorMode).
type WinErrorMode interface {
	ErrorMode() uint32
	SetErrorMode(mode uint32) uint32
}

// WinFileLocks is a Windows host's byte-range locks of a file's handle: exclusive, failing at once
// where another handle holds the range (LockFileEx with LOCKFILE_EXCLUSIVE_LOCK and
// LOCKFILE_FAIL_IMMEDIATELY), and their release (UnlockFileEx).
type WinFileLocks interface {
	LockFile(h uintptr, off uint64, n uint32) error
	UnlockFile(h uintptr, off uint64, n uint32) error
}

// WinClocks is a Windows host's clocks as CPython's time module reads them there: the performance
// counter (QueryPerformanceCounter, at QueryPerformanceFrequency's ticks a second), the
// milliseconds since boot (GetTickCount64), the time as nanoseconds since the Unix epoch
// (GetSystemTimeAsFileTime), and the period of the clock interrupt in 100-nanosecond units
// (GetSystemTimeAdjustment's time increment), the resolution of the last two.
type WinClocks interface {
	PerformanceCounter() (ticks, perSecond int64)
	TickCount() uint64
	SystemTime() int64
	ClockIncrement() (uint32, error)
}
