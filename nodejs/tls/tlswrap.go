package tls

import (
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
	"github.com/samyfodil/warp/nodejs/internal/streambase"
)

// extStatusRequest is the status_request extension a client asks for an OCSP staple with. Go's
// client sends it in every ClientHello, so a server sees an OCSP request from a warp client that
// did not pass requestOCSP; node's client sends it only then.
const extStatusRequest = 5

// TLSWrap (src/crypto/crypto_tls.cc): a TLS session over another stream (a TCP or pipe handle, a
// JSStream), and to JS a stream itself, of the cleartext. Go's crypto/tls runs the session on a
// goroutine, over a memConn: what the stream underneath reads is fed to it, what it writes is
// written to that stream from the loop, and its handshake events, cleartext and errors are posted
// to the loop, where node's callbacks (onhandshakestart, onhandshakedone, oncertcb, onerror, ...)
// run as TLSWrap's do.

type tlsWrap struct {
	streambase.Common
	handle *eventloop.Handle
	under  streambase.Layer
	server bool
	sc     *secureContext

	mu       sync.Mutex // guards what the session's goroutines read: the settings below
	conn     *tls.Conn
	mc       *memConn
	jobs     chan func()
	started  bool
	finished bool

	requestCert, rejectUnauthorized bool
	alpn                            []string
	servername                      string
	session                         *tls.ClientSessionState
	// offered is the session setSession gave, which a full handshake (not a resumption) leaves behind.
	offered                   *tls.ClientSessionState
	ocspRequested             bool
	ocspResponse              []byte
	certCb, alpnCb, sessionCb bool
	keylog                    bool
	// peerChainGone: getPeerX509Certificate used up SSL_get_peer_cert_chain (see peerCerts).
	peerChainGone bool
	dead          chan struct{} // closed when the session is destroyed
	certCbWait    chan *secureContext

	// Loop-side state.
	eof         bool
	verify      verifyResult
	verified    bool
	state       tls.ConnectionState
	handshaken  bool
	inflight    int
	writeQueued int
	// The encrypted bytes go to the stream underneath one write at a time, as TLSWrap's EncOut
	// writes them: outBuf waits while a write is out (outBusy). outQueued, outSent and outDone count
	// the bytes queued, handed to the stream and written. A failed write stays out, as in node, so
	// nothing more is written: outFailed is its status, for the first outFailedSeq writes.
	outBuf                      []byte
	outBusy                     bool
	outQueued, outSent, outDone int
	outFailed, outFailedSeq     int
	writes                      int
	shutdown                    bool
	finishing                   []finishing
	// jobsOut counts the writes and shutdowns on the session's goroutine whose end the loop has not run.
	jobsOut   int
	destroyed bool
}

// post runs fn on the loop, from a session goroutine.
func (w *tlsWrap) post(fn func() error) {
	w.handle.Post(func(*js.Runtime) error { return fn() })
}

// hold and release count work the session does off the loop, which keeps the loop alive.
func (w *tlsWrap) hold() {
	if w.inflight++; w.inflight == 1 {
		w.handle.Ref()
	}
}

func (w *tlsWrap) release() {
	if w.inflight == 0 { // destroy released all
		return
	}
	if w.inflight--; w.inflight == 0 {
		w.handle.Unref()
	}
}

// call runs the JS callback name on the TLSWrap object with args, in its callback scope.
func (w *tlsWrap) call(name string, args ...js.Value) (js.Value, error) {
	fn, err := w.Object().Get(name)
	if err != nil || !fn.IsFunction() {
		return js.Value{}, err
	}
	return w.Loop.MakeCallback(w.Wrap, w.Object(), fn, args...)
}

// ask runs JS for a session goroutine and waits for its answer; nil once the session is gone.
func (w *tlsWrap) ask(fn func() (any, error)) any {
	ch := make(chan any, 1)
	w.post(func() error {
		v, err := fn()
		ch <- v
		return err
	})
	select {
	case v := <-ch:
		return v
	case <-w.dead:
		return nil
	}
}

func (w *tlsWrap) FD() int { return w.under.FD() }

// ReadStart and ReadStop pause the stream underneath, as node's TLSWrap does: cleartext already
// decrypted is delivered either way.
func (w *tlsWrap) ReadStart() int {
	if w.destroyed || w.eof {
		return 0
	}
	return w.under.ReadStart()
}

func (w *tlsWrap) ReadStop() int { return w.under.ReadStop() }

