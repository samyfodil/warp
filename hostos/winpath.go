package hostos

import (
	"strings"
	"unicode/utf8"
)

// Windows' path syntax: pure functions of a string, which a Windows host's programs reach whatever
// host they run on (a host that grants nothing still has them).

// SkipRoot is PathCchSkipRoot: the length of path's root (a drive, a UNC server and share, a
// \\?\-prefixed drive, UNC or volume), false where it finds none. path's separators are
// backslashes.
func SkipRoot(path string) (int, bool) {
	if path == "" || len(path) >= 3 && strings.EqualFold(path[:3], `\\?`) && !prefixedVolume(path) && !prefixedUNC(path) && !prefixedDisk(path) {
		return 0, false
	}
	end, ok := rootEnd(path)
	if !ok {
		return 0, false
	}
	end++
	switch {
	case prefixedUNC(path):
		end = nextSegment(path, nextSegment(path, end))
	case at(path, 0) == '\\' && at(path, 1) == '\\' && at(path, 2) != '?':
		end = nextSegment(path, end)
		if at(path, end) != '\\' {
			end = nextSegment(path, end)
		}
	}
	return end, true
}

// rootEnd is the index of the last character of path's root.
func rootEnd(path string) (int, bool) {
	switch {
	case prefixedVolume(path):
		if at(path, 48) == '\\' {
			return 48, true
		}
		return 47, true
	case prefixedUNC(path):
		return 7, true
	case prefixedDisk(path):
		n := 4 + driveLen(path[4:])
		if at(path, n) == '\\' {
			return n, true
		}
		return n - 1, true
	case at(path, 0) == '\\' && at(path, 1) == '\\':
		return 1, true
	case at(path, 0) == '\\':
		return 0, true
	case driveSpec(path):
		n := driveLen(path)
		if at(path, n) == '\\' {
			return n, true
		}
		return n - 1, true
	}
	return 0, false
}

// nextSegment is the index past the backslash that ends the segment at i, the end of path when
// none does.
func nextSegment(path string, i int) int {
	if j := strings.IndexByte(path[min(i, len(path)):], '\\'); j >= 0 {
		return i + j + 1
	}
	return len(path)
}

func at(s string, i int) byte {
	if i < len(s) {
		return s[i]
	}
	return 0
}

// driveSpec is a drive: a letter, then a colon. The system's letters are Latin-1's: ASCII's and
// U+00C0 to U+00FF but for × and ÷.
func driveSpec(s string) bool {
	c, n := utf8.DecodeRuneInString(s)
	letter := c|0x20 >= 'a' && c|0x20 <= 'z' || c >= 0xc0 && c <= 0xff && c != 0xd7 && c != 0xf7
	return letter && at(s, n) == ':'
}

// driveLen is the length of the drive s starts with.
func driveLen(s string) int {
	_, n := utf8.DecodeRuneInString(s)
	return n + 1
}

