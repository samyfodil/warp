package hostos

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// The birth time is statx's stx_btime; where statx is unavailable, libuv's fallback to stat(2)
// reports ctime.
func TestStatxBirthtime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	var sx unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, path, 0, unix.STATX_BTIME, &sx); err != nil {
		t.Skip("no statx:", err)
	}
	fi, err := realFs{}.Statx(path, true)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := StatOf(fi)
	var want unix.StatxTimestamp // no btime from this file system: zero, as libuv
	if sx.Mask&unix.STATX_BTIME != 0 {
		want = sx.Btime
	}
	if s.Birthtime.Unix() != want.Sec || s.Birthtime.Nanosecond() != int(want.Nsec) {
		t.Fatalf("birthtime %v, statx %v.%v", s.Birthtime, want.Sec, want.Nsec)
	}

	noStatx.Store(true)
	defer noStatx.Store(false)
	if fi, err = (realFs{}).Statx(path, true); err != nil {
		t.Fatal(err)
	}
	if s, _ = StatOf(fi); !s.Birthtime.Equal(s.Ctime) {
		t.Fatalf("stat fallback: birthtime %v, ctime %v", s.Birthtime, s.Ctime)
	}
}
