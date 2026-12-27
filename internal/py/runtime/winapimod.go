package runtime

import (
	"slices"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/wtf8"
)

// The _winapi module (Modules/_winapi.c): the Windows calls subprocess, multiprocessing, asyncio
// and shutil make, over the host's Windows capabilities (hostos/winapi.go). A program whose platform
// is Windows has it; a call whose capability the host does not grant fails with ENOSYS.
//
// A handle is an int, as CPython gives it. A pointer argument (security attributes) is one only a
// program that reached into memory could make: warp gives none, and refuses any but NULL with
// ERROR_NOACCESS, the system's error for an address it cannot read. GetLastError is the code the
// last of these calls set: a failure's, and CreateFileMapping's on success too, which
// multiprocessing.shared_memory reads.

const winOverlappedCls = "_winapi.Overlapped"

// The system's numbers _winapi.c tests (winerror.h, winbase.h).
const (
	winErrNoAccess         = 998
	winErrMoreData         = 234
	winErrIOPending        = 997
	winErrIOIncomplete     = 996
	winErrOperationAborted = 995
	winErrNotFound         = 1168
	winErrPipeConnected    = 535
	winErrAlreadyExists    = 183
	winErrNoMoreItems      = 259
	winErrSuccess          = 0
	winErrFileMissing      = 2
	winErrDirectory        = 267
	winErrInvalidHandle    = 6
	winWaitFailed          = 0xFFFFFFFF
	winInvalidHandle       = ^uint64(0)
	winLCMapUppercase      = 0x200
	winRegSZ               = 1
	winKeyRead             = 0x20019
	winMaxWaitObjects      = 64
	winMaxPath             = 260
	winCSTREqual           = 2
	// LCMAP_SORTHANDLE, LCMAP_HASH, LCMAP_BYTEREV and LCMAP_SORTKEY, which LCMapStringEx refuses.
	winLCMapUnsupported = 0x20000000 | 0x00040000 | 0x00000800 | 0x00000400
)

// winOverlapped is an Overlapped's operation (OverlappedObject): pending until it ends, completed
// once GetOverlappedResult saw it end. A read's bytes go in the object's state, field 0.
type winOverlapped struct {
	op                 hostos.Overlapped
	read               bool
	pending, completed bool
}

func (o *winOverlapped) release(r *Runtime, obj mem.Ref) { o.op.Close() }

// winCap is the host's capability C, the OSError for ENOSYS where it grants none.
func winCap[C any](r *Runtime) (C, error) {
	c, ok := hostCap[C](r)
	if !ok {
		var zero C
		return zero, r.osErr(syscall.ENOSYS)
	}
	return c, nil
}

// codePages is the host's code pages; a host that does not give them has Windows' UTF-8 code page
// (65001) as its ANSI and OEM ones, and no console. A Windows program always has an ANSI code page:
// encodings asks for it whenever a codec lookup fails.
func (r *Runtime) codePages() hostos.CodePages {
	if cps, ok := hostCap[hostos.CodePages](r); ok {
		return cps
	}
	return utf8CodePages{}
}

type utf8CodePages struct{}

func (utf8CodePages) ACP() uint32             { return 65001 }
func (utf8CodePages) OEMCP() uint32           { return 65001 }
func (utf8CodePages) ConsoleCP() uint32       { return 0 }
func (utf8CodePages) ConsoleOutputCP() uint32 { return 0 }

// winFail is the OSError of a failed call, whose code GetLastError then gives.
func (r *Runtime) winFail(err error, names ...Value) error {
	if code, ok := hostos.WinError(err); ok {
		r.winLastError = code
	}
	return r.osErr(err, names...)
}

// winCode is the system error code of a call's error, 0 for none.
func winCode(err error) uint32 {
	if err == nil {
		return 0
	}
	if code, ok := hostos.WinError(err); ok {
		return code
	}
	return ^uint32(0)
}

// winHandle is a HANDLE result (HANDLE_TO_PYNUM): None for NULL.
func (r *Runtime) winHandle(h uintptr) (Value, error) {
	if h == 0 {
		return None, nil
	}
	return r.newUint64(uint64(h))
}

// winPointer is an F_POINTER argument, which must be NULL.
func winPointer(p uint64) error {
	if p != 0 {
		return syscall.Errno(winErrNoAccess)
	}
	return nil
}

// winHandleOf is PYNUM_TO_HANDLE, PyLong_AsUnsignedLongLong: an int, not negative, of 64 bits.
func (r *Runtime) winHandleOf(v Value) (uintptr, error) {
	u := r.unwrap(v)
	if !isIntLike(u) {
		return 0, raise("TypeError", "an integer is required")
	}
	n := r.bigOf(u)
	switch {
	case n.Sign() < 0:
		return 0, raise("OverflowError", "can't convert negative int to unsigned")
	case !n.IsUint64():
		return 0, raise("OverflowError", "int too big to convert")
	}
	return uintptr(n.Uint64()), nil
}

// winWide is a Py_UNICODE argument (_PyUnicode_WideCharString_Converter): a str without NUL, or
// nil for None where noneOK.
func (r *Runtime) winWide(v Value, noneOK bool) (*string, error) {
	if v.Kind == model.KNone && noneOK {
		return nil, nil
	}
	s, ok := r.strValue(v)
	if !ok {
		want := "str"
		if noneOK {
			want = "str or None"
		}
		return nil, raise("TypeError", "argument must be %s, not %s", want, r.argTypeName(v))
	}
	if containsNUL(s) {
		return nil, raise("ValueError", "embedded null character")
	}
	return &s, nil
}

func containsNUL(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == 0 {
			return true
		}
	}
	return false
}

// wideArg is an O& converter storing a Py_UNICODE argument.
func (r *Runtime) wideArg(dst **string, noneOK bool) func(Value) error {
	return func(v Value) error {
		s, err := r.winWide(v, noneOK)
		*dst = s
		return err
	}
}

// given is a keyword parser's arguments without the trailing ones a call left out.
func given(args []Value) []Value {
	for len(args) > 0 && args[len(args)-1] == (Value{}) {
		args = args[:len(args)-1]
	}
	return args
}

// wtf16Len is a str's length in UTF-16 units.
func wtf16Len(s string) int { return len(wtf8.Decode(s)) }

// wtf16Prefix is the first n UTF-16 units of s.
func wtf16Prefix(s string, n int) string {
	units := wtf8.Decode(s)
	if len(units) <= n {
		return s
	}
	return wtf8.Encode(units[:n])
}

