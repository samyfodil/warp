package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/py/compiler"
)

// heldExitCause raises an exception whose cause's str() runs code that collects: the report of the
// uncaught one runs that code while it holds the exception, which nothing counts.
const heldExitCause = `
def churn(n):
    return [(i, i + 1, i + 2, i + 3, i + 4, i + 5) for i in range(n)]


class Cause(Exception):
    def __str__(self):
        churn(200)
        return "the cause"


try:
    raise Cause()
except Cause as c:
    raise OSError(5, "top level", "name") from c
`

// heldExitFlush puts sys.stdout and sys.stderr behind a flush that collects: the end of the run
// flushes them before it reports the exception.
const heldExitFlush = `
import sys


class Out:
    def __init__(self, f):
        self.f = f

    def write(self, s):
        return self.f.write(s)

    def flush(self):
        churn(200)
        self.f.flush()


sys.stdout = Out(sys.stdout)
sys.stderr = Out(sys.stderr)
`

// heldExitHook is a sys.excepthook that lets go of its arguments, then raises an exception whose
// str() collects: its report runs before the original exception's, which only Go holds by then.
const heldExitHook = `
import sys


class HookError(Exception):
    def __str__(self):
        churn(200)
        return "the hook failed"


def hook(t, v, tb):
    del t, v, tb
    churn(200)
    raise HookError()


sys.excepthook = hook
`

// TestHeldUncaught: the exception a program ends with stays alive while the end of the run flushes
// the streams and while the report runs code (the -i report has no other hold on it), its causes'
// str() or a failing sys.excepthook's.
//
// Ablate: drop the fly around Run's flushIO (flush), FormatException's and reportUncaught's
// (inspect), or reportUncaught's (excepthook), and the run panics on the freed exception.
func TestHeldUncaught(t *testing.T) {
	for _, c := range []struct {
		name, src string
		inspect   bool
		want      []string
	}{
		{"flush", heldExitFlush + heldExitCause, false, nil},
		{"inspect", heldExitCause, true, nil},
		{"excepthook", heldExitHook + heldExitCause, true, []string{"Error in sys.excepthook:\n",
			"HookError: the hook failed\n", "\nOriginal exception was:\n"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			art, err := compiler.CompileWith(c.src, "heldexit.py", testLoader)
			if err != nil {
				t.Fatal(err)
			}
			var out, errs progOut
			opts := Options{Out: &out, Err: &errs}
			opts.Config.Flags.NoSite = 1
			if c.inspect {
				opts.Config.Flags.Inspect = 1
			}
			r, err := New(art, opts)
			if err != nil {
				t.Fatal(err)
			}
			err = r.Run()
			if !c.inspect {
				if err == nil || err.Error() != "OSError: [Errno 5] top level: 'name'" {
					t.Fatalf("run: %v, want the OSError", err)
				}
			}
			report := errs.String()
			for _, want := range append(c.want,
				"Cause: the cause\n",
				"\nThe above exception was the direct cause of the following exception:\n",
				"\nOSError: [Errno 5] top level: 'name'\n",
			) {
				if !strings.Contains(report, want) {
					t.Errorf("the report lacks %q:\n%s", want, report)
				}
			}
		})
	}
}
