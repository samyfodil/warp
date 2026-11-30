//go:build linux || darwin

package runtime

import (
	"testing"
	"time"

	"github.com/samyfodil/warp/hostos"
	"golang.org/x/sys/unix"
)

// eintrPoll is the real host whose first poll that would not wait is interrupted by a signal.
type eintrPoll struct {
	hostos.Process
	hostos.Piper
	hostos.FdIO
	hostos.FileControl
	hit bool
}

func (p *eintrPoll) Poll(fds []hostos.PollFd, timeout int) (int, error) {
	if timeout == 0 && !p.hit {
		p.hit = true
		return -1, unix.EINTR
	}
	return hostos.Real().Proc.(hostos.Poller).Poll(fds, timeout)
}

// TestNonBlockingReadPollInterrupted: a read of a descriptor the program made non-blocking polls
// first, and a signal interrupting that poll is no readiness: the read still finds nothing waiting.
func TestNonBlockingReadPollInterrupted(t *testing.T) {
	h := hostos.Real()
	proc := &eintrPoll{Process: h.Proc, Piper: h.Proc.(hostos.Piper), FdIO: h.Proc.(hostos.FdIO),
		FileControl: h.Proc.(hostos.FileControl)}
	host := *h
	host.Proc = proc
	src := "import os\nr, w = os.pipe()\nos.set_blocking(r, False)\ntry:\n    os.read(r, 1)\nexcept BlockingIOError as e:\n    print(type(e).__name__)\n"
	out, err, _ := runThreaded(t, src, Options{Host: &host}, 20*time.Second)
	if err != nil || out != "BlockingIOError\n" || !proc.hit {
		t.Fatalf("printed %q, err %v, poll interrupted %v", out, err, proc.hit)
	}
}
