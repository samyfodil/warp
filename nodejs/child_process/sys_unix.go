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
