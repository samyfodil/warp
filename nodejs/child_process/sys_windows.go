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

// stdioPair: a child's pipes on Windows are the host's (hostos.Piper), read and written as files.
func stdioPair(*hostos.Host) (parent, child int, ok bool) { return -1, -1, false }

func inheritBlocking(*hostos.Host, uintptr) {}

// watchExit reports false: a Windows host waits for its children on goroutines.
func (c *child) watchExit(*eventloop.EventLoop, func(code int, sig string)) bool { return false }
