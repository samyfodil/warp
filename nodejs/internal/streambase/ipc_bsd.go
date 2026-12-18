//go:build unix && !linux

package streambase

// recvCloexec is none: recvIPC makes each descriptor close-on-exec after recvmsg, as libuv does
// where recvmsg has no MSG_CMSG_CLOEXEC.
const recvCloexec = 0
