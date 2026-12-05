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
