package eventloop_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// Each case in testdata/exit ends the way node ended it (gen.js --process): what it printed, its
// exit code, and its stderr. Uncaught exceptions from timers, immediates, ticks, queueMicrotask,
// fs callbacks, event listeners and the main module, handled ('uncaughtException', origin and
// all, and what runs next) and fatal (the report: inspect's rendering of the error, a primitive
// with the --trace-uncaught hint, the Node.js version line; exit code 1, or 7 when the handler
// throws, or what an 'exit' listener set); unhandled rejections ('unhandledRejection',
// 'rejectionHandled', the warning, which promises count, the UnhandledPromiseRejection wrapper,
// origin 'unhandledRejection'); process.exit, process.exitCode, 'beforeExit' and 'exit'; an
// unref'd timer or immediate, which keeps no process alive, and one ref'd again.
func TestExit(t *testing.T) {
	files, err := filepath.Glob("testdata/exit/*.js")
	if err != nil || len(files) == 0 {
		t.Fatal("no cases", err)
	}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".js")
		t.Run(name, func(t *testing.T) {
			nodetest.CheckProcess(t, f, strings.HasPrefix(name, "header_"))
		})
	}
}
