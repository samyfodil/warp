// Package net is Node.js's "net", "dgram", "dns", "dns/promises" and "cluster" core modules: TCP
// servers and sockets, UDP sockets, name lookup and resolution, and the cluster primary. "net" is
// Go (docs/84): the module (netmod.go), net.Socket with its connect (socket.go, connect.go) and
// net.Server (server.go). "dgram" is Go too: internal/dgram (dgram.go) and dgram.Socket
// (dgramsocket.go), and so are "dns" and "dns/promises" with internal/dns/* (dns.go). "cluster" is
// Go too: the module, internal/cluster/utils and worker (cluster.go), the primary's handles
// (clusterhandles.go), the primary (clusterprimary.go) and a worker's side (clusterchild.go), and so
// is "tty" (ttymod.go), its ReadStream and WriteStream net.Sockets over tty_wrap's handles (tty.go).
// All of them stand on bindings written here in Go on the host's sockets and resolver: tcp_wrap
// (tcp.go) and udp_wrap (udp.go) on the handles of nodejs/internal/streambase, cares_wrap
// (cares.go: getaddrinfo and getnameinfo; resolver.go: ChannelWrap, a DNS client over the host's
// sockets), and block_list (blocklist.go: SocketAddress and BlockList), under net.SocketAddress
// (socketaddress.go) and net.BlockList (blocklistmod.go).
package net

import (
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	_ "github.com/samyfodil/warp/nodejs/internal/streambase" // stream_wrap
	_ "github.com/samyfodil/warp/nodejs/stream"
)

func init() {
	builtin.CoreModule("net", "net")
	builtin.CoreModule("dns", "dns")
	builtin.CoreModule("dns/promises", "dns/promises")
	builtin.RegisterBinding("tcp_wrap", tcpBinding)
	builtin.RegisterBinding("cares_wrap", caresBinding)
	builtin.RegisterBinding("udp_wrap", udpBinding)
	builtin.RegisterBinding("pipe_wrap", pipeBinding)
	builtin.RegisterBinding("tty_wrap", ttyBinding)
	builtin.CoreModule("tty", "tty")
	builtin.RegisterBinding("block_list", blockListBinding)
	builtin.CoreModule("dgram", "dgram")
	builtin.CoreModule("cluster", "cluster")
}
