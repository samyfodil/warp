package fs

import (
	"errors"
	iofs "io/fs"
	"os"
	"slices"
	"strconv"
	"syscall"

	"github.com/samyfodil/warp/js"
	nodeerrors "github.com/samyfodil/warp/nodejs/errors"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
)

// uvMessages are libuv's uv_strerror texts, which Node puts in an fs error's message
// ("ENOENT: no such file or directory, open '/x'"), for the codes file operations produce.
var uvMessages = map[string]string{
	"E2BIG":        "argument list too long",
	"EACCES":       "permission denied",
	"EAGAIN":       "resource temporarily unavailable",
	"EBADF":        "bad file descriptor",
	"EBUSY":        "resource busy or locked",
	"ECANCELED":    "operation canceled",
	"ECHARSET":     "invalid Unicode character",
	"EEXIST":       "file already exists",
	"EFAULT":       "bad address in system call argument",
	"EFBIG":        "file too large",
	"EFTYPE":       "inappropriate file type or format",
	"EINTR":        "interrupted system call",
	"EINVAL":       "invalid argument",
	"EIO":          "i/o error",
	"EISDIR":       "illegal operation on a directory",
	"ELOOP":        "too many symbolic links encountered",
	"EMFILE":       "too many open files",
	"EMLINK":       "too many links",
	"ENAMETOOLONG": "name too long",
	"ENFILE":       "file table overflow",
	"ENODEV":       "no such device",
	"ENOENT":       "no such file or directory",
	"ENOMEM":       "not enough memory",
	"ENOSPC":       "no space left on device",
	"ENOSYS":       "function not implemented",
	"ENOTDIR":      "not a directory",
	"ENOTEMPTY":    "directory not empty",
	"ENOTSUP":      "operation not supported on socket",
	"ENOTTY":       "inappropriate ioctl for device",
	"ENXIO":        "no such device or address",
	"EOF":          "end of file",
	"EOVERFLOW":    "value too large for defined data type",
	"EPERM":        "operation not permitted",
	"EPIPE":        "broken pipe",
	"ERANGE":       "result too large",
	"EROFS":        "read-only file system",
	"ESPIPE":       "invalid seek",
	"ESRCH":        "no such process",
	"ETIMEDOUT":    "connection timed out",
	"ETXTBSY":      "text file is busy",
	"EXDEV":        "cross-device link not permitted",
	"UNKNOWN":      "unknown error",
}

// fsError is a failed file operation, rendered as Node's uvException: the libuv code of err, the
// syscall Node names for the operation, and the path (and dest, for two-path operations) it was
// given. An empty path is left out, as Node does for fd operations ("EBADF: bad file descriptor,
// read").
type fsError struct {
	err           error
	syscall       string
	path, dest    string
	usePathErrors bool   // take the path from err's *PathError (realpath reports the failing prefix)
	msg           string // the message in place of uv_strerror's (UVException's msg)
}

func (e *fsError) Error() string { return e.syscall + ": " + e.err.Error() }

func wrap(err error, syscall, path string) error {
	if err == nil {
		return nil
	}
	return &fsError{err: err, syscall: syscall, path: path}
}

// failedIn is whether err is a failure of one of syscalls.
func failedIn(err error, syscalls ...string) bool {
	var e *fsError
	return errors.As(err, &e) && slices.Contains(syscalls, e.syscall)
}

func wrap2(err error, syscall, path, dest string) error {
	if err == nil {
		return nil
	}
	return &fsError{err: err, syscall: syscall, path: path, dest: dest}
}

// uvCode maps a Go error to its libuv code and errno: through the platform's errno table
// (errno_unix.go, errno_windows.go) when it carries one, else through the io/fs sentinels.
func uvCode(err error) (string, int) {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		if code, ok := errnoCode(errno); ok {
			return code, uvErrno(code)
		}
	}
	switch {
	case errors.Is(err, iofs.ErrNotExist):
		return "ENOENT", uvErrno("ENOENT")
	case errors.Is(err, iofs.ErrExist):
		return "EEXIST", uvErrno("EEXIST")
	case errors.Is(err, iofs.ErrPermission):
		return "EACCES", uvErrno("EACCES")
	case errors.Is(err, iofs.ErrClosed):
		return "EBADF", uvErrno("EBADF")
	case errors.Is(err, iofs.ErrInvalid):
		return "EINVAL", uvErrno("EINVAL")
	}
	return "UNKNOWN", uvErrno("UNKNOWN")
}

