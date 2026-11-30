package runtime

import "golang.org/x/sys/unix"

// fcntlNoWait maps fcntl's waiting lock commands to the ones that fail instead, which fcntlBuf
// polls with.
var fcntlNoWait = map[int]int{unix.F_SETLKW: unix.F_SETLK, unix.F_OFD_SETLKW: unix.F_OFD_SETLK}

// FIOCLEX, FIONCLEX and FIONBIO, <asm-generic/ioctls.h>.
const fioclex, fionclex, fionbio = 0x5451, 0x5450, 0x5421

// pipeBuf is PIPE_BUF: what a descriptor that polls writable takes without blocking.
const pipeBuf = 4096
