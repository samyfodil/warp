//go:build unix

package hostos

import "golang.org/x/sys/unix"

// UnixRights is the SCM_RIGHTS control message that sends fds with a Sendmsg.
func UnixRights(fds ...int) []byte { return unix.UnixRights(fds...) }

// ParseRights is the descriptors the SCM_RIGHTS messages in oob, a Recvmsg's control data, carry.
func ParseRights(oob []byte) []int {
	msgs, err := unix.ParseSocketControlMessage(oob)
	if err != nil {
		return nil
	}
	var fds []int
	for i := range msgs {
		if f, err := unix.ParseUnixRights(&msgs[i]); err == nil {
			fds = append(fds, f...)
		}
	}
	return fds
}
