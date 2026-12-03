//go:build unix

package net

import "github.com/samyfodil/warp/hostos"

// On Unix a pipe is a Unix-domain stream socket, bound to a path that closing it removes.

const pipeUnlinks = true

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

// connectPipe connects at once only on Windows.
func (t *conn) connectPipe(string) (bool, error) { return false, nil }
