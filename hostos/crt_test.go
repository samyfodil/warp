package hostos

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"testing/fstest"
)

// plainFs is a file system with none of the optional interfaces.
type plainFs struct{ Fs }

// TestOpenCRTWithoutOpener: a file system without CRTOpener opens with Go's flags for the C
// runtime's, and refuses the flags Go has none for.
func TestOpenCRTWithoutOpener(t *testing.T) {
	fsys := plainFs{Real().FS}
	p := filepath.Join(t.TempDir(), "f")
	f, err := OpenCRT(fsys, p, CRTRdwr|CRTCreat|CRTExcl, 0o666)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, err := OpenCRT(fsys, p, CRTRdwr|CRTCreat|CRTExcl, 0o666); !errors.Is(err, os.ErrExist) {
		t.Errorf("_O_CREAT|_O_EXCL of an existing file: %v, want it to exist", err)
	}
	if _, err := OpenCRT(fsys, p, CRTRdwr|CRTTemporary, 0o666); !errors.Is(err, syscall.ENOSYS) {
		t.Errorf("_O_TEMPORARY without CRTOpener: %v, want ENOSYS", err)
	}
	if _, err := OpenCRT(fsys, p, 3, 0o666); !errors.Is(err, WindowsError(87)) {
		t.Errorf("access mode 3: %v, want ERROR_INVALID_PARAMETER", err)
	}
}

// TestMountOpenCRT: the mount's files open for reading only; a host file opens on the host.
func TestMountOpenCRT(t *testing.T) {
	dir := t.TempDir()
	lib := filepath.Join(dir, "lib")
	m := Mount(Real().FS, lib, fstest.MapFS{"a.py": {Data: []byte("x")}}).(CRTOpener)
	f, err := m.OpenCRT(filepath.Join(lib, "a.py"), 0, 0o666)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	for _, oflag := range []int{CRTRdwr, CRTTemporary} {
		if _, err := m.OpenCRT(filepath.Join(lib, "a.py"), oflag, 0o666); !errors.Is(err, syscall.EROFS) {
			t.Errorf("oflag %#x of a mount file: %v, want EROFS", oflag, err)
		}
	}
	f, err = m.OpenCRT(filepath.Join(dir, "h"), CRTWronly|CRTCreat, 0o666)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, err := os.Stat(filepath.Join(dir, "h")); err != nil {
		t.Errorf("a host file: %v", err)
	}
}
