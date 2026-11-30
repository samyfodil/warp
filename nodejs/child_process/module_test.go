package child_process_test

import (
	"runtime"
	"testing"

	_ "github.com/samyfodil/warp/nodejs/child_process"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

func check(t *testing.T, file string) {
	if runtime.GOOS == "windows" {
		t.Skip("the cases run /bin/sh and unix tools, and the recordings are node's on linux")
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
