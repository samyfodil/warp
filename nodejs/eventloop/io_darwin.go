package eventloop

import (
	"syscall"
	"time"

	"github.com/samyfodil/warp/hostos"
	"golang.org/x/sys/unix"
)

// kqueueQueue is a BSD host's kqueue(2) as the loop's readiness queue: a read and a write filter per
// descriptor, as libuv keeps them.
type kqueueQueue struct {
	kq     hostos.Kqueuer
	kqf    hostos.File
	fd     int
	wakeFd int
	evs    []hostos.Kevent
}

// newReadyQueue makes the loop's kqueue, with the wake pipe's read end in it; nil when the host has
// no kqueue.
func newReadyQueue(proc hostos.Process, wakeFd int) readyQueue {
	kq, ok := proc.(hostos.Kqueuer)
	if !ok {
		return nil
	}
	f, err := kq.Kqueue()
	if err != nil {
		return nil
	}
	fder, ok := f.(hostos.Fder)
	if !ok {
		f.Close()
		return nil
	}
	q := &kqueueQueue{kq: kq, kqf: f, fd: int(fder.Fd()), wakeFd: wakeFd, evs: make([]hostos.Kevent, 128)}
	wake := []hostos.Kevent{{Ident: uint64(wakeFd), Filter: unix.EVFILT_READ, Flags: unix.EV_ADD}}
	if _, err := kq.Kevent(q.fd, wake, nil, nil); err != nil {
		f.Close()
		return nil
	}
	return q
}

// arm sets both of fd's filters: one-shot for the events asked for, deleted for the rest. A filter
// that was not there to delete is no error.
func (q *kqueueQueue) arm(fd int, events int16) error {
	ch := [2]hostos.Kevent{
		{Ident: uint64(fd), Filter: unix.EVFILT_READ, Flags: unix.EV_DELETE | unix.EV_RECEIPT},
		{Ident: uint64(fd), Filter: unix.EVFILT_WRITE, Flags: unix.EV_DELETE | unix.EV_RECEIPT},
	}
	if events&PollIn != 0 {
		ch[0].Flags = unix.EV_ADD | unix.EV_ONESHOT | unix.EV_RECEIPT
	}
	if events&PollOut != 0 {
		ch[1].Flags = unix.EV_ADD | unix.EV_ONESHOT | unix.EV_RECEIPT
	}
	var rec [2]hostos.Kevent
	n, err := q.kq.Kevent(q.fd, ch[:], rec[:], &hostos.Timespec{})
	if err != nil {
		return err
	}
	for _, r := range rec[:n] {
		if r.Flags&unix.EV_ERROR == 0 || r.Data == 0 {
			continue
		}
		deleting := r.Filter == unix.EVFILT_READ && events&PollIn == 0 || r.Filter == unix.EVFILT_WRITE && events&PollOut == 0
		if !deleting || r.Data != int64(syscall.ENOENT) {
			return syscall.Errno(r.Data)
		}
	}
	return nil
}

// armExit has the queue give the child pid's end once.
func (q *kqueueQueue) armExit(pid int) error {
	return q.change(hostos.Kevent{Ident: uint64(pid), Filter: unix.EVFILT_PROC, Flags: unix.EV_ADD | unix.EV_ONESHOT | unix.EV_RECEIPT, Fflags: unix.NOTE_EXIT})
}

// disarmExit takes the child pid's filter out; one that fired has left the queue by itself.
func (q *kqueueQueue) disarmExit(pid int) {
	q.change(hostos.Kevent{Ident: uint64(pid), Filter: unix.EVFILT_PROC, Flags: unix.EV_DELETE | unix.EV_RECEIPT})
}

// change makes one change to the queue, with its receipt's error.
func (q *kqueueQueue) change(ev hostos.Kevent) error {
	var rec [1]hostos.Kevent
	n, err := q.kq.Kevent(q.fd, []hostos.Kevent{ev}, rec[:], &hostos.Timespec{})
	if err != nil {
		return err
	}
	if n == 1 && rec[0].Flags&unix.EV_ERROR != 0 && rec[0].Data != 0 {
		return syscall.Errno(rec[0].Data)
	}
	return nil
}

// disarm deletes fd's filters; one already closed has left the queue by itself.
func (q *kqueueQueue) disarm(fd int) {
	q.arm(fd, 0)
}

// wait gives each ready descriptor once, at the place of its first event: libuv's poll bits for a
// filter that fired, and an error for an end of file that carries one; a child that ended as ^pid.
func (q *kqueueQueue) wait(ready []hostos.PollFd, timeout time.Duration) ([]hostos.PollFd, bool, error) {
	var ts *hostos.Timespec
	if timeout >= 0 {
		ts = &hostos.Timespec{Sec: int64(timeout / time.Second), Nsec: int64(timeout % time.Second)}
	}
	n, err := q.kq.Kevent(q.fd, nil, q.evs, ts)
	if err != nil {
		return ready, false, err
	}
	woken := false
	for _, e := range q.evs[:n] {
		if e.Filter == unix.EVFILT_PROC {
			ready = append(ready, hostos.PollFd{Fd: ^int(e.Ident)})
			continue
		}
		if int(e.Ident) == q.wakeFd {
			woken = true
			continue
		}
		var rev int16
		switch e.Filter {
		case unix.EVFILT_READ:
			rev = PollIn
		case unix.EVFILT_WRITE:
			rev = PollOut
		}
		if e.Flags&unix.EV_ERROR != 0 || e.Flags&unix.EV_EOF != 0 && e.Fflags != 0 {
			rev |= PollErr
		}
		ready = mergeReady(ready, int(e.Ident), rev)
	}
	return ready, woken, nil
}

func mergeReady(ready []hostos.PollFd, fd int, rev int16) []hostos.PollFd {
	for i := range ready {
		if ready[i].Fd == fd {
			ready[i].Revents |= rev
			return ready
		}
	}
	return append(ready, hostos.PollFd{Fd: fd, Revents: rev})
}

func (q *kqueueQueue) close() { q.kqf.Close() }
