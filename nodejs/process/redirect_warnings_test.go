package process_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// --redirect-warnings as node 23 writes the warnings' file.
func TestRedirectWarnings(t *testing.T) {
	nodetest.Check(t, "testdata/redirect_warnings.js", withTMP(t))
}

// --diagnostic-dir alone leaves warnings on stderr. node 23's lazyOption takes the directory's own
// path for the warnings' file, so it writes a file of that name, or warns on stderr when the
// directory is there to fail opening.
func TestRedirectWarningsDiagnosticDir(t *testing.T) {
	got := nodetest.Run(t, "testdata/redirect_warnings_diag.js", withTMP(t))
	want := "status 0 stderr \"(node:PID) Warning: first\"\nfiles []\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
