package eventloop

import (
	"syscall"
	"time"

	"github.com/samyfodil/warp/hostos"
)

// A Windows host's pipes are never inherited.
const cloexec = 0

func setNonblock(hostos.Process, int) error { return syscall.ENOSYS }

// portQueue is a Windows host's socket poll (hostos.SocketPoll) as the loop's readiness queue.
type portQueue struct{ sp hostos.SocketPoll }

// newWakingQueue makes the loop's socket poll; nil when the host has none.
func newWakingQueue(proc hostos.Process) wakingQueue {
	sp, ok := proc.(hostos.SocketPoller)
	if !ok {
		return nil
	}
	s, err := sp.NewSocketPoll()
	if err != nil {
		return nil
	}
	return portQueue{s}
}

func (q portQueue) arm(fd int, events int16) error { return q.sp.Arm(fd, events) }

func (q portQueue) disarm(fd int) { q.sp.Disarm(fd) }

func (q portQueue) wait(ready []hostos.PollFd, timeout time.Duration) ([]hostos.PollFd, bool, error) {
	ms := -1
	if timeout >= 0 {
		ms = int((timeout + time.Millisecond - 1) / time.Millisecond) // whole milliseconds, as libuv's timeout is
	}
	return q.sp.Wait(ready, ms)
}

// wake posts to the port. A post fails only when the system is out of resources, which leaves the
// wait to its timeout.
func (q portQueue) wake() { q.sp.Wake() }

func (q portQueue) close() { q.sp.Close() }
