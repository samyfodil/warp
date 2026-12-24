package child_process

import (
	"path/filepath"
	"strings"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/nodejs/eventloop"
)

const isWindows = true

// lookPath is os/exec's LookPath over the host's file system and the child's PATH: a name with a
// separator or a drive is used as given, anything else is searched for along PATH, each with the
// PATHEXT extensions when it has none of them.
func lookPath(h *hostos.Host, file string, env []string, cwd string) (string, error) {
	exts := []string{".com", ".exe", ".bat", ".cmd"}
	if x, ok := envValue(env, "PATHEXT"); ok {
		exts = nil
		for _, e := range strings.Split(strings.ToLower(x), ";") {
			if e != "" {
				if e[0] != '.' {
					e = "." + e
				}
				exts = append(exts, e)
			}
		}
	}
	find := func(p string) (string, error) {
		if !filepath.IsAbs(p) && cwd != "" {
			p = filepath.Join(cwd, p)
		}
		stat := func(p string) bool {
			st, err := h.FS.Stat(p)
			return err == nil && !st.IsDir()
		}
		ext := strings.ToLower(filepath.Ext(p))
		for _, e := range exts {
			if ext == e && stat(p) {
				return p, nil
			}
		}
		for _, e := range exts {
			if stat(p + e) {
				return p + e, nil
			}
		}
		return "", syscall.ENOENT
	}
	if strings.ContainsAny(file, `:\/`) {
		return find(file)
	}
	path, _ := envValue(env, "PATH")
	for _, dir := range filepath.SplitList(path) {
		if p, err := find(filepath.Join(dir, file)); err == nil {
			return p, nil
		}
	}
	return "", syscall.ENOENT
}

// stdioPair is the pipe libuv makes for a child's stdio on Windows (uv__create_stdio_pipe_pair): a
// named pipe of the host's whose server end is the parent's, its client end the child's, overlapped
// for an 'overlapped' or IPC pipe. ok is false on a host without such pipes, whose pipes are its
// files.
func stdioPair(h *hostos.Host, overlapped bool) (parent int, child uintptr, ok bool) {
	ps, isPS := h.Net.(hostos.PipeStreams)
	if !isPS {
		return -1, 0, false
	}
	fd, c, err := ps.StdioPipe(overlapped)
	if err != nil {
		return -1, 0, false
	}
	return fd, c, true
}

// closeChildEnd closes the child's end of a stdio pipe once the child has it.
func closeChildEnd(h *hostos.Host, fd uintptr) {
	if wh, ok := h.Proc.(hostos.WinHandles); ok {
		wh.CloseHandle(fd)
	}
}

// wrapPasses reports whether a stream of the class can be a child's stdio: on Windows a pipe or a
// terminal, whose handle libuv passes (UV_INHERIT_STREAM); a socket cannot be.
func wrapPasses(class string) bool { return class == "pipe" || class == "tty" }

// killSignals: libuv on Windows reports the signal of the last kill that succeeded as the exit's
// (uv_process_kill sets exit_signal), as TerminateProcess leaves none in the exit code.
const killSignals = true

func inheritBlocking(*hostos.Host, uintptr) {}

// watchExit waits for the child's end in the loop's poll, which hears of it after the ends of the
// child's pipes, as node does from its completion port; a host without such a watch has waitOff wait.
func (c *child) watchExit(loop *eventloop.EventLoop, done func(code int, sig string), waitOff func()) {
	pw, ok := c.h.Proc.(interface {
		hostos.ProcessWatcher
		hostos.StreamIO
	})
	if !ok {
		waitOff()
		return
	}
	fd, err := pw.WatchProcess(c.pid)
	if err != nil {
		waitOff()
		return
	}
	var w *eventloop.IOWatcher
	w = loop.NewIOWatcher(fd, func(int16) error {
		w.Stop()
		pw.Close(fd)
		pid, status, _, err := c.sp.Wait4(c.pid, wnohang)
		switch {
		case err != nil:
			done(0, "")
		case pid == 0:
			waitOff()
		default:
			done(ended(status))
		}
		return nil
	})
	if w.Start(eventloop.PollIn) != nil {
		pw.Close(fd)
		waitOff()
	}
}

// wnohang is wait4's WNOHANG, which Wait4 takes on Windows too.
const wnohang = 1
