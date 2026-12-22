package tls

import (
	"crypto/tls"
	"crypto/x509"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	ncrypto "github.com/samyfodil/warp/nodejs/crypto"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/certobj"
	"github.com/samyfodil/warp/nodejs/internal/ossl"
	"github.com/samyfodil/warp/nodejs/internal/streambase"
)

func streamWrap(r *js.Runtime) (js.Value, error) { return builtin.Binding(r, "stream_wrap") }

func wrapOf(r *js.Runtime, v js.Value) (*tlsWrap, error) {
	if d, ok := r.HostData(v); ok {
		if w, ok := d.(*tlsWrap); ok {
			return w, nil
		}
	}
	return nil, nerrors.Throw(r.NewError("TypeError", "Illegal invocation"))
}

// peerCerts is what the session has of the peer's certificates as OpenSSL keeps them: a server's
// SSL_get_peer_certificate (a client has none) and SSL_get_peer_cert_chain, which on a client
// starts with the peer's certificate and on a server does not. getPeerX509Certificate empties
// that chain: node takes the client's first certificate out of it, and X509Certificate's
// constructor each issuer after, so later calls see none of it.
func (w *tlsWrap) peerCerts() (cert *x509.Certificate, chain []*x509.Certificate) {
	if !w.handshaken {
		return nil, nil
	}
	chain = w.state.PeerCertificates
	if w.server && len(chain) > 0 {
		cert, chain = chain[0], chain[1:]
	}
	if w.peerChainGone {
		chain = nil
	}
	return cert, chain
}

