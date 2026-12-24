package hostos

import (
	"slices"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The real host is a Spawner on Windows too, starting a child as libuv's uv_spawn does: its command
// line quoted as libuv quotes it, its environment block sorted with the variables Windows needs
// added from the host's, its descriptors handed down in the C runtime's table, and the child in a
// job that ends it when the host ends. The child's handle is kept until Wait4 reads its exit code.
var children = struct {
	sync.Mutex
	handles map[int]syscall.Handle
}{handles: map[int]syscall.Handle{}}

func (realProc) Spawn(path string, argv, env []string, attr *SpawnAttr) (int, error) {
	n := max(len(attr.Files), 3)
	if n > crtMaxFds {
		return 0, syscall.Errno(windows.ERROR_NOT_SUPPORTED)
	}
	app, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	line := strings.Join(argv, " ")
	if !attr.Verbatim {
		line = commandLine(argv)
	}
	cmd, err := windows.UTF16PtrFromString(line)
	if err != nil {
		return 0, err
	}
	block, err := envBlock(env)
	if err != nil {
		return 0, err
	}
	var dir *uint16
	if attr.Dir != "" {
		if dir, err = windows.UTF16PtrFromString(attr.Dir); err != nil {
			return 0, err
		}
	}
	// Each descriptor goes to the child as an inherited duplicate, and only those are inherited.
	cur := windows.CurrentProcess()
	handles := make([]windows.Handle, n)
	var list []windows.Handle
	defer func() {
		for _, h := range list {
			windows.CloseHandle(h)
		}
	}()
	for i, f := range attr.Files {
		if f == 0 || f == ^uintptr(0) {
			continue
		}
		if err := windows.DuplicateHandle(cur, windows.Handle(f), cur, &handles[i], 0, true, windows.DUPLICATE_SAME_ACCESS); err != nil {
			return 0, err
		}
		list = append(list, handles[i])
	}
	crt := crtBuffer(handles)
	si := startupInfoEx{flags: windows.STARTF_USESTDHANDLES | windows.STARTF_USESHOWWINDOW, showWindow: windows.SW_SHOWDEFAULT,
		cbReserved2: uint16(len(crt)), lpReserved2: &crt[0]}
	si.cb = uint32(unsafe.Sizeof(si))
	si.stdInput, si.stdOutput, si.stdErr = getHandle(crt[4+n:]), getHandle(crt[4+n+handleSize:]), getHandle(crt[4+n+2*handleSize:])
	if attr.HideWindow {
		si.showWindow = windows.SW_HIDE
	}
	flags := uint32(windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_SUSPENDED)
	if attr.NoWindow {
		flags |= windows.CREATE_NO_WINDOW
	}
	if attr.Detached {
		flags |= windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP
	}
	if len(list) > 0 {
		al, err := windows.NewProcThreadAttributeList(1)
		if err != nil {
			return 0, err
		}
		defer al.Delete()
		if err := al.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&list[0]), uintptr(len(list))*unsafe.Sizeof(list[0])); err != nil {
			return 0, err
		}
		si.attrs = al.List()
		flags |= windows.EXTENDED_STARTUPINFO_PRESENT
	}
	var pi windows.ProcessInformation
	if err := windows.CreateProcess(app, cmd, nil, nil, len(list) > 0, flags, &block[0], dir, si.info(), &pi); err != nil {
		return 0, err
	}
	defer windows.CloseHandle(pi.Thread)
	if !attr.Detached {
		if err := joinSpawnJob(pi.Process); err != nil {
			windows.TerminateProcess(pi.Process, 1)
			windows.CloseHandle(pi.Process)
			return 0, err
		}
	}
	if _, err := windows.ResumeThread(pi.Thread); err != nil {
		windows.TerminateProcess(pi.Process, 1)
		windows.CloseHandle(pi.Process)
		return 0, err
	}
	children.Lock()
	children.handles[int(pi.ProcessId)] = syscall.Handle(pi.Process)
	children.Unlock()
	return int(pi.ProcessId), nil
}

// spawnJob is libuv's global job: closed when the host ends, it ends every child in it, and lets a
// child's own children out of it (uv__init_global_job_handle).
var spawnJob = sync.OnceValues(func() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK | windows.JOB_OBJECT_LIMIT_SILENT_BREAKAWAY_OK |
		windows.JOB_OBJECT_LIMIT_DIE_ON_UNHANDLED_EXCEPTION | windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
})

// joinSpawnJob puts process h in the job. A host whose own job allows no other is let be, as libuv
// lets it (ERROR_ACCESS_DENIED): its children then outlive it.
func joinSpawnJob(h windows.Handle) error {
	job, err := spawnJob()
	if err != nil {
		return err
	}
	if err := windows.AssignProcessToJobObject(job, h); err != nil && err != windows.ERROR_ACCESS_DENIED {
		return err
	}
	return nil
}

// commandLine is libuv's make_program_args: the arguments quoted as quote_cmd_arg quotes them, for
// CommandLineToArgvW and the C runtime to split back, separated by spaces.
func commandLine(argv []string) string {
	var b strings.Builder
	for i, a := range argv {
		if i > 0 {
			b.WriteByte(' ')
		}
		quoteArg(&b, a)
	}
	return b.String()
}

