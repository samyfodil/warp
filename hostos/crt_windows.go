package hostos

import (
	"io/fs"
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The real host's C runtime, ucrtbase.dll: the one every program on the system shares.
var (
	ucrtbase      = windows.NewLazySystemDLL("ucrtbase.dll")
	procKbhit     = ucrtbase.NewProc("_kbhit")
	procGetch     = ucrtbase.NewProc("_getch")
	procGetwch    = ucrtbase.NewProc("_getwch")
	procGetche    = ucrtbase.NewProc("_getche")
	procGetwche   = ucrtbase.NewProc("_getwche")
	procPutch     = ucrtbase.NewProc("_putch")
	procPutwch    = ucrtbase.NewProc("_putwch")
	procUngetch   = ucrtbase.NewProc("_ungetch")
	procUngetwch  = ucrtbase.NewProc("_ungetwch")
	procHeapmin   = ucrtbase.NewProc("_heapmin")
	procUmask     = ucrtbase.NewProc("_umask")
	procGetErrno  = ucrtbase.NewProc("_get_errno")
	procSetErrno  = ucrtbase.NewProc("_set_errno")
	procGetErrMod = kernel32.NewProc("GetErrorMode")
	procSetErrMod = kernel32.NewProc("SetErrorMode")
)

// crtCall calls a C runtime function and reads the errno it set on the same thread, 0 for none.
func crtCall(p *windows.LazyProc, args ...uintptr) (uintptr, CRTErrno) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	procSetErrno.Call(0)
	r, _, _ := p.Call(args...)
	var e int32
	procGetErrno.Call(uintptr(unsafe.Pointer(&e)))
	return r, CRTErrno(e)
}

func (realProc) Kbhit() int32 {
	r, _ := crtCall(procKbhit)
	return int32(r)
}

func (realProc) Getch() int32 {
	r, _ := crtCall(procGetch)
	return int32(r)
}

func (realProc) Getwch() uint16 {
	r, _ := crtCall(procGetwch)
	return uint16(r)
}

func (realProc) Getche() int32 {
	r, _ := crtCall(procGetche)
	return int32(r)
}

func (realProc) Getwche() uint16 {
	r, _ := crtCall(procGetwche)
	return uint16(r)
}

func (realProc) Putch(c byte) { crtCall(procPutch, uintptr(c)) }

func (realProc) Putwch(c uint16) { crtCall(procPutwch, uintptr(c)) }

func (realProc) Ungetch(c byte) error {
	// A char argument, sign-extended as C passes it; EOF (-1) is the failure.
	if r, e := crtCall(procUngetch, uintptr(int32(int8(c)))); int32(r) == -1 {
		return e
	}
	return nil
}

func (realProc) Ungetwch(c uint16) error {
	if r, e := crtCall(procUngetwch, uintptr(c)); uint16(r) == 0xFFFF {
		return e
	}
	return nil
}

func (realProc) HeapMin() error {
	if r, e := crtCall(procHeapmin); int32(r) != 0 {
		return e
	}
	return nil
}

func (realProc) ErrorMode() uint32 {
	r, _, _ := procGetErrMod.Call()
	return uint32(r)
}

func (realProc) SetErrorMode(mode uint32) uint32 {
	r, _, _ := procSetErrMod.Call(uintptr(mode))
	return uint32(r)
}

func (realProc) LockFile(h uintptr, off uint64, n uint32) error {
	o := windows.Overlapped{Offset: uint32(off), OffsetHigh: uint32(off >> 32)}
	return windows.LockFileEx(windows.Handle(h), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, n, 0, &o)
}

func (realProc) UnlockFile(h uintptr, off uint64, n uint32) error {
	o := windows.Overlapped{Offset: uint32(off), OffsetHigh: uint32(off >> 32)}
	return windows.UnlockFileEx(windows.Handle(h), 0, n, 0, &o)
}

// crtUmask is the C runtime's _umask, which keeps only _S_IREAD and _S_IWRITE.
func crtUmask(mask int) int {
	r, _ := crtCall(procUmask, uintptr(mask))
	return int(int32(r))
}

func (realFs) OpenCRT(name string, oflag, pmode int) (File, error) {
	fail := func(err error) (File, error) { return nil, &fs.PathError{Op: "open", Path: name, Err: err} }
	var access uint32
	switch oflag & 3 {
	case 0:
		access = windows.GENERIC_READ
	case CRTWronly:
		access = windows.GENERIC_WRITE
	case CRTRdwr:
		access = windows.GENERIC_READ | windows.GENERIC_WRITE
	default:
		return fail(windows.ERROR_INVALID_PARAMETER)
	}
	var disp uint32
	switch oflag & (CRTCreat | CRTExcl | CRTTrunc) {
	case 0, CRTExcl:
		disp = windows.OPEN_EXISTING
	case CRTCreat:
		disp = windows.OPEN_ALWAYS
	case CRTCreat | CRTExcl, CRTCreat | CRTTrunc | CRTExcl:
		disp = windows.CREATE_NEW
	case CRTTrunc, CRTTrunc | CRTExcl:
		disp = windows.TRUNCATE_EXISTING
	case CRTCreat | CRTTrunc:
		disp = windows.CREATE_ALWAYS
	}
	share := uint32(windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE)
	attrs := uint32(windows.FILE_ATTRIBUTE_NORMAL)
	if oflag&CRTCreat != 0 {
		mask := crtUmask(0)
		crtUmask(mask)
		if pmode&^mask&0o200 == 0 {
			attrs = windows.FILE_ATTRIBUTE_READONLY
		}
	}
	if oflag&CRTTemporary != 0 {
		attrs |= windows.FILE_FLAG_DELETE_ON_CLOSE
		access |= windows.DELETE
		share |= windows.FILE_SHARE_DELETE
	}
	if oflag&CRTShortLived != 0 {
		attrs |= windows.FILE_ATTRIBUTE_TEMPORARY
	}
	switch {
	case oflag&CRTSequential != 0:
		attrs |= windows.FILE_FLAG_SEQUENTIAL_SCAN
	case oflag&CRTRandom != 0:
		attrs |= windows.FILE_FLAG_RANDOM_ACCESS
	}
	if oflag&CRTObtainDir != 0 {
		attrs |= windows.FILE_FLAG_BACKUP_SEMANTICS
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{}))}
	if oflag&CRTNoinherit == 0 {
		sa.InheritHandle = 1
	}
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return fail(err)
	}
	h, err := windows.CreateFile(p, access, share, &sa, disp, attrs, 0)
	if err != nil {
		return fail(err)
	}
	// _wsopen refuses a handle whose type the system cannot tell.
	if t, terr := windows.GetFileType(h); t == windows.FILE_TYPE_UNKNOWN {
		windows.CloseHandle(h)
		if errno, ok := terr.(syscall.Errno); !ok || errno == 0 || terr == syscall.EINVAL {
			terr = windows.ERROR_ACCESS_DENIED
		}
		return fail(terr)
	}
	return os.NewFile(uintptr(h), name), nil
}
