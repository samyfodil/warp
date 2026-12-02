package hostos

import (
	"encoding/binary"
	"errors"
	"os"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The real host's Windows kernel objects.

var (
	procWaitNamedPipeW     = kernel32.NewProc("WaitNamedPipeW")
	procPeekNamedPipe      = kernel32.NewProc("PeekNamedPipe")
	procCreateFileMapping  = kernel32.NewProc("CreateFileMappingW")
	procOpenFileMappingW   = kernel32.NewProc("OpenFileMappingW")
	procGetOEMCP           = kernel32.NewProc("GetOEMCP")
	procGetLocaleInfoW     = kernel32.NewProc("GetLocaleInfoW")
	procGetConsoleCP       = kernel32.NewProc("GetConsoleCP")
	procGetConsoleOutputCP = kernel32.NewProc("GetConsoleOutputCP")
	procLCMapStringEx      = kernel32.NewProc("LCMapStringEx")
	procCopyFile2          = kernel32.NewProc("CopyFile2")
	procCompareStringOrd   = kernel32.NewProc("CompareStringOrdinal")
)

func (realProc) CloseHandle(h uintptr) error { return windows.CloseHandle(windows.Handle(h)) }

func (realProc) DuplicateHandle(srcProc, src, dstProc uintptr, access uint32, inherit bool, options uint32) (uintptr, error) {
	var out windows.Handle
	err := windows.DuplicateHandle(windows.Handle(srcProc), windows.Handle(src), windows.Handle(dstProc), &out, access, inherit, options)
	return uintptr(out), err
}

func (realProc) CurrentProcess() uintptr { return uintptr(windows.CurrentProcess()) }

func (realProc) StdHandle(which uint32) (uintptr, error) {
	h, err := windows.GetStdHandle(which)
	return uintptr(h), err
}

func (realProc) FileType(h uintptr) (uint32, error) { return windows.GetFileType(windows.Handle(h)) }

func (realProc) WaitForObjects(hs []uintptr, all bool, ms uint32, wake <-chan struct{}) (uint32, error) {
	if wake == nil || all {
		if len(hs) == 1 {
			return windows.WaitForSingleObject(windows.Handle(hs[0]), ms)
		}
		return windows.WaitForMultipleObjects(handlesOf(hs), all, ms)
	}
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(ev)
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-wake:
			windows.SetEvent(ev)
		case <-done:
		}
	}()
	return windows.WaitForMultipleObjects(append(handlesOf(hs), ev), false, ms)
}

func handlesOf(hs []uintptr) []windows.Handle {
	out := make([]windows.Handle, len(hs))
	for i, h := range hs {
		out[i] = windows.Handle(h)
	}
	return out
}

func (realProc) NewFile(h uintptr) File { return os.NewFile(h, "") }

