package hostos

import (
	"errors"
	"io"
	"io/fs"
	"path/filepath"
	"strings"
	"syscall"
)

// The helpers below are what a C library or Go's os package does on top of the system calls, done
// here over a Host so both engines and the Node.js layer share them (docs/57).

// Getenv is key's value in h's environment, "" when unset.
func (h *Host) Getenv(key string) string {
	v, _ := h.LookupEnv(key)
	return v
}

// LookupEnv is key's value in h's environment and whether it is set.
func (h *Host) LookupEnv(key string) (string, bool) {
	if l, ok := h.Env.(EnvLookuper); ok {
		return l.LookupEnv(key)
	}
	for _, kv := range h.Env.Environ() {
		if v, ok := strings.CutPrefix(kv, key+"="); ok {
			return v, true
		}
	}
	return "", false
}

// TempDir is os.TempDir over h's environment: $TMPDIR, else /tmp; on Windows GetTempPath's order,
// TMP, TEMP, USERPROFILE, then the Windows directory.
func (h *Host) TempDir() string {
	if h.Platform() != "windows" {
		if d := h.Getenv("TMPDIR"); d != "" {
			return d
		}
		return "/tmp"
	}
	for _, k := range []string{"TMP", "TEMP", "USERPROFILE", "SystemRoot", "windir"} {
		if d := h.Getenv(k); d != "" {
			return filepath.Clean(d)
		}
	}
	return `C:\Windows`
}

// StatOf is the system's stat inside a FileInfo h's file system made, false for one it emulates.
func StatOf(fi fs.FileInfo) (StatSys, bool) {
	switch s := fi.Sys().(type) {
	case *StatSys:
		return *s, true
	case StatSys:
		return s, true
	}
	return sysOf(fi)
}

// Realpath is realpath(3) of absolute path p over h's file system: every symbolic link resolved
// through Lstat and Readlink, ELOOP past 40. A file system without links leaves p as it is.
func (h *Host) Realpath(p string) (string, error) {
	sl, ok := h.FS.(Symlinker)
	if !ok {
		return filepath.Clean(p), nil
	}
	sep := string(filepath.Separator)
	p = filepath.Clean(p)
	vol := filepath.VolumeName(p)
	rest := strings.Split(p[len(vol):], sep)
	resolved := vol + sep
	for hops := 0; len(rest) > 0; {
		c := rest[0]
		rest = rest[1:]
		if c == "" || c == "." {
			continue
		}
		next := filepath.Join(resolved, c)
		fi, err := sl.Lstat(next)
		if err != nil {
			return "", err
		}
		if fi.Mode()&fs.ModeSymlink == 0 {
			resolved = next
			continue
		}
		if hops++; hops > 40 {
			return "", syscall.ELOOP
		}
		target, err := sl.Readlink(next)
		if err != nil {
			return "", err
		}
		if filepath.IsAbs(target) {
			v := filepath.VolumeName(target)
			resolved, target = v+sep, target[len(v):]
		}
		rest = append(strings.Split(target, sep), rest...)
	}
	return resolved, nil
}

// RemoveAll is os.RemoveAll over h's file system: path and everything under it, nil when path does
// not exist, the first error otherwise.
func (h *Host) RemoveAll(path string) error {
	lstat := h.FS.Stat
	if l, ok := h.FS.(Lstater); ok {
		lstat = l.Lstat
	}
	fi, err := lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if fi.IsDir() {
		d, err := h.FS.Open(path)
		if err != nil {
			return err
		}
		var first error
		for {
			ents, rerr := d.ReadDir(256)
			for _, e := range ents {
				if err := h.RemoveAll(filepath.Join(path, e.Name())); err != nil && first == nil {
					first = err
				}
			}
			if rerr == io.EOF || len(ents) == 0 {
				break
			}
			if rerr != nil {
				first = rerr
				break
			}
		}
		d.Close()
		if first != nil {
			return first
		}
	}
	if err := h.FS.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Unlinker is a file system that removes a file and a directory with the calls that tell them
// apart (unlink(2) refuses a directory, rmdir(2) a file), each with its system's error; without it
// Remove serves both.
type Unlinker interface {
	Unlink(name string) error
	Rmdir(name string) error
}

// Deleter is a file system that removes a file or an empty directory with one call, as Windows'
// C++ library does (MSVC's std::filesystem::remove): through a handle opened for deletion, with
// POSIX semantics (the name goes at once, though others hold it open) and the read-only attribute
// ignored. Delete fails with the system's error, a missing name's among them.
type Deleter interface {
	Delete(name string) error
}

// Statxer is a file system that reports what stat(2) does not, as libuv's stat does on Linux with
// statx(2): Statx of a path (follow false for lstat); Fstatx of a host descriptor. StatOf reads
// the FileInfo's StatSys, the birth time among it.
type Statxer interface {
	Statx(name string, follow bool) (fs.FileInfo, error)
}

// FdStatxer is a host that reports a descriptor's statx (Statxer).
type FdStatxer interface {
	Fstatx(fd int) (fs.FileInfo, error)
}
