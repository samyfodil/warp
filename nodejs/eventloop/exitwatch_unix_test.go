//go:build unix

package eventloop

import (
	"errors"
	"os"
	"os/exec"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/samyfodil/warp/js"
)

// A child's end is a poll-phase event with the end of its pipe: its exit, fed as child_process feeds
// it, runs after the pipe's callback, as node runs the exit its SIGCHLD pipe brings after the
// descriptors ready with it. A goroutine that waits for the child and posts can come in a poll phase
// ahead of the pipe's, unless the child had ended before the loop polled: a kqueue takes no watch of
// a child that ended (ESRCH), and one waits then. On a host whose queue cannot wait for a process
// (Linux: a pidfd does it there) the watcher reports ErrUnsupported.
//
// Ablate: have the kqueue's wait drop EVFILT_PROC events; the child that ends while watched never
// ends.
func TestExitWatcher(t *testing.T) {
	t.Run("ends while watched", func(t *testing.T) { exitWatch(t, "read x; exit 7", 0, false) })
	t.Run("ended before", func(t *testing.T) { exitWatch(t, "exit 7", 100*time.Millisecond, true) })
}

// exitWatch runs script in a child, waits settle, then watches its stdout's end and its exit; early
// says it may have ended before the watch. The child's stdin ends once the watch is set, so a script
// that reads it ends while watched however long the loop took to start.
func exitWatch(t *testing.T, script string, settle time.Duration, early bool) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	in, release, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/bin/sh", "-c", script)
	cmd.Stdin, cmd.Stdout = in, w
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	in.Close()
	w.Close()
	pid := cmd.Process.Pid
	reaped := false
	defer func() {
		if !reaped {
			cmd.Wait()
		}
	}()
	defer release.Close()
	time.Sleep(settle)

	loop := newLoop(t)
	var order []string
	var startErr error
	status := -1
	loop.Run(func(vm *js.Runtime) {
		h := loop.NewHandle()
		h.Ref()
		fd := int(r.Fd())
		if startErr = setNonblock(loop.vm.Host().Proc, fd); startErr != nil {
			h.Close()
			return
		}
		var pipe *IOWatcher
		pipe = loop.NewIOWatcher(fd, func(int16) error {
			order = append(order, "eof")
			pipe.Stop()
			return nil
		})
		if startErr = pipe.Start(PollIn); startErr != nil {
			h.Close()
			return
		}
		ended := func(ws syscall.WaitStatus) {
			reaped, status = true, ws.ExitStatus()
			h.Feed(func(*js.Runtime) error {
				order = append(order, "exit")
				h.Close()
				return nil
			})
		}
		waitOff := func() {
			go func() {
				var ws syscall.WaitStatus
				syscall.Wait4(pid, &ws, 0, nil)
				h.Post(func(*js.Runtime) error {
					ended(ws)
					return nil
				})
			}()
		}
		reap := func() error {
			var ws syscall.WaitStatus
			switch p, err := syscall.Wait4(pid, &ws, syscall.WNOHANG, nil); {
			case err != nil:
				h.Close()
				return err
			case p == 0:
				waitOff()
			default:
				ended(ws)
			}
			return nil
		}
		startErr = loop.NewExitWatcher(pid, reap).Start()
		if errors.Is(startErr, syscall.ESRCH) && early {
			startErr = nil
			waitOff()
		}
		if startErr != nil {
			pipe.Stop()
			h.Close()
		}
		release.Close()
	})
	if errors.Is(startErr, errors.ErrUnsupported) {
		t.Skip("the loop's readiness queue does not wait for processes")
	}
	if startErr != nil {
		t.Fatal(startErr)
	}
	if status != 7 {
		t.Errorf("exit status %d, want 7", status)
	}
	if !slices.Equal(order, []string{"eof", "exit"}) {
		t.Fatalf("callbacks ran %q, want the pipe's end before the exit: [eof exit]", order)
	}
}
