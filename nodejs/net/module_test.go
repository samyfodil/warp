package net_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	_ "github.com/samyfodil/warp/nodejs/child_process" // cluster requires it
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

// Closed connections are collected once JS drops them: their wrappers hold themselves only weakly.
func TestTCPCollected(t *testing.T) { nodetest.Check(t, "testdata/tcpgc.js", nil) }

// dgram over loopback: bind, send/receive with rinfo, a connected socket, send callbacks, options.
func TestUDP(t *testing.T) { nodetest.Check(t, "testdata/udp.js", nil) }

// net over a Unix-domain socket path.
func TestPipe(t *testing.T) {
	nodetest.Check(t, "testdata/pipe.js", func(vm *js.Runtime) error { return vm.Set("TMP", t.TempDir()) })
}

// dns.Resolver against a DNS server the test runs: every record type, ANY, NXDOMAIN, NODATA,
// SERVFAIL, a timeout, a truncated answer retried over TCP, cancel, and numeric lookups.
func TestDNS(t *testing.T) { nodetest.Check(t, "testdata/dns.js", nil) }

// net.SocketAddress and net.BlockList over internalBinding('block_list'): parsing and printing
// addresses, the rules across IPv4 and IPv6, clones sharing a list's rules, a refused connect.
func TestBlockList(t *testing.T) { nodetest.Check(t, "testdata/blocklist.js", nil) }