func (w *tlsWrap) gotClear(b []byte) error {
	if w.destroyed || w.eof {
		return nil
	}
	w.BytesRead += int64(len(b))
	return w.EmitRead(len(b), b)
}

func (w *tlsWrap) gotEnd(code int) error {
	if w.eof {
		return nil
	}
	w.eof = true
	return w.EmitRead(code, nil)
}

// Write encrypts data on the session's writer, which finishes req once the session took it.
func (w *tlsWrap) Write(req js.Value, data []byte) (int, error) {
	r := w.R
	data = append([]byte(nil), data...) // the session writes it later
	req = req.Keep()                    // the completion's, from the loop
	b, err := builtinStreamState(r)
	if err != nil {
		return 0, err
	}
	b.setBytesWritten(r, len(data))
	b.setAsync(r, true)
	if w.conn == nil {
		return streambase.UVErr("EBADF"), nil
	}
	wrap, err := w.Loop.NewAsyncWrap(req, eventloop.Provider("WRITEWRAP"))
	if err != nil {
		return 0, err
	}
	w.hold()
	w.writes++
	seq := w.writes
	// The write waits from now, as node's current write does from DoWrite: what fails or cancels the
	// writes started by then reaches it while the session still encrypts it.
	w.finishing = append(w.finishing, finishing{req: req, wrap: wrap, seq: seq, upTo: -1})
	w.writeQueued += len(data)
	conn := w.conn
	queued := !w.handshaken || w.jobsOut > 0
	write := func() {
		_, werr := conn.Write(data)
		w.post(func() error {
			if queued {
				w.jobsOut--
			}
			w.release()
			w.writeQueued -= len(data)
			if werr == nil {
				w.BytesWritten += int64(len(data))
			}
			for i := range w.finishing {
				if f := &w.finishing[i]; f.seq == seq {
					f.upTo = w.outQueued
					if werr != nil {
						f.status = streambase.UVErr("EPROTO")
					}
					break
				}
			}
			return w.finishWrites()
		})
	}
	// Once the loop has seen the handshake done, with nothing out on the session's goroutine, the
	// write is encrypted here, as DoWrite's SSL_write is on node's loop.
	if !queued {
		write()
		return 0, nil
	}
	w.jobsOut++
	w.jobs <- write
	return 0, nil
}

// finishing is a write the session takes, the seq-th, done once the stream underneath has written
// the encrypted bytes queued when the session took it (upTo, -1 until then): node's current write,
// which InvokeQueued finishes.
type finishing struct {
	req    js.Value
	wrap   *eventloop.AsyncWrap
	seq    int
	upTo   int
	status int
}

// queueOut queues encrypted bytes from the session for the stream underneath.
func (w *tlsWrap) queueOut(p []byte) error {
	if w.destroyed {
		return nil
	}
	w.outBuf = append(w.outBuf, p...)
	w.outQueued += len(p)
	return w.encOut()
}

// encOut writes the encrypted bytes queued to the stream underneath, unless a write is out.
func (w *tlsWrap) encOut() error {
	if w.outBusy || len(w.outBuf) == 0 {
		return nil
	}
	p := w.outBuf
	w.outBuf = nil
	w.outBusy = true
	w.outSent += len(p)
	return w.under.WriteGo(p, w.wroteOut)
}

// wroteOut is the end of an encrypted write to the stream underneath (OnStreamAfterWrite). A failure
// fails the writes started by then, unless the session was shut down, and leaves the write out; with
// none waiting it goes nowhere, as in node, whose read side is the stream's own.
func (w *tlsWrap) wroteOut(status int) error {
	if w.destroyed {
		return nil
	}
	if status < 0 {
		if !w.shutdown {
			w.outFailed, w.outFailedSeq = status, w.writes
		}
		return w.finishWrites()
	}
	w.outBusy = false
	w.outDone = w.outSent
	if err := w.finishWrites(); err != nil {
		return err
	}
	return w.encOut()
}

// finishWrites finishes in order the writes whose encrypted bytes the stream underneath has
// written, those a failed write fails, and on a destroyed session every write, canceled.
func (w *tlsWrap) finishWrites() error {
	for len(w.finishing) > 0 {
		f := w.finishing[0]
		status, msg := f.status, ""
		switch {
		case w.destroyed:
			status, msg = streambase.UVErr("ECANCELED"), "Canceled because of SSL destruction"
		case status != 0:
		case w.outFailed != 0 && f.seq <= w.outFailedSeq:
			status = w.outFailed
		case f.upTo < 0, w.outFailed != 0, f.upTo > w.outDone:
			return nil
		}
		w.finishing = w.finishing[1:]
		if err := w.complete(f.req, f.wrap, status, msg); err != nil {
			return err
		}
	}
	return nil
}

