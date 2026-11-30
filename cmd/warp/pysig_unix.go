//go:build unix

package main

import (
	"os"
	"os/signal"
	"syscall"
	"time"

	pyruntime "github.com/samyfodil/warp/internal/py/runtime"
)

// forwardSignals hands the signals a Python program can handle to its runtime, as CPython's own
// handlers would receive them, and ignores SIGPIPE as CPython does (a write to a closed pipe is a
// BrokenPipeError). A signal the program left at a terminating default ends the process at once,
// as the system would, even while the program waits in a system call. The stop signals keep their
// default action.
func forwardSignals(r *pyruntime.Runtime) func() {
	signal.Ignore(syscall.SIGPIPE)
	ch := make(chan os.Signal, 16)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT, syscall.SIGUSR1, syscall.SIGUSR2,
		syscall.SIGWINCH, syscall.SIGALRM, syscall.SIGXCPU)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case s := <-ch:
				sig := int(s.(syscall.Signal))
				if r.SignalFatal(sig) {
					dieBySignal(sig)
				}
				r.Signal(sig)
			case <-done:
				return
			}
		}
	}()
	return func() {
		signal.Stop(ch)
		close(done)
	}
}

// dieBySignal ends the process with sig's default action, as CPython does after an uncaught
// KeyboardInterrupt (SIGINT) or when a signal's default action ends the program. Go's runtime
// catches some signals without acting on them (SIGUSR1, SIGALRM...) and SIGABRT dumps its
// goroutines, so the disposition is set to SIG_DFL first (setDefault).
func dieBySignal(sig int) {
	signal.Reset(syscall.Signal(sig))
	setDefault(sig)
	syscall.Kill(os.Getpid(), syscall.Signal(sig))
	time.Sleep(100 * time.Millisecond)
	os.Exit(128 + sig)
}
