package hostos

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"
)

// TestMountOverAFile: an archive is a file on the host, mounted as a directory at its own path. A path
// under it the archive does not have is missing (ENOENT), as in a directory, not ENOTDIR, which the host
// answers because the mount point is a file there; a path outside the mount keeps the host's answer.
func TestMountOverAFile(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "app.warp")
	if err := os.WriteFile(archive, []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := Mount(Real().FS, archive, fstest.MapFS{"server.js": {Data: []byte("x")}})
	if _, err := m.Stat(filepath.Join(archive, "server.js")); err != nil {
		t.Fatalf("a file the archive has: %v", err)
	}
	missing := filepath.Join(archive, "public")
	if _, err := m.Stat(missing); !errors.Is(err, syscall.ENOENT) {
		t.Errorf("Stat of a path the archive lacks: %v, want ENOENT", err)
	}
	if _, err := m.Open(missing); !errors.Is(err, syscall.ENOENT) {
		t.Errorf("Open of a path the archive lacks: %v, want ENOENT", err)
	}
	other := filepath.Join(dir, "plain")
	if err := os.WriteFile(other, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Stat(filepath.Join(other, "x")); !errors.Is(err, syscall.ENOTDIR) {
		t.Errorf("a path under a plain file outside the mount: %v, want the host's ENOTDIR", err)
	}
}

// TestMountNamespacedPath: on Windows node's fs hands the host every path as \\?\C:\..., which names
// the mount as the plain path does, and so does the path in another case.
//
// Ablate: compare name with m.dir as it comes in under, and the archive's file is missing.
func TestMountNamespacedPath(t *testing.T) {
	if filepath.Separator != '\\' {
		t.Skip("Windows paths")
	}
	archive := filepath.Join(t.TempDir(), "app.warp")
	if err := os.WriteFile(archive, []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := Mount(Real().FS, archive, fstest.MapFS{"src/main.js": {Data: []byte("x")}})
	for _, p := range []string{`\\?\` + archive + `\src\main.js`, strings.ToUpper(archive) + `\src\main.js`} {
		if fi, err := m.Stat(p); err != nil || fi.Size() != 1 {
			t.Errorf("Stat(%s) = %v %v, want the archive's file", p, fi, err)
		}
	}
	if _, err := m.Stat(`\\?\` + archive + `\public`); !errors.Is(err, syscall.ENOENT) {
		t.Errorf("a path the archive lacks: %v, want ENOENT", err)
	}
}

// streamFS is fsys whose files read only in order, as a deflated archive entry does.
type streamFS struct{ fsys fs.FS }

type streamFile struct{ f fs.File }

func (s streamFS) Open(name string) (fs.File, error) {
	f, err := s.fsys.Open(name)
	if err != nil {
		return nil, err
	}
	if st, err := f.Stat(); err == nil && st.IsDir() {
		return f, nil
	}
	return streamFile{f}, nil
}

func (s streamFile) Read(p []byte) (int, error) { return s.f.Read(p) }
func (s streamFile) Stat() (fs.FileInfo, error) { return s.f.Stat() }
func (s streamFile) Close() error               { return s.f.Close() }

// TestMountReadsByPosition: a file of the mount reads at an offset and seeks though its file system
// only reads in order (node's fs.read with a position, a ranged createReadStream), and its in-order
// reads go on where they were; a directory's positioned read is EISDIR.
//
// Ablate: drop content in ReadAt and the positioned read is EISDIR.
func TestMountReadsByPosition(t *testing.T) {
	dir := t.TempDir()
	m := Mount(Real().FS, dir, streamFS{fstest.MapFS{"a.js": {Data: []byte("0123456789abcdef")}, "d/x": {Data: []byte("x")}}})
	f, err := m.Open(filepath.Join(dir, "a.js"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b := make([]byte, 4)
	if n, err := f.Read(b); n != 4 || err != nil || string(b) != "0123" {
		t.Fatalf("read %q %v", b[:n], err)
	}
	ra := f.(io.ReaderAt)
	if n, err := ra.ReadAt(b, 10); n != 4 || err != nil || string(b) != "abcd" {
		t.Fatalf("read at 10: %q %v", b[:n], err)
	}
	if n, err := f.Read(b); n != 4 || err != nil || string(b) != "4567" {
		t.Fatalf("the read after it: %q %v, want it to go on at 4", b[:n], err)
	}
	if off, err := f.(io.Seeker).Seek(0, io.SeekEnd); off != 16 || err != nil {
		t.Fatalf("seek to the end: %d %v", off, err)
	}
	d, err := m.Open(filepath.Join(dir, "d"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.(io.ReaderAt).ReadAt(b, 0); !errors.Is(err, syscall.EISDIR) {
		t.Errorf("a directory's positioned read: %v, want EISDIR", err)
	}
}

// TestMountAtFSFollowsBase: the mount is an AtFS only over one, so that a caller refuses the
// *at() calls' flags where the host has no such calls.
func TestMountAtFSFollowsBase(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "m")
	if _, ok := Mount(plainFs{Real().FS}, dir, fstest.MapFS{}).(AtFS); ok {
		t.Error("a mount over a file system without AtFS is one")
	}
	_, baseAt := Real().FS.(AtFS)
	if _, ok := Mount(Real().FS, dir, fstest.MapFS{}).(AtFS); ok != baseAt {
		t.Errorf("a mount over the real host is an AtFS: %v; the host is: %v", ok, baseAt)
	}
}