func (realProc) CreateProcess(app, cmdline *string, inherit bool, flags uint32, env []string, dir *string, si *StartupInfo) (ProcessInformation, error) {
	app16, err := utf16PtrOrNil(app)
	if err != nil {
		return ProcessInformation{}, err
	}
	cmd16, err := utf16PtrOrNil(cmdline)
	if err != nil {
		return ProcessInformation{}, err
	}
	dir16, err := utf16PtrOrNil(dir)
	if err != nil {
		return ProcessInformation{}, err
	}
	var block *uint16
	if env != nil {
		var b []uint16
		for _, kv := range env {
			w, err := syscall.UTF16FromString(kv)
			if err != nil {
				return ProcessInformation{}, err
			}
			b = append(b, w...)
		}
		if len(env) == 0 {
			b = append(b, 0)
		}
		b = append(b, 0)
		block = &b[0]
	}
	sx := &windows.StartupInfoEx{}
	sx.Cb = uint32(unsafe.Sizeof(*sx))
	sx.Flags, sx.ShowWindow = si.Flags, si.ShowWindow
	sx.StdInput, sx.StdOutput, sx.StdErr = windows.Handle(si.StdInput), windows.Handle(si.StdOutput), windows.Handle(si.StdError)
	if si.AttributeList {
		count := uint32(0)
		if len(si.HandleList) > 0 {
			count = 1
		}
		al, err := windows.NewProcThreadAttributeList(count)
		if err != nil {
			return ProcessInformation{}, err
		}
		defer al.Delete()
		if len(si.HandleList) > 0 {
			err = al.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&si.HandleList[0]),
				uintptr(len(si.HandleList))*unsafe.Sizeof(si.HandleList[0]))
			if err != nil {
				return ProcessInformation{}, err
			}
		}
		sx.ProcThreadAttributeList = al.List()
	}
	var pi windows.ProcessInformation
	flags |= windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT
	if err := windows.CreateProcess(app16, cmd16, nil, nil, inherit, flags, block, dir16, &sx.StartupInfo, &pi); err != nil {
		return ProcessInformation{}, err
	}
	return ProcessInformation{uintptr(pi.Process), uintptr(pi.Thread), pi.ProcessId, pi.ThreadId}, nil
}

func utf16PtrOrNil(s *string) (*uint16, error) {
	if s == nil {
		return nil, nil
	}
	return syscall.UTF16PtrFromString(*s)
}

func (realProc) OpenProcess(access uint32, inherit bool, pid uint32) (uintptr, error) {
	h, err := windows.OpenProcess(access, inherit, pid)
	return uintptr(h), err
}

func (realProc) TerminateProcessHandle(h uintptr, code uint32) error {
	return windows.TerminateProcess(windows.Handle(h), code)
}

func (realProc) ExitCodeProcess(h uintptr) (uint32, error) {
	var code uint32
	err := windows.GetExitCodeProcess(windows.Handle(h), &code)
	return code, err
}

func (realProc) ModuleFileName(module uintptr) (string, error) {
	buf := make([]uint16, windows.MAX_PATH)
	for {
		n, err := windows.GetModuleFileName(windows.Handle(module), &buf[0], uint32(len(buf)))
		if err != nil {
			return "", err
		}
		if int(n) < len(buf) {
			return syscall.UTF16ToString(buf[:n]), nil
		}
		buf = make([]uint16, 2*len(buf))
	}
}

func (realProc) CreatePipe(size uint32) (uintptr, uintptr, error) {
	var r, w windows.Handle
	err := windows.CreatePipe(&r, &w, nil, size)
	return uintptr(r), uintptr(w), err
}

func (realProc) CreateNamedPipe(name string, openMode, pipeMode, maxInstances, outSize, inSize, timeout uint32) (uintptr, error) {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateNamedPipe(p, openMode, pipeMode, maxInstances, outSize, inSize, timeout, nil)
	return uintptr(h), err
}

func (realProc) ConnectNamedPipe(h uintptr) error {
	return windows.ConnectNamedPipe(windows.Handle(h), nil)
}

func (realProc) WaitNamedPipe(name string, timeout uint32) error {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	if r, _, e := procWaitNamedPipeW.Call(uintptr(unsafe.Pointer(p)), uintptr(timeout)); r == 0 {
		return e
	}
	return nil
}

func (realProc) SetNamedPipeHandleState(h uintptr, mode, maxCollection, timeout *uint32) error {
	return windows.SetNamedPipeHandleState(windows.Handle(h), mode, maxCollection, timeout)
}

func (realProc) PeekNamedPipe(h uintptr, size int) ([]byte, uint32, uint32, error) {
	var buf []byte
	var p unsafe.Pointer
	if size > 0 {
		buf = make([]byte, size)
		p = unsafe.Pointer(&buf[0])
	}
	var n, avail, left uint32
	if r, _, e := procPeekNamedPipe.Call(h, uintptr(p), uintptr(size), uintptr(unsafe.Pointer(&n)),
		uintptr(unsafe.Pointer(&avail)), uintptr(unsafe.Pointer(&left))); r == 0 {
		return nil, 0, 0, e
	}
	return buf[:n], avail, left, nil
}

