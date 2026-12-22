package worker_test

import (
	"path/filepath"
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/node"
)

// Messages both ways, workerData, eval'd code, exit codes, the errors a worker throws or rejects
// with, terminate (of a busy loop too), nested workers, ports in the transfer list, resource limits
// and the constructor's errors.
func TestWorker(t *testing.T) { nodetest.CheckProcess(t, "testdata/worker.js", false) }

// A worker's process: its environment (copied, its own, shared), what it may not do, its working
// directory as its parent changes it, its stdio, execArgv.
func TestState(t *testing.T) { nodetest.CheckProcess(t, "testdata/state.js", false) }

// A worker's options from execArgv and its env's NODE_OPTIONS, and the constructor's errors for them.
func TestOptions(t *testing.T) { nodetest.CheckProcess(t, "testdata/options.js", false) }

// Workers as threads: Atomics.wait / notify across them, several at once, ES module workers,
// environment data, a BroadcastChannel, a worker's heap snapshot and event loop, unref.
func TestThreads(t *testing.T) { nodetest.CheckProcess(t, "testdata/threads.js", false) }

// postMessageToThread between threads, its errors and their frames, and a waitAsync another thread
// settles while the loop runs on.
func TestMessaging(t *testing.T) { nodetest.CheckProcess(t, "testdata/messaging.js", false) }

// A worker's exit while its parent is busy: the thread is joined before its ports deliver, so the
// exit drains the public port's message ahead of the internal port's error.
func TestExitOrder(t *testing.T) { nodetest.Check(t, "testdata/exitorder.js", nil) }

// internal/worker's frames under a Worker's constructor, its events, process's 'worker' event, the
// worker_threads channel, terminate's deprecated callback, a stopped worker's getHeapSnapshot,
// process.chdir's wrapper and the constructor's errors; the module's shapes.
func TestFrames(t *testing.T) { nodetest.Check(t, "testdata/frames.js", nil) }

// The worker main's frames under the code it runs and its _fatalException, the error the parent
// gets, and the argv it gives the worker.
func TestMainFrames(t *testing.T) {
	nodetest.Check(t, "testdata/main_frames.js", func(r *js.Runtime) error {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			return err
		}
		return r.Set("TMP", dir)
	})
}

// internal/error_serdes: each encoding serializeError picks, the properties it keeps, what it does
// when a step throws, the frames a getter it calls sees, and deserializeError's values; against
// node with --expose-internals.
func TestErrorSerdes(t *testing.T) {
	nodetest.Check(t, "testdata/error_serdes.js", func(r *js.Runtime) error {
		m, err := builtin.Require(r, "internal/error_serdes")
		if err != nil {
			return err
		}
		return r.Set("errorSerdesModule", m)
	})
}
