package eventloop

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
)

// The host's poll(2) has no Windows counterpart yet: ioPoller finds no Poller there.
const cloexec = 0

func setNonblock(hostos.Process, int) error { return syscall.ENOSYS }