// jsError converts an error from an operation to the JS error Node throws for it.
// codedError is a node error (lib/internal/errors.js) an operation fails with instead of a
// uvException.
type codedError struct{ kind, code, msg string }

func (e *codedError) Error() string { return e.code + ": " + e.msg }

// kIoMaxLength is the largest file node reads whole.
const kIoMaxLength = 1<<31 - 1

func fileTooLarge(size int64) error {
	return &codedError{"RangeError", "ERR_FS_FILE_TOO_LARGE", "File size (" + strconv.FormatInt(size, 10) + ") is greater than 2 GiB"}
}

func jsError(r *js.Runtime, err error) (js.Value, error) {
	var ce *codedError
	if errors.As(err, &ce) {
		return nodeerrors.NewKind(r, ce.kind, ce.code, "%s", ce.msg)
	}
	var se *systemError
	if errors.As(err, &se) {
		return se.toJS(r)
	}
	var fe *fsError
	if !errors.As(err, &fe) {
		fe = &fsError{err: err}
	}
	code, errno := uvCode(fe.err)
	path := fe.path
	if fe.usePathErrors {
		var pe *os.PathError
		if errors.As(fe.err, &pe) {
			path = pe.Path
		}
	}
	dest := nodehost.Of(r).ErrorPath(fe.dest)
	if fe.syscall != "symlink" { // node namespaces a link's path, not its target
		path = nodehost.Of(r).ErrorPath(path)
	}
	msg := code + ": " + uvMessages[code]
	switch {
	case fe.msg != "":
		msg = code + ": " + fe.msg
	case code == "UNKNOWN":
		msg = code + ": " + fe.err.Error()
	}
	if fe.syscall != "" {
		msg += ", " + fe.syscall
	}
	if path != "" {
		msg += " '" + path + "'"
	}
	if dest != "" {
		msg += " -> '" + dest + "'"
	}
	e, err := r.NewError("Error", msg)
	if err != nil {
		return js.Value{}, err
	}
	props := []struct {
		key string
		v   any
	}{{"errno", errno}, {"code", code}}
	for _, p := range []struct{ key, v string }{{"syscall", fe.syscall}, {"path", path}, {"dest", dest}} {
		if p.v != "" {
			props = append(props, struct {
				key string
				v   any
			}{p.key, p.v})
		}
	}
	for _, p := range props {
		if err := e.Set(p.key, p.v); err != nil {
			return js.Value{}, err
		}
	}
	return e, nil
}

// systemError is Node's SystemError, which a few operations throw instead of a uvException:
// rm on a directory without recursive is ERR_FS_EISDIR, "Path is a directory: rm returned EISDIR
// (is a directory) <path>".
type systemError struct {
	code, prefix  string
	uv, uvMessage string // the underlying code and its strerror text
	errno         int
	syscall, path string
}

func (e *systemError) Error() string { return e.prefix + ": " + e.syscall + " " + e.path }

func (e *systemError) toJS(r *js.Runtime) (js.Value, error) {
	msg := e.prefix + ": " + e.syscall + " returned " + e.uv + " (" + e.uvMessage + ") " + e.path
	v, err := nodeerrors.NewError(r, js.Value{}, e.code, "%s", msg)
	if err != nil {
		return js.Value{}, err
	}
	name, err := r.ToValue("SystemError")
	if err != nil {
		return js.Value{}, err
	}
	if err := v.DefineDataProperty("name", name, true, false, true); err != nil {
		return js.Value{}, err
	}
	info, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, p := range []struct {
		key string
		v   any
	}{{"code", e.uv}, {"message", e.uvMessage}, {"path", e.path}, {"syscall", e.syscall}, {"errno", e.errno}} {
		if err := info.Set(p.key, p.v); err != nil {
			return js.Value{}, err
		}
	}
	for _, p := range []struct {
		key string
		v   any
	}{{"info", info}, {"errno", e.errno}, {"syscall", e.syscall}, {"path", e.path}} {
		if err := v.Set(p.key, p.v); err != nil {
			return js.Value{}, err
		}
	}
	return v, nil
}