var winapiConsts = []struct {
	name string
	v    uint64
}{
	{"CREATE_NEW_CONSOLE", 16}, {"CREATE_NEW_PROCESS_GROUP", 512}, {"DUPLICATE_SAME_ACCESS", 2},
	{"DUPLICATE_CLOSE_SOURCE", 1}, {"ERROR_ACCESS_DENIED", 5}, {"ERROR_ALREADY_EXISTS", 183},
	{"ERROR_BROKEN_PIPE", 109}, {"ERROR_IO_PENDING", 997}, {"ERROR_MORE_DATA", 234},
	{"ERROR_NETNAME_DELETED", 64}, {"ERROR_NO_SYSTEM_RESOURCES", 1450}, {"ERROR_NO_DATA", 232},
	{"ERROR_OPERATION_ABORTED", 995}, {"ERROR_PIPE_BUSY", 231}, {"ERROR_PIPE_CONNECTED", 535},
	{"ERROR_PRIVILEGE_NOT_HELD", 1314}, {"ERROR_SEM_TIMEOUT", 121}, {"FILE_FLAG_FIRST_PIPE_INSTANCE", 524288},
	{"FILE_FLAG_OVERLAPPED", 1073741824}, {"FILE_GENERIC_READ", 1179785}, {"FILE_GENERIC_WRITE", 1179926},
	{"FILE_MAP_ALL_ACCESS", 983071}, {"FILE_MAP_COPY", 1}, {"FILE_MAP_EXECUTE", 32}, {"FILE_MAP_READ", 4},
	{"FILE_MAP_WRITE", 2}, {"GENERIC_READ", 2147483648}, {"GENERIC_WRITE", 1073741824},
	{"INFINITE", 4294967295}, {"INVALID_HANDLE_VALUE", 18446744073709551615}, {"MEM_COMMIT", 4096},
	{"MEM_FREE", 65536}, {"MEM_IMAGE", 16777216}, {"MEM_MAPPED", 262144}, {"MEM_PRIVATE", 131072},
	{"MEM_RESERVE", 8192}, {"NMPWAIT_WAIT_FOREVER", 4294967295}, {"OPEN_EXISTING", 3}, {"PAGE_EXECUTE", 16},
	{"PAGE_EXECUTE_READ", 32}, {"PAGE_EXECUTE_READWRITE", 64}, {"PAGE_EXECUTE_WRITECOPY", 128},
	{"PAGE_GUARD", 256}, {"PAGE_NOACCESS", 1}, {"PAGE_NOCACHE", 512}, {"PAGE_READONLY", 2},
	{"PAGE_READWRITE", 4}, {"PAGE_WRITECOMBINE", 1024}, {"PAGE_WRITECOPY", 8}, {"PIPE_ACCESS_DUPLEX", 3},
	{"PIPE_ACCESS_INBOUND", 1}, {"PIPE_READMODE_MESSAGE", 2}, {"PIPE_TYPE_MESSAGE", 4},
	{"PIPE_UNLIMITED_INSTANCES", 255}, {"PIPE_WAIT", 0}, {"PROCESS_ALL_ACCESS", 2097151},
	{"SYNCHRONIZE", 1048576}, {"PROCESS_DUP_HANDLE", 64}, {"SEC_COMMIT", 134217728}, {"SEC_IMAGE", 16777216},
	{"SEC_LARGE_PAGES", 2147483648}, {"SEC_NOCACHE", 268435456}, {"SEC_RESERVE", 67108864},
	{"SEC_WRITECOMBINE", 1073741824}, {"STARTF_USESHOWWINDOW", 1}, {"STARTF_USESTDHANDLES", 256},
	{"STD_INPUT_HANDLE", 4294967286}, {"STD_OUTPUT_HANDLE", 4294967285}, {"STD_ERROR_HANDLE", 4294967284},
	{"STILL_ACTIVE", 259}, {"SW_HIDE", 0}, {"WAIT_OBJECT_0", 0}, {"WAIT_ABANDONED_0", 128},
	{"WAIT_TIMEOUT", 258}, {"ABOVE_NORMAL_PRIORITY_CLASS", 32768}, {"BELOW_NORMAL_PRIORITY_CLASS", 16384},
	{"HIGH_PRIORITY_CLASS", 128}, {"IDLE_PRIORITY_CLASS", 64}, {"NORMAL_PRIORITY_CLASS", 32},
	{"REALTIME_PRIORITY_CLASS", 256}, {"CREATE_NO_WINDOW", 134217728}, {"DETACHED_PROCESS", 8},
	{"CREATE_DEFAULT_ERROR_MODE", 67108864}, {"CREATE_BREAKAWAY_FROM_JOB", 16777216}, {"FILE_TYPE_UNKNOWN", 0},
	{"FILE_TYPE_DISK", 1}, {"FILE_TYPE_CHAR", 2}, {"FILE_TYPE_PIPE", 3}, {"FILE_TYPE_REMOTE", 32768},
	{"LOCALE_NAME_MAX_LENGTH", 85}, {"LCMAP_FULLWIDTH", 8388608}, {"LCMAP_HALFWIDTH", 4194304},
	{"LCMAP_HIRAGANA", 1048576}, {"LCMAP_KATAKANA", 2097152}, {"LCMAP_LINGUISTIC_CASING", 16777216},
	{"LCMAP_LOWERCASE", 256}, {"LCMAP_SIMPLIFIED_CHINESE", 33554432}, {"LCMAP_TITLECASE", 768},
	{"LCMAP_TRADITIONAL_CHINESE", 67108864}, {"LCMAP_UPPERCASE", 512},
	{"COPY_FILE_ALLOW_DECRYPTED_DESTINATION", 8}, {"COPY_FILE_COPY_SYMLINK", 2048},
	{"COPY_FILE_FAIL_IF_EXISTS", 1}, {"COPY_FILE_NO_BUFFERING", 4096}, {"COPY_FILE_NO_OFFLOAD", 262144},
	{"COPY_FILE_OPEN_SOURCE_FOR_WRITE", 4}, {"COPY_FILE_RESTARTABLE", 2},
	{"COPY_FILE_REQUEST_SECURITY_PRIVILEGES", 8192}, {"COPY_FILE_RESUME_FROM_PAUSE", 16384},
	{"COPY_FILE_REQUEST_COMPRESSED_TRAFFIC", 268435456}, {"COPYFILE2_CALLBACK_CHUNK_STARTED", 1},
	{"COPYFILE2_CALLBACK_CHUNK_FINISHED", 2}, {"COPYFILE2_CALLBACK_STREAM_STARTED", 3},
	{"COPYFILE2_CALLBACK_STREAM_FINISHED", 4}, {"COPYFILE2_CALLBACK_POLL_CONTINUE", 5},
	{"COPYFILE2_CALLBACK_ERROR", 6}, {"COPYFILE2_PROGRESS_CONTINUE", 0}, {"COPYFILE2_PROGRESS_CANCEL", 1},
	{"COPYFILE2_PROGRESS_STOP", 2}, {"COPYFILE2_PROGRESS_QUIET", 3}, {"COPYFILE2_PROGRESS_PAUSE", 4},
	{"NULL", 0},
}

