package net

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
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
	fd, err := ps.PipeBind(name, 0)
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

// openFd is uv_pipe_open: the pipe is a duplicate of the OS handle under program descriptor fd, so
// that closing it never closes a standard stream.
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
	return nil
}
