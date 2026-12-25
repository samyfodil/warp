//go:build unix

package net

import (
	"encoding/binary"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/streambase"
	"golang.org/x/sys/unix"
)

// acceptIPC is AcceptHandle for a descriptor an IPC pipe received: a handle object of the kind
// uv_pipe_pending_type tells it is (a TCP socket, a Unix-domain stream socket for a Pipe, a UDP
// socket), made as node makes it, new TCP(SOCKET), new Pipe(SOCKET) or new UDP(), and given the
// descriptor as uv_accept gives it. Any other descriptor is closed and makes none.
func acceptIPC(r *js.Runtime, n hostos.Net, got streambase.Received) (js.Value, error) {
	fd := got.Fd
	kind := ipcHandleKind(n, fd)
	if kind == "" {
		closeFd(r, fd)
		return js.Value{}, nil
	}
	if _, err := builtin.Binding(r, kind); err != nil {
		closeFd(r, fd)
		return js.Value{}, err
	}
	var h js.Value
	var err error
	switch kind {
	case "udp_wrap":
		ctor, _ := r.Data(udpCtorKey{}).(js.Value)
		if h, err = r.New(ctor); err == nil {
			var u *udp
			if u, err = udpOf(r, h); err == nil {
				err = u.openFd(r, fd)
			}
		}
	default:
		k := kindTCP
		if kind == "pipe_wrap" {
			k = kindPipe
		}
		ctor, _ := r.Data(ctorKey{k}).(js.Value)
		if h, err = r.New(ctor, r.Number(tcpSocket)); err == nil {
			var t *conn
			if t, err = connOf(r, h); err == nil {
				if err = setNonblock(r, fd); err == nil {
					t.Open(fd)
				}
			}
		}
	}
	if err != nil {
		closeFd(r, fd)
		return js.Value{}, err
	}
	return h, nil
}

// ipcHandleKind is the binding of the handle class a descriptor makes (uv_guess_handle), "" for
// none.
func ipcHandleKind(n hostos.Net, fd int) string {
	b, err := n.Getsockopt(fd, unix.SOL_SOCKET, unix.SO_TYPE, 4)
	if err != nil || len(b) < 4 {
		return ""
	}
	typ := int(binary.NativeEndian.Uint32(b))
	sa, err := n.Getsockname(fd)
	if err != nil {
		return ""
	}
	switch sa.(type) {
	case *hostos.SockaddrInet4, *hostos.SockaddrInet6:
		switch typ {
		case unix.SOCK_STREAM:
			return "tcp_wrap"
		case unix.SOCK_DGRAM:
			return "udp_wrap"
		}
	case *hostos.SockaddrUnix:
		if typ == unix.SOCK_STREAM {
			return "pipe_wrap"
		}
	}
	return ""
}

// opened is uv_tcp_open's look at a socket it was given, which only Windows keeps.
func (t *conn) opened() {}
