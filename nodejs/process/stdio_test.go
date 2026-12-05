package process_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/readline"
)

func checkChild(t *testing.T, file string) {
	nodetest.CheckChild(t, file, "TestChild")
}

// TestChild runs a case for CheckChild in its child process.
func TestChild(t *testing.T) { nodetest.RunChild(t) }

// process.stdout / process.stderr as Writable streams on pipes: synchronous writes in order with
// console.log, encodings, callbacks, cork, pipe and pipeline into stdout (which do not end it).
func TestStdout(t *testing.T) { checkChild(t, "testdata/stdout.js") }

// process.stdin on a pipe, read line by line through readline, then 'end'.
func TestStdin(t *testing.T) { checkChild(t, "testdata/stdin.js") }

// stdin 'data' with setEncoding over 85 KB, pause() and resume().
func TestStdinData(t *testing.T) { checkChild(t, "testdata/stdin_data.js") }

// A read from stdin is in a callback scope: its ticks wait past a nested one.
func TestStdinScope(t *testing.T) { checkChild(t, "testdata/stdin_scope.js") }

// A read-then-paused stdin lets the process exit.
func TestStdinUnread(t *testing.T) { checkChild(t, "testdata/stdin_unread.js") }

// stdin, stdout and stderr on pipes are net.Socket streams over Pipe handles: the handles, the
// active resources they show, and ending stdout.
func TestStdioHandles(t *testing.T) { checkChild(t, "testdata/stdio_handles.js") }