func quoteArg(b *strings.Builder, a string) {
	switch {
	case a == "":
		b.WriteString(`""`)
		return
	case !strings.ContainsAny(a, " \t\""):
		b.WriteString(a)
		return
	case !strings.ContainsAny(a, "\"\\"):
		b.WriteByte('"')
		b.WriteString(a)
		b.WriteByte('"')
		return
	}
	// From the end: a backslash is doubled while a quote follows it, and a quote escaped.
	out := make([]byte, 0, 2*len(a)+2)
	quoteHit := true
	for i := len(a) - 1; i >= 0; i-- {
		c := a[i]
		out = append(out, c)
		switch {
		case quoteHit && c == '\\':
			out = append(out, '\\')
		case c == '"':
			quoteHit = true
			out = append(out, '\\')
		default:
			quoteHit = false
		}
	}
	slices.Reverse(out)
	b.WriteByte('"')
	b.Write(out)
	b.WriteByte('"')
}

// requiredEnv is what libuv's make_program_env gives a child from the host's environment when its
// own has none of the name: what Winsock, the temporary directory and Cygwin need.
var requiredEnv = []string{"HOMEDRIVE", "HOMEPATH", "LOGONSERVER", "PATH", "SYSTEMDRIVE", "SYSTEMROOT", "TEMP",
	"USERDOMAIN", "USERNAME", "USERPROFILE", "WINDIR"}

// envBlock is libuv's make_program_env: the entries with a name (those with an '='), and the
// required variables they lack, sorted by name as Windows compares names (CompareStringOrdinal,
// ignoring case), each ended by a NUL and the block by another.
func envBlock(env []string) ([]uint16, error) {
	var vars [][]uint16
	for _, kv := range env {
		if !strings.Contains(kv, "=") {
			continue
		}
		w, err := windows.UTF16FromString(kv)
		if err != nil {
			return nil, err
		}
		vars = append(vars, w[:len(w)-1])
	}
	for _, name := range requiredEnv {
		w := utf16.Encode([]rune(name))
		if slices.ContainsFunc(vars, func(v []uint16) bool { return compareEnvNames(w, envName(v)) == 0 }) {
			continue
		}
		if value, ok := syscall.Getenv(name); ok {
			kv, err := windows.UTF16FromString(name + "=" + value)
			if err != nil {
				return nil, err
			}
			vars = append(vars, kv[:len(kv)-1])
		}
	}
	slices.SortStableFunc(vars, func(a, b []uint16) int { return compareEnvNames(envName(a), envName(b)) })
	var block []uint16
	for _, v := range vars {
		block = append(append(block, v...), 0)
	}
	return append(block, 0), nil
}

func envName(kv []uint16) []uint16 { return kv[:slices.Index(kv, '=')] }

func compareEnvNames(a, b []uint16) int {
	r, _, _ := procCompareStringOrd.Call(utf16Ptr(a), uintptr(len(a)), utf16Ptr(b), uintptr(len(b)), 1)
	return int(r) - 2 // CSTR_EQUAL
}

func utf16Ptr(s []uint16) uintptr {
	if len(s) == 0 {
		return 0
	}
	return uintptr(unsafe.Pointer(&s[0]))
}

// Wait4 waits for a child Spawn started, no longer than a poll for WNOHANG, and gives its exit
// code as the status.
func (realProc) Wait4(pid, options int) (int, int, Rusage, error) {
	children.Lock()
	h, ok := children.handles[pid]
	children.Unlock()
	if !ok {
		return 0, 0, Rusage{}, syscall.ECHILD
	}
	ms := uint32(syscall.INFINITE)
	if options&1 != 0 { // WNOHANG
		ms = 0
	}
	ev, err := syscall.WaitForSingleObject(h, ms)
	if err != nil {
		return 0, 0, Rusage{}, err
	}
	if ev == syscall.WAIT_TIMEOUT {
		return 0, 0, Rusage{}, nil
	}
	var code uint32
	if err := syscall.GetExitCodeProcess(h, &code); err != nil {
		return 0, 0, Rusage{}, err
	}
	children.Lock()
	delete(children.handles, pid)
	children.Unlock()
	syscall.CloseHandle(h)
	return pid, int(code), Rusage{}, nil
}

// WatchProcess waits for the child on a duplicate of its handle, which Wait4 keeps for its exit code.
func (realProc) WatchProcess(pid int) (int, error) {
	children.Lock()
	h, ok := children.handles[pid]
	children.Unlock()
	if !ok {
		return 0, syscall.ECHILD
	}
	self := windows.CurrentProcess()
	var dup windows.Handle
	if err := windows.DuplicateHandle(self, windows.Handle(h), self, &dup, windows.SYNCHRONIZE, false, 0); err != nil {
		return 0, err
	}
	fd, err := watchChild(dup)
	if err != nil {
		windows.CloseHandle(dup)
	}
	return fd, err
}

// Terminator is a Windows host's control of other processes, which has no signals: end one with an
// exit code, and tell whether one is still running. Both fail as OpenProcess does for a process
// they cannot open.
type Terminator interface {
	TerminateProcess(pid, code int) error
	ProcessRunning(pid int) (bool, error)
}

func (realProc) TerminateProcess(pid, code int) error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return windows.TerminateProcess(h, uint32(code))
}

func (realProc) ProcessRunning(pid int) (bool, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false, err
	}
	defer windows.CloseHandle(h)
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return false, err
	}
	return code == 259, nil // STILL_ACTIVE
}
