package fs

import (
	"errors"
	iofs "io/fs"
	"slices"
	"strconv"
	"syscall"

	"github.com/samyfodil/warp/js"
	nodeerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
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
	err        error
	syscall    string
	path, dest string
	msg        string // the message in place of uv_strerror's (UVException's msg)
}

func (e *fsError) Error() string { return e.syscall + ": " + e.err.Error() }

func wrap(err error, syscall, path string) error {
	if err == nil {
		return nil
	}
	return &fsError{err: err, syscall: syscall, path: path}
}

// sizedReadError is a read readFile failed in reading a regular file's size, node's first read loop.
type sizedReadError struct{ error }

func (e sizedReadError) Unwrap() error { return e.error }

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
	var re *rmSyncError
	if errors.As(err, &re) {
		return re.toJS(r)
	}
	var fe *fsError
	if !errors.As(err, &fe) {
		fe = &fsError{err: err}
	}
	code, errno := uvCode(fe.err)
	path := fe.path
	dest := nodehost.Of(r).ErrorPath(fe.dest)
	if fe.syscall != "symlink" && fe.syscall != "mkdtemp" { // node namespaces neither a link's target nor mkdtemp's template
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
// new codes[code](context), the context's properties in the order node writes them (rm on a
// directory without recursive is ERR_FS_EISDIR, "Path is a directory: rm returned EISDIR (is a
// directory) <path>").
type systemError struct {
	code string
	ctx  []prop
}

type prop struct {
	key string
	v   any
}

func (e *systemError) Error() string {
	msg := e.code
	for _, p := range e.ctx {
		if s, ok := p.v.(string); ok && p.key == "message" {
			msg += ": " + s
		}
	}
	return msg
}

func (e *systemError) toJS(r *js.Runtime) (js.Value, error) {
	codes, err := errorCodes(r)
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := codes.Get(e.code)
	if err != nil {
		return js.Value{}, err
	}
	ctx, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, p := range e.ctx {
		if err := ctx.Set(p.key, p.v); err != nil {
			return js.Value{}, err
		}
	}
	return r.New(ctor, ctx)
}

// errorCodes is internal/errors' codes.
func errorCodes(r *js.Runtime) (js.Value, error) {
	errs, err := builtin.Require(r, "internal/errors")
	if err != nil {
		return js.Value{}, err
	}
	return errs.Get("codes")
}
