package eventloop

import (
	"fmt"
	"io"
	"runtime"
	"strconv"
	"syscall"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
)

// How node's process ends when its C++ gives up (src/util.h ABORT, src/node_errors.cc Assert,
// src/debug_utils.cc): what it writes to stderr, and the abort. The loop ends with an *ExitError
// whose Signal is SIGABRT, for the embedder to end the process by it (hostos.DieBySignal); on
// Windows, which has no signals, node's _exit(134).

// abortStatus is the exit status of an abort: SIGABRT's, the status a shell reports for it.
const abortStatus = 134

// NativeAbort is node's Abort(), which process.abort() calls: the native and the JavaScript
// stacks, then the abort.
func (loop *EventLoop) NativeAbort() error {
	if err := loop.ended(); err != nil {
		return err
	}
	loop.dumpBacktraces()
	return loop.abortNoBacktrace()
}

// ended is the error of a process that has ended already, nil while it runs: node's would not be
// there to fail again, while here the frames unwind to the loop.
func (loop *EventLoop) ended() error {
	if loop.fatal != nil {
		return &js.EngineError{Err: loop.fatal}
	}
	return nil
}

// CheckFailed is node's Assert, a CHECK of node's C++ failing in function (its
// __PRETTY_FUNCTION__) at fileLine with message (the expression the CHECK macro stringifies):
// where and what, then NativeAbort.
func (loop *EventLoop) CheckFailed(function, fileLine, message string) error {
	if err := loop.ended(); err != nil {
		return err
	}
	loop.stderr.Write(builtin.CStdio("\n  #  " + loop.processName() + ": " + function + " at " + fileLine +
		"\n  #  Assertion failed: " + message + "\n\n"))
	return loop.NativeAbort()
}

// failCorruptedAsyncStack is AsyncHooks::FailWithCorruptedAsyncStack: a pop of the async context
// stack for expected found actual on top. The process ends with code 1, or aborts under
// --abort-on-uncaught-exception.
func (loop *EventLoop) failCorruptedAsyncStack(actual, expected float64) error {
	if err := loop.ended(); err != nil {
		return err
	}
	loop.stderr.Write(builtin.CStdio(fmt.Sprintf("Error: async hook stack has become corrupted (actual: %.f, expected: %.f)\n",
		actual, expected)))
	loop.dumpBacktraces()
	if !builtin.OptionBool(loop.vm, "--abort-on-uncaught-exception") {
		loop.traceExit(1)
		loop.fatal = &ExitError{Code: 1}
		return &js.EngineError{Err: loop.fatal}
	}
	loop.stderr.Write(builtin.CStdio("\n"))
	return loop.abortNoBacktrace()
}

// dumpBacktraces is DumpNativeBacktrace then DumpJavaScriptBacktrace: the native stack from here
// out, then the JavaScript one, at most 10 frames of it (kMaxFrameCountForLogging).
func (loop *EventLoop) dumpBacktraces() {
	loop.stderr.Write(builtin.CStdio(builtin.NativeBacktrace(builtin.ExecPath(loop.vm)) +
		"\n----- JavaScript stack trace -----\n\n" + builtin.FormatStackTrace(loop.vm.CurrentStack(10), true) + "\n"))
}

// abortNoBacktrace is ABORT_NO_BACKTRACE: the process ends at once, by SIGABRT.
func (loop *EventLoop) abortNoBacktrace() error {
	ee := &ExitError{Code: abortStatus}
	if runtime.GOOS != "windows" {
		ee.Signal = int(syscall.SIGABRT)
	}
	loop.fatal = ee
	return &js.EngineError{Err: loop.fatal}
}

// v8Fatal is V8_Fatal as node's release build has it, a CHECK of V8's failing with message before
// any JavaScript runs: V8's report, node's native stack (exe the executable), then V8's OS::Abort
// under --hard-abort, a trap. The *ExitError it returns ends the process by SIGTRAP; on Windows,
// with the breakpoint exception's status.
func v8Fatal(stderr io.Writer, exe, message string) *ExitError {
	stderr.Write(builtin.CStdio(fmt.Sprintf("\n\n#\n# Fatal error in , line 0\n# %s\n#\n#\n#\n#FailureMessage Object: %p\n",
		message, &message) + builtin.NativeBacktrace(exe)))
	if runtime.GOOS == "windows" {
		return &ExitError{Code: -0x7ffffffd} // STATUS_BREAKPOINT, 0x80000003
	}
	return &ExitError{Code: 128 + int(syscall.SIGTRAP), Signal: int(syscall.SIGTRAP)}
}

// processName is GetHumanReadableProcessName: the process title and the pid.
func (loop *EventLoop) processName() string {
	return builtin.ProcessTitle(loop.vm) + "[" + strconv.Itoa(nodehost.Of(loop.vm).Host.Proc.Getpid()) + "]"
}
