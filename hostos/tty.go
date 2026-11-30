package hostos

// TTY is a host's terminal control of its descriptors, as libuv's uv_tty_* does it: whether one is
// a terminal, its window size in columns and rows, and raw mode on and off (cfmakeraw-like settings
// on a Unix terminal; line input, echo and processed input off and virtual-terminal input on for a
// Windows console), off restoring the mode the descriptor had before.
type TTY interface {
	IsTerminal(fd int) bool
	WindowSize(fd int) (cols, rows int, err error)
	SetRawMode(fd int, raw bool) error
}
