//go:build unix

package child_process

import (
	"path/filepath"
	"strings"
	"syscall"

	"github.com/samyfodil/warp/hostos"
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
// the parent's end non-blocking for the loop's poller and the child's blocking. ok is false on a
// host without socket pairs or descriptor I/O, whose pipes are its files.
func stdioPair(h *hostos.Host) (parent, child int, ok bool) {
	fc, isFC := h.Proc.(hostos.FileControl)
	sio, isIO := h.Proc.(hostos.StreamIO)
	if h.Net == nil || !isFC || !isIO {
		return -1, -1, false
	}
	fds, err := h.Net.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		return -1, -1, false
	}
	fl, err := fc.Fcntl(fds[1], syscall.F_GETFL, 0)
	if err == nil {
		_, err = fc.Fcntl(fds[1], syscall.F_SETFL, fl&^syscall.O_NONBLOCK)
	}
	if err != nil {
		sio.Close(fds[0])
		sio.Close(fds[1])
		return -1, -1, false
	}
	return fds[0], fds[1], true
}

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
