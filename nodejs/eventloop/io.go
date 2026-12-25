package eventloop

import (
	"errors"
	"maps"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/samyfodil/warp/hostos"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
)

// poll(2)'s event bits, the same on every system the host's Poll serves.
const (
	PollIn   int16 = 0x1
	PollOut  int16 = 0x4
	PollErr  int16 = 0x8
	PollHup  int16 = 0x10
	PollNval int16 = 0x20
)

// An IOWatcher waits for a descriptor of the host's to be readable or writable: libuv's uv__io_t.
// The loop's poll phase waits on all of them at once in the host's epoll or kqueue, as libuv's
// uv__io_poll does; a host with neither has a poller goroutine wait in its poll(2). A ready one is
// disarmed and its callback runs on the loop as a poll-phase callback, which re-arms it with Start
// when it wants more. A callback may run when the descriptor is not ready after all (the readiness
// was consumed, or the number was reused): it must take EAGAIN in its stride.
//
// A watcher does not keep the loop alive; the Handle of what it serves does. Start, Stop and the
// callback run on the loop.
type IOWatcher struct {
	loop *EventLoop
	fd   int
	cb   func(revents int16) error
}

// A readyQueue is the host's epoll or kqueue. The loop arms descriptors in it one-shot and waits on
// it, getting the ready ones in the order the kernel saw them become ready: the order node runs
// their callbacks in, which poll(2)'s answer does not carry.
type readyQueue interface {
	arm(fd int, events int16) error
	disarm(fd int)
	// wait blocks for up to timeout (negative: until descriptors are ready) and appends the ready
	// ones, with poll(2)'s revents, to ready (a child an exitQueue waits for, ended, as the entry
	// ^pid); woken says the poller was woken.
	wait(ready []hostos.PollFd, timeout time.Duration) (_ []hostos.PollFd, woken bool, err error)
	close()
}

// A wakingQueue is a readiness queue that another goroutine wakes without the wake pipe: a Windows
// host's socket poll, whose completion port takes a packet the program posts.
type wakingQueue interface {
	readyQueue
	wake()
}

// poller is what the loop's descriptors wait in: the readiness queue the poll phase waits on, or
// the poller goroutine of a host without one. Other goroutines wake a wait through the wake pipe,
// or through the queue itself where it wakes without one.
type poller struct {
	mu       sync.Mutex
	q        readyQueue  // nil: the poller goroutine's poll(2) over interest
	waking   wakingQueue // q, where it wakes without the wake pipe
	interest map[int]int16
	watchers map[int]*IOWatcher
	exits    map[int]*ExitWatcher // by pid
	wakeR    hostos.File
	wakeW    hostos.File
	wakeRfd  int
	wakeWfd  int
	closed   bool
	err      error // why the poller could not start
	ready    []hostos.PollFd
	drain    []byte
}

// NewIOWatcher makes a watcher of fd that calls cb with poll(2)'s revents when it is ready.
func (loop *EventLoop) NewIOWatcher(fd int, cb func(revents int16) error) *IOWatcher {
	return &IOWatcher{loop: loop, fd: fd, cb: cb}
}

// Start arms the watcher for events (PollIn, PollOut). It reports why the poller could not start.
func (w *IOWatcher) Start(events int16) error {
	p, err := w.loop.ioPoller()
	if err != nil {
		return err
	}
	p.mu.Lock()
	p.interest[w.fd] = events
	p.watchers[w.fd] = w
	p.mu.Unlock()
	if p.q != nil {
		return p.q.arm(w.fd, events)
	}
	p.wake()
	return nil
}

// Stop disarms the watcher; a readiness already delivered may still run its callback, which then
// finds it stopped.
func (w *IOWatcher) Stop() {
	p := w.loop.io
	if p == nil {
		return
	}
	p.mu.Lock()
	mine := p.watchers[w.fd] == w
	if mine {
		delete(p.interest, w.fd)
		delete(p.watchers, w.fd)
	}
	p.mu.Unlock()
	if p.q == nil {
		p.wake()
	} else if mine {
		p.q.disarm(w.fd)
	}
}

func (w *IOWatcher) active() bool {
	p := w.loop.io
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.watchers[w.fd] == w
}

