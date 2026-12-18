package streambase

import (
	"encoding/binary"
	"errors"
	"math"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"golang.org/x/sys/windows"
)

// A Windows IPC pipe carries frames, as libuv's (src/win/pipe.c): every write is one, a header,
// then the description of a socket sent with it (WSADuplicateSocketW's, for the process at the
// other end, and the socket's delayed error), then the data. Only a TCP handle can be sent.
const (
	ipcHasData     = 0x01
	ipcHasSocket   = 0x02
	ipcConnection  = 0x04
	ipcXferFlags   = 0x06
	ipcValidFlags  = 0x07
	ipcHeaderSize  = 16  // flags, reserved, the data's length, reserved (zero)
	ipcInfoSize    = 628 // WSAPROTOCOL_INFOW
	ipcXferSize    = ipcInfoSize + 4
	ipcMaxDataSize = math.MaxUint32
)

// ipcOS is a read's place in the frames: the header and socket description read so far, and the
// frame's data not read yet.
type ipcOS struct {
	head  [ipcHeaderSize + ipcXferSize]byte
	have  int
	flags uint32
	data  uint32
}

// ipcXfer is a socket a write sends: the frame's flags for it and its description.
type ipcXfer struct {
	flags uint32
	info  [ipcXferSize]byte
}

// SocketSharer is a handle class's state (a Stream's Ext) whose socket a Windows IPC pipe can send,
// as libuv sends a TCP handle's (uv__tcp_xfer_export): whether it goes as a connection or as a
// server, a server only bound listening first, and the error its socket keeps for its next call.
type SocketSharer interface {
	ShareSocket() (connection bool, err error)
	DelayedError() error
}

var errBadFrame = syscall.Errno(windows.WSAECONNABORTED)

// recvIPC is uv__pipe_read_ipc: the frames' data, the sockets sent with them queued. A frame with
// no data goes by, and one libuv would not write ends the reads with ECONNABORTED.
func (st *Stream) recvIPC(buf []byte) (int, error) {
	x := &st.ipc.ipcOS
	for x.data == 0 {
		if x.have < ipcHeaderSize {
			if done, err := st.readHead(ipcHeaderSize); !done {
				return 0, err
			}
			if err := x.header(); err != nil {
				return 0, err
			}
		}
		if x.flags&ipcHasSocket != 0 {
			if done, err := st.readHead(ipcHeaderSize + ipcXferSize); !done {
				return 0, err
			}
			if err := st.importSocket(); err != nil {
				x.have = 0
				return 0, err
			}
		}
		x.have = 0
		if x.flags&ipcHasData != 0 {
			x.data = binary.LittleEndian.Uint32(x.head[8:])
		}
	}
	n, err := st.fdio.Read(st.fd, buf[:min(uint64(len(buf)), uint64(x.data))])
	x.data -= uint32(n)
	return n, err
}

// readHead reads the frame's head up to size bytes; done once it has them.
func (st *Stream) readHead(size int) (bool, error) {
	x := &st.ipc.ipcOS
	for x.have < size {
		n, err := st.fdio.Read(st.fd, x.head[x.have:size])
		x.have += n
		if err != nil || n == 0 {
			return false, err
		}
	}
	return true, nil
}

// header checks a frame's header as libuv does: known flags, a connection only with a socket, data
// only with its flag, and the last field zero.
func (x *ipcOS) header() error {
	flags := binary.LittleEndian.Uint32(x.head[:])
	length := binary.LittleEndian.Uint32(x.head[8:])
	reserved := binary.LittleEndian.Uint32(x.head[12:])
	switch {
	case flags&^ipcValidFlags != 0, reserved != 0,
		flags&ipcXferFlags != 0 && flags&ipcHasSocket == 0,
		flags&ipcHasData == 0 && length != 0:
		x.have = 0
		return errBadFrame
	}
	x.flags = flags
	return nil
}

// importSocket is uv__tcp_xfer_import: the socket made from its description, queued for a handle.
func (st *Stream) importSocket() error {
	ws, ok := st.ipc.net.(hostos.WinSockets)
	if !ok {
		return syscall.Errno(windows.ERROR_NOT_SUPPORTED)
	}
	x := &st.ipc.ipcOS
	fd, err := ws.SocketFromShare(x.head[ipcHeaderSize : ipcHeaderSize+ipcInfoSize])
	if err != nil {
		return err
	}
	var delayed error
	if code := binary.LittleEndian.Uint32(x.head[ipcHeaderSize+ipcInfoSize:]); code != 0 {
		delayed = syscall.Errno(code)
	}
	st.ipc.got = append(st.ipc.got, Received{Fd: fd, Connection: x.flags&ipcConnection != 0, Delayed: delayed})
	return nil
}

// exportHandle is uv__pipe_write_ipc's export of the handle a write sends: a TCP handle's socket,
// described for the process at the other end.
func (st *Stream) exportHandle(send *Stream) (*ipcXfer, error) {
	sh, ok := send.Ext.(SocketSharer)
	ws, isWS := st.ipc.net.(hostos.WinSockets)
	if !ok || !isWS {
		return nil, syscall.Errno(windows.ERROR_NOT_SUPPORTED)
	}
	connection, err := sh.ShareSocket()
	if err != nil {
		return nil, err
	}
	if st.ipc.peer == 0 {
		ps, ok := st.ipc.net.(hostos.PipeStreams)
		if !ok {
			return nil, syscall.Errno(windows.ERROR_NOT_SUPPORTED)
		}
		if st.ipc.peer, err = ps.PipePeer(st.fd); err != nil {
			return nil, err
		}
	}
	info, err := ws.ShareSocket(send.fd, st.ipc.peer)
	if err != nil {
		return nil, err
	}
	x := &ipcXfer{flags: ipcHasSocket}
	if connection {
		x.flags |= ipcConnection
	}
	copy(x.info[:ipcInfoSize], info)
	var code syscall.Errno
	if errors.As(sh.DelayedError(), &code) {
		binary.LittleEndian.PutUint32(x.info[ipcInfoSize:], uint32(code))
	}
	return x, nil
}

// sendIPC writes w's frame, its socket with its data, whole.
func (st *Stream) sendIPC(w *write) (int, bool, error) {
	if sent, err := st.writeFrame(w.xfer, w.data); !sent {
		return 0, false, err
	}
	return len(w.data), true, nil
}

// writeIPC is a write on an IPC pipe that sends no handle: a frame of the data.
func (st *Stream) writeIPC(data []byte) (int, error) {
	if sent, err := st.writeFrame(nil, data); !sent {
		return 0, err
	}
	return len(data), nil
}

// writeFrame writes one frame, which the pipe takes whole or not at all (sent false, with no error
// while it is still writing an earlier one).
func (st *Stream) writeFrame(x *ipcXfer, data []byte) (bool, error) {
	if uint64(len(data)) > ipcMaxDataSize {
		return false, syscall.Errno(windows.WSAENOBUFS)
	}
	frame := make([]byte, ipcHeaderSize, ipcHeaderSize+ipcXferSize+len(data))
	var flags uint32
	if x != nil {
		flags = x.flags
		frame = append(frame, x.info[:]...)
	}
	if len(data) > 0 {
		flags |= ipcHasData
		binary.LittleEndian.PutUint32(frame[8:], uint32(len(data)))
	}
	binary.LittleEndian.PutUint32(frame, flags)
	frame = append(frame, data...)
	_, err := st.fdio.Write(st.fd, frame)
	if hostos.WouldBlock(err) {
		return false, nil
	}
	return err == nil, err
}
