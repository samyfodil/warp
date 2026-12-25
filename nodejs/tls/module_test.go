package tls_test

import (
	"testing"
	"time"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/node"
	"github.com/samyfodil/warp/nodejs/tls"
)

// tls and https over loopback: a CA-signed server, trusted and untrusted clients, the peer
// certificate, cipher, protocol and ALPN, a hostname mismatch, a self-signed server, and https.get.
func TestTLS(t *testing.T) { nodetest.Check(t, "testdata/tls.js", nil) }

// tls's API besides the sockets: the exports, getCACertificates, convertALPNProtocols,
// checkServerIdentity, SecureContext and createSecureContext's checks, and translatePeerCertificate,
// with node's frames.
func TestTLSAPI(t *testing.T) { nodetest.Check(t, "testdata/tls_api.js", nil) }

// PKCS#12 files whose bags or MAC need the legacy provider are unsupported without it.
func TestPFX(t *testing.T) { nodetest.Check(t, "testdata/pfx.js", nil) }

// Under --openssl-legacy-provider, their RC2, RC4, PBES1, MD4 and Whirlpool load.
//
// Ablate: refuse the legacy MAC digests whatever the providers, and md4mac.pfx is unsupported.
func TestPFXLegacy(t *testing.T) {
	o, err := builtin.NewOptions()
	if err != nil {
		t.Fatal(err)
	}
	if _, errs := o.Parse([]string{"--openssl-legacy-provider"}, false); len(errs) > 0 {
		t.Fatal(errs)
	}
	nodetest.Check(t, "testdata/pfx_legacy.js", nil, builtin.WithOptions(o))
}

// _tls_wrap's API: TLSSocket's and Server's shapes and own properties, their option and argument
// checks with node's frames, and the errors and events _tls_wrap makes itself over loopback.
func TestTLSWrap(t *testing.T) { nodetest.Check(t, "testdata/tls_wrap.js", nil) }

// _tls_wrap driven by live sessions: keylog, OCSP stapling, custom SNICallbacks, client certificates,
// sessions and their resumption, keying material, certificates, a renegotiation, and TLSSockets over
// net.Sockets connected, connecting and raw.
func TestTLSWrapLive(t *testing.T) { nodetest.Check(t, "testdata/tls_wrap_live.js", nil) }

// _tls_wrap's frames on receivers of other types: tls.Server and TLSSocket called as functions, their
// prototype methods on subclasses (V8's inferred names), setOptions inside deprecate().
func TestTLSWrapFrames(t *testing.T) { nodetest.Check(t, "testdata/tls_wrap_frames.js", nil) }

// https: Server and Agent made every way, getName, the session cache, request and get, and loopback
// requests that reuse the agent's cached session, a broken handshake as clientError, asyncDispose.
func TestHTTPSAPI(t *testing.T) { nodetest.Check(t, "testdata/https_api.js", nil) }

// tls.createSecurePair: SecurePair and DuplexSocket, a handshake between two pairs, and the frames of
// each throw.
func TestSecurePair(t *testing.T) { nodetest.Check(t, "testdata/secure_pair.js", nil) }

// internal/js_stream_socket's JSStreamSocket over JS duplexes, with node's frames.
func TestJSStreamSocket(t *testing.T) {
	nodetest.Check(t, "testdata/js_stream_socket.js", func(vm *js.Runtime) error {
		m, err := builtin.Require(vm, "internal/js_stream_socket")
		if err != nil {
			return err
		}
		return vm.Set("JSStreamSocket", m)
	})
}

// With the session's goroutine late, JS sees the same: the loop encrypts the writes and shuts the
// session down when nothing is out on the goroutine, as node's loop does. A server's shutdown before
// its handshake is done does not wait for it, so the server's tlsClientError comes before the next
// connection's events; writes finish in node's order.
//
// slowduplex's goroutine is later than its duplex finishes a write (200 ms), so a write that went
// through the goroutine would finish before the echo.
//
// Ablate: shut a session down from its goroutine always, and tls's tlsClientErrors come late; write
// from it always, and slowduplex's later writes finish before the echo.
func TestTLSLateSession(t *testing.T) {
	for _, c := range []struct {
		name string
		late time.Duration
	}{{"tls", 50 * time.Millisecond}, {"slowduplex", 500 * time.Millisecond}, {"writefail", 50 * time.Millisecond}, {"jsstream", 50 * time.Millisecond}} {
		t.Run(c.name, func(t *testing.T) {
			tls.LateJobs(t, c.late)
			nodetest.Check(t, "testdata/"+c.name+".js", nil)
		})
	}
}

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

// Failed handshakes as node's OpenSSL reports them at each end, the alert a server sends out before
// the failure destroys its socket, and an end of the stream after a failure past the handshake.
//
// Ablate: write what the session holds after reporting the failure, as before, and every client
// gets ECONNRESET for the server's alert.
func TestHandshakeErrors(t *testing.T) { nodetest.Check(t, "testdata/handshake_errors.js", nil) }
