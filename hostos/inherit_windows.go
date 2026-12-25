package hostos

import (
	"encoding/binary"
	"io"
	"io/fs"
	"strconv"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The C runtime's descriptor flags in a child's descriptor table (STARTUPINFO's lpReserved2), as
// libuv writes them.
const (
	crtFOPEN   = 0x01
	crtFPIPE   = 0x08
	crtFAPPEND = 0x20
	crtFDEV    = 0x40
)

// crtMaxFds is libuv's limit on a child's descriptors (uv__stdio_create).
const crtMaxFds = 255

const handleSize = int(unsafe.Sizeof(uintptr(0)))

var procGetHandleInformation = kernel32.NewProc("GetHandleInformation")

// startupInfoEx is STARTUPINFOEXW with the C runtime's descriptor table (cbReserved2,
// lpReserved2) named, which x/sys/windows leaves blank.
type startupInfoEx struct {
	cb                                 uint32
	reserved, desktop, title           *uint16
	x, y, xSize, ySize, xCount, yCount uint32
	fillAttribute, flags               uint32
	showWindow, cbReserved2            uint16
	lpReserved2                        *byte
	stdInput, stdOutput, stdErr        windows.Handle
	attrs                              *windows.ProcThreadAttributeList
}

func (si *startupInfoEx) info() *windows.StartupInfo {
	return (*windows.StartupInfo)(unsafe.Pointer(si))
}

// crtTable is the descriptor table the process was started with: the handles a parent passed it
// beyond the standard three, by descriptor, as the C runtime reads lpReserved2 at start.
var crtTable = func() map[int]crtEntry {
	var si startupInfoEx
	if windows.GetStartupInfo(si.info()) != nil || si.lpReserved2 == nil {
		return nil
	}
	return parseCRT(unsafe.Slice(si.lpReserved2, si.cbReserved2))
}()

type crtEntry struct {
	h     windows.Handle
	flags byte
}

// parseCRT reads a descriptor table laid out as libuv's child_stdio_buffer: the count, a flags
// byte per descriptor, then a handle each, unaligned. Descriptors above 2 that are open with a
// handle are kept.
func parseCRT(b []byte) map[int]crtEntry {
	if len(b) < 4 {
		return nil
	}
	n := int(binary.LittleEndian.Uint32(b))
	if n < 0 || n > (len(b)-4)/(1+handleSize) {
		n = (len(b) - 4) / (1 + handleSize)
	}
	out := map[int]crtEntry{}
	for fd := 3; fd < n; fd++ {
		flags := b[4+fd]
		h := getHandle(b[4+n+fd*handleSize:])
		if flags&crtFOPEN == 0 || h == 0 || h == windows.InvalidHandle {
			continue
		}
		out[fd] = crtEntry{h: h, flags: flags}
	}
	return out
}

func getHandle(b []byte) windows.Handle {
	if handleSize == 8 {
		return windows.Handle(binary.LittleEndian.Uint64(b))
	}
	return windows.Handle(binary.LittleEndian.Uint32(b))
}

func putHandle(b []byte, h windows.Handle) {
	if handleSize == 8 {
		binary.LittleEndian.PutUint64(b, uint64(h))
	} else {
		binary.LittleEndian.PutUint32(b, uint32(h))
	}
}

// crtBuffer is the descriptor table for a child: libuv's child_stdio_buffer of the handles, a
// zero or invalid handle making a descriptor that is not open.
func crtBuffer(handles []windows.Handle) []byte {
	n := len(handles)
	b := make([]byte, 4+n+n*handleSize)
	binary.LittleEndian.PutUint32(b, uint32(n))
	for fd, h := range handles {
		if h == 0 || h == windows.InvalidHandle {
			h = windows.InvalidHandle
		} else {
			b[4+fd] = crtFlags(h)
		}
		putHandle(b[4+n+fd*handleSize:], h)
	}
	return b
}

// crtFlags are the flags libuv gives a handle it passes, by its type: a pipe, a device or a file.
func crtFlags(h windows.Handle) byte {
	t, _ := windows.GetFileType(h)
	switch t {
	case windows.FILE_TYPE_DISK:
		return crtFOPEN
	case windows.FILE_TYPE_PIPE:
		return crtFOPEN | crtFPIPE
	}
	return crtFOPEN | crtFDEV
}

// Inherited is the descriptors above 2 the process's parent passed it in its descriptor table
// that it still has, as the C runtime's: the handle as a File that reads and writes it with no
// completion port of its own, so a pipe may be opened on it (PipeOpen). A handle closed since, or
// whose value went to a handle of the process's own, is not: Go makes its handles not inherited.
func (realProc) Inherited() []InheritedFd {
	var out []InheritedFd
	for fd, e := range crtTable {
		var fl uint32
		if r, _, _ := procGetHandleInformation.Call(uintptr(e.h), uintptr(unsafe.Pointer(&fl))); r == 0 || fl&windows.HANDLE_FLAG_INHERIT == 0 {
			continue
		}
		out = append(out, InheritedFd{Fd: fd, File: newHandleFile(e.h, fd), Append: e.flags&crtFAPPEND != 0})
	}
	return out
}

// handleFile is a File over a handle the process was given: synchronous calls on a handle made
// for them, and on an overlapped one a call that waits on its own event, from the position the
// file keeps.
type handleFile struct {
	h          windows.Handle
	fd         int
	overlapped bool
	mu         sync.Mutex
	pos        int64
}

func newHandleFile(h windows.Handle, fd int) *handleFile {
	var iosb windows.IO_STATUS_BLOCK
	var mode uint32
	sync := windows.NtQueryInformationFile(h, &iosb, (*byte)(unsafe.Pointer(&mode)), 4, fileModeInformation) == nil &&
		mode&(fileSynchronousIOAlert|fileSynchronousIONonalert) != 0
	return &handleFile{h: h, fd: fd, overlapped: !sync}
}

func (f *handleFile) Name() string { return "fd " + strconv.Itoa(f.fd) }
func (f *handleFile) Fd() uintptr  { return uintptr(f.h) }

// io runs ReadFile or WriteFile at off (-1: where the file is), as the handle allows.
func (f *handleFile) io(write bool, b []byte, off int64) (int, error) {
	call := windows.ReadFile
	if write {
		call = windows.WriteFile
	}
	var n uint32
	if !f.overlapped && off < 0 {
		err := call(f.h, b, &n, nil)
		return int(n), err
	}
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(ev)
	at := off
	if at < 0 {
		at = f.pos
	}
	o := windows.Overlapped{HEvent: ev, Offset: uint32(at), OffsetHigh: uint32(at >> 32)}
	err = call(f.h, b, &n, &o)
	if err == windows.ERROR_IO_PENDING {
		err = windows.GetOverlappedResult(f.h, &o, &n, true)
	}
	if off < 0 {
		f.pos += int64(n)
	}
	return int(n), err
}

func (f *handleFile) Read(b []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(b) == 0 {
		return 0, nil
	}
	return readResult(f.io(false, b, -1))
}

func (f *handleFile) ReadAt(b []byte, off int64) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	read := 0
	for read < len(b) {
		n, err := readResult(f.io(false, b[read:], off+int64(read)))
		read += n
		if err != nil {
			return read, err
		}
	}
	return read, nil
}

// readResult is a read's end of file (a closed pipe's, or the file's) as io.EOF.
func readResult(n int, err error) (int, error) {
	if err == windows.ERROR_BROKEN_PIPE || err == windows.ERROR_HANDLE_EOF || err == nil && n == 0 {
		return n, io.EOF
	}
	return n, err
}

func (f *handleFile) Write(b []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.writeAll(b, -1)
}

func (f *handleFile) WriteAt(b []byte, off int64) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.writeAll(b, off)
}