// complete calls req.oncomplete(status, handle, error), error being msg when there is one, which
// req.error holds too, as StreamReq::Done sets it.
func (w *tlsWrap) complete(req js.Value, wrap *eventloop.AsyncWrap, status int, msg string) error {
	oncomplete, err := req.Get("oncomplete")
	if err != nil {
		return err
	}
	var ev js.Value
	if msg != "" {
		if ev, err = w.R.ToValue(msg); err != nil {
			return err
		}
		if err := req.Set("error", ev); err != nil {
			return err
		}
	}
	if oncomplete.IsFunction() {
		sv, err := w.R.ToValue(status)
		if err != nil {
			return err
		}
		if _, err := w.Loop.MakeCallback(wrap, req, oncomplete, sv, w.Object(), ev); err != nil {
			return err
		}
	}
	return w.Loop.EmitDestroy(wrap.ID)
}

// Shutdown sends close_notify, then shuts the stream underneath; req finishes with that.
func (w *tlsWrap) Shutdown(req js.Value) (int, error) {
	req = req.Keep() // the completion's, from the loop
	wrap, err := w.Loop.NewAsyncWrap(req, eventloop.Provider("SHUTDOWNWRAP"))
	if err != nil {
		return 0, err
	}
	finish := func() error {
		w.under.ShutdownGo(func(status int) error { return w.complete(req, wrap, status, "") })
		return nil
	}
	if w.conn == nil {
		return 0, finish()
	}
	w.hold()
	w.shutdown = true
	conn := w.conn
	queued := w.jobsOut > 0
	// close_notify goes out before the stream underneath shuts, as TLSWrap's EncOut runs before its
	// DoShutdown: a shutdown asked for while the handshake's last flight is held waits for it.
	shut := func() {
		w.mc.afterFlush(func() {
			w.post(func() error {
				if queued {
					w.jobsOut--
				}
				w.release()
				return finish()
			})
		})
	}
	// With nothing out on the session's goroutine the shutdown is the loop's, as DoShutdown is node's:
	// close_notify once the loop has seen the handshake done (SSL_shutdown sends nothing before), then
	// the stream underneath, after what the session gave the loop.
	if !queued {
		if w.handshaken {
			conn.CloseWrite()
		}
		shut()
		return 0, nil
	}
	w.jobsOut++
	w.jobs <- func() {
		conn.CloseWrite()
		shut()
	}
	return 0, nil
}

// lateJobs delays each job of a session's goroutine (tests): what JS sees must not wait on it.
var lateJobs atomic.Int64

// config is the session's tls.Config from the context sc and the TLSWrap's settings.
func (w *tlsWrap) config(sc *secureContext) (*tls.Config, error) {
	min, max := sc.versions()
	curves := sc.curves
	if curves == nil {
		curves = defaultCurves
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	cfg := &tls.Config{
		MinVersion:             min,
		MaxVersion:             max,
		CipherSuites:           sc.ciphers,
		CurvePreferences:       curves,
		SessionTicketsDisabled: sc.options&opNoTicket != 0,
		NextProtos:             w.alpn,
		Time:                   time.Now,
	}
	if w.keylog {
		cfg.KeyLogWriter = keylogWriter{w}
	}
	if w.server {
		cfg.Certificates = sc.certificates()
		for i := range cfg.Certificates {
			cfg.Certificates[i].OCSPStaple = w.ocspResponse
		}
		cfg.ClientCAs = sc.clientCAPool()
		cfg.SetSessionTicketKeys([][32]byte{sc.sessionTicketKey()})
		if w.requestCert {
			cfg.ClientAuth = tls.RequestClientCert
			if w.rejectUnauthorized {
				cfg.ClientAuth = tls.RequireAnyClientCert
			}
		}
		// A client certificate that fails verification does not fail the handshake: node's
		// VerifyCallback accepts every one, and onServerSocketSecure destroys the socket after.
		cfg.VerifyConnection = func(cs tls.ConnectionState) error {
			res := verifyChain(sc, cs.PeerCertificates, time.Now())
			w.post(func() error {
				w.verify, w.verified = res, true
				return nil
			})
			return nil
		}
		return cfg, nil
	}
	cfg.InsecureSkipVerify = true
	if ip := net.ParseIP(w.servername); ip == nil {
		cfg.ServerName = w.servername
	}
	if c := sc.clientCertificate(); c != nil {
		cfg.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return c, nil }
	}
	cfg.ClientSessionCache = sessionCache{w}
	cfg.VerifyConnection = func(cs tls.ConnectionState) error {
		res := verifyChain(sc, cs.PeerCertificates, time.Now())
		w.post(func() error {
			w.verify, w.verified = res, true
			return nil
		})
		return nil
	}
	return cfg, nil
}

