package main

import (
	"os"
	"os/signal"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/nodejs/eventloop"
)

// raiseFileLimit does nothing: node raises the open file limit on Unix only.
func raiseFileLimit() {}

// forwardNodeSignals hands Ctrl+C to a vm run breaking on SIGINT, or else to the program as SIGINT
// when it listens for it; otherwise it ends the process.
func forwardNodeSignals(loop *eventloop.EventLoop) func() {
	ch := make(chan os.Signal, 4)
	signal.Notify(ch, os.Interrupt)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-ch:
				if eventloop.InterruptSigint() {
					continue
				}
				if loop.HasSignalHandler(2) {
					loop.Signal(2)
					continue
				}
				hostos.DieBySignal(2)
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
