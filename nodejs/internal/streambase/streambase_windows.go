package streambase

import (
	"syscall"

	"github.com/samyfodil/warp/js"
)

// SD_SEND.
const shutWR = 1

func setBlocking(*js.Runtime, int, bool) error { return syscall.ENOSYS }