// sessionCache is the client's one session: the one setSession gave, and each new one the server
// issues, which onnewsession hands JS.
type sessionCache struct{ w *tlsWrap }

func (c sessionCache) Get(string) (*tls.ClientSessionState, bool) {
	c.w.mu.Lock()
	defer c.w.mu.Unlock()
	return c.w.session, c.w.session != nil
}

func (c sessionCache) Put(_ string, cs *tls.ClientSessionState) {
	w := c.w
	w.mu.Lock()
	w.session = cs
	notify := w.sessionCb && cs != nil
	w.mu.Unlock()
	if !notify {
		return
	}
	data, err := encodeSession(cs)
	if err != nil {
		return
	}
	w.post(func() error {
		id, err := buffer.WrapBytes(w.R, nil)
		if err != nil {
			return err
		}
		sess, err := buffer.WrapBytes(w.R, data)
		if err != nil {
			return err
		}
		_, err = w.call("onnewsession", id, sess)
		return err
	})
}

// encodeSession is a session as getSession gives it: Go's resumption ticket and state, each
// length-prefixed.
func encodeSession(cs *tls.ClientSessionState) ([]byte, error) {
	ticket, state, err := cs.ResumptionState()
	if err != nil || state == nil {
		return nil, errors.New("no session")
	}
	sb, err := state.Bytes()
	if err != nil {
		return nil, err
	}
	out := binary.BigEndian.AppendUint32(nil, uint32(len(ticket)))
	out = append(out, ticket...)
	return append(out, sb...), nil
}

// handshakeSession is getSession's session of a handshake that left nothing to resume, as OpenSSL's
// SSL_get_session has one from the handshake on: a server's, a client's whose server issued no ticket
// or whose TLS 1.3 ticket is still to come. Like OpenSSL's non-resumable session, setSession takes it
// and the next handshake is a full one: decodeSession makes it no session (nil). It is an empty
// ticket, then the version and cipher suite.
func handshakeSession(st tls.ConnectionState) []byte {
	out := binary.BigEndian.AppendUint32(nil, 0)
	out = binary.BigEndian.AppendUint16(out, st.Version)
	return binary.BigEndian.AppendUint16(out, st.CipherSuite)
}

func decodeSession(data []byte) (*tls.ClientSessionState, error) {
	if len(data) < 4 {
		return nil, errors.New("bad session")
	}
	n := binary.BigEndian.Uint32(data)
	if n == 0 {
		return nil, nil
	}
	if int(n) > len(data)-4 {
		return nil, errors.New("bad session")
	}
	state, err := tls.ParseSessionState(data[4+n:])
	if err != nil {
		return nil, err
	}
	return tls.NewResumptionState(append([]byte(nil), data[4:4+n]...), state)
}

// keylogWriter hands each NSS key log line to onkeylog.
type keylogWriter struct{ w *tlsWrap }

func (k keylogWriter) Write(p []byte) (int, error) {
	line := append([]byte(nil), p...)
	k.w.post(func() error {
		b, err := buffer.WrapBytes(k.w.R, line)
		if err != nil {
			return err
		}
		_, err = k.w.call("onkeylog", b)
		return err
	})
	return len(p), nil
}

// begin starts the session: its writer, and the goroutine that runs the handshake and then reads.
func (w *tlsWrap) begin() error {
	if w.server {
		w.conn = tls.Server(w.mc, &tls.Config{GetConfigForClient: w.clientHello})
	} else {
		cfg, err := w.config(w.sc)
		if err != nil {
			return err
		}
		w.conn = tls.Client(w.mc, cfg)
	}
	w.jobs = make(chan func(), 64)
	jobs := w.jobs
	go func() {
		for job := range jobs {
			if d := lateJobs.Load(); d != 0 {
				time.Sleep(time.Duration(d))
			}
			job()
		}
	}()
	w.hold()
	conn := w.conn
	go w.run(conn)
	return nil
}

