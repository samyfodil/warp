package hostos

// ExitStatus reads a Wait4 status, which on Windows is the exit code itself: a Windows process has
// no terminating signal.
func ExitStatus(status int) (code, sig int, signaled bool) { return status, 0, false }
