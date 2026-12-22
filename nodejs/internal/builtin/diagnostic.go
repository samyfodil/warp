package builtin

import (
	"fmt"
	"sync/atomic"
	"time"

	"github.com/samyfodil/warp/js"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
)

// ThreadID is node's Environment::thread_id of the thread r runs: 0 for the main thread, a worker's
// own id otherwise. The worker package sets it, which this one cannot import.
var ThreadID = func(*js.Runtime) uint64 { return 0 }

var diagnosticSeq atomic.Int32

// DiagnosticFilename is node's DiagnosticFilename: prefix.YYYYMMDD.HHMMSS.pid.thread.seq.ext in local
// time, the sequence counting every such name the process makes.
func DiagnosticFilename(r *js.Runtime, thread uint64, prefix, ext string) string {
	pid := nodehost.Of(r).Host.Proc.Getpid()
	return fmt.Sprintf("%s.%s.%d.%d.%03d.%s", prefix, time.Now().Format("20060102.150405"), pid, thread,
		diagnosticSeq.Add(1), ext)
}
