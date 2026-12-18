package streambase

import "syscall"

var errBadSendHandle = syscall.EBADF

func (st *Stream) recvIPC(buf []byte) (int, error) { return st.fdio.Read(st.fd, buf) }

func (st *Stream) sendIPC([]byte, int) (int, error) { return 0, syscall.EWINDOWS }