func lazyInit116() {
	spec("_winapi").present = func(r *Runtime) bool { return r.platform() == "windows" }

	modFn("_winapi", "CloseHandle", func(r *Runtime, args []Value) (Value, error) {
		var h uint64
		if err := r.parseArg(args[0], "K:CloseHandle", &h); err != nil {
			return Value{}, err
		}
		wh, err := winCap[hostos.WinHandles](r)
		if err != nil {
			return Value{}, err
		}
		var herr error
		if err := r.allowThreads(func() error { herr = wh.CloseHandle(uintptr(h)); return nil }); err != nil {
			return Value{}, err
		}
		if herr != nil {
			return Value{}, r.winFail(herr)
		}
		return None, nil
	})
	modFn("_winapi", "ConnectNamedPipe", func(r *Runtime, args []Value) (Value, error) {
		var h uint64
		var useOverlapped bool
		if err := r.parseTuple(given(args), "K|p:ConnectNamedPipe", &h, &useOverlapped); err != nil {
			return Value{}, err
		}
		if useOverlapped {
			ov, err := winCap[hostos.WinOverlappedIO](r)
			if err != nil {
				return Value{}, err
			}
			op, herr := ov.ConnectNamedPipeOverlapped(uintptr(h))
			code := winCode(herr)
			if code != 0 && code != winErrIOPending && code != winErrPipeConnected {
				if op != nil {
					op.Close()
				}
				return Value{}, r.winFail(herr)
			}
			return r.newWinOverlapped(&winOverlapped{op: op, pending: code == winErrIOPending})
		}
		wp, err := winCap[hostos.WinPipes](r)
		if err != nil {
			return Value{}, err
		}
		var herr error
		if err := r.allowThreads(func() error { herr = wp.ConnectNamedPipe(uintptr(h)); return nil }); err != nil {
			return Value{}, err
		}
		if herr != nil {
			return Value{}, r.winFail(herr)
		}
		return None, nil
	})
	modFn("_winapi", "CreateFile", func(r *Runtime, args []Value) (Value, error) {
		var name *string
		var access, share, sa, creation, flags, template uint64
		if err := r.parseTuple(args, "O&kkKkkK:CreateFile", r.wideArg(&name, false), &access, &share, &sa, &creation, &flags, &template); err != nil {
			return Value{}, err
		}
		if len(r.auditHooks) != 0 {
			n, err := r.newStr(*name)
			if err != nil {
				return Value{}, err
			}
			if err := r.audit("_winapi.CreateFile", []Value{n, Int(int64(uint32(access))), Int(int64(uint32(share))),
				Int(int64(uint32(creation))), Int(int64(uint32(flags)))}); err != nil {
				return Value{}, err
			}
		}
		wp, err := winCap[hostos.WinPipes](r)
		if err != nil {
			return Value{}, err
		}
		if err := winPointer(sa); err != nil {
			return Value{}, r.winFail(err)
		}
		h, herr := wp.CreateFile(r.resolve(*name), uint32(access), uint32(share), uint32(creation), uint32(flags), uintptr(template))
		if herr != nil {
			return Value{}, r.winFail(herr)
		}
		return r.winHandle(h)
	})
	modFn("_winapi", "CreateFileMapping", func(r *Runtime, args []Value) (Value, error) {
		var file, sa, protect, high, low uint64
		var name *string
		if err := r.parseTuple(args, "KKkkkO&:CreateFileMapping", &file, &sa, &protect, &high, &low, r.wideArg(&name, false)); err != nil {
			return Value{}, err
		}
		fm, err := winCap[hostos.WinFileMapping](r)
		if err != nil {
			return Value{}, err
		}
		nv, err := r.newStr(*name)
		if err != nil {
			return Value{}, err
		}
		if err := winPointer(sa); err != nil {
			return Value{}, r.winFail(err, nv)
		}
		h, existed, herr := fm.CreateFileMapping(uintptr(file), uint32(protect), uint32(high), uint32(low), name)
		if herr != nil {
			return Value{}, r.winFail(herr, nv)
		}
		r.winLastError = 0
		if existed {
			r.winLastError = winErrAlreadyExists
		}
		return r.winHandle(h)
	})
	modFn("_winapi", "CreateNamedPipe", func(r *Runtime, args []Value) (Value, error) {
		var name string
		var openMode, pipeMode, maxInstances, outSize, inSize, timeout, sa uint64
		if err := r.parseTuple(args, "skkkkkkK:CreateNamedPipe", &name, &openMode, &pipeMode, &maxInstances, &outSize, &inSize, &timeout, &sa); err != nil {
			return Value{}, err
		}
		if len(r.auditHooks) != 0 {
			n, err := r.newStr(name)
			if err != nil {
				return Value{}, err
			}
			if err := r.audit("_winapi.CreateNamedPipe", []Value{n, Int(int64(uint32(openMode))), Int(int64(uint32(pipeMode)))}); err != nil {
				return Value{}, err
			}
		}
		wp, err := winCap[hostos.WinPipes](r)
		if err != nil {
			return Value{}, err
		}
		if err := winPointer(sa); err != nil {
			return Value{}, r.winFail(err)
		}
		var h uintptr
		var herr error
		if err := r.allowThreads(func() error {
			h, herr = wp.CreateNamedPipe(name, uint32(openMode), uint32(pipeMode), uint32(maxInstances), uint32(outSize), uint32(inSize), uint32(timeout))
			return nil
		}); err != nil {
			return Value{}, err
		}
		if herr != nil {
			return Value{}, r.winFail(herr)
		}
		return r.winHandle(h)
	})
	modFn("_winapi", "CreatePipe", func(r *Runtime, args []Value) (Value, error) {
		var attrs Value
		var size uint64
		if err := r.parseTuple(args, "Ok:CreatePipe", &attrs, &size); err != nil {
			return Value{}, err
		}
		if len(r.auditHooks) != 0 {
			if err := r.audit("_winapi.CreatePipe", nil); err != nil {
				return Value{}, err
			}
		}
		wp, err := winCap[hostos.WinPipes](r)
		if err != nil {
			return Value{}, err
		}
		var rd, wr uintptr
		var herr error
		if err := r.allowThreads(func() error { rd, wr, herr = wp.CreatePipe(uint32(size)); return nil }); err != nil {
			return Value{}, err
		}
		if herr != nil {
			return Value{}, r.winFail(herr)
		}
		a, err := r.newUint64(uint64(rd))
		if err != nil {
			return Value{}, err
		}
		b, err := r.newUint64(uint64(wr))
		if err != nil {
			return Value{}, err
		}
		return r.newTuple([]Value{a, b})
	})
	modFn("_winapi", "CreateProcess", (*Runtime).winCreateProcess)
	modFn("_winapi", "CreateJunction", func(r *Runtime, args []Value) (Value, error) {
		var src, dst string
		for i, p := range []*string{&src, &dst} {
			s, ok := r.strValue(args[i])
			if !ok {
				return Value{}, raise("TypeError", "CreateJunction() argument %d must be str, not %s", i+1, r.argTypeName(args[i]))
			}
			if containsNUL(s) {
				return Value{}, raise("ValueError", "embedded null character")
			}
			*p = s
		}
		if len(src) >= 4 && src[:4] == `\??\` {
			return Value{}, r.winFail(syscall.Errno(87))
		}
		if len(r.auditHooks) != 0 {
			if err := r.audit("_winapi.CreateJunction", []Value{args[0], args[1]}); err != nil {
				return Value{}, err
			}
		}
		wf, err := winCap[hostos.WinFiles](r)
		if err != nil {
			return Value{}, err
		}
		if herr := wf.CreateJunction(r.resolve(src), r.resolve(dst)); herr != nil {
			return Value{}, r.winFail(herr)
		}
		return None, nil
	})
	modFn("_winapi", "DuplicateHandle", func(r *Runtime, args []Value) (Value, error) {
		var srcProc, src, dstProc, access, options uint64
		var inherit int
		if err := r.parseTuple(args, "KKKki|k:DuplicateHandle", &srcProc, &src, &dstProc, &access, &inherit, &options); err != nil {
			return Value{}, err
		}
		wh, err := winCap[hostos.WinHandles](r)
		if err != nil {
			return Value{}, err
		}
		h, herr := wh.DuplicateHandle(uintptr(srcProc), uintptr(src), uintptr(dstProc), uint32(access), inherit != 0, uint32(options))
		if herr != nil {
			return Value{}, r.winFail(herr)
		}
		return r.winHandle(h)
	})
	modFn("_winapi", "ExitProcess", func(r *Runtime, args []Value) (Value, error) {
		var code uint64
		if err := r.parseArg(args[0], "I:ExitProcess", &code); err != nil {
			return Value{}, err
		}
		return Value{}, &exitError{int(uint32(code))}
	})
	modFn("_winapi", "GetCurrentProcess", func(r *Runtime, args []Value) (Value, error) {
		wh, err := winCap[hostos.WinHandles](r)
		if err != nil {
			return Value{}, err
		}
		return r.winHandle(wh.CurrentProcess())
	})
	modFn("_winapi", "GetExitCodeProcess", func(r *Runtime, args []Value) (Value, error) {
		var h uint64
		if err := r.parseArg(args[0], "K:GetExitCodeProcess", &h); err != nil {
			return Value{}, err
		}
		wp, err := winCap[hostos.WinProcesses](r)
		if err != nil {
			return Value{}, err
		}
		code, herr := wp.ExitCodeProcess(uintptr(h))
		if herr != nil {
			return Value{}, r.winFail(herr)
		}
		return Int(int64(code)), nil
	})
	modFn("_winapi", "GetLastError", func(r *Runtime, args []Value) (Value, error) {
		return Int(int64(r.winLastError)), nil
	})
	modFn("_winapi", "GetModuleFileName", func(r *Runtime, args []Value) (Value, error) {
		var h uint64
		if err := r.parseArg(args[0], "K:GetModuleFileName", &h); err != nil {
			return Value{}, err
		}
		wp, err := winCap[hostos.WinProcesses](r)
		if err != nil {
			return Value{}, err
		}
		name, herr := wp.ModuleFileName(uintptr(h))
		if herr != nil {
			return Value{}, r.winFail(herr)
		}
		// The name as a MAX_PATH buffer holds it.
		return r.newStr(wtf16Prefix(name, winMaxPath-1))
	})
	modFn("_winapi", "GetStdHandle", func(r *Runtime, args []Value) (Value, error) {
		var which uint64
		if err := r.parseArg(args[0], "k:GetStdHandle", &which); err != nil {
			return Value{}, err
		}
		wh, err := winCap[hostos.WinHandles](r)
		if err != nil {
			return Value{}, err
		}
		h, herr := wh.StdHandle(uint32(which))
		if herr != nil {
			return Value{}, r.winFail(herr)
		}
		return r.winHandle(h)
	})
	modFn("_winapi", "GetVersion", func(r *Runtime, args []Value) (Value, error) {
		ws, err := winCap[hostos.WindowsSystem](r)
		if err != nil {
			return Value{}, err
		}
		v, herr := ws.WindowsVersion()
		if herr != nil {
			return Value{}, r.winFail(herr)
		}
		return Int(int64(int32(v.Build<<16 | (v.Minor&0xFF)<<8 | v.Major&0xFF))), nil
	})
	modFn("_winapi", "MapViewOfFile", func(r *Runtime, args []Value) (Value, error) {
		var h, access, high, low uint64
		var size uint64
		if err := r.parseTuple(args, "KkkkO&:MapViewOfFile", &h, &access, &high, &low, func(v Value) error {
			n, err := r.sizeT(v)
			size = n
			return err
		}); err != nil {
			return Value{}, err
		}
		fm, err := winCap[hostos.WinFileMapping](r)
		if err != nil {
			return Value{}, err
		}
		addr, herr := fm.MapViewOfFile(uintptr(h), uint32(access), uint32(high), uint32(low), uintptr(size))
		if herr != nil {
			return Value{}, r.winFail(herr)
		}
		return r.newUint64(uint64(addr))
	})
	modFn("_winapi", "UnmapViewOfFile", func(r *Runtime, args []Value) (Value, error) {
		var addr uint64
		if err := r.parseArg(args[0], "K:UnmapViewOfFile", &addr); err != nil {
			return Value{}, err
		}
		fm, err := winCap[hostos.WinFileMapping](r)
		if err != nil {
			return Value{}, err
		}
		if herr := fm.UnmapViewOfFile(uintptr(addr)); herr != nil {
			return Value{}, r.winFail(herr)
		}
		return None, nil
	})
	modFn("_winapi", "OpenFileMapping", func(r *Runtime, args []Value) (Value, error) {
		var access uint64
		var inherit int
		var name *string
		if err := r.parseTuple(args, "kiO&:OpenFileMapping", &access, &inherit, r.wideArg(&name, false)); err != nil {
			return Value{}, err
		}
		fm, err := winCap[hostos.WinFileMapping](r)
		if err != nil {
			return Value{}, err
		}
		h, herr := fm.OpenFileMapping(uint32(access), inherit != 0, *name)
		if herr != nil {
			nv, err := r.newStr(*name)
			if err != nil {
				return Value{}, err
			}
			return Value{}, r.winFail(herr, nv)
		}
		return r.winHandle(h)
	})
	modFn("_winapi", "OpenProcess", func(r *Runtime, args []Value) (Value, error) {
		var access, pid uint64
		var inherit int
		if err := r.parseTuple(args, "kik:OpenProcess", &access, &inherit, &pid); err != nil {
			return Value{}, err
		}
		if len(r.auditHooks) != 0 {
			if err := r.audit("_winapi.OpenProcess", []Value{Int(int64(uint32(pid))), Int(int64(uint32(access)))}); err != nil {
				return Value{}, err
			}
		}
		wp, err := winCap[hostos.WinProcesses](r)
		if err != nil {
			return Value{}, err
		}
		h, herr := wp.OpenProcess(uint32(access), inherit != 0, uint32(pid))
		if herr != nil {
			return Value{}, r.winFail(herr)
		}
		return r.winHandle(h)
	})
	modFn("_winapi", "PeekNamedPipe", func(r *Runtime, args []Value) (Value, error) {
		var h uint64
		size := 0
		if err := r.parseTuple(args, "K|i:PeekNamedPipe", &h, &size); err != nil {
			return Value{}, err
		}
		if size < 0 {
			return Value{}, raise("ValueError", "negative size")
		}
		wp, err := winCap[hostos.WinPipes](r)
		if err != nil {
			return Value{}, err
		}
		data, avail, left, herr := wp.PeekNamedPipe(uintptr(h), size)
		if herr != nil {
			return Value{}, r.winFail(herr)
		}
		if size == 0 {
			return r.newTuple([]Value{Int(int64(avail)), Int(int64(left))})
		}
		b, err := r.newBytes(string(data))
		if err != nil {
			return Value{}, err
		}
		return r.newTuple([]Value{b, Int(int64(avail)), Int(int64(left))})
	})
	modFn("_winapi", "LCMapStringEx", func(r *Runtime, args []Value) (Value, error) {
		var locale *string
		var flags uint64
		var src Value
		if err := r.parseTuple(args, "O&kU:LCMapStringEx", r.wideArg(&locale, false), &flags, &src); err != nil {
			return Value{}, err
		}
		return r.lcMapString(*locale, uint32(flags), src)
	})
	modFn("_winapi", "ReadFile", func(r *Runtime, args []Value) (Value, error) {
		var h, size uint64
		var useOverlapped bool
		if err := r.parseTuple(given(args), "Kk|p:ReadFile", &h, &size, &useOverlapped); err != nil {
			return Value{}, err
		}
		if useOverlapped {
			ov, err := winCap[hostos.WinOverlappedIO](r)
			if err != nil {
				return Value{}, err
			}
			op, herr := ov.ReadFileOverlapped(uintptr(h), int(size))
			code := winCode(herr)
			if code != 0 && code != winErrIOPending && code != winErrMoreData {
				if op != nil {
					op.Close()
				}
				return Value{}, r.winFail(herr)
			}
			o, err := r.newWinOverlapped(&winOverlapped{op: op, read: true, pending: code == winErrIOPending})
			if err != nil {
				return Value{}, err
			}
			return r.newTuple([]Value{o, Int(int64(code))})
		}
		wp, err := winCap[hostos.WinPipes](r)
		if err != nil {
			return Value{}, err
		}
		buf := make([]byte, size)
		var n uint32
		var herr error
		if err := r.allowThreads(func() error { n, herr = wp.ReadFile(uintptr(h), buf); return nil }); err != nil {
			return Value{}, err
		}
		code := winCode(herr)
		if code != 0 && code != winErrMoreData {
			return Value{}, r.winFail(herr)
		}
		b, err := r.newBytes(string(buf[:n]))
		if err != nil {
			return Value{}, err
		}
		return r.newTuple([]Value{b, Int(int64(code))})
	})
	modFn("_winapi", "SetNamedPipeHandleState", func(r *Runtime, args []Value) (Value, error) {
		var h uint64
		var settings [3]Value
		if err := r.parseTuple(args, "KOOO:SetNamedPipeHandleState", &h, &settings[0], &settings[1], &settings[2]); err != nil {
			return Value{}, err
		}
		var vals [3]uint32
		var ptrs [3]*uint32
		for i, v := range settings {
			if v.Kind == model.KNone {
				continue
			}
			if !isIntLike(r.unwrap(v)) {
				if _, err := r.toIndex(v); err != nil {
					return Value{}, err
				}
			}
			n, err := r.longMask(v)
			if err != nil {
				return Value{}, err
			}
			vals[i] = uint32(n)
			ptrs[i] = &vals[i]
		}
		wp, err := winCap[hostos.WinPipes](r)
		if err != nil {
			return Value{}, err
		}
		if herr := wp.SetNamedPipeHandleState(uintptr(h), ptrs[0], ptrs[1], ptrs[2]); herr != nil {
			return Value{}, r.winFail(herr)
		}
		return None, nil
	})
	modFn("_winapi", "TerminateProcess", func(r *Runtime, args []Value) (Value, error) {
		var h, code uint64
		if err := r.parseTuple(args, "KI:TerminateProcess", &h, &code); err != nil {
			return Value{}, err
		}
		if len(r.auditHooks) != 0 {
			if err := r.audit("_winapi.TerminateProcess", []Value{Int(int64(h)), Int(int64(uint32(code)))}); err != nil {
				return Value{}, err
			}
		}
		wp, err := winCap[hostos.WinProcesses](r)
		if err != nil {
			return Value{}, err
		}
		if herr := wp.TerminateProcessHandle(uintptr(h), uint32(code)); herr != nil {
			return Value{}, r.winFail(herr)
		}
		return None, nil
	})
	modFn("_winapi", "VirtualQuerySize", func(r *Runtime, args []Value) (Value, error) {
		var addr uint64
		if err := r.parseArg(args[0], "K:VirtualQuerySize", &addr); err != nil {
			return Value{}, err
		}
		fm, err := winCap[hostos.WinFileMapping](r)
		if err != nil {
			return Value{}, err
		}
		n, herr := fm.VirtualQuerySize(uintptr(addr))
		if herr != nil {
			return Value{}, r.winFail(herr)
		}
		return r.newUint64(uint64(n))
	})
	modFn("_winapi", "WaitNamedPipe", func(r *Runtime, args []Value) (Value, error) {
		var name string
		var timeout uint64
		if err := r.parseTuple(args, "sk:WaitNamedPipe", &name, &timeout); err != nil {
			return Value{}, err
		}
		wp, err := winCap[hostos.WinPipes](r)
		if err != nil {
			return Value{}, err
		}
		var herr error
		if err := r.allowThreads(func() error { herr = wp.WaitNamedPipe(name, uint32(timeout)); return nil }); err != nil {
			return Value{}, err
		}
		if herr != nil {
			return Value{}, r.winFail(herr)
		}
		return None, nil
	})
	modFn("_winapi", "WaitForMultipleObjects", (*Runtime).winWaitForMultipleObjects)
	modFn("_winapi", "WaitForSingleObject", func(r *Runtime, args []Value) (Value, error) {
		var h, ms uint64
		if err := r.parseTuple(args, "Kk:WaitForSingleObject", &h, &ms); err != nil {
			return Value{}, err
		}
		wh, err := winCap[hostos.WinHandles](r)
		if err != nil {
			return Value{}, err
		}
		var res uint32
		var herr error
		if err := r.allowThreads(func() error {
			res, herr = wh.WaitForObjects([]uintptr{uintptr(h)}, false, uint32(ms), nil)
			return nil
		}); err != nil {
			return Value{}, err
		}
		if herr != nil {
			return Value{}, r.winFail(herr)
		}
		return Int(int64(res)), nil
	})
	modFn("_winapi", "WriteFile", func(r *Runtime, args []Value) (Value, error) {
		var h uint64
		var buffer Value
		var useOverlapped bool
		if err := r.parseTuple(given(args), "KO|p:WriteFile", &h, &buffer, &useOverlapped); err != nil {
			return Value{}, err
		}
		var data string
		if err := r.parseArg(buffer, "y*", &data); err != nil {
			return Value{}, err
		}
		if len(data) > 0xFFFFFFFF {
			data = data[:0xFFFFFFFF]
		}
		if useOverlapped {
			ov, err := winCap[hostos.WinOverlappedIO](r)
			if err != nil {
				return Value{}, err
			}
			op, herr := ov.WriteFileOverlapped(uintptr(h), []byte(data))
			code := winCode(herr)
			if code != 0 && code != winErrIOPending {
				if op != nil {
					op.Close()
				}
				return Value{}, r.winFail(herr)
			}
			o, err := r.newWinOverlapped(&winOverlapped{op: op, pending: code == winErrIOPending})
			if err != nil {
				return Value{}, err
			}
			return r.newTuple([]Value{o, Int(int64(code))})
		}
		wp, err := winCap[hostos.WinPipes](r)
		if err != nil {
			return Value{}, err
		}
		var n uint32
		var herr error
		if err := r.allowThreads(func() error { n, herr = wp.WriteFile(uintptr(h), []byte(data)); return nil }); err != nil {
			return Value{}, err
		}
		if herr != nil {
			return Value{}, r.winFail(herr)
		}
		return r.newTuple([]Value{Int(int64(n)), Int(0)})
	})
	modFn("_winapi", "GetACP", func(r *Runtime, args []Value) (Value, error) {
		return Int(int64(r.codePages().ACP())), nil
	})
	modFn("_winapi", "GetFileType", func(r *Runtime, args []Value) (Value, error) {
		var h uint64
		if err := r.parseTuple(given(args), "K:GetFileType", &h); err != nil {
			return Value{}, err
		}
		wh, err := winCap[hostos.WinHandles](r)
		if err != nil {
			return Value{}, err
		}
		t, herr := wh.FileType(uintptr(h))
		if herr != nil {
			return Value{}, r.winFail(herr)
		}
		return Int(int64(t)), nil
	})
	modFn("_winapi", "_mimetypes_read_windows_registry", func(r *Runtime, args []Value) (Value, error) {
		return r.winMimeTypes(args[0])
	})
	modFn("_winapi", "NeedCurrentDirectoryForExePath", func(r *Runtime, args []Value) (Value, error) {
		s, ok := r.strValue(args[0])
		if !ok {
			return Value{}, raise("TypeError", "NeedCurrentDirectoryForExePath() argument must be str, not %s", r.argTypeName(args[0]))
		}
		if containsNUL(s) {
			return Value{}, raise("ValueError", "embedded null character")
		}
		// NeedCurrentDirectoryForExePathW: a name with a backslash, or no
		// NoDefaultCurrentDirectoryInExePath in the environment, searches the current directory.
		for i := 0; i < len(s); i++ {
			if s[i] == '\\' {
				return Bool(true), nil
			}
		}
		_, set := r.hostOS().LookupEnv("NoDefaultCurrentDirectoryInExePath")
		return Bool(!set), nil
	})
	modFn("_winapi", "CopyFile2", func(r *Runtime, args []Value) (Value, error) {
		var src, dst *string
		var flags uint64
		var progress Value
		if err := r.parseTuple(given(args), "O&O&k|O:CopyFile2", r.wideArg(&src, false), r.wideArg(&dst, false), &flags, &progress); err != nil {
			return Value{}, err
		}
		if len(r.auditHooks) != 0 {
			s, err := r.newStr(*src)
			if err != nil {
				return Value{}, err
			}
			d, err := r.newStr(*dst)
			if err != nil {
				return Value{}, err
			}
			if err := r.audit("_winapi.CopyFile2", []Value{s, d, Int(int64(uint32(flags)))}); err != nil {
				return Value{}, err
			}
		}
		wf, err := winCap[hostos.WinFiles](r)
		if err != nil {
			return Value{}, err
		}
		var herr error
		if err := r.allowThreads(func() error { herr = wf.CopyFile2(r.resolve(*src), r.resolve(*dst), uint32(flags)); return nil }); err != nil {
			return Value{}, err
		}
		if herr != nil {
			return Value{}, r.winFail(herr)
		}
		return None, nil
	})

	ioDef(winOverlappedCls, "GetOverlappedResult", func(r *Runtime, args []Value) (Value, error) {
		o, st, err := r.winOverlappedSelf(args, "GetOverlappedResult", 1)
		if err != nil {
			return Value{}, err
		}
		wait, err := r.truth(args[1])
		if err != nil {
			return Value{}, err
		}
		var n uint32
		var herr error
		if err := r.allowThreads(func() error { n, herr = o.op.Result(wait); return nil }); err != nil {
			return Value{}, err
		}
		code := winCode(herr)
		switch code {
		case winErrSuccess, winErrMoreData, winErrOperationAborted:
			o.completed, o.pending = true, false
		case winErrIOIncomplete:
		default:
			o.pending = false
			return Value{}, r.winFail(herr)
		}
		if o.completed && o.read && r.ioField(st, 0).Kind == model.KNone {
			b, err := r.newBytes(string(o.op.Buffer(n)))
			if err != nil {
				return Value{}, err
			}
			r.ioSetField(st, 0, b)
		}
		return r.newTuple([]Value{Int(int64(n)), Int(int64(code))})
	})
	ioDef(winOverlappedCls, "getbuffer", func(r *Runtime, args []Value) (Value, error) {
		o, st, err := r.winOverlappedSelf(args, "getbuffer", 0)
		if err != nil {
			return Value{}, err
		}
		if !o.completed {
			return Value{}, raise("ValueError", "can't get read buffer before GetOverlappedResult() signals the operation completed")
		}
		b := r.ioField(st, 0)
		return b, nil
	})
	ioDef(winOverlappedCls, "cancel", func(r *Runtime, args []Value) (Value, error) {
		o, _, err := r.winOverlappedSelf(args, "cancel", 0)
		if err != nil {
			return Value{}, err
		}
		if o.pending {
			var herr error
			if err := r.allowThreads(func() error { herr = o.op.Cancel(); return nil }); err != nil {
				return Value{}, err
			}
			if herr != nil && winCode(herr) != winErrNotFound {
				return Value{}, r.winFail(herr)
			}
		}
		o.pending = false
		return None, nil
	})
	ioMember(winOverlappedCls, "event", func(r *Runtime, self Value) (Value, error) {
		o, ok := r.winOverlappedOf(self)
		if !ok {
			return Value{}, raise("TypeError", "descriptor 'event' for '_winapi.Overlapped' objects doesn't apply to a '%s' object", r.typeName(self))
		}
		return r.newUint64(uint64(o.op.Event()))
	})

	spec("_winapi").consts = func(r *Runtime) ([]moduleConst, error) {
		doc, err := r.newStr("OVERLAPPED structure wrapper")
		if err != nil {
			return nil, err
		}
		r.hold(doc)
		cls, err := r.goClass("_winapi", "Overlapped", typeValue(tyObject), ioMembers[winOverlappedCls], moduleConst{"__doc__", doc})
		if err != nil {
			return nil, err
		}
		r.hold(cls)
		if err := r.addNativeAttrs(cls, ioPropIDs[winOverlappedCls]); err != nil {
			return nil, err
		}
		r.forever(cls)
		if r.hostClasses == nil {
			r.hostClasses = map[string]Value{}
		}
		r.hostClasses[winOverlappedCls] = cls
		r.markFinal(cls, winOverlappedCls)
		if err := r.markNoDict(cls); err != nil {
			return nil, err
		}
		r.markNoNew(cls)
		out := []moduleConst{{"Overlapped", cls}}
		for i, c := range winapiConsts {
			v, err := r.newUint64(c.v)
			if err != nil {
				return nil, err
			}
			r.hold(v)
			out = append(out, moduleConst{c.name, v})
			switch i {
			case 88: // after FILE_TYPE_REMOTE
				inv, err := r.newStr("")
				if err != nil {
					return nil, err
				}
				r.hold(inv)
				out = append(out, moduleConst{"LOCALE_NAME_INVARIANT", inv})
			case 89: // after LOCALE_NAME_MAX_LENGTH
				sys, err := r.newStr("!x-sys-default-locale")
				if err != nil {
					return nil, err
				}
				r.hold(sys)
				out = append(out, moduleConst{"LOCALE_NAME_SYSTEM_DEFAULT", sys}, moduleConst{"LOCALE_NAME_USER_DEFAULT", None})
			}
		}
		return out, nil
	}
}

// newWinOverlapped is an Overlapped object holding o, its read's bytes None until it completes.
func (r *Runtime) newWinOverlapped(o *winOverlapped) (Value, error) {
	obj, err := r.ioNew(r.hostClasses[winOverlappedCls], ioWinOverlapped, None)
	if err != nil {
		o.op.Close()
		return Value{}, err
	}
	r.holdHost(mem.Ref(obj.Payload), o)
	return obj, nil
}

// winOverlappedOf is the operation of Overlapped self.
func (r *Runtime) winOverlappedOf(self Value) (*winOverlapped, bool) {
	if _, k, ok := r.ioKind(self); !ok || k != ioWinOverlapped {
		return nil, false
	}
	o, ok := r.hostHeld[mem.Ref(self.Payload)].(*winOverlapped)
	return o, ok
}

// winOverlappedSelf is the operation and state of an Overlapped method's self, which takes n
// arguments.
func (r *Runtime) winOverlappedSelf(args []Value, method string, n int) (*winOverlapped, mem.Ref, error) {
	st, k, ok := r.ioKind(args[0])
	o, held := r.hostHeld[mem.Ref(args[0].Payload)].(*winOverlapped)
	if !ok || k != ioWinOverlapped || !held {
		return nil, 0, raise("TypeError", "descriptor '%s' for '_winapi.Overlapped' objects doesn't apply to a '%s' object", method, r.typeName(args[0]))
	}
	if len(args) != n+1 {
		if n == 0 {
			return nil, 0, raise("TypeError", "_winapi.Overlapped.%s() takes no arguments (%d given)", method, len(args)-1)
		}
		return nil, 0, raise("TypeError", "_winapi.Overlapped.%s() takes exactly one argument (%d given)", method, len(args)-1)
	}
	return o, st, nil
}

// sizeT is _PyLong_Size_t_Converter: an int, not negative, that fits a size_t.
func (r *Runtime) sizeT(v Value) (uint64, error) {
	u := r.unwrap(v)
	if !isIntLike(u) {
		return 0, raise("TypeError", "an integer is required")
	}
	n := r.bigOf(u)
	if n.Sign() < 0 {
		return 0, raise("ValueError", "value must be positive")
	}
	if !n.IsUint64() {
		return 0, raise("OverflowError", "Python int too large to convert to C size_t")
	}
	return n.Uint64(), nil
}

// lcMapString is LCMapStringEx of str src.
func (r *Runtime) lcMapString(locale string, flags uint32, src Value) (Value, error) {
	if flags&winLCMapUnsupported != 0 {
		return Value{}, raise("ValueError", "unsupported flags")
	}
	s, ok := r.strValue(src)
	if !ok {
		return Value{}, raise("TypeError", "bad argument type for built-in operation")
	}
	if wtf16Len(s) > 1<<31-1 {
		return Value{}, raise("OverflowError", "input string is too long")
	}
	ws, err := winCap[hostos.WinStrings](r)
	if err != nil {
		return Value{}, err
	}
	out, herr := ws.LCMapStringEx(locale, flags, s)
	if herr != nil {
		return Value{}, r.winFail(herr)
	}
	return r.newStr(out)
}

// winWaitForMultipleObjects is WaitForMultipleObjects; in the main thread, waiting for any of the
// handles, a signal ends the wait too, as Ctrl-C's event does in CPython's.
func (r *Runtime) winWaitForMultipleObjects(args []Value) (Value, error) {
	var seq Value
	var all int
	ms := uint64(0xFFFFFFFF)
	if err := r.parseTuple(args, "Oi|k:WaitForMultipleObjects", &seq, &all, &ms); err != nil {
		return Value{}, err
	}
	if !r.sequenceCheck(seq) {
		return Value{}, raise("TypeError", "sequence type expected, got '%s'", r.typeName(seq))
	}
	n, err := r.length(seq)
	if err != nil {
		return Value{}, err
	}
	if n > winMaxWaitObjects-1 {
		return Value{}, raise("ValueError", "need at most %d handles, got a sequence of length %d", winMaxWaitObjects-1, n)
	}
	hs := make([]uintptr, n)
	for i := range hs {
		v, err := r.getItem(seq, Int(int64(i)))
		if err != nil {
			return Value{}, err
		}
		var h uint64
		err = r.parseArg(v, "K", &h)
		if err != nil {
			return Value{}, err
		}
		hs[i] = uintptr(h)
	}
	wh, err := winCap[hostos.WinHandles](r)
	if err != nil {
		return Value{}, err
	}
	var wake <-chan struct{}
	if all == 0 && r.cur.ident == 1 {
		select {
		case <-r.sigWake:
		default:
		}
		wake = r.sigWake
	}
	var res uint32
	var herr error
	if err := r.allowThreads(func() error { res, herr = wh.WaitForObjects(hs, all != 0, uint32(ms), wake); return nil }); err != nil {
		return Value{}, err
	}
	if herr != nil {
		return Value{}, r.winFail(herr)
	}
	if wake != nil && res == uint32(len(hs)) {
		if err := r.sigDispatch(); err != nil {
			return Value{}, err
		}
		no, _ := r.errnoValue("EINTR")
		return Value{}, r.errnoErr(no)
	}
	return Int(int64(int32(res))), nil
}

// winCreateProcess is _winapi.CreateProcess.
func (r *Runtime) winCreateProcess(args []Value) (Value, error) {
	var app, dir *string
	var cmdline, procAttrs, threadAttrs, envMap, si Value
	var inherit int
	var flags uint64
	if err := r.parseTuple(args, "O&OOOikOO&O:CreateProcess", r.wideArg(&app, true), &cmdline, &procAttrs, &threadAttrs,
		&inherit, &flags, &envMap, r.wideArg(&dir, true), &si); err != nil {
		return Value{}, err
	}
	if len(r.auditHooks) != 0 {
		a, err := r.optStr(app)
		if err != nil {
			return Value{}, err
		}
		d, err := r.optStr(dir)
		if err != nil {
			return Value{}, err
		}
		if err := r.audit("_winapi.CreateProcess", []Value{a, cmdline, d}); err != nil {
			return Value{}, err
		}
	}
	var info hostos.StartupInfo
	var first error
	keep := func(err error) {
		if first == nil {
			first = err
		}
	}
	// getulong and gethandle: a missing attribute is 0, NULL.
	attr := func(name string) (Value, bool) {
		v, err := r.getAttr(si, name)
		if err != nil {
			return Value{}, false
		}
		return v, true
	}
	if v, ok := attr("dwFlags"); ok {
		n, err := r.asULong(v)
		keep(err)
		info.Flags = uint32(n)
	}
	if v, ok := attr("wShowWindow"); ok {
		n, err := r.asULong(v)
		keep(err)
		info.ShowWindow = uint16(n)
	}
	for _, h := range []struct {
		name string
		dst  *uintptr
	}{{"hStdInput", &info.StdInput}, {"hStdOutput", &info.StdOutput}, {"hStdError", &info.StdError}} {
		if v, ok := attr(h.name); ok {
			if v.Kind != model.KNone {
				hv, err := r.winHandleOf(v)
				keep(err)
				*h.dst = hv
			}
		}
	}
	if first != nil {
		return Value{}, first
	}
	var env []string
	if envMap.Kind != model.KNone {
		var err error
		if env, err = r.winEnvironment(envMap); err != nil {
			return Value{}, err
		}
	} else {
		env = r.hostOS().Env.Environ()
	}
	if err := r.winAttributeList(si, &info); err != nil {
		return Value{}, err
	}
	var cmd *string
	if s, ok := r.strValue(cmdline); ok {
		if containsNUL(s) {
			return Value{}, raise("ValueError", "embedded null character")
		}
		cmd = &s
	} else if cmdline.Kind != model.KNone {
		return Value{}, raise("TypeError", "CreateProcess() argument 2 must be str or None, not %s", r.typeName(cmdline))
	}
	if app != nil {
		p := r.resolve(*app)
		app = &p
	}
	if dir != nil {
		p := r.resolve(*dir)
		dir = &p
	} else if wd, err := r.cwdPath(); err == nil {
		dir = &wd
	}
	wp, err := winCap[hostos.WinProcesses](r)
	if err != nil {
		return Value{}, err
	}
	pi, herr := wp.CreateProcess(app, cmd, inherit != 0, uint32(flags), env, dir, &info)
	if herr != nil {
		return Value{}, r.winFail(herr)
	}
	out := make([]Value, 0, 4)
	for _, h := range []uintptr{pi.Process, pi.Thread} {
		v, err := r.newUint64(uint64(h))
		if err != nil {
			return Value{}, err
		}
		out = append(out, v)
	}
	out = append(out, Int(int64(pi.ProcessID)), Int(int64(pi.ThreadID)))
	return r.newTuple(out)
}

// winAttributeList is getattributelist: si.lpAttributeList, a mapping or None, its handle_list a
// sequence of handles or None.
func (r *Runtime) winAttributeList(si Value, info *hostos.StartupInfo) error {
	v, err := r.getAttr(si, "lpAttributeList")
	if err != nil {
		return nil
	}
	if v.Kind == model.KNone {
		return nil
	}
	if !r.isMappingValue(v) {
		return raise("TypeError", "lpAttributeList must be a mapping or None")
	}
	info.AttributeList = true
	key, err := r.newStr("handle_list")
	if err != nil {
		return err
	}
	list, err := r.getItem(v, key)
	if err != nil {
		return nil
	}
	if list.Kind == model.KNone {
		return nil
	}
	u := r.unwrap(list)
	if u.Kind != model.KList && u.Kind != model.KTuple {
		if _, err := r.getIter(list); err != nil {
			if r.errIs(err, "TypeError") {
				return raise("TypeError", "handle_list must be a sequence or None")
			}
			return err
		}
	}
	items, err := r.items(list)
	if err != nil {
		return err
	}
	for _, it := range items {
		h, err := r.winHandleOf(it)
		if err != nil {
			return err
		}
		info.HandleList = append(info.HandleList, h)
	}
	return nil
}

// winEnvironment is getenvironment: the mapping's keys sorted as Windows sorts them (upper case,
// invariant locale), the last of keys equal but for case kept, as KEY=VALUE strings.
func (r *Runtime) winEnvironment(m Value) ([]string, error) {
	if !r.isMappingValue(m) {
		return nil, raise("TypeError", "environment must be dictionary or None")
	}
	keysObj, err := r.callMethod(m, "keys")
	if err != nil {
		return nil, err
	}
	keys, err := r.items(keysObj)
	if err != nil {
		return nil, err
	}
	ws, err := winCap[hostos.WinStrings](r)
	if err != nil {
		return nil, err
	}
	upper := make([]string, len(keys))
	for i, k := range keys {
		u, err := r.lcMapString("", winLCMapUppercase, k)
		if err != nil {
			return nil, err
		}
		upper[i] = r.m.ReadString(mem.Ref(u.Payload))
	}
	order := make([]int, len(keys))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return compareUTF16(upper[a], upper[b]) })
	var kept []Value
	for i, idx := range order {
		k := keys[idx]
		if i+1 < len(order) {
			a, aok := r.strValue(k)
			b, bok := r.strValue(keys[order[i+1]])
			if !aok || !bok {
				return nil, raise("TypeError", "bad argument type for built-in operation")
			}
			res, herr := ws.CompareStringOrdinal(a, b, true)
			if herr != nil {
				return nil, r.winFail(herr)
			}
			if res == winCSTREqual {
				continue
			}
		}
		kept = append(kept, k)
	}
	env := make([]string, 0, len(kept))
	for _, k := range kept {
		v, err := r.getItem(m, k)
		if err != nil {
			return nil, err
		}
		ks, kok := r.strValue(k)
		vs, vok := r.strValue(v)
		if !kok || !vok {
			return nil, raise("TypeError", "environment can only contain strings")
		}
		if containsNUL(ks) || containsNUL(vs) {
			return nil, raise("ValueError", "embedded null character")
		}
		if ks == "" || indexByteFrom(ks, '=', 1) >= 0 {
			return nil, raise("ValueError", "illegal environment variable name")
		}
		env = append(env, ks+"="+vs)
	}
	return env, nil
}

// compareUTF16 orders two strs as list.sort orders them: by code point.
func compareUTF16(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	return slices.Compare(ra, rb)
}

func indexByteFrom(s string, c byte, from int) int {
	for i := from; i < len(s); i++ {
		if s[i] == c {
			return i
		}
	}
	return -1
}

// winMimeTypes is _mimetypes_read_windows_registry: on_type_read(type, ext) for each extension
// key of HKEY_CLASSES_ROOT with a "Content Type", in batches of 64 as the C walk calls back.
func (r *Runtime) winMimeTypes(onTypeRead Value) (Value, error) {
	reg, err := r.registry()
	if err != nil {
		return Value{}, r.osErr(err)
	}
	type entry struct{ ext, typ string }
	var batch []entry
	flush := func() error {
		for _, e := range batch {
			t, err := r.newStr(e.typ)
			if err != nil {
				return err
			}
			x, err := r.newStr(e.ext)
			if err != nil {
				return err
			}
			if _, err := r.call(onTypeRead, []Value{t, x}); err != nil {
				return err
			}
		}
		batch = batch[:0]
		return nil
	}
	const hkcr = hkeyClassesRoot
	hk, herr := reg.RegOpenKeyEx(hkcr, nil, 0, winKeyRead)
	code := winCode(herr)
	for i := uint32(0); code == winErrSuccess || code == winErrMoreData; i++ {
		ext, eerr := reg.RegEnumKeyEx(hk, i)
		code = winCode(eerr)
		// A name of 128 units or more does not fit the walk's buffer.
		if code == winErrSuccess && wtf16Len(ext) >= 128 {
			code = winErrMoreData
		}
		if code != winErrSuccess || (ext != "" && ext[0] != '.') {
			continue
		}
		sub, oerr := reg.RegOpenKeyEx(hk, &ext, 0, winKeyRead)
		code = winCode(oerr)
		if code == winErrFileMissing {
			code = winErrSuccess
			continue
		} else if code != winErrSuccess {
			continue
		}
		name := "Content Type"
		typ, data, qerr := reg.RegQueryValueEx(sub, &name)
		reg.RegCloseKey(sub)
		code = winCode(qerr)
		if code == winErrSuccess && len(data) > 510 {
			code = winErrMoreData
		}
		if code == winErrFileMissing {
			code = winErrSuccess
			continue
		} else if code != winErrSuccess || typ != winRegSZ || len(data) == 0 {
			continue
		}
		units := make([]uint16, len(data)/2)
		for j := range units {
			units[j] = uint16(data[2*j]) | uint16(data[2*j+1])<<8
		}
		for j, u := range units {
			if u == 0 {
				units = units[:j]
				break
			}
		}
		batch = append(batch, entry{ext, wtf8.Encode(units)})
		if len(batch) == 64 {
			if err := flush(); err != nil {
				reg.RegCloseKey(hk)
				return Value{}, err
			}
		}
	}
	if hk != 0 {
		reg.RegCloseKey(hk)
	}
	if code != winErrSuccess && code != winErrNoMoreItems {
		return Value{}, r.winFail(syscall.Errno(code))
	}
	if err := flush(); err != nil {
		return Value{}, err
	}
	return None, nil
}

func init() { lazyInits = append(lazyInits, lazyInit116) }
