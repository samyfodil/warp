//go:build unix && !linux && !darwin

package fs

import "syscall"

const uvFSOFilemap = 0

// openFlags are the open flags every Unix defines, in node's order.
var openFlags = []fsConstant{{"O_NOCTTY", syscall.O_NOCTTY}, {"O_TRUNC", syscall.O_TRUNC}, {"O_APPEND", syscall.O_APPEND},
	{"O_DIRECTORY", syscall.O_DIRECTORY}, {"O_NOFOLLOW", syscall.O_NOFOLLOW}, {"O_SYNC", syscall.O_SYNC},
	{"O_NONBLOCK", syscall.O_NONBLOCK}}
