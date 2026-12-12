//go:build unix

package process_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// stdin, stdout and stderr on a terminal are tty streams over TTY handles: their shape, the window
// size, writes, raw mode, and a typed line read before pause() lets the process end.
func TestStdioTTY(t *testing.T) { nodetest.CheckChildTTY(t, "testdata/stdio_tty.js", "TestChild") }
