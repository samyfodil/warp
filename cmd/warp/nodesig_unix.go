//go:build unix

package main

import (
	"os"
	"os/signal"
	"syscall"

	"github.com/samyfodil/warp/nodejs/eventloop"
)

// forwardNodeSignals is node's signal handling for the process: SIGPIPE is ignored, as node ignores
// it; SIGINT ends a vm run breaking on it, when one is running; a signal the program listens for
// (process.on) goes to its loop; one it does not ends the process with the signal's default action at
// once, even while JS runs, as the system would. SIGUSR1, which node keeps for its inspector, and the
// signals the system ignores by default stay ignored. The stop signals keep their default action.
func forwardNodeSignals(loop *eventloop.EventLoop) func() {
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
				switch {
				case s == syscall.SIGINT && eventloop.InterruptSigint():
				case loop.HasSignalHandler(sig):
					loop.Signal(sig)
				case sig == int(syscall.SIGUSR1) || sig == int(syscall.SIGWINCH):
				default:
					dieBySignal(sig)
				}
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
