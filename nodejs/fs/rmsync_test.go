package fs

import (
	"errors"
	iofs "io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/samyfodil/warp/hostos"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
)

// rmFS is the real file system with each directory read in name order, except first, read before
// the rest, and with deny's unlink failing as it does in a directory without write permission.
type rmFS struct {
	hostos.Fs
	first, deny string
}

func (f rmFS) Lstat(name string) (iofs.FileInfo, error) { return f.Fs.(hostos.Lstater).Lstat(name) }
func (f rmFS) Rmdir(name string) error                  { return f.Fs.(hostos.Unlinker).Rmdir(name) }

func (f rmFS) Unlink(name string) error {
	if name == f.deny {
		return &iofs.PathError{Op: "unlink", Path: name, Err: syscall.EACCES}
	}
	return f.Fs.(hostos.Unlinker).Unlink(name)
}

func (f rmFS) Open(name string) (hostos.File, error) {
	d, err := f.Fs.Open(name)
	if err != nil {
		return nil, err
	}
	return rmDir{d, f.first}, nil
}

type rmDir struct {
	hostos.File
	first string
}

func (d rmDir) ReadDir(n int) ([]iofs.DirEntry, error) {
	ents, err := d.File.ReadDir(n)
	slices.SortFunc(ents, func(a, b iofs.DirEntry) int {
		switch {
		case a.Name() == d.first:
			return -1
		case b.Name() == d.first:
			return 1
		}
		return strings.Compare(a.Name(), b.Name())
	})
	return ents, err
}

// What a removal leaves when one file under the tree cannot be removed, read first or last, by
// each C++ library's remove_all, as node 23 on Linux (libstdc++) and macOS (libc++) leaves it.
func TestRemoveAll(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows' removal is MSVC's (TestRemoveAllMSVC)")
	}
	for _, c := range []struct {
		lib, first string
		want       error
		left       string
	}{
		{"libstdc++", "locked", syscall.EACCES, "d0,f0,f1,locked"},
		{"libstdc++", "~", syscall.EACCES, "locked"},
		{"libc++", "locked", syscall.ENOTEMPTY, "locked"},
		{"libc++", "~", syscall.ENOTEMPTY, "locked"},
	} {
		dir := t.TempDir()
		tree := filepath.Join(dir, "t")
		for _, p := range []string{"locked/g", "f0", "f1", "d0/inner/h"} {
			p = filepath.Join(tree, p)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		fsys := rmFS{hostos.Real().FS, c.first, filepath.Join(tree, "locked", "g")}
		b := &binding{st: &nodehost.State{Host: &hostos.Host{FS: fsys}}}
		remove := b.removeAllFirst
		if c.lib == "libc++" {
			remove = b.removeAllEach
		}
		err := remove(tree)
		var left []string
		if ents, rerr := os.ReadDir(tree); rerr == nil {
			for _, e := range ents {
				left = append(left, e.Name())
			}
		}
		if !errors.Is(err, c.want) || strings.Join(left, ",") != c.left {
			t.Errorf("%s, %s first: %v, left %v; want %v, left %s", c.lib, c.first, err, left, c.want, c.left)
		}
	}
}

// MSVC's remove_all, node 23's on Windows, removes what is read-only too: a file, and a directory
// (chmod 0o500's attribute) with entries.
func TestRemoveAllMSVC(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("MSVC's removal is Windows'")
	}
	tree := filepath.Join(t.TempDir(), "t")
	for _, p := range []string{"ro/sub/f", "ro/g", "h"} {
		p = filepath.Join(tree, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"ro/g", "ro/sub", "ro"} {
		if err := os.Chmod(filepath.Join(tree, p), 0o500); err != nil {
			t.Fatal(err)
		}
	}
	b := &binding{st: &nodehost.State{Host: hostos.Real()}}
	if err := b.removeAll(tree); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(tree); !errors.Is(err, iofs.ErrNotExist) {
		t.Fatalf("left: %v", err)
	}
	if err := b.removeAll(tree); err != nil {
		t.Fatalf("missing: %v", err)
	}
}