// tlsWrapBinding is internalBinding('tls_wrap'): wrap(handle, context, isServer,
// hasActiveWriteFromPrevOwner) and the TLSWrap class.
func tlsWrapBinding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	asyncProto, err := streambase.AsyncWrapPrototype(r)
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := r.NewAPIConstructor("TLSWrap", func(js.FunctionCall) (js.Value, error) {
		return js.Value{}, nerrors.Throw(r.NewError("TypeError", "Illegal constructor"))
	})
	if err != nil {
		return js.Value{}, err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	if err := proto.SetPrototype(asyncProto); err != nil {
		return js.Value{}, err
	}
	if err := goutil.DropConstructor(proto); err != nil {
		return js.Value{}, err
	}
	// writeQueueSize is the bytes written and not yet encrypted, as node's getter has them pending in
	// the session's output BIO.
	queueSize, err := r.NewScopedFunction("get writeQueueSize", func(call js.FunctionCall) (js.Value, error) {
		w, err := wrapOf(r, call.This)
		if err != nil {
			return js.Value{}, err
		}
		return r.Number(float64(w.writeQueued)), nil
	})
	if err != nil {
		return js.Value{}, err
	}
	if err := proto.DefineAccessorProperty("writeQueueSize", queueSize, js.Value{}, true, false); err != nil {
		return js.Value{}, err
	}
	method := func(f func(w *tlsWrap, call js.FunctionCall) (js.Value, error)) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			w, err := wrapOf(r, call.This)
			if err != nil {
				return js.Value{}, err
			}
			return f(w, call)
		}
	}
	setFlag := func(f func(w *tlsWrap)) js.Func {
		return method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			w.mu.Lock()
			f(w)
			w.mu.Unlock()
			return js.Value{}, nil
		})
	}
	stateOf := func(w *tlsWrap) (tls.ConnectionState, bool) { return w.state, w.handshaken }
	fns := map[string]js.Func{
		"start": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			if w.started {
				return js.Value{}, nil
			}
			w.started = true
			return js.Value{}, w.begin()
		}),
		"receive": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			b, ok := r.Bytes(call.Argument(0))
			if ok && len(b) > 0 && w.mc != nil && !w.destroyed && w.mc.feed(append([]byte(nil), b...)) {
				w.hold()
			}
			return js.Value{}, nil
		}),
		// renegotiate is SSL_renegotiate: a TLS 1.3 session has none. Go's TLS starts no renegotiation
		// of its own, so any other session refuses one as OpenSSL does under SSL_OP_NO_RENEGOTIATION.
		"renegotiate": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			if w.handshaken && w.state.Version == tls.VersionTLS13 {
				return js.Value{}, cryptoError(r, ossl.LibSSL, "wrong ssl version")
			}
			return js.Value{}, cryptoError(r, ossl.LibSSL, "no renegotiation")
		}),
		"setVerifyMode": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			w.mu.Lock()
			w.requestCert, w.rejectUnauthorized = call.Argument(0).ToBoolean(), call.Argument(1).ToBoolean()
			w.mu.Unlock()
			return js.Value{}, nil
		}),
		"setServername": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			w.mu.Lock()
			w.servername = call.Argument(0).String()
			w.mu.Unlock()
			return js.Value{}, nil
		}),
		"getServername": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			w.mu.Lock()
			name := w.servername
			w.mu.Unlock()
			if name == "" {
				return r.ToValue(false)
			}
			return r.ToValue(name)
		}),
		// setALPNProtocols(buffer): the protocols, each length-prefixed.
		"setALPNProtocols": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			b, _ := r.Bytes(call.Argument(0))
			var protos []string
			for len(b) > 0 {
				n := int(b[0])
				if 1+n > len(b) {
					break
				}
				protos = append(protos, string(b[1:1+n]))
				b = b[1+n:]
			}
			w.mu.Lock()
			w.alpn = protos
			w.mu.Unlock()
			return js.Value{}, nil
		}),
		"getALPNNegotiatedProtocol": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			if st, ok := stateOf(w); ok && st.NegotiatedProtocol != "" {
				return r.ToValue(st.NegotiatedProtocol)
			}
			return r.ToValue(false)
		}),
		"setSession": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			b, ok := r.Bytes(call.Argument(0))
			if !ok {
				return js.Value{}, nerrors.Throw(nerrors.NewNativeError(r, "TypeError", "ERR_INVALID_ARG_TYPE", "The \"session\" argument must be a buffer"))
			}
			cs, err := decodeSession(b)
			if err != nil {
				return js.Value{}, nil // a session OpenSSL cannot decode is ignored too
			}
			w.mu.Lock()
			w.session = cs
			w.offered = cs
			w.mu.Unlock()
			return js.Value{}, nil
		}),
		"getSession": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			w.mu.Lock()
			cs := w.session
			w.mu.Unlock()
			if cs != nil {
				if data, err := encodeSession(cs); err == nil {
					return buffer.WrapBytes(r, data)
				}
			}
			if !w.handshaken {
				return js.Value{}, nil
			}
			return buffer.WrapBytes(r, handshakeSession(w.state))
		}),
		"getTLSTicket": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			w.mu.Lock()
			cs := w.session
			w.mu.Unlock()
			if cs == nil {
				return js.Value{}, nil
			}
			ticket, _, err := cs.ResumptionState()
			if err != nil || len(ticket) == 0 {
				return js.Value{}, nil
			}
			return buffer.WrapBytes(r, append([]byte(nil), ticket...))
		}),
		"isSessionReused": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			st, _ := stateOf(w)
			return r.ToValue(st.DidResume)
		}),
		"verifyError": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			res := w.verify
			if !w.verified {
				res = errNoPeerCert
			}
			if res == verifyOK {
				return r.ToValue(nil)
			}
			e, err := r.NewError("Error", res.message())
			if err != nil {
				return js.Value{}, err
			}
			return e, e.Set("code", res.code)
		}),
		"getPeerCertificate": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			cert, chain := w.peerCerts()
			if cert != nil {
				chain = append([]*x509.Certificate{cert}, chain...)
			}
			return certobj.PeerObject(r, chain, w.sc.store.certs, call.Argument(0).ToBoolean())
		}),
		"getCertificate": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			if s := w.sc.current; s != nil && s.cert != nil {
				return certobj.Object(r, s.cert)
			}
			return js.Value{}, nil
		}),
		"getPeerX509Certificate": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			cert, chain := w.peerCerts()
			if cert == nil {
				if len(chain) == 0 {
					return js.Value{}, nil
				}
				cert, chain = chain[0], chain[1:]
			}
			w.peerChainGone = true
			return ncrypto.NewX509Handle(r, cert, chain)
		}),
		"getX509Certificate": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			if s := w.sc.current; s != nil && s.cert != nil {
				return ncrypto.NewX509Handle(r, s.cert, nil)
			}
			return js.Value{}, nil
		}),
		"getCipher": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			st, ok := stateOf(w)
			if !ok {
				return js.Value{}, nil
			}
			return r.ToValue(struct {
				Name         string `js:"name"`
				StandardName string `js:"standardName"`
				Version      string `js:"version"`
			}{cipherName(st.CipherSuite), tls.CipherSuiteName(st.CipherSuite), cipherVersion(st.CipherSuite)})
		}),
		"getProtocol": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			st, ok := stateOf(w)
			if !ok {
				// OpenSSL's SSL starts at TLS 1.3 whatever its context allows, and says so until a handshake.
				return r.ToValue("TLSv1.3")
			}
			return r.ToValue(protocolNames[st.Version])
		}),
		"getEphemeralKeyInfo": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			st, ok := stateOf(w)
			if !ok || w.server {
				return r.NewObject()
			}
			c, known := curveSizes[st.CurveID]
			if !known {
				return r.NewObject()
			}
			return r.ToValue(struct {
				Type string `js:"type"`
				Name string `js:"name"`
				Size int    `js:"size"`
			}{"ECDH", c.name, c.size})
		}),
		"getSharedSigalgs": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			return r.NewArray()
		}),
		"exportKeyingMaterial": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			st, ok := stateOf(w)
			if !ok {
				return js.Value{}, nerrors.Throw(nerrors.NewNativeError(r, "Error", "ERR_TLS_INVALID_STATE", "TLS socket connection must be securely established"))
			}
			n, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			var ctxBytes []byte
			if b, ok := r.Bytes(call.Argument(2)); ok {
				ctxBytes = append([]byte(nil), b...)
			}
			km, err := st.ExportKeyingMaterial(call.Argument(1).String(), ctxBytes, int(n))
			if err != nil {
				return js.Value{}, nerrors.Throw(r.NewError("Error", "Key export failed"))
			}
			return buffer.WrapBytes(r, km)
		}),
		"enableSessionCallbacks": setFlag(func(w *tlsWrap) { w.sessionCb = true }),
		"enableKeylogCallback":   setFlag(func(w *tlsWrap) { w.keylog = true }),
		"enableCertCb":           setFlag(func(w *tlsWrap) { w.certCb = true }),
		"enableALPNCb":           setFlag(func(w *tlsWrap) { w.alpnCb = true }),
		"requestOCSP":            setFlag(func(w *tlsWrap) { w.ocspRequested = true }),
		"setOCSPResponse": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			b, _ := r.Bytes(call.Argument(0))
			w.mu.Lock()
			w.ocspResponse = append([]byte{}, b...)
			w.mu.Unlock()
			return js.Value{}, nil
		}),
		// certCbDone: the certificate callback's answer, this.sni_context when JS set one.
		"certCbDone": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			done := w.certCbWait
			w.certCbWait = nil
			if done == nil {
				return js.Value{}, nil
			}
			v, err := call.This.Get("sni_context")
			var ctx *secureContext
			if err == nil && !v.IsUndefined() {
				ctx, err = secureContextOf(r, v)
			}
			done <- ctx
			return js.Value{}, err
		}),
		"setKeyCert": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			sc, err := secureContextOf(r, call.Argument(0))
			if err != nil {
				return js.Value{}, err
			}
			w.sc = sc
			return js.Value{}, nil
		}),
		// writesIssuedByPrevListenerDone: the stream underneath writes in order, so writes the
		// previous owner left queued already go out before the session's.
		"writesIssuedByPrevListenerDone": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			return js.Value{}, nil
		}),
		"destroySSL": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			return js.Value{}, w.destroy()
		}),
		// setMaxSendFragment: Go's TLS sends records of its own sizing; only the protocol's
		// maximum is the size it already uses.
		"setMaxSendFragment": method(func(w *tlsWrap, call js.FunctionCall) (js.Value, error) {
			n, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			if n == 16384 {
				return r.ToValue(1)
			}
			return r.ToValue(0)
		}),
	}
	ncrypto.Guarded(r, fns, "renegotiate", "getCertificate", "getX509Certificate", "getPeerCertificate",
		"getPeerX509Certificate")
	// tls_wrap.cc's order: its methods, then StreamBase's.
	if err := goutil.SetFuncs(r, proto, fns, "certCbDone", "destroySSL", "enableCertCb", "enableALPNCb",
		"enableKeylogCallback", "enableSessionCallbacks", "getServername", "receive", "renegotiate", "requestOCSP",
		"setALPNProtocols", "setKeyCert", "setOCSPResponse", "setServername", "setSession", "setVerifyMode", "start",
		"writesIssuedByPrevListenerDone", "exportKeyingMaterial", "isSessionReused", "getALPNNegotiatedProtocol",
		"getCertificate", "getX509Certificate", "getCipher", "getEphemeralKeyInfo", "getPeerCertificate",
		"getPeerX509Certificate", "getProtocol", "getSession", "getSharedSigalgs", "getTLSTicket", "verifyError",
		"setMaxSendFragment"); err != nil {
		return js.Value{}, err
	}
	if err := streambase.AddStreamBaseMethods(r, proto); err != nil {
		return js.Value{}, err
	}
	if err := goutil.ConstructorLast(proto, ctor); err != nil {
		return js.Value{}, err
	}
	err = goutil.SetFunc(r, o, "wrap", func(call js.FunctionCall) (js.Value, error) {
		under, ok := streambase.BaseOf(r, call.Argument(0))
		if !ok {
			return js.Value{}, nerrors.Throw(r.NewError("TypeError", "wrap: not a stream handle"))
		}
		layer, ok := under.(streambase.Layer)
		if !ok {
			return js.Value{}, nerrors.Throw(r.NewError("TypeError", "wrap: this stream cannot carry a TLS session"))
		}
		sc, err := secureContextOf(r, call.Argument(1))
		if err != nil {
			return js.Value{}, err
		}
		loop := eventloop.Get(r)
		if loop == nil {
			return js.Value{}, nerrors.Throw(r.NewError("Error", "TLSWrap needs an event loop"))
		}
		w := &tlsWrap{
			Common: streambase.Common{Loop: loop, R: r},
			handle: loop.NewHandle(),
			under:  layer,
			server: call.Argument(2).ToBoolean(),
			sc:     sc,
			dead:   make(chan struct{}),
		}
		w.handle.Unref()
		obj, err := r.NewHostObject(proto, w)
		if err != nil {
			return js.Value{}, err
		}
		if w.Wrap, err = loop.NewAsyncWrap(obj, eventloop.Provider("TLSWRAP")); err != nil {
			return js.Value{}, err
		}
		w.Wrap.MakeWeak()
		w.mc = newMemConn(func(p []byte) {
			w.post(func() error { return w.queueOut(p) })
		})
		// A session waiting for the peer holds the loop no more: its hold goes until a feed.
		w.mc.onIdle = func() {
			w.post(func() error {
				w.release()
				return nil
			})
		}
		layer.Core().Listener = w.underRead
		if w.server {
			w.started = true
			if err := w.begin(); err != nil {
				return js.Value{}, err
			}
		}
		return obj, nil
	})
	if err != nil {
		return js.Value{}, err
	}
	if err := o.Set("HAVE_SSL_TRACE", 0); err != nil {
		return js.Value{}, err
	}
	return o, o.Set("TLSWrap", ctor)
}