func prefixedUNC(s string) bool { return len(s) >= 8 && strings.EqualFold(s[:8], `\\?\UNC\`) }

func prefixedDisk(s string) bool { return strings.HasPrefix(s, `\\?\`) && driveSpec(s[4:]) }

// prefixedVolume is \\?\Volume{GUID}.
func prefixedVolume(s string) bool {
	if len(s) < 48 || !strings.EqualFold(s[:10], `\\?\Volume`) {
		return false
	}
	for i, c := range []byte(s[10:48]) {
		switch i {
		case 0:
			if c != '{' {
				return false
			}
		case 9, 14, 19, 24:
			if c != '-' {
				return false
			}
		case 37:
			if c != '}' {
				return false
			}
		default:
			if !isHex(c) {
				return false
			}
		}
	}
	return true
}

func isHex(c byte) bool { return c >= '0' && c <= '9' || c|0x20 >= 'a' && c|0x20 <= 'f' }

// winPathKind is RtlDetermineDosPathNameType_U's type of a path.
type winPathKind int

const (
	winRelative      winPathKind = iota // foo
	winRooted                           // \foo
	winDriveRelative                    // C:foo
	winDriveAbsolute                    // C:\foo
	winUNC                              // \\server\share
	winDevice                           // \\.\foo, \\?\foo
	winDeviceRoot                       // \\., \\?
)

func isWinSep(c byte) bool { return c == '\\' || c == '/' }

func winPathKindOf(p string) winPathKind {
	switch {
	case len(p) >= 2 && isWinSep(p[0]) && isWinSep(p[1]):
		if len(p) >= 3 && (p[2] == '.' || p[2] == '?') {
			if len(p) == 3 {
				return winDeviceRoot
			}
			if isWinSep(p[3]) {
				return winDevice
			}
		}
		return winUNC
	case len(p) >= 1 && isWinSep(p[0]):
		return winRooted
	}
	if n := driveUnit(p); n > 0 {
		if n < len(p) && isWinSep(p[n]) {
			return winDriveAbsolute
		}
		return winDriveRelative
	}
	return winRelative
}

// driveUnit is the length of the drive the system reads at p's start, one UTF-16 unit then a
// colon (a lone surrogate among them); 0 for none.
func driveUnit(p string) int {
	c, n := utf8.DecodeRuneInString(p)
	if c == utf8.RuneError && n == 1 && len(p) >= 3 && p[0] == 0xed && p[1]&0xe0 == 0xa0 {
		n = 3
	} else if c == utf8.RuneError && n <= 1 || c >= 0x10000 {
		return 0
	}
	if at(p, n) != ':' {
		return 0
	}
	return n + 1
}

// Drive is the drive path starts with, as the system upcases it ("C:"); "" for none.
func Drive(path string) string {
	n := driveUnit(path)
	if n == 0 {
		return ""
	}
	c, _ := utf8.DecodeRuneInString(path)
	if c == utf8.RuneError {
		return path[:n]
	}
	return string(upcase(c)) + ":"
}

// dosDevices are the names the system reads as a device (Windows 11's RtlIsDosDeviceName_U): COM0
// and LPT0 are not among them, the superscript digits are.
var dosDevices = []string{"NUL", "CON", "PRN", "AUX", "CONIN$", "CONOUT$",
	"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "COM\u00b9", "COM\u00b2", "COM\u00b3",
	"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9", "LPT\u00b9", "LPT\u00b2", "LPT\u00b3"}

// DosDevice is the DOS device path names, its last component less the spaces, dots and colons
// after it, and the directory part before that (a drive among them): any device for a bare name,
// only NUL after a directory part.
func DosDevice(path string) (name, dir string, ok bool) {
	start := 0
	switch winPathKindOf(path) {
	case winUNC, winDevice, winDeviceRoot:
		return "", "", false
	case winDriveAbsolute, winDriveRelative:
		start = driveUnit(path)
	}
	for i := start; i < len(path); i++ {
		if isWinSep(path[i]) {
			start = i + 1
		}
	}
	name = strings.TrimRight(path[start:], " .:")
	devices := dosDevices
	if start > 0 {
		devices = dosDevices[:1]
	}
	for _, d := range devices {
		if len(name) == len(d) && asciiEqualFold(name, d) {
			return name, path[:start], true
		}
	}
	return "", "", false
}

func asciiEqualFold(a, b string) bool {
	for i := 0; i < len(a); i++ {
		x, y := a[i], b[i]
		if 'a' <= x && x <= 'z' {
			x -= 'a' - 'A'
		}
		if x != y {
			return false
		}
	}
	return true
}

// FullPathName is GetFullPathNameW's full path name of path against the working directory wd, a full
// path name itself: a device name for a DOS device (\\.\NUL); otherwise the path on wd, its drive or
// its root, with separators made backslashes and doubled ones single, . and .. components gone (..
// never above the root), a single dot ending an inner component dropped and the dots and spaces
// ending the last one. A path relative to a drive other than wd's is on that drive's working
// directory, driveDir's for it ("C:"), else its root. A path that is empty or all spaces is
// ERROR_INVALID_NAME.
func FullPathName(path, wd string, driveDir func(drive string) string) (string, error) {
	if strings.Trim(path, " ") == "" {
		return "", WindowsError(123)
	}
	if name, _, ok := DosDevice(path); ok {
		return `\\.\` + name, nil
	}
	return fullPath(path, wd, driveDir), nil
}

// OpenPathName is the full path name the system opens for path (RtlDosPathNameToNtPathName_U's):
// a \\?\ path as it is; FullPathName's otherwise, but for NUL after a directory that does not
// exist, which names a file there (exists reports which full path names do).
func OpenPathName(path, wd string, driveDir func(drive string) string, exists func(string) bool) (string, error) {
	if strings.HasPrefix(path, `\\?\`) {
		return path, nil
	}
	if strings.Trim(path, " ") == "" {
		return "", WindowsError(123)
	}
	if name, dir, ok := DosDevice(path); ok && (dir == "" || exists(fullPath(dir, wd, driveDir))) {
		return `\\.\` + name, nil
	}
	return fullPath(path, wd, driveDir), nil
}

func fullPath(path, wd string, driveDir func(drive string) string) string {
	full := path
	switch winPathKindOf(path) {
	case winRooted:
		root, _, _ := splitWinRoot(strings.ReplaceAll(wd, "/", `\`))
		full = root + path
	case winDriveRelative:
		n := driveUnit(path)
		dir := wd
		if d := Drive(path); d != Drive(wd) {
			dir = ""
			if driveDir != nil {
				dir = driveDir(d)
			}
			if dir == "" {
				dir = d + `\`
			}
		}
		full = dir
		if n < len(path) {
			full += `\` + path[n:]
		}
	case winRelative:
		full = wd + `\` + path
	}
	return collapseWinPath(full)
}

// splitWinRoot splits a full path name (backslashes only) into its root and the rest: a drive or
// device root, whose name always ends in a backslash (fixed), or a UNC server and share, which a
// backslash separates from the rest.
func splitWinRoot(p string) (root, rest string, fixed bool) {
	switch winPathKindOf(p) {
	case winDriveAbsolute:
		n := driveUnit(p)
		return p[:n], p[n+1:], true
	case winDeviceRoot:
		return p, "", true
	case winDevice:
		return p[:3], p[4:], true
	case winUNC:
		j := 2 + strings.IndexByte(p[2:]+`\`, '\\')
		k := j
		for k < len(p) && p[k] == '\\' {
			k++
		}
		if k == j {
			return p[:j], "", false
		}
		e := k + strings.IndexByte(p[k:]+`\`, '\\')
		root = p[:j] + `\` + p[k:e]
		if e == len(p) {
			return root, "", false
		}
		return root, p[e:], false
	}
	return p, "", false
}

func collapseWinPath(p string) string {
	root, rest, fixed := splitWinRoot(strings.ReplaceAll(p, "/", `\`))
	var parts []string
	if fixed || rest != "" {
		if !fixed {
			rest = rest[1:]
		}
		all := strings.Split(rest, `\`)
		for i, c := range all {
			if c != "" || i == len(all)-1 {
				parts = append(parts, c)
			}
		}
	}
	out := parts[:0]
	for i, c := range parts {
		switch c {
		case ".":
		case "..":
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
		default:
			if i == len(parts)-1 {
				c = strings.TrimRight(c, ". ")
			} else if strings.HasSuffix(c, ".") && !strings.HasSuffix(c, "..") {
				c = c[:len(c)-1]
			}
			out = append(out, c)
		}
	}
	switch {
	case len(out) > 0:
		return root + `\` + strings.Join(out, `\`)
	case fixed:
		return root + `\`
	}
	return root
}
