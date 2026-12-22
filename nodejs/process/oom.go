package process

import (
	"fmt"
	"io"
	"strings"

	"github.com/samyfodil/warp/js"
)

// OutOfMemory is node's OOMErrorHandler for the main thread's JS heap, which reached its limit
// (--max-old-space-size): the fatal error on stderr, the report --report-on-fatalerror asks for, and
// the native stack trace node's abort prints. The caller then ends the process with SIGABRT, as node
// aborts. r's JS has unwound: the report has no JS stack, as node's captures none in an OOM state,
// and no environment, as node's may not know one then.
func OutOfMemory(r *js.Runtime) {
	const message = "Allocation failed - JavaScript heap out of memory"
	stderr := stderrOf(r)
	io.WriteString(stderr, "FATAL ERROR: Reached heap limit "+message+"\n")
	p, err := procOf(r)
	if err != nil {
		return
	}
	ps := reportProcessOf(r)
	ps.mu.Lock()
	report := ps.onFatalError
	ps.mu.Unlock()
	if report {
		p.triggerReport(reportRequest{message: message, trigger: "OOMError", noEnv: true}, "")
	}
	var b strings.Builder
	b.WriteString("----- Native stack trace -----\n\n")
	for i, f := range nativeFrames(p.inv.ExecPath) {
		fmt.Fprintf(&b, "%2d: %#x %s\n", i+1, f.pc, f.symbol)
	}
	io.WriteString(stderr, b.String())
}
