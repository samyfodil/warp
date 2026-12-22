//go:build unix

package fs

import "syscall"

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

// The positive errnos node's SystemErrors carry (os.constants.errno).
const (
	eexist  = int(syscall.EEXIST)
	einval  = int(syscall.EINVAL)
	eisdir  = int(syscall.EISDIR)
	enotdir = int(syscall.ENOTDIR)
)

// rmdirErr is the host's rmdir error, which libuv reports as it is on Unix.
func rmdirErr(err error) error { return err }

// permissionDeniedCode is the errno node's RmSync reports a permission denied with.
const permissionDeniedCode = "EACCES"

// rmErrc is the std::errc err compares equal to, the errno's own.
func rmErrc(err error) errc {
	code, _ := uvCode(err)
	switch code {
	case "EPERM":
		return errcNotPermitted
	case "ENOTEMPTY":
		return errcNotEmpty
	case "ENOTDIR":
		return errcNotDirectory
	case "EACCES":
		return errcPermissionDenied
	case "EBUSY":
		return errcBusy
	case "EMFILE":
		return errcTooManyFiles
	case "ENFILE":
		return errcTooManyFilesInSystem
	}
	return errcOther
}
