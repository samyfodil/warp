//go:build unix

package main

import (
	"os"
	"testing"
)

// TestPyLockfAcrossProcesses runs testdata/pycli/lockf.py, which holds a lockf lock in a child
// warp and tests it from the parent: the conflict needs a second process, which the runtime's
// program tests cannot start (an embedded runtime has no sys.executable).
func TestPyLockfAcrossProcesses(t *testing.T) {
	want, err := os.ReadFile("testdata/pycli/lockf.want")
	if err != nil {
		t.Fatal(err)
	}
	if out, code := warp(t, "testdata/pycli/lockf.py"); out != string(want) || code != 0 {
		t.Errorf("exit %d, printed %q, want %q", code, out, want)
	}
}
