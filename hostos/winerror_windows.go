package hostos

import (
	"errors"
	"syscall"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

// winError is the code of a syscall.Errno the system returned: one without APPLICATION_ERROR's bit,
// which the errno values Go's syscall package invents carry.
func winError(err error) (uint32, bool) {
	var e syscall.Errno
	if errors.As(err, &e) && e != 0 && e&applicationError == 0 {
		return uint32(e), true
	}
	return 0, false
}

const applicationError = 1 << 29

// ErrNotDir is the error of a call that needs a directory and was given a file: ERROR_DIRECTORY,
// as Windows' own calls fail. Go's syscall.ENOTDIR there is ERROR_PATH_NOT_FOUND.
const ErrNotDir = syscall.Errno(windows.ERROR_DIRECTORY)

// SystemMessage is FormatMessageW's text for code in the user's default language, as CPython asks
// for it (FORMAT_MESSAGE_FROM_SYSTEM | FORMAT_MESSAGE_IGNORE_INSERTS, LANG_NEUTRAL/SUBLANG_DEFAULT).
func (realProc) SystemMessage(code uint32) (string, bool) {
	b := make([]uint16, 512)
	for {
		n, err := windows.FormatMessage(windows.FORMAT_MESSAGE_FROM_SYSTEM|windows.FORMAT_MESSAGE_IGNORE_INSERTS, 0, code, 0x400, b, nil)
		if err == windows.ERROR_INSUFFICIENT_BUFFER && len(b) < 1<<16 {
			b = make([]uint16, 2*len(b))
			continue
		}
		if err != nil {
			return "", false
		}
		return string(utf16.Decode(b[:n])), true
	}
}
