package builtin

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
)

// A bounded run of a script or a module (vm's timeout and breakOnSigint) is node's Watchdog and
// SigintWatchdog: running out of time ends it with ERR_SCRIPT_EXECUTION_TIMEOUT, and SIGINT, which
// the embedder offers InterruptSigint before the program, ends the newest run breaking on it with
// ERR_SCRIPT_EXECUTION_INTERRUPTED.

var (
	errTimedOut    = errors.New("vm: timed out")
	errInterrupted = errors.New("vm: interrupted by SIGINT")
)

// sigintRuns is the cancels of the runs breaking on SIGINT, in every runtime of the process, newest
// last, as node's SigintWatchdogHelper keeps its watchdogs.
var sigintRuns struct {
	sync.Mutex
	cancels []*context.CancelCauseFunc
}

// InterruptSigint ends the newest run breaking on SIGINT and reports true, or reports false when no
// run is: the embedder offers each SIGINT here before it delivers the signal to the program. It is
// safe from any goroutine.
func InterruptSigint() bool {
	sigintRuns.Lock()
	defer sigintRuns.Unlock()
	n := len(sigintRuns.cancels)
	if n == 0 {
		return false
	}
	(*sigintRuns.cancels[n-1])(errInterrupted)
	return true
}

// runBounded runs f, code that ContextifyScript or ModuleWrap runs, ended after timeout
// milliseconds unless timeout is negative, and by SIGINT when breakOnSigint.
func runBounded(r *js.Runtime, timeout int64, breakOnSigint bool, f func() (js.Value, error)) (js.Value, error) {
	if timeout < 0 && !breakOnSigint {
		return f()
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	if timeout >= 0 {
		var stop context.CancelFunc
		ctx, stop = context.WithTimeoutCause(ctx, time.Duration(timeout)*time.Millisecond, errTimedOut)
		defer stop()
	}
	if breakOnSigint {
		sigintRuns.Lock()
		sigintRuns.cancels = append(sigintRuns.cancels, &cancel)
		sigintRuns.Unlock()
		defer func() {
			sigintRuns.Lock()
			defer sigintRuns.Unlock()
			for i := len(sigintRuns.cancels) - 1; i >= 0; i-- {
				if sigintRuns.cancels[i] == &cancel {
					sigintRuns.cancels = append(sigintRuns.cancels[:i], sigintRuns.cancels[i+1:]...)
					break
				}
			}
		}()
	}
	var res js.Value
	err := r.RunContext(ctx, func() error {
		var err error
		res, err = f()
		return err
	})
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return js.Value{}, nerrors.Throw(nerrors.NewNativeError(r, "Error", "ERR_SCRIPT_EXECUTION_TIMEOUT",
			"Script execution timed out after "+strconv.FormatInt(timeout, 10)+"ms"))
	case errors.Is(err, context.Canceled) && errors.Is(context.Cause(ctx), errInterrupted):
		return js.Value{}, nerrors.Throw(nerrors.NewNativeError(r, "Error", "ERR_SCRIPT_EXECUTION_INTERRUPTED",
			"Script execution was interrupted by `SIGINT`"))
	}
	return res, err
}
