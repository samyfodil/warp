package hostos

import (
	"os"
	"testing"
)

// TestWinsockLoopback: a TCP connection over the loopback through the host's Winsock: a connect that
// would wait, Poll's writability and readability, the bytes both ways, the peer's address, and a
// socket shared with this process and made again from its description.
func TestWinsockLoopback(t *testing.T) {
	n := Real().Net
	ws := n.(WinSockets)
	p := Real().Proc.(Poller)
	ln, err := n.Socket(winAFInet, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseSocket(ln)
	if err := n.Bind(ln, &SockaddrInet4{Addr: [4]byte{127, 0, 0, 1}}); err != nil {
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
	if err := n.Connect(c, sa); !WouldBlock(err) {
		t.Fatalf("connect on a non-blocking socket: %v, want WSAEWOULDBLOCK", err)
	}
	fds := []PollFd{{Fd: c, Events: PollOut | PollErr}}
	if k, err := p.Poll(fds, 5000); err != nil || k != 1 || fds[0].Revents != PollOut {
		t.Fatalf("Poll for the connect: %d %v %#x", k, err, fds[0].Revents)
	}
	if k, err := p.Poll([]PollFd{{Fd: ln, Events: PollIn}}, 5000); err != nil || k != 1 {
		t.Fatalf("Poll for the accept: %d %v", k, err)
	}
	a, peer, err := n.Accept(ln, true)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseSocket(a)
	local, err := n.Getsockname(c)
	if err != nil {
		t.Fatal(err)
	}
	if peer.(*SockaddrInet4).Port != local.(*SockaddrInet4).Port {
		t.Fatalf("accept's peer %+v, the connecting socket's name %+v", peer, local)
	}
	buf := make([]byte, 16)
	if _, _, err := n.Recvfrom(a, buf, 0); !WouldBlock(err) {
		t.Fatalf("recv with nothing sent: %v, want WSAEWOULDBLOCK", err)
	}
	if k, err := n.Sendto(c, []byte("ping"), 0, nil); err != nil || k != 4 {
		t.Fatalf("send: %d %v", k, err)
	}
	if k, err := p.Poll([]PollFd{{Fd: a, Events: PollIn}}, 5000); err != nil || k != 1 {
		t.Fatalf("Poll for the data: %d %v", k, err)
	}
	k, from, err := n.Recvfrom(a, buf, 0)
	if raw, ok := from.(*SockaddrRaw); err != nil || string(buf[:k]) != "ping" || !ok || raw.Family != 0 {
		t.Fatalf("recv: %q %+v %v; want the zeroed address of a connected socket", buf[:k], from, err)
	}
	info, err := ws.ShareSocket(c, uint32(os.Getpid()))
	if err != nil || len(info) != ws.ShareInfoSize() {
		t.Fatalf("ShareSocket: %d bytes, %v", len(info), err)
	}
	d, err := ws.SocketFromShare(info)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseSocket(d)
	if k, err := n.Sendto(d, []byte("pong"), 0, nil); err != nil || k != 4 {
		t.Fatalf("send on the shared socket: %d %v", k, err)
	}
	if k, err := p.Poll([]PollFd{{Fd: a, Events: PollIn}}, 5000); err != nil || k != 1 {
		t.Fatalf("Poll for the shared socket's data: %d %v", k, err)
	}
	if k, _, err := n.Recvfrom(a, buf, 0); err != nil || string(buf[:k]) != "pong" {
		t.Fatalf("recv from the shared socket: %q %v", buf[:k], err)
	}
	if _, err := p.Poll(nil, 0); err == nil {
		t.Fatal("Poll of no socket succeeded; Winsock's select refuses it")
	}
}

// TestWinsockNames: getaddrinfo of localhost and a numeric address, getnameinfo, the services and
// protocols databases, and the interfaces.
func TestWinsockNames(t *testing.T) {
	n := Real().Net
	ws := n.(WinSockets)
	host, serv := "127.0.0.1", "80"
	res, err := n.GetAddrInfo(&host, &serv, AddrInfo{Family: winAFInet, Socktype: 1, Flags: 4})
	if err != nil || len(res) != 1 {
		t.Fatalf("getaddrinfo(127.0.0.1, 80): %+v %v", res, err)
	}
	if a, ok := res[0].Addr.(*SockaddrInet4); !ok || a.Port != 80 || a.Addr != [4]byte{127, 0, 0, 1} {
		t.Fatalf("getaddrinfo's address %+v", res[0].Addr)
	}
	bad := "no-such-host.invalid"
	if _, err := n.GetAddrInfo(&bad, nil, AddrInfo{}); err == nil {
		t.Fatal("getaddrinfo of an invalid name succeeded")
	} else if ge, ok := err.(*GaiError); !ok || ge.Code != 11001 {
		t.Fatalf("getaddrinfo of an invalid name: %v, want WSAHOST_NOT_FOUND", err)
	}
	const niNumerichost, niNumericserv = 0x2, 0x8
	h, s, err := n.GetNameInfo(&SockaddrInet4{Port: 80, Addr: [4]byte{127, 0, 0, 1}}, niNumerichost|niNumericserv)
	if err != nil || h != "127.0.0.1" || s != "80" {
		t.Fatalf("getnameinfo numeric: %q %q %v", h, s, err)
	}
	if port, err := n.GetServByName("http", "tcp"); err != nil || port != 80 {
		t.Fatalf("getservbyname(http): %d %v", port, err)
	}
	if name, err := n.GetServByPort(80, "tcp"); err != nil || name != "http" {
		t.Fatalf("getservbyport(80): %q %v", name, err)
	}
	if proto, err := n.GetProtoByName("tcp"); err != nil || proto != 6 {
		t.Fatalf("getprotobyname(tcp): %d %v", proto, err)
	}
	he, err := ws.GetHostByName("localhost")
	if err != nil || he.Family != winAFInet || len(he.Addrs) == 0 || len(he.Addrs[0]) != 4 {
		t.Fatalf("gethostbyname(localhost): %+v %v", he, err)
	}
	if _, err := ws.GetHostByAddr([]byte{0, 0, 0, 1}, winAFInet); err == nil {
		t.Fatal("gethostbyaddr(0.0.0.1) succeeded")
	} else if code, _ := WinError(err); code != 11004 {
		t.Fatalf("gethostbyaddr(0.0.0.1): %v, want WSANO_DATA", err)
	}
	ifs, err := n.Interfaces()
	if err != nil || len(ifs) == 0 {
		t.Fatalf("if_nameindex: %v %v", ifs, err)
	}
	loopback := false
	for _, i := range ifs {
		loopback = loopback || i.Name == "loopback_0"
	}
	if !loopback {
		t.Errorf("if_nameindex %v has no loopback_0", ifs)
	}
}
