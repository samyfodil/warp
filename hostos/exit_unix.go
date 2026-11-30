//go:build unix

package hostos

import "syscall"

// ExitStatus reads a Wait4 status: the exit code, or the signal that ended the child.
func ExitStatus(status int) (code, sig int, signaled bool) {
	ws := syscall.WaitStatus(status)
	if ws.Signaled() {
		return 0, int(ws.Signal()), true
	}
	return ws.ExitStatus(), 0, false
}
