package eventloop

import (
	"sync"

	"github.com/samyfodil/warp/hostos"
)

// maxIdleWorkers is how many workers wait for work between bursts. An idle one holds no thread,
// only its goroutine and pipe; a burst of requests (a compressed response for each of a server's
// connections) starts as many as are in flight.
const maxIdleWorkers = 16

// workPool is the process's thread pool, libuv's. An idle worker waits on a read of its own wake
// pipe, which Go's network poller watches: handing it a job is a write the kernel wakes the poller's
// thread for, and that thread runs the worker. A goroutine started for each job, or one woken
// through a channel, instead lands in the submitting thread's run queue, where the loop thread
// (which does not yield it) leaves it for a spinning thread to steal, after a futex wake and a
// sleep. A job never waits for a worker: when none is idle a new one starts, and one that finds no
// work exits when maxIdleWorkers already wait. The pipes are the process's own (hostos.PollerPipe),
// not a host's descriptors.
type workPool struct {
	mu   sync.Mutex
	jobs []func()
	idle []*worker
}

type worker struct {
	r, w hostos.File
	buf  [1]byte
}

var pool workPool

// QueueWork runs work on the thread pool (libuv's uv_queue_work) and returns at once. work must not
// touch the Runtime or any Value; it hands its result to the loop with RunOnLoop or a Handle's Post.
func (loop *EventLoop) QueueWork(work func()) { pool.submit(work) }

func (p *workPool) submit(work func()) {
	p.mu.Lock()
	p.jobs = append(p.jobs, work)
	var w *worker
	if n := len(p.idle); n > 0 {
		w, p.idle = p.idle[n-1], p.idle[:n-1]
	}
	p.mu.Unlock()
	if w != nil {
		w.w.Write(wakeByte)
		return
	}
	go p.run(newWorker())
}

// newWorker makes a worker with its wake pipe; nil when there is none to be had, for a worker that
// runs what is queued and exits.
func newWorker() *worker {
	r, w, err := hostos.PollerPipe()
	if err != nil {
		return nil
	}
	return &worker{r: r, w: w}
}

func (p *workPool) run(w *worker) {
	for {
		p.mu.Lock()
		if len(p.jobs) == 0 {
			if w == nil || len(p.idle) >= maxIdleWorkers {
				p.mu.Unlock()
				w.close()
				return
			}
			p.idle = append(p.idle, w)
			p.mu.Unlock()
			if n, err := w.r.Read(w.buf[:]); n != 1 || err != nil {
				p.drop(w)
				return
			}
			continue
		}
		job := p.jobs[0]
		p.jobs[0] = nil
		p.jobs = p.jobs[1:]
		p.mu.Unlock()
		job()
	}
}

// drop retires a worker whose pipe failed; a submit that took it from the idle list started no
// other, so it starts one for what is queued.
func (p *workPool) drop(w *worker) {
	p.mu.Lock()
	idle := false
	for i, x := range p.idle {
		if x == w {
			p.idle = append(p.idle[:i], p.idle[i+1:]...)
			idle = true
			break
		}
	}
	queued := len(p.jobs) > 0
	p.mu.Unlock()
	w.close()
	if !idle && queued {
		go p.run(newWorker())
	}
}

func (w *worker) close() {
	if w != nil {
		w.r.Close()
		w.w.Close()
	}
}
