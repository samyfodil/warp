//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package hostos

import (
	"sync"

	"golang.org/x/sys/unix"
)

func (realProc) IsTerminal(fd int) bool {
	_, err := unix.IoctlGetTermios(fd, ioctlReadTermios)
	return err == nil
}

func (realProc) WindowSize(fd int) (int, int, error) {
	ws, err := unix.IoctlGetWinsize(fd, unix.TIOCGWINSZ)
	if err != nil {
		return 0, 0, err
	}
	return int(ws.Col), int(ws.Row), nil
}

var (
	rawMu    sync.Mutex
	origMode = map[int]*unix.Termios{} // the mode each fd had before its first SetRawMode(true)
)

func (realProc) SetRawMode(fd int, raw bool) error {
	rawMu.Lock()
	defer rawMu.Unlock()
	if !raw {
		if orig, ok := origMode[fd]; ok {
			return unix.IoctlSetTermios(fd, ioctlWriteTermios, orig)
		}
		return nil
	}
	t, err := unix.IoctlGetTermios(fd, ioctlReadTermios)
	if err != nil {
		return err
	}
	if _, ok := origMode[fd]; !ok {
		saved := *t
		origMode[fd] = &saved
	}
	t.Iflag &^= unix.BRKINT | unix.ICRNL | unix.INPCK | unix.ISTRIP | unix.IXON
	t.Oflag |= unix.ONLCR
	t.Cflag |= unix.CS8
	t.Lflag &^= unix.ECHO | unix.ICANON | unix.IEXTEN | unix.ISIG
	t.Cc[unix.VMIN] = 1
	t.Cc[unix.VTIME] = 0
	return unix.IoctlSetTermios(fd, ioctlWriteTermios, t)
}
