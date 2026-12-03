package fs

import (
	"strings"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
)

// On Windows libuv translates the Win32 error (uv_translate_sys_error, src/win/error.c) to its own
// fixed error numbers (UV_ENOENT is -4058, not -2). winErrors is that translation for the errors
// file operations return; builtin.GoErrnoCode covers the errnos Go's syscall package invents on
// Windows (syscall.ENOENT and friends, APPLICATION_ERROR + n), which some os functions return.
var winErrors = map[syscall.Errno]string{
	1:    "EISDIR",       // ERROR_INVALID_FUNCTION
	2:    "ENOENT",       // ERROR_FILE_NOT_FOUND
	3:    "ENOENT",       // ERROR_PATH_NOT_FOUND
	4:    "EMFILE",       // ERROR_TOO_MANY_OPEN_FILES
	5:    "EPERM",        // ERROR_ACCESS_DENIED
	6:    "EBADF",        // ERROR_INVALID_HANDLE
	8:    "ENOMEM",       // ERROR_NOT_ENOUGH_MEMORY
	14:   "ENOMEM",       // ERROR_OUTOFMEMORY
	15:   "ENOENT",       // ERROR_INVALID_DRIVE
	17:   "EXDEV",        // ERROR_NOT_SAME_DEVICE
	19:   "EROFS",        // ERROR_WRITE_PROTECT
	21:   "EAGAIN",       // ERROR_NOT_READY
	32:   "EBUSY",        // ERROR_SHARING_VIOLATION
	33:   "EBUSY",        // ERROR_LOCK_VIOLATION
	38:   "EOF",          // ERROR_HANDLE_EOF
	39:   "ENOSPC",       // ERROR_HANDLE_DISK_FULL
	50:   "ENOTSUP",      // ERROR_NOT_SUPPORTED
	80:   "EEXIST",       // ERROR_FILE_EXISTS
	87:   "EINVAL",       // ERROR_INVALID_PARAMETER
	109:  "EOF",          // ERROR_BROKEN_PIPE
	112:  "ENOSPC",       // ERROR_DISK_FULL
	123:  "ENOENT",       // ERROR_INVALID_NAME
	126:  "ENOENT",       // ERROR_MOD_NOT_FOUND
	131:  "EINVAL",       // ERROR_NEGATIVE_SEEK
	132:  "ESPIPE",       // ERROR_SEEK_ON_DEVICE
	145:  "ENOTEMPTY",    // ERROR_DIR_NOT_EMPTY
	161:  "ENOENT",       // ERROR_BAD_PATHNAME
	183:  "EEXIST",       // ERROR_ALREADY_EXISTS
	206:  "ENAMETOOLONG", // ERROR_FILENAME_EXCED_RANGE
	267:  "ENOTDIR",      // ERROR_DIRECTORY
	740:  "EACCES",       // ERROR_ELEVATION_REQUIRED
	995:  "ECANCELED",    // ERROR_OPERATION_ABORTED
	998:  "EACCES",       // ERROR_NOACCESS
	1004: "EBADF",        // ERROR_INVALID_FLAGS
	1113: "ECHARSET",     // ERROR_NO_UNICODE_TRANSLATION
	1314: "EPERM",        // ERROR_PRIVILEGE_NOT_HELD
	1464: "EINVAL",       // ERROR_SYMLINK_NOT_SUPPORTED
	1920: "EACCES",       // ERROR_CANT_ACCESS_FILE
	1921: "ELOOP",        // ERROR_CANT_RESOLVE_FILENAME
	4390: "EINVAL",       // ERROR_NOT_A_REPARSE_POINT
	4392: "ENOENT",       // ERROR_INVALID_REPARSE_DATA
}

// uvErrnos are libuv's Windows error numbers (include/uv/errno.h, the UV__E* values used where the
// platform has no errno of its own).
var uvErrnos = map[string]int{
	"E2BIG": -4093, "EACCES": -4092, "EAGAIN": -4088, "EBADF": -4083, "EBUSY": -4082,
	"ECANCELED": -4081, "ECHARSET": -4080, "EEXIST": -4075, "EFAULT": -4074, "EINTR": -4072,
	"EINVAL": -4071, "EIO": -4070, "EISDIR": -4068, "ELOOP": -4067, "EMFILE": -4066,
	"ENAMETOOLONG": -4064, "ENFILE": -4061, "ENODEV": -4059, "ENOENT": -4058, "ENOMEM": -4057,
	"ENOSPC": -4055, "ENOSYS": -4054, "ENOTDIR": -4052, "ENOTEMPTY": -4051, "ENOTSUP": -4049,
	"EPERM": -4048, "EPIPE": -4047, "EROFS": -4043, "ESPIPE": -4041, "ESRCH": -4040,
	"ETIMEDOUT": -4039, "ETXTBSY": -4038, "EXDEV": -4037, "EFBIG": -4036, "ERANGE": -4034,
	"ENXIO": -4033, "EMLINK": -4032, "ENOTTY": -4029, "EFTYPE": -4028, "EOVERFLOW": -4026,
	"EOF": -4095, "UNKNOWN": -4094,
}

func errnoCode(e syscall.Errno) (string, bool) {
	if code, ok := winErrors[e]; ok {
		return code, true
	}
	return builtin.GoErrnoCode(e)
}

func uvErrno(code string) int { return uvErrnos[code] }

// eisdir is the EISDIR Node's ERR_FS_EISDIR SystemError carries (the C runtime's, 21).
const eisdir = 21

const errorDirectory = 267 // ERROR_DIRECTORY

// rmdirErr is fs__unlink_rmdir's: rmdir of a file that is no directory fails ENOENT on Windows.
func rmdirErr(err error) error {
	if code, ok := hostos.WinError(err); ok && code == errorDirectory {
		return syscall.ENOENT
	}
	return err
}

// namespacedPath is ToNamespacedPath (src/path.cc), which node gives the binding's paths on
// Windows: a drive's resolved path with \\?\ before it, a share's with \\?\UNC\, any other
// path as it is.
func namespacedPath(st *nodehost.State, p string) string {
	abs, err := st.Abs(p)
	switch {
	case err != nil || len(abs) <= 2:
	case abs[0] == '\\' && abs[1] == '\\' && abs[2] != '?' && abs[2] != '.':
		return `\\?\UNC\` + abs[2:]
	case ('A' <= abs[0] && abs[0] <= 'Z' || 'a' <= abs[0] && abs[0] <= 'z') && abs[1] == ':' && abs[2] == '\\':
		return `\\?\` + abs
	}
	return p
}

// errorPath is a path as node's UVException shows it on Windows: StringFromPath of the namespaced
// path, which takes the \\?\ off again.
func errorPath(r *js.Runtime, p string) string {
	if p == "" {
		return p
	}
	n := namespacedPath(nodehost.Of(r), p)
	if rest, ok := strings.CutPrefix(n, `\\?\UNC\`); ok {
		return `\\` + rest
	}
	return strings.TrimPrefix(n, `\\?\`)
}
