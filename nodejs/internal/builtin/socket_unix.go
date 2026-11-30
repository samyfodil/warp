//go:build unix

package builtin

import (
	"encoding/binary"

	"github.com/samyfodil/warp/hostos"
	"golang.org/x/sys/unix"
)

// socketHandleType is uv_guess_handle of a socket: a Unix stream socket is a pipe, an inet one TCP
// or UDP by its type.
func socketHandleType(n hostos.Net, h int) int {
	b, err := n.Getsockopt(h, unix.SOL_SOCKET, unix.SO_TYPE, 4)
	if err != nil || len(b) < 4 {
		return handleUnknown
	}
	t := int(int32(binary.NativeEndian.Uint32(b)))
	sa, err := n.Getsockname(h)
	if err != nil {
		return handleUnknown
	}
	switch sa.(type) {
	case *hostos.SockaddrUnix:
		if t == unix.SOCK_STREAM {
			return handlePipe
		}
	case *hostos.SockaddrInet4, *hostos.SockaddrInet6:
		if t == unix.SOCK_STREAM {
			return handleTCP
		}
		if t == unix.SOCK_DGRAM {
			return handleUDP
		}
	}
	return handleUnknown
}
