//go:build unix

package child_process

import (
	"errors"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/nodejs/eventloop"
)

const isWindows = false

// lookPath is execvp's search, which libuv's child runs with the child's environment, over the
// host's file system: a file with a slash is used as it is (relative to cwd), anything else is
// looked up in the child's PATH.
func lookPath(h *hostos.Host, file string, env []string, cwd string) (string, error) {
	if strings.Contains(file, "/") {
		return file, nil
	}
	path, ok := envValue(env, "PATH")
	if !ok {
		path = "/usr/local/bin:/usr/bin:/bin"
	}
	var denied error
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			dir = "."
		}
		p := filepath.Join(dir, file)
		if !filepath.IsAbs(p) && cwd != "" {
			p = filepath.Join(cwd, p)
		}
		st, err := h.FS.Stat(p)
		if err != nil || st.IsDir() {
			continue
		}
		if st.Mode()&0o111 == 0 {
			denied = syscall.EACCES
			continue
		}
		return p, nil
	}
	if denied != nil {
		return "", denied
	}
	return "", syscall.ENOENT
}

// stdioPair is the pipe libuv makes for a child's stdio (uv_socketpair): a Unix stream socket pair,
// the parent's end non-blocking for the loop's poller and the child's blocking, overlapped or not
// (a Windows flag). ok is false on a host without socket pairs or descriptor I/O, whose pipes are
// its files.
func stdioPair(h *hostos.Host, _ bool) (parent int, child uintptr, ok bool) {
	fc, isFC := h.Proc.(hostos.FileControl)
	sio, isIO := h.Proc.(hostos.StreamIO)
	if h.Net == nil || !isFC || !isIO {
		return -1, 0, false
	}
	fds, err := h.Net.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		return -1, 0, false
	}
	fl, err := fc.Fcntl(fds[1], syscall.F_GETFL, 0)
	if err == nil {
		_, err = fc.Fcntl(fds[1], syscall.F_SETFL, fl&^syscall.O_NONBLOCK)
	}
	if err != nil {
		sio.Close(fds[0])
		sio.Close(fds[1])
		return -1, 0, false
	}
	return fds[0], uintptr(fds[1]), true
}

// closeChildEnd closes the child's end of a stdio pair once the child has it.
func closeChildEnd(h *hostos.Host, fd uintptr) {
	if sio, ok := h.Proc.(hostos.StreamIO); ok {
		sio.Close(int(fd))
	}
}

// wrapPasses reports whether a stream of the class can be a child's stdio: any on Unix.
func wrapPasses(string) bool { return true }

// killSignals: on Unix the signal an exit reports is the one that ended the child, from its wait
// status.
const killSignals = false

// inheritBlocking is what libuv's child does to an inherited descriptor that becomes its fd 0, 1 or
// 2 (uv__process_child_init): O_NONBLOCK cleared. The flag is the open file's, which the parent's
// descriptor shares, so clearing it before the spawn does the same.
func inheritBlocking(h *hostos.Host, fd uintptr) {
	fc, ok := h.Proc.(hostos.FileControl)
	if !ok {
		return
	}
	if fl, err := fc.Fcntl(int(fd), syscall.F_GETFL, 0); err == nil && fl&syscall.O_NONBLOCK != 0 {
		fc.Fcntl(int(fd), syscall.F_SETFL, fl&^syscall.O_NONBLOCK) // the child copes with either, as libuv's does
	}
}

// watchExit has done called on the loop, in the poll phase, when the child ends, so no thread waits
// for it: through a pidfd of the child's the loop polls (Linux), or the loop's kqueue (a BSD host),
// where libuv's SIGCHLD pipe brings it. The ends of the child's descriptors, closed before it could
// end, are ready in that poll too. A host with neither has waitOff wait for it on a goroutine.
func (c *child) watchExit(loop *eventloop.EventLoop, done func(code int, sig string), waitOff func()) {
	if !c.watchPidfd(loop, done) && !c.watchProc(loop, done, waitOff) {
		waitOff()
	}
}

// watchPidfd waits for the child's pidfd to be readable; it reports false for a host with none.
func (c *child) watchPidfd(loop *eventloop.EventLoop, done func(code int, sig string)) bool {
	k, ok := c.h.Proc.(hostos.KernelObjects)
	if !ok {
		return false
	}
	f, err := k.PidfdOpen(c.pid, 0)
	if err != nil {
		return false
	}
	fd, err := hostDesc(f)
	if err != nil {
		f.Close()
		return false
	}
	var w *eventloop.IOWatcher
	w = loop.NewIOWatcher(int(fd), func(int16) error {
		pid, status, _, err := c.sp.Wait4(c.pid, syscall.WNOHANG)
		if err == syscall.EINTR || err == nil && pid == 0 {
			return w.Start(eventloop.PollIn)
		}
		w.Stop()
		f.Close()
		if err != nil {
			done(0, "")
		} else {
			done(ended(status))
		}
		return nil
	})
	if w.Start(eventloop.PollIn) != nil {
		f.Close()
		return false
	}
	return true
}

// watchProc waits for the child's end in the loop's kqueue; it reports false for a host with none. A
// child that ended before it could be watched, or that the kernel ended but has not yet made
// reapable, is left to waitOff: its descriptors are closed, so the poll that runs the post sees their
// ends, and the exit is fed after them. Reaped at once, its exit would be fed ahead of that poll.
func (c *child) watchProc(loop *eventloop.EventLoop, done func(code int, sig string), waitOff func()) bool {
	reap := func() {
		for {
			pid, status, _, err := c.sp.Wait4(c.pid, syscall.WNOHANG)
			switch {
			case err == syscall.EINTR:
				continue
			case err != nil:
				done(0, "")
			case pid == 0:
				waitOff()
			default:
				done(ended(status))
			}
			return
		}
	}
	err := loop.NewExitWatcher(c.pid, func() error { reap(); return nil }).Start()
	if errors.Is(err, syscall.ESRCH) {
		waitOff()
		return true
	}
	return err == nil
}
