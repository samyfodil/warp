package hostos

import (
	"testing"
	"time"
)

// TestIOCP: a completion port's packets for overlapped sends and receives on a loopback connection,
// a packet posted by hand, a wait on an event posted from the system's wait thread, an accept and a
// connect through the extension calls, and numeric host strings.
func TestIOCP(t *testing.T) {
	n := Real().Net
	ws := n.(WinSockets)
	io := Real().Proc.(WinIOCP)
	if err := io.LoadExtensions(); err != nil {
		t.Fatal(err)
	}
	const invalidHandle = ^uintptr(0)
	port, err := io.CreateIoCompletionPort(invalidHandle, 0, 0, 0xFFFFFFFF)
	if err != nil {
		t.Fatal(err)
	}
	defer Real().Proc.(WinHandles).CloseHandle(port)
	if addr, _, _, err := io.GetQueuedCompletionStatus(port, 0); addr != 0 || winCodeOf(err) != 258 {
		t.Fatalf("empty port: %#x %v, want WAIT_TIMEOUT", addr, err)
	}
	next := func() (uintptr, uint32, uintptr, error) {
		t.Helper()
		addr, k, key, err := io.GetQueuedCompletionStatus(port, 5000)
		if addr == 0 {
			t.Fatalf("no packet: %v", err)
		}
		return addr, k, key, err
	}

	lo, err := ws.StringToAddress("127.0.0.1", winAFInet)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ws.StringToAddress("::1", winAFInet); winCodeOf(err) != 10022 {
		t.Fatalf("an IPv6 string as IPv4: %v, want WSAEINVAL", err)
	}
	if a, err := ws.StringToAddress("::1", winAFInet6); err != nil || a.(*SockaddrInet6).Addr[15] != 1 {
		t.Fatalf("::1: %+v %v", a, err)
	}
	ln, err := n.Socket(winAFInet, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseSocket(ln)
	if err := n.Bind(ln, lo); err != nil {
		t.Fatal(err)
	}
	if err := n.Listen(ln, 1); err != nil {
		t.Fatal(err)
	}
	sa, err := n.Getsockname(ln)
	if err != nil {
		t.Fatal(err)
	}
	c, err := n.Socket(winAFInet, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseSocket(c)
	if err := n.Bind(c, &SockaddrInet4{}); err != nil {
		t.Fatal(err)
	}
	a, err := n.Socket(winAFInet, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseSocket(a)
	for _, s := range []int{ln, c, a} {
		if _, err := io.CreateIoCompletionPort(uintptr(s), port, 7, 0); err != nil {
			t.Fatal(err)
		}
	}
	acc, con := io.NewIOOverlapped(0), io.NewIOOverlapped(0)
	defer acc.Close(true)
	defer con.Close(true)
	if err := acc.AcceptEx(uintptr(ln), uintptr(a)); winCodeOf(err) != 997 {
		t.Fatalf("AcceptEx: %v, want ERROR_IO_PENDING", err)
	}
	if err := con.ConnectEx(uintptr(c), sa); err != nil && winCodeOf(err) != 997 {
		t.Fatalf("ConnectEx: %v", err)
	}
	for range 2 {
		addr, _, key, err := next()
		if err != nil || key != 7 || addr != acc.Address() && addr != con.Address() {
			t.Fatalf("accept/connect packet %#x key %d: %v", addr, key, err)
		}
	}
	if _, err := acc.Result(false); err != nil {
		t.Fatalf("AcceptEx's result: %v", err)
	}

	buf := make([]byte, 16)
	rd, wr := io.NewIOOverlapped(0), io.NewIOOverlapped(0)
	defer rd.Close(true)
	defer wr.Close(true)
	if err := rd.WSARecv(uintptr(a), buf, 0); winCodeOf(err) != 997 || rd.Completed() {
		t.Fatalf("WSARecv with nothing sent: %v completed %v", err, rd.Completed())
	}
	if _, err := rd.Result(false); winCodeOf(err) != 996 {
		t.Fatalf("a running receive's result: %v, want ERROR_IO_INCOMPLETE", err)
	}
	if err := wr.WSASend(uintptr(c), []byte("ping"), 0); err != nil && winCodeOf(err) != 997 {
		t.Fatalf("WSASend: %v", err)
	}
	for range 2 {
		next()
	}
	if k, err := rd.Result(false); err != nil || string(buf[:k]) != "ping" || !rd.Completed() {
		t.Fatalf("WSARecv: %q %v", buf[:k], err)
	}

	ov := io.NewIOOverlapped(0)
	if err := io.PostQueuedCompletionStatus(port, 5, 9, ov.Address()); err != nil {
		t.Fatal(err)
	}
	if addr, k, key, err := next(); addr != ov.Address() || k != 5 || key != 9 || err != nil {
		t.Fatalf("posted packet: %#x %d %d %v", addr, k, key, err)
	}

	ev, err := io.CreateEvent(true, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	evOv := io.NewIOOverlapped(ev)
	defer evOv.Close(false)
	wait, err := io.RegisterWaitWithQueue(ev, port, evOv.Address(), 0xFFFFFFFF)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	if err := io.SetEvent(ev); err != nil {
		t.Fatal(err)
	}
	if addr, k, _, err := next(); addr != evOv.Address() || k != 0 || err != nil {
		t.Fatalf("event wait packet: %#x %d %v", addr, k, err)
	}
	if err := io.UnregisterWait(wait); err != nil && winCodeOf(err) != 997 {
		t.Fatalf("UnregisterWait after the wait posted: %v", err)
	}
	if err := io.ResetEvent(ev); err != nil {
		t.Fatal(err)
	}
	timer := io.NewIOOverlapped(0)
	if _, err := io.RegisterWaitWithQueue(ev, port, timer.Address(), 10); err != nil {
		t.Fatal(err)
	}
	if addr, k, _, err := next(); addr != timer.Address() || k != 1 || err != nil {
		t.Fatalf("timed wait packet: %#x %d %v, want bytes 1 for the timeout", addr, k, err)
	}
}

func winCodeOf(err error) uint32 {
	code, _ := WinError(err)
	return code
}
