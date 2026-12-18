//go:build unix && !linux

package hostos

// MsgCmsgCloexec is the Recvmsg flag that makes the descriptors it receives close-on-exec. The
// system has none, so the host does it after the call, as libuv does there.
const MsgCmsgCloexec = 1 << 30