func (f *handleFile) writeAll(b []byte, off int64) (int, error) {
	written := 0
	for written < len(b) {
		at := off
		if off >= 0 {
			at += int64(written)
		}
		n, err := f.io(true, b[written:], at)
		written += n
		if err != nil {
			return written, err
		}
	}
	return written, nil
}

func (f *handleFile) Seek(off int64, whence int) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.overlapped {
		return windows.Seek(f.h, off, whence)
	}
	switch whence {
	case io.SeekCurrent:
		off += f.pos
	case io.SeekEnd:
		st, err := f.Stat()
		if err != nil {
			return 0, err
		}
		off += st.Size()
	}
	if off < 0 {
		return 0, syscall.EINVAL
	}
	f.pos = off
	return off, nil
}

func (f *handleFile) Stat() (fs.FileInfo, error) { return realProc{}.StatHandle(uintptr(f.h)) }
func (f *handleFile) Sync() error                { return windows.FlushFileBuffers(f.h) }
func (f *handleFile) Truncate(size int64) error  { return windows.Ftruncate(f.h, size) }
func (f *handleFile) Close() error               { return windows.CloseHandle(f.h) }
func (f *handleFile) ReadDir(int) ([]fs.DirEntry, error) {
	return nil, &fs.PathError{Op: "readdir", Path: f.Name(), Err: syscall.ENOTDIR}
}
