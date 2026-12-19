package net_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	_ "github.com/samyfodil/warp/nodejs/child_process" // cluster requires it
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/net"
)

// TCP over loopback: echo, half-close, a large queued write, many connections, a refused connect,
// an address in use, a timeout, destroy, a lookup of localhost, and the socket options.
func TestTCP(t *testing.T) { nodetest.Check(t, "testdata/tcp.js", nil) }

// A socket's reads and writes (internal/stream_base_commons): every write encoding, writev, a write
// the handle refuses, the onread option, EOF with and without half-open, setTimeout, and writes after
// the other side's end.
//
// Ablate: drop the callback afterWriteDispatched calls for a write done at once (the cb lines go).
func TestSocketIO(t *testing.T) { nodetest.Check(t, "testdata/socket_io.js", nil) }

// A 'data' listener that throws: its exception reaches uncaughtException and the socket reads on.
//
// Ablate: return from Stream.events before Arm when a callback failed (the reads after 'a' go).
func TestReadThrow(t *testing.T) { nodetest.Check(t, "testdata/read_throw.js", nil) }

// A socket whose read side ends with bytes unread stops keeping the loop alive, as libuv's handle
// stops at the end.
//
// Ablate: drop the settle at the end in Stream.read (the unref'd timer runs).
func TestReadEnd(t *testing.T) { nodetest.Check(t, "testdata/read_end.js", nil) }

// net.Socket (Go, internal/net/socket): the prototype's keys, names, lengths and descriptors, the
// constructor's own properties and option checks, and the state getters through connecting, open,
// half-closed and closed; end and writes while connecting, destroySoon, resetAndDestroy, destroy, a
// refused connect and abort signals.
//
// Ablate: drop bufferSize's handle check (the fresh socket's bufferSize becomes 0, not undefined).
func TestSocketAPI(t *testing.T) {
	nodetest.Check(t, "testdata/socket_api.js", func(vm *js.Runtime) error { return vm.Set("TMP", t.TempDir()) })
}

// With NODE_DEBUG=net, the debug lines of a socket's life (connect, reads, timeout, end, destroy),
// the Socket's among the Server's, in node's order.
//
// Ablate: drop _final's "call shutdown()" line (the closed and destroy lines lose it).
func TestSocketDebug(t *testing.T) {
	t.Setenv("NODE_DEBUG", "net")
	nodetest.Check(t, "testdata/socket_debug.js", nil)
}

// net.Server's surface: the prototype, the constructor's own properties and option checks, listen's
// forms and errors, close, getConnections, the options accepted sockets get, maxConnections and
// blockList drops, abort signals, Symbol.asyncDispose and captureRejections.
//
// Ablate: give the 'drop' event's data object a prototype (it prints [object Object], not null).
func TestServerAPI(t *testing.T) {
	nodetest.Check(t, "testdata/server_api.js", func(vm *js.Runtime) error { return vm.Set("TMP", t.TempDir()) })
}

// net's connect: Socket.prototype.connect's entries and checks, a custom lookup and its results, an
// IP host, localAddress and localPort, the attempt events, refused, blocked and pipe connects, family
// autoselection over several addresses, the autoselection defaults, ref/unref before a handle, and
// the timeout option.
//
// Ablate: drop the autoselecting lookup's dedupe ("auto one" tries its one address twice).
func TestConnectAPI(t *testing.T) {
	nodetest.Check(t, "testdata/connect_api.js", func(vm *js.Runtime) error { return vm.Set("TMP", t.TempDir()) })
}

// The "net" module (Go, netmod.go): its exports with their descriptors, names and lengths, the lazy
// BlockList and SocketAddress, _normalizeArgs, _createServerHandle, _setSimultaneousAccepts's one
// warning, createServer's forms, and connect's, with the net.client.socket channel.
//
// Ablate: warn on every _setSimultaneousAccepts (the DEP0121 warning comes twice).
func TestNetModule(t *testing.T) {
	nodetest.Check(t, "testdata/net_module.js", func(vm *js.Runtime) error { return vm.Set("TMP", t.TempDir()) })
}

// Closed connections are collected once JS drops them: their wrappers hold themselves only weakly.
func TestTCPCollected(t *testing.T) { nodetest.Check(t, "testdata/tcpgc.js", nil) }

// dgram over loopback: bind, send/receive with rinfo, a connected socket, send callbacks, options.
func TestUDP(t *testing.T) { nodetest.Check(t, "testdata/udp.js", nil) }

// dgram's surface as scripts see it: shapes, option reads, the errors and stacks of each method,
// lookups, the send queue, listener frames and the deprecated accessors' warnings.
func TestDgramPublic(t *testing.T) { nodetest.Check(t, "testdata/dgram_public.js", nil) }

// net over a Unix-domain socket path.
func TestPipe(t *testing.T) {
	nodetest.Check(t, "testdata/pipe.js", func(vm *js.Runtime) error { return vm.Set("TMP", t.TempDir()) })
}

// dns.Resolver against a DNS server the test runs: every record type, ANY, NXDOMAIN, NODATA,
// SERVFAIL, a timeout, a truncated answer retried over TCP, cancel, and numeric lookups.
func TestDNS(t *testing.T) { nodetest.Check(t, "testdata/dns.js", nil) }

// dns and dns/promises' shapes, validation errors and the frames they show, numeric and localhost
// lookups, a resolver whose server never answers, setServers' formats and the 'dns' perf entries.
func TestDNSFrames(t *testing.T) { nodetest.Check(t, "testdata/dns_frames.js", nil) }

// internal/net, which node records with --expose-internals; here the test hands the module over.
func TestInternalNet(t *testing.T) {
	nodetest.Check(t, "testdata/inet_frames.js", func(vm *js.Runtime) error {
		if err := vm.Set("TMP", t.TempDir()); err != nil {
			return err
		}
		m, err := builtin.Require(vm, "internal/net")
		if err != nil {
			return err
		}
		return vm.Set("InternalNet", m)
	})
}

// net.SocketAddress and net.BlockList over internalBinding('block_list'): parsing and printing
// addresses, the rules across IPv4 and IPv6, clones sharing a list's rules, a refused connect.
func TestBlockList(t *testing.T) { nodetest.Check(t, "testdata/blocklist.js", nil) }

// SocketAddress and BlockList as classes: shapes, the order options are read in, other receivers,
// inspect, a replaced URL.parse, and the errors with internal/socketaddress's and internal/blocklist's
// frames.
func TestBlockListFrames(t *testing.T) { nodetest.Check(t, "testdata/blocklist_frames.js", nil) }

// tty without a terminal: isatty, the streams' shapes and fd checks, a descriptor that is no
// terminal, the prototype methods on other receivers, and internal/tty's color depth: env reads in
// order, FORCE_COLOR's warning, errors in node's frames.
func TestTTYFrames(t *testing.T) { nodetest.Check(t, "testdata/tty_frames.js", nil) }

// cluster, with the fixture as its own workers: the shapes, setupPrimary, the events in their order,
// a round-robin handle's connections, messages, disconnect and destroy from either side, a UDP
// socket's shared handle and the errors with their frames. The workers are this test binary run as
// node (nodetest.Main).
func TestCluster(t *testing.T) { nodetest.Check(t, "testdata/cluster.js", nil) }

func TestMain(m *testing.M) { nodetest.Main(m) }
