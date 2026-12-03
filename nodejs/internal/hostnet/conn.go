// Package hostnet is a net.Conn over the host's sockets: names resolve with the host's
// getaddrinfo, and connect, read, write and the waits between them go through hostos (Net, FdIO,
// Poller), so a Go client in the runtime (fetch's) reaches only the network the host grants.
package hostnet

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/samyfodil/warp/hostos"
)

const (
	pollIn  = 0x1
	pollOut = 0x4
	pollErr = 0x8 // a failed connect: a Windows host's poll reports it only when asked
	// pollSlice bounds one wait, so a Close or a deadline set during it is seen.
	pollSlice = 50 * time.Millisecond
)

// Conn is a connected stream socket of the host's.
type Conn struct {
	h             *hostos.Host
	fdio          hostos.StreamIO
	poll          hostos.Poller
	fd            int
	local, remote net.Addr
	closed        atomic.Bool
	closeOnce     sync.Once
	readDL        atomic.Int64 // unix nanoseconds, 0 for none
	writeDL       atomic.Int64
}

// Dial connects to address ("host:port") over network ("tcp", "tcp4", "tcp6"), trying each of the
// host's addresses for the name in turn.
func Dial(ctx context.Context, h *hostos.Host, network, address string) (net.Conn, error) {
	if h == nil || h.Net == nil {
		return nil, opErr("dial", network, address, syscall.ENOSYS)
	}
	fdio, ok1 := h.Proc.(hostos.StreamIO)
	poll, ok2 := h.Proc.(hostos.Poller)
	if !ok1 || !ok2 {
		return nil, opErr("dial", network, address, syscall.ENOSYS)
	}
	host, portStr, err := net.SplitHostPort(address)
	if err != nil {
		return nil, opErr("dial", network, address, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 0 || port > 65535 {
		svc := portStr
		if port, err = h.Net.GetServByName(svc, "tcp"); err != nil {
			return nil, opErr("dial", network, address, err)
		}
	}
	addrs, err := resolve(h.Net, network, host)
	if err != nil {
		return nil, opErr("dial", network, address, err)
	}
	var firstErr error
	for _, a := range addrs {
		c, err := dialOne(ctx, h, fdio, poll, a, port)
		if err == nil {
			return c, nil
		}
		if firstErr == nil {
			firstErr = &net.OpError{Op: "dial", Net: network, Addr: &net.TCPAddr{IP: a.AsSlice(), Port: port, Zone: a.Zone()}, Err: err}
		}
		if ctx.Err() != nil {
			break
		}
	}
	return nil, firstErr
}

func opErr(op, network, address string, err error) error {
	return &net.OpError{Op: op, Net: network, Addr: stringAddr{network, address}, Err: err}
}

type stringAddr struct{ network, addr string }

func (a stringAddr) Network() string { return a.network }
func (a stringAddr) String() string  { return a.addr }

// resolve is the host's getaddrinfo for a stream socket, an IP literal as it is.
func resolve(n hostos.Net, network, host string) ([]netip.Addr, error) {
	if a, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{a}, nil
	}
	family := afUnspec
	switch network {
	case "tcp4":
		family = afInet
	case "tcp6":
		family = afInet6
	}
	res, err := n.GetAddrInfo(&host, nil, hostos.AddrInfo{Family: family, Socktype: sockStream})
	if err != nil {
		return nil, err
	}
	var out []netip.Addr
	for _, ai := range res {
		switch sa := ai.Addr.(type) {
		case *hostos.SockaddrInet4:
			out = append(out, netip.AddrFrom4(sa.Addr))
		case *hostos.SockaddrInet6:
			out = append(out, netip.AddrFrom16(sa.Addr))
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no addresses for " + host)
	}
	return out, nil
}

func dialOne(ctx context.Context, h *hostos.Host, fdio hostos.StreamIO, poll hostos.Poller, a netip.Addr, port int) (*Conn, error) {
	n := h.Net
	family := afInet
	var sa hostos.Sockaddr = &hostos.SockaddrInet4{Port: port, Addr: a.As4()}
	if a.Is6() && !a.Is4In6() {
		family = afInet6
		sa = &hostos.SockaddrInet6{Port: port, Addr: a.As16(), ScopeID: zoneID(h, a.Zone())}
	} else if a.Is4In6() {
		sa = &hostos.SockaddrInet4{Port: port, Addr: a.Unmap().As4()}
	}
	fd, err := n.Socket(family, sockStream, 0)
	if err != nil {
		return nil, err
	}
	c := &Conn{h: h, fdio: fdio, poll: poll, fd: fd}
	if err := n.Connect(fd, sa); err != nil && !hostos.InProgress(err) {
		c.Close()
		return nil, err
	}
	if dl, ok := ctx.Deadline(); ok {
		c.writeDL.Store(dl.UnixNano())
	}
	for {
		ready, err := c.wait(ctx, pollOut|pollErr, &c.writeDL)
		if err != nil {
			c.Close()
			return nil, err
		}
		if ready {
			break
		}
	}
	c.writeDL.Store(0)
	if err := socketError(n, fd); err != nil {
		c.Close()
		return nil, err
	}
	c.remote = &net.TCPAddr{IP: a.AsSlice(), Port: port, Zone: a.Zone()}
	if la, err := n.Getsockname(fd); err == nil {
		c.local = tcpAddr(la)
	}
	setNoDelay(n, fd)
	return c, nil
}

func zoneID(h *hostos.Host, zone string) uint32 {
	if zone == "" {
		return 0
	}
	if id, err := strconv.Atoi(zone); err == nil {
		return uint32(id)
	}
	ifs, err := h.Net.Interfaces()
	if err != nil {
		return 0
	}
	for _, i := range ifs {
		if i.Name == zone {
			return uint32(i.Index)
		}
	}
	return 0
}

func tcpAddr(sa hostos.Sockaddr) net.Addr {
	switch a := sa.(type) {
	case *hostos.SockaddrInet4:
		return &net.TCPAddr{IP: a.Addr[:], Port: a.Port}
	case *hostos.SockaddrInet6:
		return &net.TCPAddr{IP: a.Addr[:], Port: a.Port}
	}
	return nil
}

// wait polls the socket for events until it is ready (true), the slice passes (false), or the
// deadline, the context or a Close ends the wait.
func (c *Conn) wait(ctx context.Context, events int16, deadline *atomic.Int64) (bool, error) {
	if c.closed.Load() {
		return false, net.ErrClosed
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return false, err
		}
	}
	slice := pollSlice
	if dl := deadline.Load(); dl != 0 {
		left := time.Until(time.Unix(0, dl))
		if left <= 0 {
			return false, os.ErrDeadlineExceeded
		}
		slice = min(slice, left)
	}
	fds := []hostos.PollFd{{Fd: c.fd, Events: events}}
	k, err := c.poll.Poll(fds, int(slice/time.Millisecond)+1)
	if err != nil && !errors.Is(err, syscall.EINTR) {
		return false, err
	}
	return k > 0 && fds[0].Revents != 0, nil
}

func (c *Conn) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for {
		if c.closed.Load() {
			return 0, net.ErrClosed
		}
		n, err := c.fdio.Read(c.fd, p)
		switch {
		case err == nil && n == 0:
			return 0, io.EOF
		case err == nil:
			return n, nil
		case errors.Is(err, io.EOF):
			return n, io.EOF
		case !hostos.WouldBlock(err) && !errors.Is(err, syscall.EINTR):
			return n, &net.OpError{Op: "read", Net: "tcp", Source: c.local, Addr: c.remote, Err: err}
		}
		if _, err := c.wait(nil, pollIn, &c.readDL); err != nil {
			return 0, &net.OpError{Op: "read", Net: "tcp", Source: c.local, Addr: c.remote, Err: err}
		}
	}
}