// clientHello is the server's SSL_CTX selection, from its goroutine: onhandshakestart, the
// certificate callback (SNI, OCSP) and the ALPN callback, each answered by JS on the loop.
func (w *tlsWrap) clientHello(hello *tls.ClientHelloInfo) (*tls.Config, error) {
	now := float64(nodehost.Hrtime()) / 1e6
	w.post(func() error {
		v, err := w.R.ToValue(now)
		if err != nil {
			return err
		}
		_, err = w.call("onhandshakestart", v)
		return err
	})
	w.mu.Lock()
	w.servername = hello.ServerName
	certCb, alpnCb := w.certCb, w.alpnCb
	w.mu.Unlock()
	cfg, err := w.config(w.sc)
	if err != nil {
		return nil, err
	}
	if certCb {
		done := make(chan *secureContext, 1)
		w.post(func() error {
			info, err := w.R.NewObject()
			if err != nil {
				return err
			}
			if err := info.Set("servername", hello.ServerName); err != nil {
				return err
			}
			if err := info.Set("OCSPRequest", slices.Contains(hello.Extensions, extStatusRequest)); err != nil {
				return err
			}
			w.certCbWait = done
			_, err = w.call("oncertcb", info)
			return err
		})
		var ctx *secureContext
		select {
		case ctx = <-done:
		case <-w.dead:
			return nil, net.ErrClosed
		}
		switch {
		case ctx != nil:
			c, err := w.config(ctx)
			if err != nil {
				return nil, err
			}
			cfg = c
		case w.ocspResponseSet():
			c, err := w.config(w.sc)
			if err != nil {
				return nil, err
			}
			cfg = c
		}
	}
	if alpnCb && len(hello.SupportedProtos) > 0 {
		chosen, ok := w.ask(func() (any, error) { return w.selectALPN(hello.SupportedProtos) }).(alpnChoice)
		if !ok {
			return nil, net.ErrClosed
		}
		c := cfg.Clone()
		c.NextProtos = []string{chosen.proto}
		if !chosen.ok {
			c.NextProtos = []string{unofferedProto(hello.SupportedProtos)}
		}
		cfg = c
	}
	cfg.CurvePreferences = serverCurves(cfg.CurvePreferences, hello.SupportedCurves)
	return cfg, nil
}

// alpnChoice is what the ALPN callback chose: proto, or with ok false none of the client's.
type alpnChoice struct {
	proto string
	ok    bool
}

// selectALPN is SelectALPNCallback with the callback enabled: handle.ALPNCallback gets a copy of
// the client's protocol list in its wire form and returns the offset in it of the one it chose, or
// undefined to refuse them all.
func (w *tlsWrap) selectALPN(protos []string) (alpnChoice, error) {
	var wire []byte
	for _, p := range protos {
		wire = append(wire, byte(len(p)))
		wire = append(wire, p...)
	}
	buf, err := buffer.WrapBytes(w.R, wire)
	if err != nil {
		return alpnChoice{}, err
	}
	v, err := w.call("ALPNCallback", buf)
	if err != nil || !v.IsNumber() {
		return alpnChoice{}, err
	}
	n, err := v.ToNumber()
	if err != nil {
		return alpnChoice{}, err
	}
	off := int(n)
	if off < 0 || off >= len(wire) || off+1+int(wire[off]) > len(wire) {
		return alpnChoice{}, nil
	}
	return alpnChoice{proto: string(wire[off+1 : off+1+int(wire[off])]), ok: true}, nil
}

// unofferedProto is a protocol the client did not offer, nor h2 (which Go lets an http/1.1 client
// past): a server offering only it ends the handshake with no_application_protocol, the fatal
// alert OpenSSL sends when the ALPN callback refuses every protocol.
func unofferedProto(offered []string) string {
	p := "\x00"
	for slices.Contains(offered, p) {
		p += "\x00"
	}
	return p
}

func (w *tlsWrap) ocspResponseSet() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.ocspResponse != nil
}