// cryptoExtend adds internalBinding('crypto')'s TLS part (src/crypto/crypto_context.cc): the
// SecureContext class and the root certificates and ciphers node's tls module reads.
func cryptoExtend(r *js.Runtime, o js.Value) error {
	sc, err := secureContextClass(r)
	if err != nil {
		return err
	}
	fns := map[string]js.Func{
		"getBundledRootCertificates": func(js.FunctionCall) (js.Value, error) {
			pems, _ := bundledRoots()
			return r.ToValue(pems)
		},
		"getExtraCACertificates": func(js.FunctionCall) (js.Value, error) {
			var pems []string
			for _, c := range extraCACerts(r) {
				pems = append(pems, pemOf(c))
			}
			return r.ToValue(append([]string{}, pems...))
		},
		// getSystemCACertificates: the host's trust store (hostos.TrustStore); none when the host
		// gives none.
		"getSystemCACertificates": func(js.FunctionCall) (js.Value, error) {
			return r.ToValue(systemCAs(r))
		},
		"getSSLCiphers": func(js.FunctionCall) (js.Value, error) {
			if providers(r).Props.FIPS() {
				o, err := ncrypto.OpenSSLErrorPeeked(r, []ossl.Raised{{Lib: ossl.LibSSL, Reason: "library has no ciphers"}})
				if err != nil {
					return js.Value{}, err
				}
				return js.Value{}, r.Throw(o)
			}
			return r.ToValue(sslCiphers())
		},
	}
	ncrypto.Guarded(r, fns, "getSSLCiphers", "getSystemCACertificates", "getExtraCACertificates")
	// node_crypto's order.
	if err := goutil.SetFunc(r, o, "getSSLCiphers", fns["getSSLCiphers"]); err != nil {
		return err
	}
	delete(fns, "getSSLCiphers")
	if err := o.Set("SecureContext", sc); err != nil {
		return err
	}
	return goutil.SetFuncs(r, o, fns, "getBundledRootCertificates", "getSystemCACertificates", "getExtraCACertificates")
}

// providers are what node's OpenSSL answers a fetch from: the legacy provider when
// --openssl-legacy-provider loads it, under the process's default properties, which setFips sets.
func providers(r *js.Runtime) ossl.Providers {
	props := builtin.ProcessData(r, ossl.PropertiesKey{}, ossl.NewProperties).(*ossl.Properties)
	return ossl.Providers{Legacy: builtin.OptionBool(r, "--openssl-legacy-provider"), Props: props}
}
