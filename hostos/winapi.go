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
