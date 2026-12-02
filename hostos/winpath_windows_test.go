package hostos

import (
	"syscall"
	"testing"
	"unsafe"
)

// TestSkipRootIsTheSystems holds SkipRoot to the system's PathCchSkipRoot.
func TestSkipRootIsTheSystems(t *testing.T) {
	proc := syscall.NewLazyDLL("api-ms-win-core-path-l1-1-0.dll").NewProc("PathCchSkipRoot")
	if err := proc.Find(); err != nil {
		t.Skip(err)
	}
	for _, p := range []string{"", "a", `a\b`, `\`, `\a`, `\\`, `\\a`, `\\a\`, `\\a\b`, `\\a\b\c`, `\\a\\c`, `\\a\b\\c`,
		`C:`, `C:a`, `C:\`, `C:\a`, `c:\a\b`, `1:\a`, `:\a`, `\\?`, `\\?\`, `\\?\a`, `\\?\C:`, `\\?\C:\`, `\\?\C:\a`,
		`\\?\C:a`, `\\?\UNC`, `\\?\UNC\`, `\\?\UNC\s`, `\\?\UNC\s\h`, `\\?\UNC\s\h\a`, `\\?\unc\s\h\a`, `\\.\`, `\\.\C:\a`,
		`\\.\pipe\x`, `\\?\Volume{01234567-89ab-cdef-0123-456789abcdef}`, `\\?\Volume{01234567-89ab-cdef-0123-456789abcdef}\a`,
		`\\?\Volume{01234567-89ab-cdef-0123-456789abcdeg}\a`, `\\?\volume{01234567-89AB-CDEF-0123-456789ABCDEF}\a`, `é:\a`,
		`\\é\ü\a`, `\\?\é:\a`, `ж:a`, `\\?\ж:`, `ℕ:\a`, `😀:\a`, `_:\a`, `٣:\a`, `ĉ:\a`, `ɐ:\a`, `Ł:\a`, `ª:\a`, `ß:\a`, `×:\a`, `÷:\a`, `µ:\a`, `ÿ:\a`, `Ā:\a`, `š:\a`, `º:\a`, `À:\a`, `Þ:\a`, `ð:\a`, `@:\a`, `[:\a`, `{:\a`, `\x{100}A:\a`} {
		w, err := syscall.UTF16FromString(p)
		if err != nil {
			t.Fatal(err)
		}
		var end *uint16
		hr, _, _ := proc.Call(uintptr(unsafe.Pointer(&w[0])), uintptr(unsafe.Pointer(&end)))
		wantOK := int32(hr) >= 0
		var want int
		if wantOK {
			want = len(syscall.UTF16ToString(w[:(uintptr(unsafe.Pointer(end))-uintptr(unsafe.Pointer(&w[0])))/2]))
		}
		got, ok := SkipRoot(p)
		if ok != wantOK || got != want {
			t.Errorf("SkipRoot(%q) = %d, %v; the system's is %d, %v", p, got, ok, want, wantOK)
		}
	}
}
