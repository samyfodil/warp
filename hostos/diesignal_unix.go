//go:build linux || darwin

package hostos

import (
	"os"
	"os/signal"
	"syscall"
	"time"
)

// DieBySignal ends the process by sig with its default action, as raise(3) does when nothing
// handles sig: the parent sees the signal, and SIGABRT or SIGQUIT leave a core where the system
// keeps one. Go's runtime catches some signals without acting on them (SIGUSR1, SIGALRM...) and
// turns SIGABRT into a dump of its goroutines, so the disposition is set to SIG_DFL first. A signal
// whose default action does not end the process ends it with exit status 128+sig.
func DieBySignal(sig int) {
	signal.Reset(syscall.Signal(sig))
	setDefault(sig)
	syscall.Kill(os.Getpid(), syscall.Signal(sig))
	time.Sleep(100 * time.Millisecond)
	os.Exit(128 + sig)
}
