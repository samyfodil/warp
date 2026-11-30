package runtime

import "golang.org/x/sys/unix"

// selectConsts are macOS's poll constants and PIPE_BUF.
var selectConsts = map[string]int64{
	"POLLIN": unix.POLLIN, "POLLPRI": unix.POLLPRI, "POLLOUT": unix.POLLOUT, "POLLERR": unix.POLLERR,
	"POLLHUP": unix.POLLHUP, "POLLNVAL": unix.POLLNVAL, "POLLRDNORM": unix.POLLRDNORM, "POLLRDBAND": unix.POLLRDBAND,
	"POLLWRNORM": unix.POLLWRNORM, "POLLWRBAND": unix.POLLWRBAND, "PIPE_BUF": 512,
}

// selectWritableHup: macOS's poll reports a pipe whose reader closed as POLLHUP alone, which its
// select reports writable, so that the write fails with EPIPE.
const selectWritableHup = unix.POLLHUP