func (realProc) CreateFile(name string, access, share, creation, flags uint32, template uintptr) (uintptr, error) {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateFile(p, access, share, nil, creation, flags, windows.Handle(template))
	return uintptr(h), err
}

func (realProc) ReadFile(h uintptr, p []byte) (uint32, error) {
	var n uint32
	err := windows.ReadFile(windows.Handle(h), p, &n, nil)
	return n, err
}

func (realProc) WriteFile(h uintptr, p []byte) (uint32, error) {
	var n uint32
	err := windows.WriteFile(windows.Handle(h), p, &n, nil)
	return n, err
}

// overlapped is one overlapped operation. Go's collector does not move it, and the pointer the
// operation holds keeps it alive until Close.
type overlapped struct {
	h       windows.Handle
	o       windows.Overlapped
	buf     []byte
	pending bool
}

func (realProc) startOverlapped(h uintptr, buf []byte, start func(*overlapped) error) (Overlapped, error) {
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return nil, err
	}
	ov := &overlapped{h: windows.Handle(h), buf: buf}
	ov.o.HEvent = ev
	err = start(ov)
	ov.pending = errors.Is(err, windows.ERROR_IO_PENDING)
	return ov, err
}

func (p realProc) ReadFileOverlapped(h uintptr, size int) (Overlapped, error) {
	return p.startOverlapped(h, make([]byte, size), func(ov *overlapped) error {
		return windows.ReadFile(ov.h, ov.buf, nil, &ov.o)
	})
}

func (p realProc) WriteFileOverlapped(h uintptr, data []byte) (Overlapped, error) {
	return p.startOverlapped(h, append([]byte(nil), data...), func(ov *overlapped) error {
		return windows.WriteFile(ov.h, ov.buf, nil, &ov.o)
	})
}

func (p realProc) ConnectNamedPipeOverlapped(h uintptr) (Overlapped, error) {
	return p.startOverlapped(h, nil, func(ov *overlapped) error {
		err := windows.ConnectNamedPipe(ov.h, &ov.o)
		if errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
			windows.SetEvent(ov.o.HEvent)
		}
		return err
	})
}

func (ov *overlapped) Event() uintptr { return uintptr(ov.o.HEvent) }

func (ov *overlapped) Result(wait bool) (uint32, error) {
	var n uint32
	err := windows.GetOverlappedResult(ov.h, &ov.o, &n, wait)
	if err == nil || !errors.Is(err, windows.ERROR_IO_INCOMPLETE) {
		ov.pending = false
	}
	return n, err
}

func (ov *overlapped) Buffer(n uint32) []byte { return ov.buf[:min(int(n), len(ov.buf))] }

func (ov *overlapped) Cancel() error { return windows.CancelIoEx(ov.h, &ov.o) }

func (ov *overlapped) Close() error {
	if ov.pending {
		var n uint32
		if windows.CancelIoEx(ov.h, &ov.o) == nil {
			windows.GetOverlappedResult(ov.h, &ov.o, &n, true)
		}
		ov.pending = false
	}
	return windows.CloseHandle(ov.o.HEvent)
}

func (realProc) CreateFileMapping(file uintptr, protect, maxHigh, maxLow uint32, name *string) (uintptr, bool, error) {
	n16, err := utf16PtrOrNil(name)
	if err != nil {
		return 0, false, err
	}
	r, _, e := procCreateFileMapping.Call(file, 0, uintptr(protect), uintptr(maxHigh), uintptr(maxLow), uintptr(unsafe.Pointer(n16)))
	if r == 0 {
		return 0, false, e
	}
	return r, e == windows.ERROR_ALREADY_EXISTS, nil
}

