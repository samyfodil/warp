package builtin

import (
	iofs "io/fs"
	"os"
	"runtime"
	"strings"

	"github.com/samyfodil/warp/hostos"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
)

// MKDirp is node's MKDirpSync, or with async its MKDirpAsync: mkdir of path on st's host, of a
// missing parent first, walking up the separators of path (on Windows of the resolved path node
// walks), code naming an error's libuv code. first is the first directory it made ("" for none); a
// failure's at is the path of the request that failed, what an async error names (req->path), where
// a sync one names the caller's path. A directory still missing once its parent is there fails with
// ENOENT, where node's would try its parent again forever (a path under /proc, which takes no
// directories).
func MKDirp(st *nodehost.State, path string, mode os.FileMode, async bool, code func(error) string) (first, at string, err error) {
	seps := "/"
	if runtime.GOOS == "windows" {
		if path, err = st.Abs(path); err != nil {
			return "", path, err
		}
		seps = `\/`
	}
	mkdir := func(p string) error {
		abs, err := st.Abs(p)
		if err != nil {
			return err
		}
		return st.Host.FS.Mkdir(abs, mode)
	}
	stat := func(p string) (os.FileInfo, error) {
		abs, err := st.Abs(p)
		if err != nil {
			return nil, err
		}
		return st.Host.FS.Stat(abs)
	}
	paths := []string{path}
	var retried map[string]bool
	for len(paths) > 0 {
		next := paths[len(paths)-1]
		paths = paths[:len(paths)-1]
		err := mkdir(next)
		for {
			c := ""
			if err != nil {
				c = code(err)
			}
			switch {
			case err == nil:
				if first == "" {
					first = next
				}
				if len(paths) == 0 {
					return first, "", nil
				}
			case c == "EACCES" || c == "ENOTDIR" || c == "EPERM" || c == "ENOSPC" && !async:
				return "", next, err
			case c == "ENOENT":
				if retried[next] {
					return "", next, err
				}
				dir := next
				if i := strings.LastIndexAny(next, seps); i >= 0 {
					dir = next[:i]
				}
				if dir != next {
					if retried == nil {
						retried = map[string]bool{}
					}
					retried[next] = true
					paths = append(paths, next, dir)
				} else if len(paths) == 0 {
					err = iofs.ErrExist
					continue
				}
			default:
				fi, serr := stat(next)
				dir := serr == nil && fi.IsDir()
				if c == "EEXIST" && len(paths) > 0 { // a parent made meanwhile, or a file
					switch {
					case dir:
					case serr != nil && !async:
						return "", next, serr
					default:
						return "", next, hostos.ErrNotDir
					}
					break
				}
				switch {
				case serr != nil:
					return "", next, serr
				case !dir:
					return "", next, iofs.ErrExist
				case async: // MKDirpAsync is done once its stat finds a directory
					return first, "", nil
				}
			}
			break
		}
	}
	return first, "", nil
}
