//go:build unix

package main

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// warpSignaled runs the CLI and returns its stdout and the signal that ended it (0 for none), after
// sending it sig once start appears on stdout (no signal for sig 0).
func warpSignaled(t *testing.T, sig syscall.Signal, args ...string) (string, syscall.Signal) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self, args...)
	cmd.Env = append(os.Environ(), "WARP_TEST_MAIN=1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var got strings.Builder
	buf := make([]byte, 256)
	sent := sig == 0
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		n, err := out.Read(buf)
		got.Write(buf[:n])
		if !sent && strings.Contains(got.String(), "start") {
			cmd.Process.Signal(sig)
			sent = true
		}
		if err != nil {
			break
		}
	}
	cmd.Wait()
	ws := cmd.ProcessState.Sys().(syscall.WaitStatus)
	if ws.Signaled() {
		return got.String(), ws.Signal()
	}
	return got.String(), 0
}

// TestPySignals checks the CLI's signals: SIGINT raises KeyboardInterrupt and an uncaught one ends
// the process by SIGINT, a handler runs for a signal the CLI receives, SIG_DFL's default action
// ends the process by the signal (also while the program waits in a read, unless it blocked the
// signal), and os.kill of the program's own pid is a signal to it.
func TestPySignals(t *testing.T) {
	if out, sig := warpSignaled(t, syscall.SIGINT, "py", "-c", "import time\nprint('start', flush=True)\ntime.sleep(10)"); sig != syscall.SIGINT {
		t.Errorf("SIGINT: ended by %v, printed %q", sig, out)
	}
	prog := "import signal, time\nsignal.signal(signal.SIGTERM, lambda s, f: print('handled', s, flush=True))\n" +
		"print('start', flush=True)\ntime.sleep(1)\nprint('done', flush=True)"
	if out, sig := warpSignaled(t, syscall.SIGTERM, "py", "-c", prog); sig != 0 || out != "start\nhandled 15\ndone\n" {
		t.Errorf("SIGTERM handler: ended by %v, printed %q", sig, out)
	}
	if out, sig := warpSignaled(t, syscall.SIGTERM, "py", "-c", "import time\nprint('start', flush=True)\ntime.sleep(10)"); sig != syscall.SIGTERM {
		t.Errorf("SIGTERM default: ended by %v, printed %q", sig, out)
	}
	blocked := "import os\nr, w = os.pipe()\nprint('start', flush=True)\nos.read(r, 1)"
	if out, sig := warpSignaled(t, syscall.SIGTERM, "py", "-c", blocked); sig != syscall.SIGTERM {
		t.Errorf("SIGTERM default in a blocking read: ended by %v, printed %q", sig, out)
	}
	blockedThread := "import os, signal, threading\nr, w = os.pipe()\nsignal.pthread_sigmask(signal.SIG_BLOCK, [signal.SIGTERM])\n" +
		"print('start', flush=True)\nthreading.Timer(1, lambda: os.write(w, b'x')).start()\nos.read(r, 1)\nprint('read', flush=True)"
	if out, sig := warpSignaled(t, syscall.SIGTERM, "py", "-c", blockedThread); sig != 0 || out != "start\nread\n" {
		t.Errorf("SIGTERM blocked: ended by %v, printed %q", sig, out)
	}
	if out, sig := warpSignaled(t, 0, "py", "-c", "import os, signal\nos.kill(os.getpid(), signal.SIGTERM)\nprint('not reached')"); sig != syscall.SIGTERM || out != "" {
		t.Errorf("os.kill self: ended by %v, printed %q", sig, out)
	}
	abort := "import atexit, os, signal\natexit.register(print, 'atexit ran')\nsignal.signal(signal.SIGABRT, lambda s, f: print('handled'))\n" +
		"try:\n    os.abort()\nfinally:\n    print('finally ran')"
	if out, sig := warpSignaled(t, 0, "py", "-c", abort); sig != syscall.SIGABRT || out != "" {
		t.Errorf("os.abort: ended by %v, printed %q", sig, out)
	}
}
