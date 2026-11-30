package hostos

import (
	"sync"

	"golang.org/x/sys/windows"
)

// A Windows descriptor is the file's handle: the TTY calls are the console's.

func (realProc) IsTerminal(fd int) bool {
	var mode uint32
	return windows.GetConsoleMode(windows.Handle(fd), &mode) == nil
}

// WindowSize is the console's window, not its buffer.
func (realProc) WindowSize(fd int) (int, int, error) {
	var info windows.ConsoleScreenBufferInfo
	if err := windows.GetConsoleScreenBufferInfo(windows.Handle(fd), &info); err != nil {
		return 0, 0, err
	}
	return int(info.Window.Right-info.Window.Left) + 1, int(info.Window.Bottom-info.Window.Top) + 1, nil
}

var (
	rawMu    sync.Mutex
	origMode = map[int]uint32{}
)

func (realProc) SetRawMode(fd int, raw bool) error {
	h := windows.Handle(fd)
	rawMu.Lock()
	defer rawMu.Unlock()
	if !raw {
		if m, ok := origMode[fd]; ok {
			return windows.SetConsoleMode(h, m)
		}
		return nil
	}
	var mode uint32
	if err := windows.GetConsoleMode(h, &mode); err != nil {
		return err
	}
	if _, ok := origMode[fd]; !ok {
		origMode[fd] = mode
	}
	mode &^= windows.ENABLE_ECHO_INPUT | windows.ENABLE_LINE_INPUT | windows.ENABLE_PROCESSED_INPUT
	mode |= windows.ENABLE_WINDOW_INPUT | windows.ENABLE_VIRTUAL_TERMINAL_INPUT
	return windows.SetConsoleMode(h, mode)
}
