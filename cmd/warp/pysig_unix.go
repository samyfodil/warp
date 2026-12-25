//go:build unix

package main

import (
	"os"
	"os/signal"
	"syscall"

	"github.com/samyfodil/warp/hostos"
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
					hostos.DieBySignal(sig)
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