func (realProc) OpenFileMapping(access uint32, inherit bool, name string) (uintptr, error) {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	var inh uintptr
	if inherit {
		inh = 1
	}
	r, _, e := procOpenFileMappingW.Call(uintptr(access), inh, uintptr(unsafe.Pointer(p)))
	if r == 0 {
		return 0, e
	}
	return r, nil
}

// views are the views MapViewOfFile mapped, which alone a program may unmap.
var views = struct {
	sync.Mutex
	addrs map[uintptr]bool
}{addrs: map[uintptr]bool{}}

func (realProc) MapViewOfFile(h uintptr, access, offHigh, offLow uint32, size uintptr) (uintptr, error) {
	addr, err := windows.MapViewOfFile(windows.Handle(h), access, offHigh, offLow, size)
	if err == nil {
		views.Lock()
		views.addrs[addr] = true
		views.Unlock()
	}
	return addr, err
}

func (realProc) UnmapViewOfFile(addr uintptr) error {
	views.Lock()
	defer views.Unlock()
	if !views.addrs[addr] {
		return windows.ERROR_INVALID_ADDRESS
	}
	if err := windows.UnmapViewOfFile(addr); err != nil {
		return err
	}
	delete(views.addrs, addr)
	return nil
}

func (realProc) VirtualQuerySize(addr uintptr) (uintptr, error) {
	var mbi windows.MemoryBasicInformation
	if err := windows.VirtualQuery(addr, &mbi, unsafe.Sizeof(mbi)); err != nil {
		return 0, err
	}
	return mbi.RegionSize, nil
}

// copyFile2Params is COPYFILE2_EXTENDED_PARAMETERS.
type copyFile2Params struct {
	size, flags               uint32
	cancel, progress, context uintptr
}

func (realProc) CopyFile2(src, dst string, flags uint32) error {
	s, err := syscall.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	d, err := syscall.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	params := copyFile2Params{size: uint32(unsafe.Sizeof(copyFile2Params{})), flags: flags}
	hr, _, _ := procCopyFile2.Call(uintptr(unsafe.Pointer(s)), uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(&params)))
	if int32(hr) >= 0 {
		return nil
	}
	// An HRESULT made from a system error code carries it in its low word.
	if hr&0xFFFF0000 == 0x80070000 {
		return syscall.Errno(hr & 0xFFFF)
	}
	return WindowsError(uint32(hr))
}

func (realProc) ACP() uint32 { return windows.GetACP() }

func (realProc) OEMCP() uint32 {
	r, _, _ := procGetOEMCP.Call()
	return uint32(r)
}

func (realProc) ConsoleCP() uint32 {
	r, _, _ := procGetConsoleCP.Call()
	return uint32(r)
}

func (realProc) ConsoleOutputCP() uint32 {
	r, _, _ := procGetConsoleOutputCP.Call()
	return uint32(r)
}

func (realProc) LCMapStringEx(locale string, flags uint32, src string) (string, error) {
	loc, err := syscall.UTF16PtrFromString(locale)
	if err != nil {
		return "", err
	}
	s, err := syscall.UTF16FromString(src)
	if err != nil {
		return "", err
	}
	n := len(s) - 1
	call := func(dst []uint16) (int, error) {
		var p unsafe.Pointer
		if len(dst) > 0 {
			p = unsafe.Pointer(&dst[0])
		}
		r, _, e := procLCMapStringEx.Call(uintptr(unsafe.Pointer(loc)), uintptr(flags), uintptr(unsafe.Pointer(&s[0])),
			uintptr(n), uintptr(p), uintptr(len(dst)), 0, 0, 0)
		if r == 0 {
			return 0, e
		}
		return int(r), nil
	}
	size, err := call(nil)
	if err != nil {
		return "", err
	}
	dst := make([]uint16, size)
	if size, err = call(dst); err != nil {
		return "", err
	}
	return syscall.UTF16ToString(append(dst[:size:size], 0)), nil
}

