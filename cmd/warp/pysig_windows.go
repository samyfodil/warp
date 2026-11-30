package main

import (
	"os"
	"os/signal"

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
					dieBySignal(2)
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

// dieBySignal ends the process as Windows ends one on Ctrl+C (STATUS_CONTROL_C_EXIT) for SIGINT, or
// with 128 plus the signal.
func dieBySignal(sig int) {
	if sig == 2 {
		os.Exit(0xC000013A)
	}
	os.Exit(128 + sig)
}