func (c *Conn) Write(p []byte) (int, error) {
	done := 0
	for done < len(p) {
		if c.closed.Load() {
			return done, net.ErrClosed
		}
		n, err := c.fdio.Write(c.fd, p[done:])
		if n > 0 {
			done += n
		}
		if err == nil {
			continue
		}
		if !hostos.WouldBlock(err) && !errors.Is(err, syscall.EINTR) {
			return done, &net.OpError{Op: "write", Net: "tcp", Source: c.local, Addr: c.remote, Err: err}
		}
		if _, err := c.wait(nil, pollOut, &c.writeDL); err != nil {
			return done, &net.OpError{Op: "write", Net: "tcp", Source: c.local, Addr: c.remote, Err: err}
		}
	}
	return done, nil
}

// Close closes the socket; a Read or Write waiting on it returns within one poll slice.
func (c *Conn) Close() error {
	var err error
	c.closeOnce.Do(func() {
		c.closed.Store(true)
		err = c.fdio.Close(c.fd)
	})
	return err
}

// CloseWrite shuts the sending side (a half close).
func (c *Conn) CloseWrite() error { return c.h.Net.Shutdown(c.fd, shutWr) }

func (c *Conn) LocalAddr() net.Addr  { return c.local }
func (c *Conn) RemoteAddr() net.Addr { return c.remote }

func (c *Conn) SetDeadline(t time.Time) error {
	c.SetReadDeadline(t)
	return c.SetWriteDeadline(t)
}

func (c *Conn) SetReadDeadline(t time.Time) error {
	c.readDL.Store(unixNano(t))
	return nil
}

func (c *Conn) SetWriteDeadline(t time.Time) error {
	c.writeDL.Store(unixNano(t))
	return nil
}

func unixNano(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixNano()
}