// An exitQueue is a readiness queue that also waits for a child process to end: kqueue's
// EVFILT_PROC with NOTE_EXIT.
type exitQueue interface {
	armExit(pid int) error
	disarmExit(pid int)
}

// An ExitWatcher waits in the loop's readiness queue for a child process to end, once: its
// callback runs in the poll phase that learns of the end, among the descriptors that became ready
// with it, as a BSD host's libuv learns of it from its SIGCHLD pipe. Start, Stop and the callback
// run on the loop.
type ExitWatcher struct {
	loop *EventLoop
	pid  int
	cb   func() error
}

// NewExitWatcher makes a watcher of the child pid that calls cb when it ends.
func (loop *EventLoop) NewExitWatcher(pid int, cb func() error) *ExitWatcher {
	return &ExitWatcher{loop: loop, pid: pid, cb: cb}
}

// Start arms the watcher. It reports errors.ErrUnsupported where the loop's queue cannot wait for a
// process, and the queue's error otherwise (ESRCH: the child had already ended).
func (w *ExitWatcher) Start() error {
	p, err := w.loop.ioPoller()
	if err != nil {
		return err
	}
	q, ok := p.q.(exitQueue)
	if !ok {
		return errors.ErrUnsupported
	}
	p.mu.Lock()
	p.exits[w.pid] = w
	p.mu.Unlock()
	if err := q.armExit(w.pid); err != nil {
		p.mu.Lock()
		delete(p.exits, w.pid)
		p.mu.Unlock()
		return err
	}
	return nil
}

// Stop disarms the watcher.
func (w *ExitWatcher) Stop() {
	p := w.loop.io
	if p == nil {
		return
	}
	p.mu.Lock()
	mine := p.exits[w.pid] == w
	if mine {
		delete(p.exits, w.pid)
	}
	p.mu.Unlock()
	if q, ok := p.q.(exitQueue); ok && mine {
		q.disarmExit(w.pid)
	}
}

func (loop *EventLoop) ioPoller() (*poller, error) {
	if loop.io != nil {
		return loop.io, loop.io.err
	}
	p := &poller{interest: map[int]int16{}, watchers: map[int]*IOWatcher{}, exits: map[int]*ExitWatcher{}, drain: make([]byte, 64)}
	loop.io = p
	host := loop.vm.Host()
	if q := newWakingQueue(host.Proc); q != nil {
		p.q, p.waking = q, q
		return p, nil
	}
	pl, ok := host.Proc.(hostos.Poller)
	piper, ok2 := host.Proc.(hostos.Piper)
	if !ok || !ok2 {
		p.err = syscall.ENOSYS
		return p, p.err
	}
	r, w, err := piper.Pipe(cloexec)
	if err != nil {
		p.err = err
		return p, err
	}
	p.wakeR, p.wakeW = r, w
	rf, ok := r.(hostos.Fder)
	wf, ok2 := w.(hostos.Fder)
	if !ok || !ok2 {
		r.Close()
		w.Close()
		p.err = syscall.ENOSYS
		return p, p.err
	}
	p.wakeRfd, p.wakeWfd = int(rf.Fd()), int(wf.Fd())
	if err := setNonblock(host.Proc, p.wakeRfd); err != nil {
		p.err = err
		return p, err
	}
	if err := setNonblock(host.Proc, p.wakeWfd); err != nil {
		p.err = err
		return p, err
	}
	if p.q = newReadyQueue(host.Proc, p.wakeRfd); p.q == nil {
		go loop.pollLoop(p, pl)
	}
	return p, nil
}

var wakeByte = []byte{1}

// wake ends the poller's wait. The lock keeps the wake off a pipe or queue closeIO closed.
func (p *poller) wake() {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case p.closed:
	case p.waking != nil:
		p.waking.wake()
	case p.wakeW != nil:
		p.wakeW.Write(wakeByte) // a full pipe already wakes the poller
	}
}

