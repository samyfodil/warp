package main

import (
	"os"
	"os/signal"

	"github.com/samyfodil/warp/hostos"
	pyruntime "github.com/samyfodil/warp/internal/py/runtime"
)

// forwardSignals hands Ctrl+C to the runtime as SIGINT; left at SIG_DFL, it ends the process.
func forwardSignals(r *pyruntime.Runtime) func() {
	ch := make(chan os.Signal, 4)
	signal.Notify(ch, os.Interrupt)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-ch:
				if r.SignalFatal(2) {
					hostos.DieBySignal(2)
				}
				r.Signal(2)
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
