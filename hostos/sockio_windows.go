package hostos

import "io"

var procSend = ws2.NewProc("send")

// A Windows host's StreamIO is its sockets': Read, Write and Close are recv, send and closesocket
// of the socket a Net call gave out.

func (realProc) Read(fd int, p []byte) (int, error) {
	n, _, err := procRecv.Call(uintptr(fd), bufPtr(p), uintptr(len(p)), 0)
	switch {
	case int32(n) == -1:
		return 0, err
	case n == 0 && len(p) > 0:
		return 0, io.EOF
	}
	return int(int32(n)), nil
}

func (realProc) Write(fd int, p []byte) (int, error) {
	n, _, err := procSend.Call(uintptr(fd), bufPtr(p), uintptr(len(p)), 0)
	if int32(n) == -1 {
		return 0, err
	}
	return int(int32(n)), nil
}

func (realProc) Close(fd int) error { return sockFail(procClosesocket.Call(uintptr(fd))) }
