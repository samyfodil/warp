//go:build unix

package fs

import (
	"syscall"

	"github.com/samyfodil/warp/js"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
)

// On unix libuv's error numbers are the negated system errno (UV_ENOENT is -ENOENT), so the code
// names come from the platform's own syscall constants.
var errnoCodes = map[syscall.Errno]string{
	syscall.E2BIG:        "E2BIG",
	syscall.EACCES:       "EACCES",
	syscall.EAGAIN:       "EAGAIN",
	syscall.EBADF:        "EBADF",
	syscall.EBUSY:        "EBUSY",
	syscall.ECANCELED:    "ECANCELED",
	syscall.EEXIST:       "EEXIST",
	syscall.EFAULT:       "EFAULT",
	syscall.EFBIG:        "EFBIG",
	syscall.EINTR:        "EINTR",
	syscall.EINVAL:       "EINVAL",
	syscall.EIO:          "EIO",
	syscall.EISDIR:       "EISDIR",
	syscall.ELOOP:        "ELOOP",
	syscall.EMFILE:       "EMFILE",
	syscall.EMLINK:       "EMLINK",
	syscall.ENAMETOOLONG: "ENAMETOOLONG",
	syscall.ENFILE:       "ENFILE",
	syscall.ENODEV:       "ENODEV",
	syscall.ENOENT:       "ENOENT",
	syscall.ENOMEM:       "ENOMEM",
	syscall.ENOSPC:       "ENOSPC",
	syscall.ENOSYS:       "ENOSYS",
	syscall.ENOTDIR:      "ENOTDIR",
	syscall.ENOTEMPTY:    "ENOTEMPTY",
	syscall.ENOTSUP:      "ENOTSUP",
	syscall.ENOTTY:       "ENOTTY",
	syscall.ENXIO:        "ENXIO",
	syscall.EOVERFLOW:    "EOVERFLOW",
	syscall.EPERM:        "EPERM",
	syscall.EPIPE:        "EPIPE",
	syscall.ERANGE:       "ERANGE",
	syscall.EROFS:        "EROFS",
	syscall.ESPIPE:       "ESPIPE",
	syscall.ESRCH:        "ESRCH",
	syscall.ETIMEDOUT:    "ETIMEDOUT",
	syscall.ETXTBSY:      "ETXTBSY",
	syscall.EXDEV:        "EXDEV",
}

var codeErrnos = func() map[string]int {
	m := map[string]int{"EOF": -4095, "UNKNOWN": -4094, "ECHARSET": -4080, "EFTYPE": -4028}
	for errno, code := range errnoCodes {
		m[code] = -int(errno)
	}
	return m
}()

func errnoCode(e syscall.Errno) (string, bool) {
	code, ok := errnoCodes[e]
	return code, ok
}

func uvErrno(code string) int { return codeErrnos[code] }

// eisdir is the positive EISDIR that Node's ERR_FS_EISDIR SystemError carries.
const eisdir = int(syscall.EISDIR)

// rmdirErr is the host's rmdir error, which libuv reports as it is on Unix.
func rmdirErr(err error) error { return err }

// namespacedPath is ToNamespacedPath, which leaves a path as it is on Unix.
func namespacedPath(_ *nodehost.State, p string) string { return p }

// errorPath is a path as node's UVException shows it, which on Unix is as it was given.
func errorPath(_ *js.Runtime, p string) string { return p }
