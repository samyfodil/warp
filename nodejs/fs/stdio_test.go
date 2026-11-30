package fs_test

import (
	"runtime"
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// The standard fds (testdata/stdio.js) are the process's own, so the case runs in a child process
// of its own, as node ran it (nodetest.CheckChild): this test binary again, with stdin empty and all
// three a pipe, print writing to the real stdout as console.log does in node, so the fd writes and
// the prints interleave on it as they did in node's run (recorded by gen.js --process).
func TestStdio(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the recording is node's output on linux")
	}
	nodetest.CheckChild(t, "testdata/stdio.js", "TestStdioChild")
}

// TestStdioChild is TestStdio's child.
func TestStdioChild(t *testing.T) { nodetest.RunChild(t) }
