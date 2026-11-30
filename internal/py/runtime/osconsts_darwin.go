package runtime

import "golang.org/x/sys/unix"

// fcntlNoWait maps fcntl's waiting lock commands to the ones that fail instead, which fcntlBuf
// polls with (F_OFD_SETLKW and F_OFD_SETLK from <sys/fcntl.h>).
var fcntlNoWait = map[int]int{unix.F_SETLKW: unix.F_SETLK, 91: 90}

// FIOCLEX, FIONCLEX and FIONBIO, <sys/filio.h>.
const fioclex, fionclex, fionbio = 0x20006601, 0x20006602, 0x8004667e

// pipeBuf is PIPE_BUF: what a descriptor that polls writable takes without blocking.
const pipeBuf = 512
