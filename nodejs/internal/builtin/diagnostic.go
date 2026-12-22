package builtin

import (
	"fmt"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/samyfodil/warp/js"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
)

// ThreadID is node's Environment::thread_id of the thread r runs: 0 for the main thread, a worker's
// own id otherwise. The worker package sets it, which this one cannot import.
var ThreadID = func(*js.Runtime) uint64 { return 0 }

// ProcessTitle is node's GetProcessTitle("Node.js") for the process r runs in: process.title, or
// "Node.js" without one. The process package sets it, which this one cannot import.
var ProcessTitle = func(*js.Runtime) string { return "Node.js" }

// ExecPath is process.execPath for the process r runs in, the file that has warp's own native code.
// The process package sets it.
var ExecPath = func(*js.Runtime) string { return "" }

// NativeFrame is a frame of the native stack: its return address, and the name of its function
// with the file that has it ("" for code no function has, as JIT code).
type NativeFrame struct {
	PC     uintptr
	Symbol string
}

// NativeFrames is the native stack of NativeFrames' caller, from it outward, as node's
// NativeSymbolDebuggingContext gives it; exe is the file that has warp's functions.
func NativeFrames(exe string) []NativeFrame { return nativeFrames(3, exe) }

// NativeBacktrace is what node's DumpNativeBacktrace writes of its caller's native stack.
func NativeBacktrace(exe string) string {
	var b strings.Builder
	b.WriteString("----- Native stack trace -----\n\n")
	for i, f := range nativeFrames(3, exe) {
		fmt.Fprintf(&b, "%2d: %#x %s\n", i+1, f.PC, f.Symbol)
	}
	return b.String()
}

// nativeFrames is the native stack from skip frames above runtime.Callers.
func nativeFrames(skip int, exe string) []NativeFrame {
	var pcs [256]uintptr
	n := runtime.Callers(skip, pcs[:])
	frames := make([]NativeFrame, n)
	for i, pc := range pcs[:n] {
		frames[i].PC = pc
		if fn := runtime.FuncForPC(pc - 1); fn != nil {
			frames[i].Symbol = fn.Name() + " [" + exe + "]"
		}
	}
	return frames
}

var diagnosticSeq atomic.Int32

// DiagnosticFilename is node's DiagnosticFilename: prefix.YYYYMMDD.HHMMSS.pid.thread.seq.ext in local
// time, the sequence counting every such name the process makes.
func DiagnosticFilename(r *js.Runtime, thread uint64, prefix, ext string) string {
	pid := nodehost.Of(r).Host.Proc.Getpid()
	return fmt.Sprintf("%s.%s.%d.%d.%03d.%s", prefix, time.Now().Format("20060102.150405"), pid, thread,
		diagnosticSeq.Add(1), ext)
}
