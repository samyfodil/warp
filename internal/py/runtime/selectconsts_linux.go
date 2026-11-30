package runtime

import "golang.org/x/sys/unix"

// selectConsts are Linux's poll constants (asm-generic/poll.h) and PIPE_BUF.
var selectConsts = map[string]int64{
	"POLLIN": unix.POLLIN, "POLLPRI": unix.POLLPRI, "POLLOUT": unix.POLLOUT, "POLLERR": unix.POLLERR,
	"POLLHUP": unix.POLLHUP, "POLLNVAL": unix.POLLNVAL, "POLLRDNORM": 0x40, "POLLRDBAND": 0x80,
	"POLLWRNORM": 0x100, "POLLWRBAND": 0x200, "POLLMSG": 0x400, "POLLRDHUP": 0x2000,
	"PIPE_BUF": 4096,
}

// selectWritableHup: Linux reports a pipe whose reader closed as POLLERR, and its select does not
// count POLLHUP as writable.
const selectWritableHup = 0
