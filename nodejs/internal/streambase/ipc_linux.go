package streambase

import "golang.org/x/sys/unix"

// recvCloexec has recvmsg make the descriptors it receives close-on-exec.
const recvCloexec = unix.MSG_CMSG_CLOEXEC
