package builtin

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
)

// MSVC's NSIG, the signals uv_kill ends a process for, and the Windows errors it reads.
const (
	nsig    = 23
	sigint  = 2
	sigquit = 3
	sigkill = 9
	sigterm = 15

	errorAccessDenied     = 5
	errorInvalidParameter = 87
)

// Kill is libuv's uv_kill on Windows, which has no signals, through the host (hostos.Terminator):
// SIGINT, SIGQUIT, SIGKILL and SIGTERM end the process with exit code 1, 0 checks that it is
// running, and any other signal fails ENOSYS. pid 0 is the calling process.
func Kill(proc hostos.Process, pid, sig int) error {
	if sig < 0 || sig >= nsig {
		return syscall.EINVAL
	}
	t, ok := proc.(hostos.Terminator)
	if !ok {
		return syscall.EPERM
	}
	if pid == 0 {
		pid = proc.Getpid()
	}
	switch sig {
	case 0:
		running, err := t.ProcessRunning(pid)
		if err != nil {
			return openErr(err)
		}
		if !running {
			return syscall.ESRCH
		}
		return nil
	case sigint, sigquit, sigkill, sigterm:
		err := t.TerminateProcess(pid, 1)
		// TerminateProcess of a process that has exited fails ERROR_ACCESS_DENIED.
		if code, ok := hostos.WinError(err); ok && code == errorAccessDenied {
			if running, rerr := t.ProcessRunning(pid); rerr == nil && !running {
				return syscall.ESRCH
			}
		}
		return openErr(err)
	}
	return syscall.ENOSYS
}

// openErr is uv_kill's error for a process it cannot open: ERROR_INVALID_PARAMETER, a pid no
// process has, is ESRCH.
func openErr(err error) error {
	if code, ok := hostos.WinError(err); ok && code == errorInvalidParameter {
		return syscall.ESRCH
	}
	return err
}
