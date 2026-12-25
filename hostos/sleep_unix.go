//go:build unix

package hostos

import (
	"time"

	"golang.org/x/sys/unix"
)

// SleepThread blocks the calling thread for d, to the microsecond, where a Go timer can end up to a
// millisecond late (the poller waits whole milliseconds). A signal can end it early.
func SleepThread(d time.Duration) {
	tv := unix.NsecToTimeval(d.Nanoseconds())
	unix.Select(0, nil, nil, nil, &tv)
}
