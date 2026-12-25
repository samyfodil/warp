package net

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
	"github.com/samyfodil/warp/nodejs/internal/streambase"
)

// On Windows a pipe is a named pipe of the host's (hostos.PipeStreams), as libuv's uv_pipe_t is:
// its name is no file, and closing it removes nothing.

const pipeUnlinks = false

func (t *conn) pipeStreams() (hostos.PipeStreams, error) {
	ps, ok := t.net.(hostos.PipeStreams)
	if !ok {
		return nil, syscall.ENOTSUP
	}
	return ps, nil
}

// pipeOSMethods is what a Pipe has on Windows only: setPendingInstances, uv_pipe_pending_instances,
// the instances of the server it binds, which a bound pipe keeps as they are.
func pipeOSMethods(method methodMaker) []namedFunc {
	return []namedFunc{{"setPendingInstances", method(func(t *conn, call js.FunctionCall) (js.Value, error) {
		n, err := call.Argument(0).ToInt32()
		if err != nil {
			return js.Value{}, err
		}
		if t.Fd() < 0 {
			t.pendingInstances = int(n)
		}
		return js.Value{}, nil
	})}}
}

// tcpOSMethods is what a TCP has on Windows only: setSimultaneousAccepts,
// uv_tcp_simultaneous_accepts, which turns a server's many waiting accepts into one and never back.
func tcpOSMethods(r *js.Runtime, method methodMaker) []namedFunc {
	return []namedFunc{{"setSimultaneousAccepts", method(func(t *conn, call js.FunctionCall) (js.Value, error) {
		enable := call.Argument(0).IsBool() && call.Argument(0).ToBoolean()
		switch {
		case t.connection:
			return r.ToValue(streambase.UVErr("EINVAL"))
		case enable != t.singleAccept:
			return r.ToValue(0)
		case enable:
			return r.ToValue(streambase.UVErr("ENOTSUP"))
		}
		t.singleAccept = true
		return r.ToValue(0)
	})}}
}

// chmodPipe lets everyone read and/or write the pipe: its name is no file to chmod.
func (t *conn) chmodPipe(_ *hostos.Host, readable, writable bool) error {
	ps, err := t.pipeStreams()
	if err != nil {
		return err
	}
	return ps.PipeChmod(t.Fd(), readable, writable)
}

func (t *conn) bindPipe(name string) error {
	ps, err := t.pipeStreams()
	if err != nil {
		return err
	}
	if t.Fd() >= 0 {
		return syscall.EINVAL
	}
	fd, err := ps.PipeBind(name, t.pendingInstances)
	if err != nil {
		return err
	}
	t.Open(fd)
	return nil
}

// listenPipe is uv_pipe_listen, which a pipe not bound fails EINVAL; libuv's backlog is its own.
func (t *conn) listenPipe(int) error {
	ps, err := t.pipeStreams()
	if err != nil {
		return err
	}
	if t.Fd() < 0 {
		return syscall.EINVAL
	}
	return ps.PipeListen(t.Fd())
}

func (t *conn) acceptFd() (int, error) {
	if t.kind != kindPipe {
		fd, _, err := t.net.Accept(t.Fd(), false)
		return fd, err
	}
	ps, err := t.pipeStreams()
	if err != nil {
		return 0, err
	}
	return ps.PipeAccept(t.Fd())
}

// connectPipe is uv_pipe_connect's open: the pipe is connected when it opens, and the connect's end
// comes from the poll phase either way.
func (t *conn) connectPipe(name string) (bool, error) {
	ps, err := t.pipeStreams()
	if err != nil {
		return true, err
	}
	fd, err := ps.PipeConnect(name)
	if err != nil {
		return true, err
	}
	t.Open(fd)
	return true, nil
}

// openFd is uv_pipe_open: the pipe is a duplicate of the OS handle under program descriptor fd. A
// standard stream's descriptor stays open when the pipe closes; any other the pipe takes over and
// closes with it, as libuv does, so a forked child's disconnect ends the channel for its parent.
func (t *conn) openFd(r *js.Runtime, fd int) error {
	ps, err := t.pipeStreams()
	if err != nil {
		return err
	}
	d, err := nodehost.Of(r).Get(fd)
	if err != nil {
		return syscall.EBADF
	}
	h, ok := d.HostFd()
	if !ok {
		return syscall.EBADF
	}
	if t.Fd() >= 0 {
		return syscall.EBUSY
	}
	pfd, err := ps.PipeOpen(uintptr(h))
	if err != nil {
		return err
	}
	t.Open(pfd)
	if fd > 2 {
		t.closeWith = func() { nodehost.Of(r).Close(fd) }
	}
	return nil
}
