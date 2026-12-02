package hostos

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// TestRealWindowsCapabilities: the real host is every Windows capability the runtime looks for.
func TestRealWindowsCapabilities(t *testing.T) {
	h := Real()
	for name, ok := range map[string]bool{
		"WinHandles":      is[WinHandles](h.Proc),
		"WinProcesses":    is[WinProcesses](h.Proc),
		"WinPipes":        is[WinPipes](h.Proc),
		"WinOverlappedIO": is[WinOverlappedIO](h.Proc),
		"WinFileMapping":  is[WinFileMapping](h.Proc),
		"WinFiles":        is[WinFiles](h.Proc),
		"CodePages":       is[CodePages](h.Proc),
		"WinStrings":      is[WinStrings](h.Proc),
		"WinLocales":      is[WinLocales](h.Proc),
		"Poller":          is[Poller](h.Proc),
		"WinSockets":      is[WinSockets](h.Net),
		"Net":             h.Net != nil,
		"WinCRT":          is[WinCRT](h.Proc),
		"WinErrorMode":    is[WinErrorMode](h.Proc),
		"WinFileLocks":    is[WinFileLocks](h.Proc),
		"WinClocks":       is[WinClocks](h.Proc),
		"CRTOpener":       is[CRTOpener](h.FS),
	} {
		if !ok {
			t.Errorf("the real host is not %s", name)
		}
	}
}

func is[C any](v any) bool {
	_, ok := v.(C)
	return ok
}

// TestRealLocaleAndDisk: the user's locale has an ISO 639 language, and the system drive a size.
func TestRealLocaleAndDisk(t *testing.T) {
	p := Real().Proc
	if lang, err := p.(WinLocales).UserLocaleInfo(0x59); err != nil || lang == "" {
		t.Errorf("LOCALE_SISO639LANGNAME = %q, %v", lang, err)
	}
	if _, total, free, err := p.(WinFiles).DiskFreeSpace(os.Getenv("SystemDrive") + `\`); err != nil || total == 0 || free > total {
		t.Errorf("DiskFreeSpace = %d, %d, %v", total, free, err)
	}
}

// TestRealOpenCRT: the C runtime's dispositions, _O_TEMPORARY's delete on close, a directory's
// ERROR_ACCESS_DENIED, and pmode without _S_IWRITE making a read-only file.
func TestRealOpenCRT(t *testing.T) {
	dir := t.TempDir()
	fsys := Real().FS
	p := filepath.Join(dir, "f")
	f, err := OpenCRT(fsys, p, CRTRdwr|CRTCreat|CRTExcl|CRTNoinherit, 0o444)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm()&0o200 != 0 {
		t.Errorf("pmode 0o444 made mode %v, want read-only", fi.Mode())
	}
	if _, err := OpenCRT(fsys, p, CRTRdwr, 0); !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		t.Errorf("writing a read-only file: %v, want ERROR_ACCESS_DENIED", err)
	}
	if _, err := OpenCRT(fsys, p, CRTCreat|CRTExcl, 0o666); !errors.Is(err, windows.ERROR_FILE_EXISTS) {
		t.Errorf("_O_CREAT|_O_EXCL of an existing file: %v, want ERROR_FILE_EXISTS", err)
	}
	if _, err := OpenCRT(fsys, dir, 0, 0); !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		t.Errorf("a directory: %v, want ERROR_ACCESS_DENIED", err)
	}
	tmp := filepath.Join(dir, "t")
	f, err = OpenCRT(fsys, tmp, CRTRdwr|CRTCreat|CRTTemporary, 0o666)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tmp); err != nil {
		t.Fatalf("_O_TEMPORARY file while open: %v", err)
	}
	f.Close()
	if _, err := os.Stat(tmp); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("_O_TEMPORARY file after close: %v, want it gone", err)
	}
}