func (realProc) CreateJunction(src, dst string) error {
	if strings.HasPrefix(src, `\??\`) {
		return windows.ERROR_INVALID_PARAMETER
	}
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &token); err != nil {
		return err
	}
	defer token.Close()
	restore, err := syscall.UTF16PtrFromString("SeRestorePrivilege")
	if err != nil {
		return err
	}
	var tp, prev windows.Tokenprivileges
	if err := windows.LookupPrivilegeValue(nil, restore, &tp.Privileges[0].Luid); err != nil {
		return err
	}
	tp.PrivilegeCount = 1
	tp.Privileges[0].Attributes = windows.SE_PRIVILEGE_ENABLED
	var prevSize uint32
	if err := windows.AdjustTokenPrivileges(token, false, &tp, uint32(unsafe.Sizeof(prev)), &prev, &prevSize); err != nil {
		return err
	}
	if prevSize != 0 {
		defer windows.AdjustTokenPrivileges(token, false, &prev, prevSize, nil, nil)
	}
	src16, err := syscall.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	if _, err := windows.GetFileAttributes(src16); err != nil {
		return err
	}
	full, err := syscall.FullPath(src)
	if err != nil {
		return err
	}
	target, err := syscall.UTF16FromString(full)
	if err != nil {
		return err
	}
	n := len(target) - 1
	// REPARSE_DATA_BUFFER's header and MountPointReparseBuffer: the substitute name (the target
	// with the native prefix) and the print name (the target), each NUL-terminated.
	path := append(append(utf16.Encode([]rune(`\??\`)), target...), target...)
	size := 16 + 2*len(path)
	rdb := make([]byte, size)
	binary.LittleEndian.PutUint32(rdb[0:], windows.IO_REPARSE_TAG_MOUNT_POINT)
	binary.LittleEndian.PutUint16(rdb[4:], uint16(size-8))
	binary.LittleEndian.PutUint16(rdb[10:], uint16(2*(4+n)))
	binary.LittleEndian.PutUint16(rdb[12:], uint16(2*(4+n)+2))
	binary.LittleEndian.PutUint16(rdb[14:], uint16(2*n))
	for i, c := range path {
		binary.LittleEndian.PutUint16(rdb[16+2*i:], c)
	}
	dst16, err := syscall.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	if err := windows.CreateDirectory(dst16, nil); err != nil {
		return err
	}
	h, err := windows.CreateFile(dst16, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	var ret uint32
	return windows.DeviceIoControl(h, windows.FSCTL_SET_REPARSE_POINT, &rdb[0], uint32(size), nil, 0, &ret, nil)
}

func (realProc) CompareStringOrdinal(a, b string, ignoreCase bool) (int, error) {
	a16, err := syscall.UTF16FromString(a)
	if err != nil {
		return 0, err
	}
	b16, err := syscall.UTF16FromString(b)
	if err != nil {
		return 0, err
	}
	var ic uintptr
	if ignoreCase {
		ic = 1
	}
	r, _, e := procCompareStringOrd.Call(uintptr(unsafe.Pointer(&a16[0])), uintptr(len(a16)-1),
		uintptr(unsafe.Pointer(&b16[0])), uintptr(len(b16)-1), ic)
	if r == 0 {
		return 0, e
	}
	return int(r), nil
}

func (realProc) DiskFreeSpace(dir string) (avail, total, free uint64, err error) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, 0, 0, err
	}
	err = windows.GetDiskFreeSpaceEx(p, &avail, &total, &free)
	return avail, total, free, err
}

func (realProc) UserLocaleInfo(lctype uint32) (string, error) {
	const localeUserDefault = 0x400
	var buf [128]uint16
	n, _, err := procGetLocaleInfoW.Call(localeUserDefault, uintptr(lctype), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return "", err
	}
	return windows.UTF16ToString(buf[:n]), nil
}
