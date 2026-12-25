package net

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/streambase"
	"golang.org/x/sys/windows"
)

// acceptIPC is AcceptHandle for a socket an IPC pipe received, which on Windows is always a TCP
// one (uv_pipe_pending_type): made as node makes it, new TCP(SOCKET), and given the socket as
// uv__tcp_xfer_import does, a connection where it was sent as one, with the error the sender's
// kept.
func acceptIPC(r *js.Runtime, _ hostos.Net, got streambase.Received) (js.Value, error) {
	h, err := func() (js.Value, error) {
		if _, err := builtin.Binding(r, "tcp_wrap"); err != nil {
			return js.Value{}, err
		}
		ctor, _ := r.Data(ctorKey{kindTCP}).(js.Value)
		h, err := r.New(ctor, r.Number(tcpSocket))
		if err != nil {
			return js.Value{}, err
		}
		t, err := connOf(r, h)
		if err != nil {
			return js.Value{}, err
		}
		t.Open(got.Fd)
		t.connection, t.delayed = got.Connection, got.Delayed
		return h, nil
	}()
	if err != nil {
		closeFd(r, got.Fd)
		return js.Value{}, err
	}
	return h, nil
}

// opened is uv_tcp_open's look at a socket it was given: one with a peer is a connection.
func (t *conn) opened() {
	if t.kind != kindTCP {
		return
	}
	if _, err := t.net.Getpeername(t.Fd()); err == nil {
		t.connection = true
	}
}

// ShareSocket is uv__tcp_xfer_export's look at the handle an IPC pipe sends: a connection goes as
// one; anything else as a server, which listens first when it is only bound, an error doing so kept
// for the receiver. Only a TCP handle with a socket can go.
func (t *conn) ShareSocket() (connection bool, err error) {
	if t.kind != kindTCP || t.Fd() < 0 {
		return false, syscall.Errno(windows.ERROR_NOT_SUPPORTED)
	}
	if t.connection || t.listening {
		return t.connection, nil
	}
	if _, err := t.net.Getsockname(t.Fd()); err != nil && t.delayed == nil {
		return false, syscall.Errno(windows.ERROR_NOT_SUPPORTED)
	}
	if t.delayed == nil {
		if err := t.net.Listen(t.Fd(), syscall.SOMAXCONN); err != nil {
			t.delayed = err
		}
	}
	return false, nil
}

// DelayedError is the error the handle's socket keeps for its next call (libuv's delayed_error).
func (t *conn) DelayedError() error { return t.delayed }
