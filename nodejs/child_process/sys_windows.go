package child_process

import (
	"errors"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/samyfodil/warp/hostos"
)

const isWindows = true

// errProcessDone is a kill of a child that already ended.
var errProcessDone = errors.New("process already finished")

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

// killProcess is uv_process_kill on Windows, through the host (hostos.Terminator): SIGTERM, SIGKILL,
// SIGINT and SIGQUIT end the process (exit code 1), 0 checks that it is running, anything else is
// ERROR_NOT_SUPPORTED.
func killProcess(c *child, sig int) error {
	t, ok := c.h.Proc.(hostos.Terminator)
	if !ok {
		return syscall.EPERM
	}
	switch sig {
	case 0:
		running, err := t.ProcessRunning(c.pid)
		if err != nil || !running {
			return errProcessDone
		}
		return nil
	case 15, 9, 2, 3:
		return t.TerminateProcess(c.pid, 1)
	}
	return syscall.Errno(50) // ERROR_NOT_SUPPORTED
}
