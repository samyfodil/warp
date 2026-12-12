package streambase

import (
	"io"
	"sync"
	"syscall"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
)

// A file stream's bytes are a file of the host's (OpenFile): a terminal, the parent's end of a
// child's pipe, an embedder's stdin, which the host gives to be read and written, not as a
// descriptor its poller watches. Go reads and writes the file on goroutines of the stream's own, and
// the stream sees a non-blocking descriptor: a read takes what the reader has read, else would
// block; a write is handed to the writer and would block until it is written, when the next try
// gives what was written, so a write's error is its own. The goroutines post the stream's events as
// a descriptor's poller would, while the stream waits for them.
type fileIO struct {
	st       *Stream
	rd       io.Reader
	wr       io.Writer
	closer   io.Closer // nil for a file the stream does not own (a standard stream)
	blocking bool      // writes complete in the call (setBlocking), as a terminal's do

	mu      sync.Mutex
	cond    *sync.Cond
	want    int16 // the events the stream waits for
	posted  bool  // an event is posted and has not run
	closed  bool
	running bool // the goroutines are started

	chunk []byte // read and not yet taken
	rerr  error  // what ended reading, after chunk

	out      []byte // handed to the writer
	inflight bool   // out is being written
	done     bool   // out is written: wn bytes, werr
	wn       int
	werr     error
}

// OpenFile gives the stream its bytes from f, read when rd is set and written when wr is, closed
// with the stream by closer unless it is nil. fd is the stream's fd, -1 for none.
func (st *Stream) OpenFile(fd int, rd io.Reader, wr io.Writer, closer io.Closer) {
	f := &fileIO{st: st, rd: rd, wr: wr, closer: closer}
	f.cond = sync.NewCond(&f.mu)
	st.file, st.fileFd = f, fd
}

// start runs the goroutines, once the stream first waits for an event.
func (f *fileIO) start() {
	f.running = true
	if f.rd != nil {
		go f.reader()
	}
	if f.wr != nil {
		go f.writer()
	}
}

func (f *fileIO) reader() {
	buf := make([]byte, readSize)
	f.mu.Lock()
	defer f.mu.Unlock()
	for {
		for !f.closed && (f.want&eventloop.PollIn == 0 || f.chunk != nil || f.rerr != nil) {
			f.cond.Wait()
		}
		if f.closed {
			return
		}
		f.mu.Unlock()
		n, err := f.rd.Read(buf)
		f.mu.Lock()
		if n > 0 {
			f.chunk = append([]byte(nil), buf[:n]...)
		}
		f.rerr = err
		f.ready()
	}
}

func (f *fileIO) writer() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for {
		for !f.closed && (!f.inflight || f.done) {
			f.cond.Wait()
		}
		if f.closed {
			return
		}
		out := f.out
		f.mu.Unlock()
		n, err := f.wr.Write(out)
		f.mu.Lock()
		f.wn, f.werr, f.done = n, err, true
		f.ready()
	}
}

// ready posts the stream's events when it waits for what the goroutines have; f.mu is held.
func (f *fileIO) ready() {
	ev := f.events()
	if ev == 0 || f.posted || f.closed {
		return
	}
	f.posted = true
	st := f.st
	st.Handle.Post(func(*js.Runtime) error {
		f.mu.Lock()
		f.posted = false
		ev := f.events()
		f.mu.Unlock()
		if ev == 0 {
			return nil
		}
		return st.onEvents(ev)
	})
}

// events is what the stream waits for that is ready; f.mu is held.
func (f *fileIO) events() int16 {
	var ev int16
	if f.want&eventloop.PollIn != 0 && (f.chunk != nil || f.rerr != nil) {
		ev |= eventloop.PollIn
	}
	if f.want&eventloop.PollOut != 0 && (!f.inflight || f.done) {
		ev |= eventloop.PollOut
	}
	return ev
}

// watch is the stream waiting for ev, 0 for nothing.
func (f *fileIO) watch(ev int16) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.want = ev
	if ev != 0 && !f.running {
		f.start()
	}
	f.cond.Broadcast()
	f.ready()
}

func (f *fileIO) read(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.chunk) > 0 {
		n := copy(p, f.chunk)
		if f.chunk = f.chunk[n:]; len(f.chunk) == 0 {
			f.chunk = nil
			f.cond.Broadcast()
		}
		return n, nil
	}
	if f.rerr != nil {
		return 0, f.rerr
	}
	return 0, syscall.EAGAIN
}

// write is a write of p, the head of the stream's queue: what the writer wrote of it once it has,
// else p handed to the writer and EAGAIN. A blocking file writes p in the call.
func (f *fileIO) write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case f.done:
		f.inflight, f.done = false, false
		return f.wn, f.werr
	case f.inflight:
		return 0, syscall.EAGAIN
	case f.blocking:
		f.mu.Unlock()
		n, err := f.wr.Write(p)
		f.mu.Lock()
		return n, err
	}
	f.out = append(f.out[:0], p...)
	f.inflight = true
	if !f.running {
		f.start()
	}
	f.cond.Broadcast()
	return 0, syscall.EAGAIN
}

// shutdown ends the write side: the file closes, when the stream owns it and does not read it.
func (f *fileIO) shutdown() error {
	if f.closer == nil || f.rd != nil {
		return nil
	}
	f.mu.Lock()
	closer := f.closer
	f.closer = nil
	f.mu.Unlock()
	return closer.Close()
}

// close stops the goroutines and closes the file, when the stream owns it. A read the reader is
// blocked in ends with the file; on a file the stream does not own, it ends with the next input,
// which is dropped.
func (f *fileIO) close() error {
	f.mu.Lock()
	f.closed = true
	closer := f.closer
	f.closer = nil
	f.cond.Broadcast()
	f.mu.Unlock()
	if closer != nil {
		return closer.Close()
	}
	return nil
}
