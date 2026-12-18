//go:build unix

package net

import (
	"io/fs"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
)

// On Unix a pipe is a Unix-domain stream socket, bound to a path that closing it removes.

const pipeUnlinks = true

// pipeOSMethods and tcpOSMethods are what a Pipe and a TCP have on Windows only.
func pipeOSMethods(methodMaker) []namedFunc             { return nil }
func tcpOSMethods(*js.Runtime, methodMaker) []namedFunc { return nil }

func (t *conn) bindPipe(name string) error {
	if err := t.socket(afUnix); err != nil {
		return err
	}
	return t.net.Bind(t.Fd(), &hostos.SockaddrUnix{Name: name})
}

func (t *conn) listenPipe(backlog int) error {
	if err := t.socket(defaultFamily); err != nil {
		return err
	}
	return t.net.Listen(t.Fd(), backlog)
}

func (t *conn) acceptFd() (int, error) {
	fd, _, err := t.net.Accept(t.Fd(), false)
	return fd, err
}

// chmodPipe makes the bound path readable and/or writable by everyone.
func (t *conn) chmodPipe(host *hostos.Host, readable, writable bool) error {
	fi, err := host.FS.Stat(t.pipeName)
	if err != nil {
		return err
	}
	perm := fi.Mode().Perm()
	if readable {
		perm |= 0o444
	}
	if writable {
		perm |= 0o222
	}
	return host.FS.Chmod(t.pipeName, fi.Mode()&^fs.ModePerm|perm)
}

// connectPipe connects at once only on Windows.
func (t *conn) connectPipe(string) (bool, error) { return false, nil }

// openFd is uv_pipe_open: the descriptor, made non-blocking, is the pipe's own (not a duplicate).
func (t *conn) openFd(r *js.Runtime, fd int) error {
	if err := setNonblock(r, fd); err != nil {
		return err
	}
	t.Open(fd)
	return nil
}
