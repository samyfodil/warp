package hostos

import (
	"strings"
	"sync"
	"syscall"

	"golang.org/x/sys/windows"
)

// The real host is a Spawner on Windows too: CreateProcess (syscall.StartProcess), the child's
// handle kept until Wait4 reads its exit code.
var children = struct {
	sync.Mutex
	handles map[int]syscall.Handle
}{handles: map[int]syscall.Handle{}}

func (realProc) Spawn(path string, argv, env []string, attr *SpawnAttr) (int, error) {
	sys := &syscall.SysProcAttr{HideWindow: attr.HideWindow}
	if attr.Verbatim {
		sys.CmdLine = strings.Join(argv, " ")
	}
	if attr.Detached {
		sys.CreationFlags |= windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP
	}
	pid, h, err := syscall.StartProcess(path, argv, &syscall.ProcAttr{Dir: attr.Dir, Env: env, Files: attr.Files, Sys: sys})
	if err != nil {
		return 0, err
	}
	children.Lock()
	children.handles[pid] = syscall.Handle(h)
	children.Unlock()
	return pid, nil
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