// run is the session's goroutine: the handshake, then the cleartext it reads, each posted. It holds
// the loop while it works (begin's hold, then each feed's that wakes it): node's session works inside
// the call that feeds it, so what a feed gives is out before the loop looks for more to do.
func (w *tlsWrap) run(conn *tls.Conn) {
	err := conn.Handshake()
	w.mc.handshook()
	if err != nil {
		w.post(func() error {
			w.release()
			herr := w.handshakeFailed(err)
			w.mc.unhold(w.destroyed)
			return herr
		})
		return
	}
	state := conn.ConnectionState()
	w.post(func() error {
		herr := w.handshakeDone(state)
		w.mc.unhold(w.destroyed)
		return herr
	})
	for {
		buf := make([]byte, 16*1024)
		n, err := conn.Read(buf)
		if n > 0 {
			data := buf[:n]
			w.post(func() error { return w.gotClear(data) })
		}
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			w.post(func() error {
				w.release()
				return w.readFailed(err)
			})
			return
		}
	}
}

func (w *tlsWrap) handshakeDone(state tls.ConnectionState) error {
	if w.destroyed {
		return nil
	}
	w.state, w.handshaken = state, true
	if !w.server && !state.DidResume {
		w.mu.Lock()
		if w.session == w.offered {
			w.session = nil
		}
		w.mu.Unlock()
	}
	if !w.server && w.ocspRequested && len(state.OCSPResponse) > 0 {
		b, err := buffer.WrapBytes(w.R, append([]byte(nil), state.OCSPResponse...))
		if err != nil {
			return err
		}
		if _, err := w.call("onocspresponse", b); err != nil {
			return err
		}
	}
	_, err := w.call("onhandshakedone")
	return err
}

