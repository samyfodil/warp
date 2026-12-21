package tls

import (
	"io"
	"net"
	"sync"
	"time"
)

// memConn is the net.Conn a TLS session runs over: its reads are the encrypted bytes the loop feeds
// it from the stream underneath, and its writes go to out, which hands them to the loop to write.
//
// During the handshake writes are held until the session waits to read, as OpenSSL's output is
// flushed only after a read cycle: the last flight goes out after the loop has seen the handshake
// done (unhold), so a client that rejects the peer there never finishes the handshake.
type memConn struct {
	mu          sync.Mutex
	cond        *sync.Cond
	in          []byte
	head        []byte // the first record's header
	eof         bool
	closed      bool
	holding     bool
	held        []byte
	afterHeld   []func() // run once what is held has gone to out (afterFlush)
	out         func([]byte)
	handshaking bool // the session's handshake has not returned
	idle        bool // the session waits in Read (with nothing to read unless fed since)
	// parked is the session waiting for the peer, which onIdle told the loop: only the stream
	// underneath keeps the loop alive for it then, as in node, until a feed wakes it.
	parked bool
	onIdle func()
}

func newMemConn(out func([]byte)) *memConn {
	c := &memConn{out: out, holding: true, handshaking: true}
	c.cond = sync.NewCond(&c.mu)
	return c
}

// unhold writes what was held and stops holding; drop discards it instead.
func (c *memConn) unhold(drop bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.holding = false
	if !drop {
		c.flushLocked()
	}
	c.held = nil
	c.runAfterHeldLocked()
}

// takeHeld stops holding and gives what was held to the loop, which writes it itself.
func (c *memConn) takeHeld() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.holding = false
	p := c.held
	c.held = nil
	c.runAfterHeldLocked()
	return p
}

func (c *memConn) flushLocked() {
	if len(c.held) > 0 {
		c.out(c.held)
		c.held = nil
	}
	c.runAfterHeldLocked()
}

// afterFlush runs fn once the writes held now have gone to out, at once when none are, so that what
// fn hands the loop comes after them.
func (c *memConn) afterFlush(fn func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.held) == 0 {
		fn()
		return
	}
	c.afterHeld = append(c.afterHeld, fn)
}

func (c *memConn) runAfterHeldLocked() {
	fns := c.afterHeld
	c.afterHeld = nil
	for _, fn := range fns {
		fn()
	}
}

// feed adds encrypted bytes read from the stream underneath. It reports whether they wake a parked
// session, busy again.
func (c *memConn) feed(p []byte) bool {
	c.mu.Lock()
	if n := len(c.head); n < 5 {
		c.head = append(c.head, p[:min(len(p), 5-n)]...)
	}
	c.in = append(c.in, p...)
	woke := c.parked
	c.parked = false
	c.mu.Unlock()
	c.cond.Broadcast()
	return woke
}

// feedEOF is the end of the stream underneath. It reports whether it ends a handshake that waits
// for bytes with none left to read: one that fails there, with nothing more to say than the end;
// and whether it wakes a parked session.
func (c *memConn) feedEOF() (ends, woke bool) {
	c.mu.Lock()
	c.eof = true
	ends = c.handshaking && c.idle && len(c.in) == 0
	woke = c.parked
	c.parked = false
	c.mu.Unlock()
	c.cond.Broadcast()
	return ends, woke
}

// ended reports the end of the stream underneath fed.
func (c *memConn) ended() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.eof
}

// firstHeader is the header of the first record fed, as much of it as was.
func (c *memConn) firstHeader() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.head
}

// handshook marks the session's handshake returned.
func (c *memConn) handshook() {
	c.mu.Lock()
	c.handshaking = false
	c.mu.Unlock()
}

func (c *memConn) Read(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.in) == 0 && !c.eof && !c.closed {
		c.flushLocked()
	}
	for len(c.in) == 0 && !c.eof && !c.closed {
		if !c.parked && c.onIdle != nil {
			c.parked = true
			c.onIdle()
		}
		c.idle = true
		c.cond.Wait()
		c.idle = false
	}
	if c.closed {
		return 0, net.ErrClosed
	}
	if len(c.in) == 0 {
		return 0, io.EOF
	}
	n := copy(p, c.in)
	c.in = c.in[n:]
	return n, nil
}

func (c *memConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return 0, net.ErrClosed
	}
	if c.holding {
		c.held = append(c.held, p...)
	} else {
		c.out(append([]byte(nil), p...))
	}
	return len(p), nil
}

func (c *memConn) Close() error {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	c.cond.Broadcast()
	return nil
}

type memAddr struct{}

func (memAddr) Network() string { return "stream" }
func (memAddr) String() string  { return "stream" }

func (c *memConn) LocalAddr() net.Addr              { return memAddr{} }
func (c *memConn) RemoteAddr() net.Addr             { return memAddr{} }
func (c *memConn) SetDeadline(time.Time) error      { return nil }
func (c *memConn) SetReadDeadline(time.Time) error  { return nil }
func (c *memConn) SetWriteDeadline(time.Time) error { return nil }
