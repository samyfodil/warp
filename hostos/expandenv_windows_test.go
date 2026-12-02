package hostos

import (
	"os"
	"syscall"
	"testing"
	"unsafe"
)

// TestExpandEnvironmentStringsIsTheSystems holds ExpandEnvironmentStrings, over the process's
// environment, to the system's.
func TestExpandEnvironmentStringsIsTheSystems(t *testing.T) {
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("ExpandEnvironmentStringsW")
	for k, v := range map[string]string{"WARPXB": "bee", "WARPXß": "sz", "WARPXÉ": "e", "WARPXı": "i"} {
		t.Setenv(k, v)
	}
	for _, s := range []string{"", "x", "%", "%%", "%%%", "a%", "%WARPXB", "%WARPXB%", "%warpxb%", "%WaRpXb%x",
		"%NOPE%WARPXB%", "%%WARPXB%", "%NOPE%%WARPXB%", "%WARPXB%%WARPXB%", "% WARPXB%", "%WARPXB %", "%=C:%", "%=::%",
		"x%NOPE", "%NOPE%", "%PATH%", "%path%", "%a=b%", "%WARPXß%", "%warpxß%", "%WARPXSS%", "%warpxé%", "%WARPXI%",
		"%warpxı%", "%SystemRoot%\\x %USERPROFILE%"} {
		w, err := syscall.UTF16FromString(s)
		if err != nil {
			t.Fatal(err)
		}
		n, _, _ := proc.Call(uintptr(unsafe.Pointer(&w[0])), 0, 0)
		buf := make([]uint16, n)
		proc.Call(uintptr(unsafe.Pointer(&w[0])), uintptr(unsafe.Pointer(&buf[0])), n)
		want := syscall.UTF16ToString(buf)
		if got := ExpandEnvironmentStrings(s, os.Environ()); got != want {
			t.Errorf("ExpandEnvironmentStrings(%q) = %q; the system's is %q", s, got, want)
		}
	}
}

// TestUpcaseIsTheSystems holds upcase to RtlUpcaseUnicodeChar over the BMP.
func TestUpcaseIsTheSystems(t *testing.T) {
	proc := syscall.NewLazyDLL("ntdll.dll").NewProc("RtlUpcaseUnicodeChar")
	bad := 0
	for c := rune(0); c <= 0xFFFF; c++ {
		r1, _, _ := proc.Call(uintptr(c))
		if want := rune(uint16(r1)); upcase(c) != want {
			if bad++; bad <= 40 {
				t.Errorf("upcase(%U) = %U; the system's is %U", c, upcase(c), want)
			}
		}
	}
	if bad > 40 {
		t.Errorf("%d characters differ", bad)
	}
}