// endOfStream reports an error that is the stream underneath ending.
func endOfStream(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

func (w *tlsWrap) handshakeFailed(err error) error {
	if w.destroyed {
		return nil
	}
	if endOfStream(err) {
		return w.gotEnd(streambase.UVErr("EOF"))
	}
	return w.onError(err)
}

func (w *tlsWrap) readFailed(err error) error {
	if w.destroyed {
		return nil
	}
	if endOfStream(err) {
		return w.gotEnd(streambase.UVErr("EOF"))
	}
	return w.onError(err)
}

// onError hands JS the session's failure as node's SSL error.
func (w *tlsWrap) onError(err error) error {
	e, jerr := sslError(w.R, err)
	if jerr != nil {
		return jerr
	}
	_, cerr := w.call("onerror", e)
	return cerr
}

// alertReasons are OpenSSL's reasons for a TLS alert received, by alert number.
var alertReasons = map[uint8]string{
	10: "sslv3 alert unexpected message", 20: "sslv3 alert bad record mac", 30: "sslv3 alert decompression failure",
	40: "sslv3 alert handshake failure", 42: "sslv3 alert bad certificate", 43: "sslv3 alert unsupported certificate",
	44: "sslv3 alert certificate revoked", 45: "sslv3 alert certificate expired", 46: "sslv3 alert certificate unknown",
	47: "sslv3 alert illegal parameter", 48: "tlsv1 alert unknown ca", 49: "tlsv1 alert access denied",
	50: "tlsv1 alert decode error", 51: "tlsv1 alert decrypt error", 70: "tlsv1 alert protocol version",
	71: "tlsv1 alert insufficient security", 80: "tlsv1 alert internal error", 86: "tlsv1 alert inappropriate fallback",
	90: "tlsv1 alert user cancelled", 109: "tlsv13 alert missing extension", 110: "tlsv1 unsupported extension",
	112: "tlsv1 unrecognized name", 113: "tlsv1 bad certificate status response", 116: "tlsv13 alert certificate required",
	120: "tlsv1 alert no application protocol",
}

// sslError is node's error for an SSL failure: OpenSSL's message, code, library and reason.
func sslError(r *js.Runtime, err error) (js.Value, error) {
	reason, errno := "", 0
	var alert tls.AlertError
	msg := err.Error()
	switch {
	case errors.As(err, &alert) && alertReasons[uint8(alert)] != "":
		reason, errno = alertReasons[uint8(alert)], 1000+int(alert)
	case strings.Contains(msg, "client didn't provide a certificate"):
		reason, errno = "peer did not return a certificate", 0xC7
	case strings.Contains(msg, "does not look like a TLS handshake"):
		reason, errno = "wrong version number", 0x10B
	case strings.Contains(msg, "no cipher suite supported"):
		reason, errno = "no shared cipher", 0xC1
	case strings.Contains(msg, "unsupported versions") || strings.Contains(msg, "protocol version not supported"):
		reason, errno = "unsupported protocol", 0x102
	case strings.Contains(msg, "no application protocol"):
		reason, errno = "no application protocol", 0xEB
	default:
		e, nerr := r.NewError("Error", strings.TrimPrefix(msg, "tls: "))
		if nerr != nil {
			return js.Value{}, nerr
		}
		return e, e.Set("code", "ERR_SSL_"+strings.ToUpper(strings.NewReplacer(" ", "_", ":", "", "'", "").Replace(strings.TrimPrefix(msg, "tls: "))))
	}
	code := "ERR_SSL_" + strings.ToUpper(strings.ReplaceAll(reason, " ", "_"))
	e, nerr := nerrors.NewNativeError(r, "Error", code, fmt.Sprintf("error:%08X:SSL routines::%s", 0x0A000000|errno, reason))
	if nerr != nil {
		return js.Value{}, nerr
	}
	for k, v := range map[string]string{"library": "SSL routines", "reason": reason} {
		if err := e.Set(k, v); err != nil {
			return js.Value{}, err
		}
	}
	return e, nil
}

// destroy is DestroySSL: the session goes, the stream underneath gets its reads back, and a write
// still waiting is canceled.
func (w *tlsWrap) destroy() error {
	if w.destroyed {
		return nil
	}
	w.destroyed = true
	close(w.dead)
	if w.mc != nil {
		w.mc.Close()
	}
	if w.jobs != nil {
		close(w.jobs)
		w.jobs = nil
	}
	w.conn = nil
	w.under.Core().Listener = nil
	for w.inflight > 0 {
		w.release()
	}
	return w.finishWrites()
}

// underRead is the listener on the stream underneath: its bytes go to the session.
func (w *tlsWrap) underRead(nread int, data []byte) error {
	if w.destroyed || w.mc == nil {
		return nil
	}
	if nread > 0 {
		if w.mc.feed(append([]byte(nil), data...)) {
			w.hold()
		}
		return nil
	}
	if nread == streambase.UVErr("EOF") {
		ends, woke := w.mc.feedEOF()
		if woke {
			w.hold()
		}
		if ends {
			// The handshake fails on this end, as OpenSSL reports it in node's read callback: before
			// anything the loop runs next. The session's own report of it finds the end reported.
			return w.handshakeFailed(io.EOF)
		}
		return nil
	}
	return w.gotEnd(nread)
}

// streamState is the stream_wrap binding's streamBaseState, which a write reports into.
type streamState struct{ v js.Value }

func builtinStreamState(r *js.Runtime) (*streamState, error) {
	b, err := streamWrap(r)
	if err != nil {
		return nil, err
	}
	v, err := b.Get("streamBaseState")
	if err != nil {
		return nil, err
	}
	return &streamState{v}, nil
}

func (s *streamState) set(r *js.Runtime, field, v int) {
	if b, ok := r.Bytes(s.v); ok && len(b) >= 4*(field+1) {
		binary.NativeEndian.PutUint32(b[4*field:], uint32(int32(v)))
	}
}

func (s *streamState) setBytesWritten(r *js.Runtime, n int) { s.set(r, 2, n) }
func (s *streamState) setAsync(r *js.Runtime, async bool) {
	v := 0
	if async {
		v = 1
	}
	s.set(r, 3, v)
}

// cipherVersion is SSL_CIPHER_get_version: the protocol a suite came with.
func cipherVersion(id uint16) string {
	if _, ok := tls13Ciphers[cipherName(id)]; ok {
		return "TLSv1.3"
	}
	for _, c := range ciphers {
		if c.id == id {
			if c.mac == "SHA1" {
				return "TLSv1.0"
			}
			return "TLSv1.2"
		}
	}
	return "unknown"
}

var protocolNames = map[uint16]string{
	tls.VersionTLS10: "TLSv1", tls.VersionTLS11: "TLSv1.1", tls.VersionTLS12: "TLSv1.2", tls.VersionTLS13: "TLSv1.3",
}

var curveSizes = map[tls.CurveID]struct {
	name string
	size int
}{
	tls.X25519: {"X25519", 253}, tls.CurveP256: {"prime256v1", 256}, tls.CurveP384: {"secp384r1", 384},
	tls.CurveP521: {"secp521r1", 521}, tls.X25519MLKEM768: {"X25519MLKEM768", 253},
}
