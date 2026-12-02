package hostos

import (
	"strings"
	"testing"
)

// TestFullPathName holds FullPathName to GetFullPathNameW's answers on Windows 11 (CPython's
// nt._getfullpathname) with the working directory C:\Users\samy\wpt.
func TestFullPathName(t *testing.T) {
	const wd = `C:\Users\samy\wpt`
	for _, c := range []struct{ path, want string }{
		{"foo", "C:\\Users\\samy\\wpt\\foo"},
		{"foo\\bar", "C:\\Users\\samy\\wpt\\foo\\bar"},
		{".\\foo", "C:\\Users\\samy\\wpt\\foo"},
		{"..\\foo", "C:\\Users\\samy\\foo"},
		{"..\\..\\..\\..\\..\\foo", "C:\\foo"},
		{"\\foo", "C:\\foo"},
		{"/foo/bar", "C:\\foo\\bar"},
		{"C:foo", "C:\\Users\\samy\\wpt\\foo"},
		{"c:foo", "C:\\Users\\samy\\wpt\\foo"},
		{"D:foo", "D:\\foo"},
		{"Z:foo", "Z:\\foo"},
		{"C:", "C:\\Users\\samy\\wpt"},
		{"D:", "D:\\"},
		{"C:\\\\a\\\\\\b", "C:\\a\\b"},
		{"C:/a//b/", "C:\\a\\b\\"},
		{"C:\\a\\.\\b\\..\\c", "C:\\a\\c"},
		{"C:\\a.\\b. ", "C:\\a\\b"},
		{"C:\\a\\b...", "C:\\a\\b"},
		{"C:\\a\\b  ", "C:\\a\\b"},
		{"a. . ", "C:\\Users\\samy\\wpt\\a"},
		{"C:\\a\\..\\..\\..\\b", "C:\\b"},
		{"\\\\server\\share\\a\\..\\b", "\\\\server\\share\\b"},
		{"\\\\server\\share\\..\\..\\x", "\\\\server\\share\\x"},
		{"\\\\server", "\\\\server"},
		{"\\\\server\\\\share", "\\\\server\\share"},
		{"//server/share/x", "\\\\server\\share\\x"},
		{"\\\\.\\C:\\a\\..\\b", "\\\\.\\C:\\b"},
		{"\\\\.\\pipe\\x\\..\\y", "\\\\.\\pipe\\y"},
		{"\\\\?\\C:\\a\\..\\b", "\\\\?\\C:\\b"},
		{"\\\\?\\C:/a", "\\\\?\\C:\\a"},
		{"\\\\?\\UNC\\s\\sh\\..\\x", "\\\\?\\UNC\\s\\x"},
		{"\\\\.", "\\\\.\\"},
		{"\\\\?", "\\\\?\\"},
		{"\\\\.\\\\", "\\\\.\\"},
		{"nul", "\\\\.\\nul"},
		{"NUL", "\\\\.\\NUL"},
		{"C:\\dir\\nul", "\\\\.\\nul"},
		{"nul.txt", "C:\\Users\\samy\\wpt\\nul.txt"},
		{"con", "\\\\.\\con"},
		{"COM1", "\\\\.\\COM1"},
		{"com1.txt", "C:\\Users\\samy\\wpt\\com1.txt"},
		{"aux:", "\\\\.\\aux"},
		{"lpt1 ", "\\\\.\\lpt1"},
		{".", "C:\\Users\\samy\\wpt"},
		{"..", "C:\\Users\\samy"},
		{"\\\\", "\\\\"},
		{"\\.", "C:\\"},
		{"\\..", "C:\\"},
		{"C:\\a\\b\\", "C:\\a\\b\\"},
		{"x\\", "C:\\Users\\samy\\wpt\\x\\"},
		{"C:\\a\\b\\.", "C:\\a\\b"},
		{"C:\\a\\b\\..", "C:\\a"},
		{"\u00e9\\\u00fc", "C:\\Users\\samy\\wpt\\\u00e9\\\u00fc"},
		{"\\\\server\\share", "\\\\server\\share"},
		{"\\\\server\\share\\\\", "\\\\server\\share\\"},
		{"C:..\\x", "C:\\Users\\samy\\x"},
		{"C:.", "C:\\Users\\samy\\wpt"},
		{"C:\\..", "C:\\"},
		{"D:\\a\\..\\..", "D:\\"},
		{"\\\\.\\C:", "\\\\.\\C:"},
		{"\\\\.\\UNC\\s\\x\\..\\y", "\\\\.\\UNC\\s\\y"},
		{"foo:bar", "C:\\Users\\samy\\wpt\\foo:bar"},
		{"..\\\\..\\\\x", "C:\\Users\\x"},
		{"a/./b/../../c", "C:\\Users\\samy\\wpt\\c"},
		{"nul.", "\\\\.\\nul"},
		{"nul .txt", "C:\\Users\\samy\\wpt\\nul .txt"},
		{"nul:x", "C:\\Users\\samy\\wpt\\nul:x"},
		{"NUL  ", "\\\\.\\NUL"},
		{"COM0", "C:\\Users\\samy\\wpt\\COM0"},
		{"COM\u00b9", "\\\\.\\COM\u00b9"},
		{"COM\u00b2", "\\\\.\\COM\u00b2"},
		{"LPT0", "C:\\Users\\samy\\wpt\\LPT0"},
		{"LPT9", "\\\\.\\LPT9"},
		{"COM10", "C:\\Users\\samy\\wpt\\COM10"},
		{"conin$", "\\\\.\\conin$"},
		{"CONOUT$", "\\\\.\\CONOUT$"},
		{"nul\\", "C:\\Users\\samy\\wpt\\nul\\"},
		{"C:nul", "\\\\.\\nul"},
		{"\\nul", "\\\\.\\nul"},
		{"dir/nul", "\\\\.\\nul"},
		{"nul..", "\\\\.\\nul"},
		{"nul. ", "\\\\.\\nul"},
		{"x\\nul.txt", "C:\\Users\\samy\\wpt\\x\\nul.txt"},
		{"CON:", "\\\\.\\CON"},
		{"con.x:y", "C:\\Users\\samy\\wpt\\con.x:y"},
		{"prn", "\\\\.\\prn"},
		{"aux.c", "C:\\Users\\samy\\wpt\\aux.c"},
		{"\\\\.\\CON", "\\\\.\\CON"},
		{"\\\\.\\nul", "\\\\.\\nul"},
		{"\\\\?\\nul", "\\\\?\\nul"},
		{"\\\\server\\nul", "\\\\server\\nul"},
		{"C:\\nul\\x", "C:\\nul\\x"},
		{"clock$", "C:\\Users\\samy\\wpt\\clock$"},
		{"nul:", "\\\\.\\nul"},
		{"nul :", "\\\\.\\nul"},
		{" nul", "C:\\Users\\samy\\wpt\\ nul"},
		{"\\\\\\\\server\\share", "\\\\\\server\\share"},
		{"\\\\server\\\\\\share\\\\x", "\\\\server\\share\\x"},
		{"\\\\s/sh/x", "\\\\s\\sh\\x"},
		{"\\\\?\\C:\\a.\\b. ", "\\\\?\\C:\\a\\b"},
		{"\\\\.\\C:\\a.\\b. ", "\\\\.\\C:\\a\\b"},
		{"C:\\a..\\b", "C:\\a..\\b"},
		{"C:\\a...\\b", "C:\\a...\\b"},
		{"C:\\a. \\b", "C:\\a. \\b"},
		{"C:\\a .\\b", "C:\\a \\b"},
		{"C:\\...\\b", "C:\\...\\b"},
		{"C:\\.. \\b", "C:\\.. \\b"},
		{"C:\\a\\.. \\b", "C:\\a\\.. \\b"},
		{"C:\\ \\b", "C:\\ \\b"},
		{"C:\\a\\ ", "C:\\a\\"},
		{"C:\\a\\. ", "C:\\a\\"},
		{"C:\\a\\.  .", "C:\\a\\"},
		{"...", "C:\\Users\\samy\\wpt\\"},
		{". .", "C:\\Users\\samy\\wpt\\"},
		{"C:\\a\\...", "C:\\a\\"},
		{"\\\\server\\share\\.", "\\\\server\\share"},
		{"\\\\server\\share\\..", "\\\\server\\share"},
		{"\\\\?\\UNC\\s\\sh\\..\\..\\x", "\\\\?\\UNC\\x"},
		{"\\\\?\\C:\\..\\..\\x", "\\\\?\\x"},
		{"\\\\.\\pipe\\..\\..\\x", "\\\\.\\x"},
		{"\\\\?\\", "\\\\?\\"},
		{"\\\\.\\", "\\\\.\\"},
		{"\\\\?\\C:", "\\\\?\\C:"},
		{"C:\\\\", "C:\\"},
		{"\\\\server\\share\\a\\..\\..\\..", "\\\\server\\share"},
		{"\\\\?\\UNC", "\\\\?\\UNC"},
		{"\\\\.\\UNC\\..\\x", "\\\\.\\x"},
		{"C:\\a\\b\\c\\..\\..\\..\\..\\..", "C:\\"},
		{"\u00e9:foo", "\u00c9:\\foo"},
		{"\u00e9:\\foo", "\u00e9:\\foo"},
		{"1:foo", "1:\\foo"},
		{"\\\\?\\Volume{01234567-89ab-cdef-0123-456789abcdef}\\a\\..\\b", "\\\\?\\Volume{01234567-89ab-cdef-0123-456789abcdef}\\b"},
		{"nul:.", "\\\\.\\nul"},
		{"nul::", "\\\\.\\nul"},
		{"nul: ", "\\\\.\\nul"},
		{"nul . :", "\\\\.\\nul"},
		{"nul:.:", "\\\\.\\nul"},
		{"nul. :", "\\\\.\\nul"},
		{"nul.:", "\\\\.\\nul"},
		{"LPT\u00b9", "\\\\.\\LPT\u00b9"},
		{"COM\u00b3", "\\\\.\\COM\u00b3"},
		{"LPT\u00b3", "\\\\.\\LPT\u00b3"},
		{"COM\u2074", "C:\\Users\\samy\\wpt\\COM\u2074"},
		{"conin$.", "\\\\.\\conin$"},
		{"CONIN$ ", "\\\\.\\CONIN$"},
		{"conin$:", "\\\\.\\conin$"},
		{"Nul", "\\\\.\\Nul"},
		{"C:\\x\\NuL. ", "\\\\.\\NuL"},
		{"C:\\x\\nul\\", "C:\\x\\nul\\"},
		{"nul\t", "C:\\Users\\samy\\wpt\\nul\t"},
		{"n\u00fcl", "C:\\Users\\samy\\wpt\\n\u00fcl"},
		{"\\\\.\\x\\nul", "\\\\.\\x\\nul"},
		{"C:\\x\\..\\nul", "\\\\.\\nul"},
		{"nul\\..", "C:\\Users\\samy\\wpt"},
		{"\\\\server\\share\\nul", "\\\\server\\share\\nul"},
		{"x/NUL:", "\\\\.\\NUL"},
		{"C:\\Users\\con", "C:\\Users\\con"},
		{".\\con", "C:\\Users\\samy\\wpt\\con"},
		{"\\con", "C:\\con"},
		{"C:con", "C:\\Users\\samy\\wpt\\con"},
		{"C:\\con", "C:\\con"},
		{"x\\..\\con", "C:\\Users\\samy\\wpt\\con"},
		{"con.", "\\\\.\\con"},
		{"con:", "\\\\.\\con"},
		{"C:\\Users\\aux", "C:\\Users\\aux"},
		{".\\nul", "\\\\.\\nul"},
		{"C:\\Users\\com1", "C:\\Users\\com1"},
		{"C:\\Users\\NUL.txt", "C:\\Users\\NUL.txt"},
		{"C:\\Users\\nul.", "\\\\.\\nul"},
		{"C:\\Users\\nul:", "\\\\.\\nul"},
		{"C:\\Users\\nul ", "\\\\.\\nul"},
		{"nope\\..\\con", "C:\\Users\\samy\\wpt\\con"},
		{"C:\\Users\\conout$", "C:\\Users\\conout$"},
		{"C:\\Users\\Nul", "\\\\.\\Nul"},
		{"C:\\Windows\\System32\\nul", "\\\\.\\nul"},
		{"C:\\Users\\samy\\wpt\\rec2.ps1\\nul", "\\\\.\\nul"},
	} {
		if got, err := FullPathName(c.path, wd, nil); err != nil || got != c.want {
			t.Errorf("FullPathName(%q) = %q, %v; want %q", c.path, got, err, c.want)
		}
	}
	for _, p := range []string{"", " "} {
		if got, err := FullPathName(p, wd, nil); err != WindowsError(123) {
			t.Errorf("FullPathName(%q) = %q, %v; want ERROR_INVALID_NAME", p, got, err)
		}
	}
	unc := func(string) string { return "" }
	for _, c := range []struct{ path, wd, want string }{
		{`\foo`, `\\localhost\C$\Users`, `\\localhost\C$\foo`},
		{`..\..\x`, `\\localhost\C$\Users`, `\\localhost\C$\x`},
		{`D:x`, `C:\a`, `D:\d\x`},
		{`C:x`, `C:\`, `C:\x`},
	} {
		dir := unc
		if c.path == `D:x` {
			dir = func(d string) string {
				if d == "D:" {
					return `D:\d`
				}
				return ""
			}
		}
		if got, err := FullPathName(c.path, c.wd, dir); err != nil || got != c.want {
			t.Errorf("FullPathName(%q) in %q = %q, %v; want %q", c.path, c.wd, got, err, c.want)
		}
	}
}

// TestOpenPathName holds OpenPathName to what Windows 11 opened for each path (CPython's os.stat in
// C:\\Users\\samy\\wpt): a device or a file; C:\\nope does not exist, rec2.ps1 is a file.
func TestOpenPathName(t *testing.T) {
	const wd = `C:\Users\samy\wpt`
	exists := func(p string) bool { return !strings.HasPrefix(p, `C:\nope`) }
	for _, c := range []struct {
		path   string
		device bool
	}{
		{"C:\\Users\\con", false},
		{".\\con", false},
		{"\\con", false},
		{"C:con", false},
		{"C:\\con", false},
		{"x\\..\\con", false},
		{"con.", true},
		{"con:", true},
		{"C:\\Users\\aux", false},
		{".\\nul", true},
		{"C:\\Users\\com1", false},
		{"C:\\Users\\NUL.txt", false},
		{"C:\\Users\\nul.", true},
		{"C:\\Users\\nul:", true},
		{"C:\\Users\\nul ", true},
		{"nope\\..\\con", false},
		{"C:\\Users\\conout$", false},
		{"C:\\Users\\Nul", true},
		{"C:\\Windows\\System32\\nul", true},
		{"C:\\Users\\samy\\wpt\\rec2.ps1\\nul", true},
		{"nul", true},
		{"NUL.", true},
		{"nul:", true},
		{"nul  ", true},
		{"C:nul", true},
		{"\\nul", true},
		{"C:\\nul", true},
		{"C:\\Users\\nul", true},
		{"C:\\nope\\nul", false},
		{".\\nul", true},
		{"x\\..\\nul", true},
		{"nul.txt", false},
		{"con", true},
		{"C:\\Users\\con", false},
		{"C:/Users/nul", true},
		{"conout$", true},
		{"COM1", true},
		{"\\\\.\\nul", true},
		{"C:\\Users\\samy\\wpt\\nul", true},
	} {
		got, err := OpenPathName(c.path, wd, nil, exists)
		if err != nil || strings.HasPrefix(got, `\\.\`) != c.device {
			t.Errorf("OpenPathName(%q) = %q, %v; a device: %v", c.path, got, err, c.device)
		}
	}
	for _, c := range []struct{ path, want string }{
		{`C:\nope\nul`, `C:\nope\nul`},
		{`x\..\NUL.`, `\\.\NUL`},
		{`\\?\C:\a\..\b.`, `\\?\C:\a\..\b.`},
		{`C:/a/./b/`, `C:\a\b\`},
	} {
		if got, err := OpenPathName(c.path, wd, nil, exists); err != nil || got != c.want {
			t.Errorf("OpenPathName(%q) = %q, %v; want %q", c.path, got, err, c.want)
		}
	}
}
