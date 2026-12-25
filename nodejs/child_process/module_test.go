package child_process_test

import (
	"runtime"
	"testing"

	_ "github.com/samyfodil/warp/nodejs/child_process"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

func check(t *testing.T, file string) {
	if runtime.GOOS == "windows" {
		t.Skip("the cases run /bin/sh and unix tools")
	}
	nodetest.Check(t, file, nil)
}

// spawn with piped stdio, the event order, exit codes, kill and signals, ENOENT, cwd / env, stdio
// ignore / inherit, exec (callback, errors, encoding, maxBuffer, timeout), execFile, the promisified
// forms, AbortSignal, validation, ref / unref.
func TestSpawn(t *testing.T) { check(t, "testdata/spawn.js") }

// spawnSync (status, signal, output, input, encoding, ENOENT, timeout / killSignal, maxBuffer, cwd,
// stdio), execSync and execFileSync with their thrown errors, validation.
func TestSync(t *testing.T) { check(t, "testdata/sync.js") }

// fork and the IPC channel: messages both ways in each serialization, the events and their order,
// send's callback, disconnect from either side, internal messages, many and large messages,
// ref / unref, the options and the errors, and net servers, sockets and dgram sockets sent as
// handles. The child is this test binary run as node (nodetest.Main). On Windows the channel is
// libuv's framed named pipe, which sends TCP handles only.
func TestFork(t *testing.T) { nodetest.Check(t, "testdata/fork.js", nil) }

// child_process's exports and shapes, what each function reads of its options and throws, with the
// frames, a ChildProcess's properties, the errors exec and the sync forms make, and the frames the
// listeners of its events run in.
func TestCPPublic(t *testing.T) { check(t, "testdata/cp_public.js") }

// TestIPC checks the channel's internals: a malformed message in either format, _channel, Control,
// Symbol.dispose, ChildProcess without new, and the socket lists of a server whose sockets went to a child.
func TestIPC(t *testing.T) { nodetest.Check(t, "testdata/ipc.js", nil) }

func TestMain(m *testing.M) { nodetest.Main(m) }

// TestReads checks the frame each read of an option, and each conversion of one to a string, runs
// in: spreads, for-in over env, direct reads, joins and template literals.
func TestReads(t *testing.T) { check(t, "testdata/reads.js") }
