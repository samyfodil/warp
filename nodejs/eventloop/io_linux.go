package eventloop

import (
	"errors"
	"syscall"
	"time"

	"github.com/samyfodil/warp/hostos"
	"golang.org/x/sys/unix"
)

// epollQueue is a Linux host's epoll(7) as the loop's readiness queue.
type epollQueue struct {
	ep     hostos.Epoller
	epf    hostos.File
	fd     int
	wakeFd int
	evs    []hostos.EpollEvent
}

// newReadyQueue makes the loop's epoll instance, with the wake pipe's read end in it; nil when the
// host has no epoll.
func newReadyQueue(proc hostos.Process, wakeFd int) readyQueue {
	ep, ok := proc.(hostos.Epoller)
	if !ok {
		return nil
	}
	f, err := ep.EpollCreate(unix.EPOLL_CLOEXEC)
	if err != nil {
		return nil
	}
	fder, ok := f.(hostos.Fder)
	if !ok {
		f.Close()
		return nil
	}
	q := &epollQueue{ep: ep, epf: f, fd: int(fder.Fd()), wakeFd: wakeFd, evs: make([]hostos.EpollEvent, 128)}
	if err := ep.EpollCtl(q.fd, unix.EPOLL_CTL_ADD, wakeFd, &hostos.EpollEvent{Events: unix.EPOLLIN, Fd: int32(wakeFd)}); err != nil {
		f.Close()
		return nil
	}
	return q
}

func (q *epollQueue) arm(fd int, events int16) error {
	ev := hostos.EpollEvent{Events: unix.EPOLLONESHOT, Fd: int32(fd)}
	if events&PollIn != 0 {
		ev.Events |= unix.EPOLLIN
	}
	if events&PollOut != 0 {
		ev.Events |= unix.EPOLLOUT
	}
	err := q.ep.EpollCtl(q.fd, unix.EPOLL_CTL_MOD, fd, &ev)
	if errors.Is(err, syscall.ENOENT) {
		err = q.ep.EpollCtl(q.fd, unix.EPOLL_CTL_ADD, fd, &ev)
	}
	return err
}

// disarm takes fd out; one already closed has left the set by itself.
func (q *epollQueue) disarm(fd int) {
	q.ep.EpollCtl(q.fd, unix.EPOLL_CTL_DEL, fd, &hostos.EpollEvent{})
}

func (q *epollQueue) wait(ready []hostos.PollFd, timeout time.Duration) ([]hostos.PollFd, bool, error) {
	ms := -1
	if timeout >= 0 {
		ms = int((timeout + time.Millisecond - 1) / time.Millisecond) // epoll waits whole milliseconds, as libuv's timeout is
	}
	n, err := q.ep.EpollWait(q.fd, q.evs, ms)
	if err != nil {
		return ready, false, err
	}
	woken := false
	for _, e := range q.evs[:n] {
		if int(e.Fd) == q.wakeFd {
			woken = true
			continue
		}
		var rev int16
		if e.Events&unix.EPOLLIN != 0 {
			rev |= PollIn
		}
		if e.Events&unix.EPOLLOUT != 0 {
			rev |= PollOut
		}
		if e.Events&unix.EPOLLERR != 0 {
			rev |= PollErr
		}
		if e.Events&unix.EPOLLHUP != 0 {
			rev |= PollHup
		}
		ready = append(ready, hostos.PollFd{Fd: int(e.Fd), Revents: rev})
	}
	return ready, woken, nil
}

func (q *epollQueue) close() { q.epf.Close() }
