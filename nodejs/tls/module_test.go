package tls_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/node"
)

// tls and https over loopback: a CA-signed server, trusted and untrusted clients, the peer
// certificate, cipher, protocol and ALPN, a hostname mismatch, a self-signed server, and https.get.
func TestTLS(t *testing.T) { nodetest.Check(t, "testdata/tls.js", nil) }

// A TLS socket over a JS duplex: a throw from the duplex's write is an uncaught exception reported
// after the write's callback scope closed (JSStream's TryCatch).
func TestJSStreamThrow(t *testing.T) { nodetest.Check(t, "testdata/jsstream.js", nil) }

// A TLS write fails with the write underneath it: over a JS duplex whose write fails after the
// handshake, the socket's write gets that error (InvokeQueued).
//
// Ablate: finish the write when the session took it, as before, and write two succeeds.
func TestTLSWriteFails(t *testing.T) { nodetest.Check(t, "testdata/writefail.js", nil) }

// The encrypted bytes go to the stream underneath one write at a time (EncOut): over a JS duplex
// that finishes its writes late, the client's Finished waits for its ClientHello's write.
//
// Ablate: let encOut write while a write is out, and JSStream's doWrite asserts.
func TestTLSWritesOneAtATime(t *testing.T) { nodetest.Check(t, "testdata/slowduplex.js", nil) }
