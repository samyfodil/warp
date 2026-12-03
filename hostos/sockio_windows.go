package hostos

import "io"

var procSend = ws2.NewProc("send")

// A Windows host's StreamIO is its sockets' and its pipes': Read, Write and Close are recv, send and
// closesocket of the socket a Net call gave out, and a PipeStreams pipe's own.

func (realProc) Read(fd int, p []byte) (int, error) {
	if pp := lookupPipe(fd); pp != nil {
		return pp.read(p)
	}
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
	if pp := lookupPipe(fd); pp != nil {
		return pp.writeTo(p)
	}
	n, _, err := procSend.Call(uintptr(fd), bufPtr(p), uintptr(len(p)), 0)
	if int32(n) == -1 {
		return 0, err
	}
	return int(int32(n)), nil
}

func (realProc) Close(fd int) error {
	if pp := lookupPipe(fd); pp != nil {
		return pp.close()
	}
	return sockFail(procClosesocket.Call(uintptr(fd)))
}