// pollLoop is the poller goroutine of a host without a readiness queue: poll(2) over the armed
// descriptors and the wake pipe; each ready descriptor is disarmed and its callback posted to the
// loop, in descriptor order.
func (loop *EventLoop) pollLoop(p *poller, pl hostos.Poller) {
	var fds []hostos.PollFd
	for {
		p.mu.Lock()
		if p.closed {
			p.wakeR.Close()
			p.wakeW.Close()
			p.mu.Unlock()
			return
		}
		fds = append(fds[:0], hostos.PollFd{Fd: p.wakeRfd, Events: PollIn})
		for _, fd := range slices.Sorted(maps.Keys(p.interest)) {
			if ev := p.interest[fd]; ev != 0 {
				fds = append(fds, hostos.PollFd{Fd: fd, Events: ev})
			}
		}
		p.mu.Unlock()
		_, err := pl.Poll(fds, -1)
		if err != nil && !errors.Is(err, syscall.EINTR) {
			loop.pollFailed(err)
			return
		}
		if fds[0].Revents != 0 {
			p.drainWake()
		}
		for _, f := range fds[1:] {
			if f.Revents != 0 {
				loop.postReady(p, f.Fd, f.Revents)
			}
		}
	}
}

// pollQueue is uv__io_poll over the readiness queue: the loop waits in it for up to timeout
// (negative: until something is ready), and the ready descriptors' callbacks join the poll queue in
// the order the queue gives them. The loop waits on no goroutine: one that posts a job while it
// waits wakes the poller (wakeup), and none wakes it while the loop runs.
func (loop *EventLoop) pollQueue(p *poller, timeout time.Duration) {
	var idle int64
	if timeout != 0 {
		loop.sleeping.Store(p)
		loop.pendingLock.Lock()
		if len(loop.pending) > 0 || loop.stopping() { // what came before the wakeup could see the wait
			timeout = 0
		}
		loop.pendingLock.Unlock()
		idle = nodehost.Hrtime()
	}
	ready, woken, err := p.q.wait(p.ready[:0], timeout)
	if timeout != 0 {
		loop.sleeping.Store(nil)
		loop.idleNs.Add(nodehost.Hrtime() - idle)
	}
	p.ready = ready
	if err != nil && !errors.Is(err, syscall.EINTR) {
		loop.pollFailed(err)
		return
	}
	loop.pendingLock.Lock()
	for _, f := range ready {
		if f.Fd < 0 {
			if w := p.exits[^f.Fd]; w != nil && !loop.terminated {
				delete(p.exits, ^f.Fd)
				loop.pending = append(loop.pending, pollJob{fn: w.cb, io: true})
			}
			continue
		}
		w := p.watchers[f.Fd]
		if w == nil || loop.terminated {
			continue
		}
		delete(p.interest, f.Fd)
		loop.pending = append(loop.pending, pollJob{w: w, revents: f.Revents, io: true})
	}
	loop.pendingLock.Unlock()
	if woken && p.wakeR != nil {
		p.drainWake()
	}
}

func (p *poller) drainWake() {
	for {
		if n, err := p.wakeR.Read(p.drain); n <= 0 || err != nil {
			return
		}
	}
}

// pollFailed hands the poller's error to the loop, which ends with it.
func (loop *EventLoop) pollFailed(err error) {
	loop.pendingLock.Lock()
	loop.pending = append(loop.pending, pollJob{fn: func() error { return err }})
	loop.pendingLock.Unlock()
	loop.wakeup()
}

// postReady disarms fd's watcher and posts its callback to the loop.
func (loop *EventLoop) postReady(p *poller, fd int, revents int16) {
	p.mu.Lock()
	w := p.watchers[fd]
	if w != nil {
		delete(p.interest, fd)
	}
	p.mu.Unlock()
	if w == nil {
		return
	}
	loop.pendingLock.Lock()
	if !loop.terminated {
		loop.pending = append(loop.pending, pollJob{w: w, revents: revents, io: true})
	}
	loop.pendingLock.Unlock()
	loop.wakeup()
}

// closeIO closes the readiness queue and the wake pipe, or ends the poller goroutine, which closes
// them.
func (loop *EventLoop) closeIO() {
	p := loop.io
	if p == nil || p.err != nil {
		return
	}
	p.mu.Lock()
	p.closed = true
	if p.q != nil {
		p.q.close()
		if p.wakeR != nil {
			p.wakeR.Close()
			p.wakeW.Close()
		}
	} else {
		p.wakeW.Write(wakeByte)
	}
	p.mu.Unlock()
	loop.io = nil
}
