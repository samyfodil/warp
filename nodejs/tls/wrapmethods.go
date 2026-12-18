package tls

import (
	"math"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// TLSSocket.prototype's methods from _init on.

// initJS is _init(socket, wrap), the constructor's guts: the handle's callbacks for the socket's
// side, its verify mode, SNI, ALPN and PSK, the handshake timer, and the stream underneath's events.
func (l *tlsLib) initJS(c js.FunctionCall) (js.Value, error) {
	r, ws, this := l.r, l.ws, c.This
	socket, wrap := c.Argument(0), c.Argument(1)
	const name = "TLSSocket._init"
	return js.Value{}, ws.f.Method(name, 809, 19, this, js.Value{}, func() error {
		options, err := l.get(this, "_tlsOptions")
		if err != nil {
			return err
		}
		ssl, err := l.handleOf(this)
		if err != nil {
			return err
		}
		server, err := l.get(options, "server")
		if err != nil {
			return err
		}
		if err := l.set(this, "server", server); err != nil {
			return err
		}
		opt := func(key string) (js.Value, error) { return l.get(options, key) }
		isServerV, err := opt("isServer")
		if err != nil {
			return err
		}
		if err := l.debugLog(func() ([]js.Value, error) {
			return []js.Value{l.key("%s _init"), l.sideOf(isServerV), l.key("handle?"), l.truthy(ssl)}, nil
		}); err != nil {
			return err
		}
		reqV, err := opt("requestCert")
		if err != nil {
			return err
		}
		requestCert := reqV.ToBoolean()
		if !requestCert {
			if isServerV, err = opt("isServer"); err != nil {
				return err
			}
			requestCert = !isServerV.ToBoolean()
		}
		rejV, err := opt("rejectUnauthorized")
		if err != nil {
			return err
		}
		reject := rejV.ToBoolean()
		if err := l.set(this, "_requestCert", r.Bool(requestCert)); err != nil {
			return err
		}
		if err := l.set(this, "_rejectUnauthorized", r.Bool(reject)); err != nil {
			return err
		}
		if requestCert || reject {
			if _, err := l.callOn(name, 826, 9, ssl, "setVerifyMode", "ssl.setVerifyMode", r.Bool(requestCert), r.Bool(reject)); err != nil {
				return err
			}
		}
		if err := l.set(ssl, "onkeylog", ws.onkeylog); err != nil {
			return err
		}
		if err := l.listenOnce(this, name, 831, 12, 832, 10, "newListener", ws.keylogNewListener); err != nil {
			return err
		}
		if isServerV, err = opt("isServer"); err != nil {
			return err
		}
		if isServerV.ToBoolean() {
			if err := l.initServerSide(this, ssl, options); err != nil {
				return err
			}
		} else if err := l.initClientSide(this, ssl, options); err != nil {
			return err
		}
		if !ws.tlsKeylog.IsUndefined() && ws.tlsKeylog.ToBoolean() {
			if err := l.initKeylog(this); err != nil {
				return err
			}
		}
		if err := l.set(ssl, "onerror", ws.onerror); err != nil {
			return err
		}
		if err := l.initSNI(this, ssl, options); err != nil {
			return err
		}
		protocols, err := opt("ALPNProtocols")
		if err != nil {
			return err
		}
		if protocols.ToBoolean() {
			if protocols, err = opt("ALPNProtocols"); err != nil {
				return err
			}
			if _, err := l.callOn(name, 911, 9, ssl, "setALPNProtocols", "ssl.setALPNProtocols", protocols); err != nil {
				return err
			}
		}
		if err := l.initPSK(this, ssl, options); err != nil {
			return err
		}
		connectOptions, err := l.sym(this, ws.connectOptions)
		if err != nil {
			return err
		}
		if isServerV, err = opt("isServer"); err != nil {
			return err
		}
		if !isServerV.ToBoolean() && connectOptions.ToBoolean() {
			servername, err := l.get(connectOptions, "servername")
			if err != nil {
				return err
			}
			if servername.ToBoolean() {
				if servername, err = l.get(connectOptions, "servername"); err != nil {
					return err
				}
				if _, err := l.callOn(name, 933, 12, this, "setServername", "this.setServername", servername); err != nil {
					return err
				}
			}
		}
		timeout, err := opt("handshakeTimeout")
		if err != nil {
			return err
		}
		if positive, err := less(l.num(0), timeout); err != nil {
			return err
		} else if positive {
			if timeout, err = opt("handshakeTimeout"); err != nil {
				return err
			}
			onTimeout, err := l.get(this, "_handleTimeout")
			if err != nil {
				return err
			}
			if _, err := l.callOn(name, 938, 10, this, "setTimeout", "this.setTimeout", timeout, onTimeout); err != nil {
				return err
			}
		}
		netSocket, err := l.get(ws.net, "Socket")
		if err != nil {
			return err
		}
		isSocket, err := r.InstanceOf(socket, netSocket)
		if err != nil {
			return err
		}
		if isSocket {
			if err := l.set(this, "_parent", socket); err != nil {
				return err
			}
			connecting, err := l.get(socket, "connecting")
			if err != nil {
				return err
			}
			if !connecting.ToBoolean() {
				h, err := l.handleOf(socket)
				if err != nil {
					return err
				}
				connecting = r.Bool(!h.ToBoolean())
			}
			if err := l.set(this, "connecting", connecting); err != nil {
				return err
			}
			connected, err := l.closure(&ws.parentConnectT, "", 0, l.parentConnected, this)
			if err != nil {
				return err
			}
			if _, err := l.callOn(name, 945, 12, socket, "once", "socket.once", l.key("connect"), connected); err != nil {
				return err
			}
		}
		if wrap.ToBoolean() {
			onError, err := l.closure(&ws.wrapErrorT, "", 1, l.wrapErrored, this)
			if err != nil {
				return err
			}
			_, err = l.callOn(name, 953, 10, wrap, "on", "wrap.on", l.key("error"), onError)
			return err
		}
		ws.f.At(name, 955, 5)
		if err := l.assertOK(!socket.ToBoolean(), js.Value{}); err != nil {
			return err
		}
		return l.set(this, "connecting", r.Bool(true))
	})
}

// sideOf is `isServer ? 'server' : 'client'`.
func (l *tlsLib) sideOf(isServer js.Value) js.Value {
	if isServer.ToBoolean() {
		return l.key("server")
	}
	return l.key("client")
}

// listenOnce is `if (this.listenerCount(event, fn) === 0) this.on(event, fn);` of the function
// name, the count at line:col and the on at onLine:onCol.
func (l *tlsLib) listenOnce(this js.Value, name string, line, col, onLine, onCol int, event string, fn js.Value) error {
	count, err := l.callOn(name, line, col, this, "listenerCount", "this.listenerCount", l.key(event), fn)
	if err != nil || !count.StrictEquals(l.num(0)) {
		return err
	}
	_, err = l.callOn(name, onLine, onCol, this, "on", "this.on", l.key(event), fn)
	return err
}

// initServerSide is _init's server branch: the handshake callbacks, the ALPN callback, and the
// session and OCSP callbacks the server's listeners ask for.
func (l *tlsLib) initServerSide(this, ssl, options js.Value) error {
	r, ws := l.r, l.ws
	const name = "TLSSocket._init"
	for _, p := range []struct {
		key string
		v   js.Value
	}{
		{"onhandshakestart", ws.onhandshakestart}, {"onhandshakedone", ws.onhandshakedone},
		{"onclienthello", ws.loadSession}, {"oncertcb", ws.loadSNI}, {"onnewsession", ws.onnewsession},
		{"lastHandshakeTime", l.num(0)}, {"handshakes", l.num(0)},
	} {
		if err := l.set(ssl, p.key, p.v); err != nil {
			return err
		}
	}
	cb, err := l.get(options, "ALPNCallback")
	if err != nil {
		return err
	}
	if cb.ToBoolean() {
		if cb, err = l.get(options, "ALPNCallback"); err != nil {
			return err
		}
		ws.f.At(name, 845, 7)
		if err := nerrors.ValidateFunction(r, cb, "options.ALPNCallback"); err != nil {
			return err
		}
		if cb, err = l.get(options, "ALPNCallback"); err != nil {
			return err
		}
		if err := l.setSym(this, ws.alpnCallback, cb); err != nil {
			return err
		}
		if err := l.set(ssl, "ALPNCallback", ws.callALPN); err != nil {
			return err
		}
		if _, err := l.callOn(name, 848, 11, ssl, "enableALPNCb", "ssl.enableALPNCb"); err != nil {
			return err
		}
	}
	server, err := l.get(this, "server")
	if err != nil || !server.ToBoolean() {
		return err
	}
	listening := func(line int, event string) (bool, error) {
		server, err := l.get(this, "server")
		if err != nil {
			return false, err
		}
		n, err := l.callOn(name, line, 23, server, "listenerCount", "this.server.listenerCount", l.key(event))
		if err != nil {
			return false, err
		}
		return less(l.num(0), n)
	}
	sessions, err := listening(852, "resumeSession")
	if err != nil {
		return err
	}
	if !sessions {
		if sessions, err = listening(853, "newSession"); err != nil {
			return err
		}
	}
	if sessions {
		if _, err := l.callOn(name, 855, 13, ssl, "enableSessionCallbacks", "ssl.enableSessionCallbacks"); err != nil {
			return err
		}
	}
	ocsp, err := listening(857, "OCSPRequest")
	if err != nil || !ocsp {
		return err
	}
	_, err = l.callOn(name, 858, 13, ssl, "enableCertCb", "ssl.enableCertCb")
	return err
}

// initClientSide is _init's client branch: the handshake's end finishes the socket's setup, a
// session to resume is loaded, and session listeners get the handle's new sessions.
func (l *tlsLib) initClientSide(this, ssl, options js.Value) error {
	ws := l.ws
	const name = "TLSSocket._init"
	if err := l.set(ssl, "onhandshakestart", ws.noop); err != nil {
		return err
	}
	done, err := l.closure(&ws.handshakeDoneT, "", 0, l.clientHandshakeDone, this)
	if err != nil {
		return err
	}
	if err := l.set(ssl, "onhandshakedone", done); err != nil {
		return err
	}
	if err := l.set(ssl, "onocspresponse", ws.onocspresponse); err != nil {
		return err
	}
	session, err := l.get(options, "session")
	if err != nil {
		return err
	}
	if session.ToBoolean() {
		if session, err = l.get(options, "session"); err != nil {
			return err
		}
		if _, err := l.callOn(name, 869, 11, ssl, "setSession", "ssl.setSession", session); err != nil {
			return err
		}
	}
	if err := l.set(ssl, "onnewsession", ws.onnewsessionclient); err != nil {
		return err
	}
	return l.listenOnce(this, name, 874, 14, 875, 12, "newListener", ws.newListener)
}

// clientHandshakeDone is the client's ssl.onhandshakedone: the socket finishes its setup.
func (l *tlsLib) clientHandshakeDone(c js.FunctionCall) (js.Value, error) {
	this := c.Data
	return js.Value{}, l.ws.f.Method("ssl.onhandshakedone", 863, 7, c.This, js.Value{}, func() error {
		if err := l.debugLog(l.msg("client onhandshakedone")); err != nil {
			return err
		}
		_, err := l.callOn("ssl.onhandshakedone", 864, 12, this, "_finishInit", "this._finishInit")
		return err
	})
}

// initKeylog is _init's --tls-keylog: each keylog line is appended to the file.
func (l *tlsLib) initKeylog(this js.Value) error {
	ws := l.ws
	const name = "TLSSocket._init"
	if !ws.keylogWarned {
		ws.keylogWarned = true
		file, err := ws.tlsKeylog.ToString()
		if err != nil {
			return err
		}
		if _, err := l.callOn(name, 882, 15, l.process, "emitWarning", "process.emitWarning",
			l.str("Using --tls-keylog makes TLS connections insecure by writing secret key material to file "+file)); err != nil {
			return err
		}
	}
	line, err := l.closure(&ws.keylogLineT, "", 1, l.keylogLine, l.emptyObject)
	if err != nil {
		return err
	}
	_, err = l.callOn(name, 885, 10, this, "on", "this.on", l.key("keylog"), line)
	return err
}

// keylogLine is --tls-keylog's 'keylog' listener: (line) => appendFile(tlsKeylog, line, ...).
func (l *tlsLib) keylogLine(c js.FunctionCall) (js.Value, error) {
	ws := l.ws
	return js.Value{}, ws.f.Method("", 886, 7, c.This, js.Value{}, func() error {
		opts, err := l.r.NewObject()
		if err != nil {
			return err
		}
		if err := opts.DefineDataProperty("mode", l.num(0o600), true, true, true); err != nil {
			return err
		}
		done, err := l.closure(&ws.appendDoneT, "", 1, l.keylogAppended, l.emptyObject)
		if err != nil {
			return err
		}
		_, err = l.r.Call(ws.appendFile, js.Value{}, ws.tlsKeylog, c.Argument(0), opts, done)
		return err
	})
}

// keylogAppended is appendFile's callback: the first failure is a warning.
func (l *tlsLib) keylogAppended(c js.FunctionCall) (js.Value, error) {
	ws, errArg := l.ws, c.Argument(0)
	if !errArg.ToBoolean() || ws.keylogErrorWarned {
		return js.Value{}, nil
	}
	return js.Value{}, ws.f.In("", 888, 11, func() error {
		ws.keylogErrorWarned = true
		e, err := errArg.ToString()
		if err != nil {
			return err
		}
		_, err = l.callOn("", 889, 19, l.process, "emitWarning", "process.emitWarning",
			l.str("Failed to write TLS keylog (this warning will not be repeated): "+e))
		return err
	})
}

// initSNI is _init's SNI: a server whose SNICallback is its own, or the default one with contexts
// to match, picks the context in the certificate callback.
func (l *tlsLib) initSNI(this, ssl, options js.Value) error {
	ws := l.ws
	isServer, err := l.get(options, "isServer")
	if err != nil || !isServer.ToBoolean() {
		return err
	}
	cb, err := l.get(options, "SNICallback")
	if err != nil || !cb.ToBoolean() {
		return err
	}
	use := !cb.StrictEquals(ws.defaultSNI)
	if !use {
		server, err := l.get(options, "server")
		if err != nil {
			return err
		}
		if server.ToBoolean() {
			contexts, err := l.get(server, "_contexts")
			if err != nil {
				return err
			}
			n, err := l.get(contexts, "length")
			if err != nil {
				return err
			}
			use = n.ToBoolean()
		}
	}
	if !use {
		return nil
	}
	if cb, err = l.get(options, "SNICallback"); err != nil {
		return err
	}
	ws.f.At("_init", 905, 5)
	if err := nerrors.ValidateFunction(l.r, cb, "options.SNICallback"); err != nil {
		return err
	}
	if cb, err = l.get(options, "SNICallback"); err != nil {
		return err
	}
	if err := l.set(this, "_SNICallback", cb); err != nil {
		return err
	}
	_, err = l.callOn("_init", 907, 9, ssl, "enableCertCb", "ssl.enableCertCb")
	return err
}

// initPSK is _init's PSK: the socket's pskCallback answers the handle's PSK exchange, where the
// handle has one.
func (l *tlsLib) initPSK(this, ssl, options js.Value) error {
	r, ws := l.r, l.ws
	const name = "TLSSocket._init"
	cb, err := l.get(options, "pskCallback")
	if err != nil || !cb.ToBoolean() {
		return err
	}
	enable, err := l.get(ssl, "enablePskCallback")
	if err != nil || !enable.ToBoolean() {
		return err
	}
	if cb, err = l.get(options, "pskCallback"); err != nil {
		return err
	}
	ws.f.At(name, 914, 5)
	if err := nerrors.ValidateFunction(r, cb, "pskCallback"); err != nil {
		return err
	}
	isServer, err := l.get(options, "isServer")
	if err != nil {
		return err
	}
	exchange := ws.onPskClient
	if isServer.ToBoolean() {
		exchange = ws.onPskServer
	}
	if err := l.setSym(ssl, ws.onPskSymbol, exchange); err != nil {
		return err
	}
	if cb, err = l.get(options, "pskCallback"); err != nil {
		return err
	}
	if err := l.setSym(this, ws.pskCallback, cb); err != nil {
		return err
	}
	if _, err := l.callOn(name, 920, 9, ssl, "enablePskCallback", "ssl.enablePskCallback"); err != nil {
		return err
	}
	hint, err := l.get(options, "pskIdentityHint")
	if err != nil || !hint.ToBoolean() {
		return err
	}
	if hint, err = l.get(options, "pskIdentityHint"); err != nil {
		return err
	}
	ws.f.At(name, 923, 7)
	if err := nerrors.ValidateString(r, hint, "options.pskIdentityHint"); err != nil {
		return err
	}
	if hint, err = l.get(options, "pskIdentityHint"); err != nil {
		return err
	}
	_, err = l.callOn(name, 924, 11, ssl, "setPskIdentityHint", "ssl.setPskIdentityHint", hint)
	return err
}

// parentConnected is _init's 'connect' listener on the socket underneath: the TLS socket connects.
func (l *tlsLib) parentConnected(c js.FunctionCall) (js.Value, error) {
	this := c.Data
	return js.Value{}, l.ws.f.Method("", 946, 7, c.This, js.Value{}, func() error {
		if err := l.set(this, "connecting", l.r.Bool(false)); err != nil {
			return err
		}
		_, err := l.callOn("", 947, 12, this, "emit", "this.emit", l.key("connect"))
		return err
	})
}

// wrapErrored is _init's (err) => this._emitTLSError(err) on the stream underneath.
func (l *tlsLib) wrapErrored(c js.FunctionCall) (out js.Value, err error) {
	this := c.Data
	return out, l.ws.f.Method("", 953, 36, c.This, js.Value{}, func() error {
		out, err = l.invoke(this, "_emitTLSError", "this._emitTLSError", c.Argument(0))
		return err
	})
}

// renegotiateJS is renegotiate(options, callback): the verify mode options asks for, then a new
// handshake, whose 'secure' calls callback.
func (l *tlsLib) renegotiateJS(c js.FunctionCall) (out js.Value, err error) {
	r, ws, this := l.r, l.ws, c.This
	options, callback := c.Argument(0), c.Argument(1)
	const name = "TLSSocket.renegotiate"
	return out, ws.f.Method(name, 961, 3, this, js.Value{}, func() error {
		if err := nerrors.ValidateObject(r, options, "options", 0); err != nil {
			return err
		}
		if !callback.IsUndefined() {
			ws.f.At(name, 963, 5)
			if err := nerrors.ValidateFunction(r, callback, "callback"); err != nil {
				return err
			}
		}
		isServer, err := l.optionOf(this, "isServer")
		if err != nil {
			return err
		}
		destroyed, err := l.get(this, "destroyed")
		if err != nil {
			return err
		}
		if err := l.debugLog(func() ([]js.Value, error) {
			return []js.Value{l.key("%s renegotiate()"), l.sideOf(isServer), l.key("destroyed?"), destroyed}, nil
		}); err != nil {
			return err
		}
		if destroyed, err = l.get(this, "destroyed"); err != nil || destroyed.ToBoolean() {
			return err
		}
		// flag is !!o[key], or keep when o[key] is undefined and keep is not nil.
		flag := func(o js.Value, key string, keep *bool) (bool, error) {
			v, err := l.get(o, key)
			if err != nil || keep == nil {
				return v.ToBoolean(), err
			}
			if v.IsUndefined() {
				return *keep, nil
			}
			v, err = l.get(o, key)
			return v.ToBoolean(), err
		}
		requestCert, err := flag(this, "_requestCert", nil)
		if err != nil {
			return err
		}
		reject, err := flag(this, "_rejectUnauthorized", nil)
		if err != nil {
			return err
		}
		if requestCert, err = flag(options, "requestCert", &requestCert); err != nil {
			return err
		}
		if reject, err = flag(options, "rejectUnauthorized", &reject); err != nil {
			return err
		}
		cur, err := l.get(this, "_requestCert")
		if err != nil {
			return err
		}
		changed := !r.Bool(requestCert).StrictEquals(cur)
		if !changed {
			if cur, err = l.get(this, "_rejectUnauthorized"); err != nil {
				return err
			}
			changed = !r.Bool(reject).StrictEquals(cur)
		}
		if changed {
			if _, err := l.handleCall(this, name, 984, 18, "setVerifyMode", r.Bool(requestCert), r.Bool(reject)); err != nil {
				return err
			}
			if err := l.set(this, "_requestCert", r.Bool(requestCert)); err != nil {
				return err
			}
			if err := l.set(this, "_rejectUnauthorized", r.Bool(reject)); err != nil {
				return err
			}
		}
		if _, err := l.callOn(name, 989, 8, this, "write", "this.write", l.key("")); err != nil {
			return err
		}
		if _, err := l.handleCall(this, name, 992, 18, "renegotiate"); err != nil {
			e, ok := goutil.Thrown(err)
			if !ok {
				return err
			}
			if callback.ToBoolean() {
				if _, err := l.callOn(name, 995, 15, l.process, "nextTick", "process.nextTick", callback, e); err != nil {
					return err
				}
			}
			out = r.Bool(false)
			return nil
		}
		if _, err := l.callOn(name, 1001, 8, this, "write", "this.write", l.key("")); err != nil {
			return err
		}
		if callback.ToBoolean() {
			secure, err := l.closure(&ws.renegotiatedT, "", 0, l.renegotiated, callback)
			if err != nil {
				return err
			}
			if _, err := l.callOn(name, 1004, 10, this, "once", "this.once", l.key("secure"), secure); err != nil {
				return err
			}
		}
		out = r.Bool(true)
		return nil
	})
}

// renegotiated is renegotiate's () => callback(null).
func (l *tlsLib) renegotiated(c js.FunctionCall) (out js.Value, err error) {
	callback := c.Data
	return out, l.ws.f.Method("", 1004, 31, c.This, js.Value{}, func() error {
		out, err = l.call(callback, js.Value{}, "callback", l.null)
		return err
	})
}

// exportKeyingMaterialJS is exportKeyingMaterial(length, label, context) of an established session.
func (l *tlsLib) exportKeyingMaterialJS(c js.FunctionCall) (out js.Value, err error) {
	r, ws, this := l.r, l.ws, c.This
	length, label, context := c.Argument(0), c.Argument(1), c.Argument(2)
	const name = "TLSSocket.exportKeyingMaterial"
	return out, ws.f.Method(name, 1011, 3, this, js.Value{}, func() error {
		if err := nerrors.ValidateUint32(r, length, "length", true); err != nil {
			return err
		}
		ws.f.At(name, 1012, 3)
		if err := nerrors.ValidateString(r, label, "label"); err != nil {
			return err
		}
		if !context.IsUndefined() {
			ws.f.At(name, 1014, 5)
			if err := nerrors.ValidateBuffer(r, context, "context"); err != nil {
				return err
			}
		}
		established, err := l.get(this, "_secureEstablished")
		if err != nil {
			return err
		}
		if !established.ToBoolean() {
			ws.f.At(name, 1017, 11)
			return l.throwNew("ERR_TLS_INVALID_STATE")
		}
		out, err = l.handleCall(this, name, 1019, 23, "exportKeyingMaterial", length, label, context)
		return err
	})
}

// setMaxSendFragmentJS is setMaxSendFragment(size): whether the handle took it.
func (l *tlsLib) setMaxSendFragmentJS(c js.FunctionCall) (out js.Value, err error) {
	this, size := c.This, c.Argument(0)
	const name = "setMaxSendFragment"
	return out, l.ws.f.Method(name, 1023, 3, this, js.Value{}, func() error {
		if err := nerrors.ValidateInt32(l.r, size, "size", math.MinInt32, math.MaxInt32); err != nil {
			return err
		}
		v, err := l.handleCall(this, name, 1024, 23, "setMaxSendFragment", size)
		out = l.r.Bool(v.StrictEquals(l.num(1)))
		return err
	})
}

// handleTimeoutJS is _handleTimeout(), the handshake timer's: ERR_TLS_HANDSHAKE_TIMEOUT.
func (l *tlsLib) handleTimeoutJS(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, l.ws.f.Method("TLSSocket._handleTimeout", 1028, 22, c.This, js.Value{}, func() error {
		return l.emitTLSErrorOf(c.This, "TLSSocket._handleTimeout", 1028, 22, 8, "ERR_TLS_HANDSHAKE_TIMEOUT")
	})
}

// emitTLSErrorJS is _emitTLSError(err): 'error' when _tlsError gives it back.
func (l *tlsLib) emitTLSErrorJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	const name = "TLSSocket._emitTLSError"
	return js.Value{}, l.ws.f.Method(name, 1032, 18, this, js.Value{}, func() error {
		e, err := l.invoke(this, "_tlsError", "this._tlsError", c.Argument(0))
		if err != nil || !e.ToBoolean() {
			return err
		}
		_, err = l.callOn(name, 1034, 10, this, "emit", "this.emit", l.key("error"), e)
		return err
	})
}

// tlsErrorJS is _tlsError(err): '_tlsError', and err itself once the socket released control.
func (l *tlsLib) tlsErrorJS(c js.FunctionCall) (out js.Value, err error) {
	this, e := c.This, c.Argument(0)
	return out, l.ws.f.Method("TLSSocket._tlsError", 1038, 8, this, js.Value{}, func() error {
		if _, err := l.invoke(this, "emit", "this.emit", l.key("_tlsError"), e); err != nil {
			return err
		}
		released, err := l.get(this, "_controlReleased")
		out = l.null
		if released.ToBoolean() {
			out = e
		}
		return err
	})
}

// releaseControlJS is _releaseControl(): errors become the socket's own, once.
func (l *tlsLib) releaseControlJS(c js.FunctionCall) (out js.Value, err error) {
	this := c.This
	return out, l.ws.f.Method("TLSSocket._releaseControl", 1045, 3, this, js.Value{}, func() error {
		released, err := l.get(this, "_controlReleased")
		if err != nil {
			return err
		}
		if released.ToBoolean() {
			out = l.r.Bool(false)
			return nil
		}
		if err := l.set(this, "_controlReleased", l.r.Bool(true)); err != nil {
			return err
		}
		tlsError, err := l.get(this, "_tlsError")
		if err != nil {
			return err
		}
		if _, err := l.callOn("_releaseControl", 1048, 8, this, "removeListener", "this.removeListener", l.key("error"), tlsError); err != nil {
			return err
		}
		out = l.r.Bool(true)
		return nil
	})
}

// finishInitJS is _finishInit(), the handshake done: the ALPN protocol and servername are known,
// the handshake timer stops, and 'secure'.
func (l *tlsLib) finishInitJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	const name = "TLSSocket._finishInit"
	return js.Value{}, l.ws.f.Method(name, 1060, 3, this, js.Value{}, func() error {
		h, err := l.handleOf(this)
		if err != nil || !h.ToBoolean() {
			return err
		}
		alpn, err := l.handleCall(this, name, 1063, 36, "getALPNNegotiatedProtocol")
		if err != nil {
			return err
		}
		if err := l.set(this, "alpnProtocol", alpn); err != nil {
			return err
		}
		servername, err := l.get(this, "servername")
		if err != nil {
			return err
		}
		if servername.IsNull() {
			if servername, err = l.handleCall(this, name, 1066, 36, "getServername"); err != nil {
				return err
			}
			if err := l.set(this, "servername", servername); err != nil {
				return err
			}
		}
		if err := l.debugLog(func() ([]js.Value, error) {
			isServer, err := l.optionOf(this, "isServer")
			if err != nil {
				return nil, err
			}
			h, err := l.handleOf(this)
			if err != nil {
				return nil, err
			}
			alpn, err := l.get(this, "alpnProtocol")
			if err != nil {
				return nil, err
			}
			servername, err := l.get(this, "servername")
			return []js.Value{l.key("%s _finishInit"), l.sideOf(isServer), l.key("handle?"), l.truthy(h),
				l.key("alpn"), alpn, l.key("servername"), servername}, err
		}); err != nil {
			return err
		}
		if err := l.set(this, "_secureEstablished", l.r.Bool(true)); err != nil {
			return err
		}
		timeout, err := l.optionOf(this, "handshakeTimeout")
		if err != nil {
			return err
		}
		if positive, err := less(l.num(0), timeout); err != nil {
			return err
		} else if positive {
			onTimeout, err := l.get(this, "_handleTimeout")
			if err != nil {
				return err
			}
			if _, err := l.callOn(name, 1077, 10, this, "setTimeout", "this.setTimeout", l.num(0), onTimeout); err != nil {
				return err
			}
		}
		_, err = l.callOn(name, 1078, 8, this, "emit", "this.emit", l.key("secure"))
		return err
	})
}

// startJS is _start(): the handshake begins once connected, asking for OCSP when told to.
func (l *tlsLib) startJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	const name = "TLSSocket._start"
	return js.Value{}, l.ws.f.Method(name, 1082, 3, this, js.Value{}, func() error {
		if err := l.debugLog(func() ([]js.Value, error) {
			isServer, err := l.optionOf(this, "isServer")
			if err != nil {
				return nil, err
			}
			h, err := l.handleOf(this)
			if err != nil {
				return nil, err
			}
			connecting, err := l.get(this, "connecting")
			if err != nil {
				return nil, err
			}
			ocsp, err := l.optionOf(this, "requestOCSP")
			return []js.Value{l.key("%s _start"), l.sideOf(isServer), l.key("handle?"), l.truthy(h),
				l.key("connecting?"), connecting, l.key("requestOCSP?"), l.truthy(ocsp)}, err
		}); err != nil {
			return err
		}
		connecting, err := l.get(this, "connecting")
		if err != nil {
			return err
		}
		if connecting.ToBoolean() {
			start, err := l.get(this, "_start")
			if err != nil {
				return err
			}
			_, err = l.callOn(name, 1089, 10, this, "once", "this.once", l.key("connect"), start)
			return err
		}
		h, err := l.handleOf(this)
		if err != nil || !h.ToBoolean() {
			return err
		}
		ocsp, err := l.optionOf(this, "requestOCSP")
		if err != nil {
			return err
		}
		if ocsp.ToBoolean() {
			if _, err := l.handleCall(this, name, 1098, 18, "requestOCSP"); err != nil {
				return err
			}
		}
		_, err = l.handleCall(this, name, 1099, 16, "start")
		return err
	})
}

// setServernameJS is setServername(name), a client's SNI.
func (l *tlsLib) setServernameJS(c js.FunctionCall) (js.Value, error) {
	this, servername := c.This, c.Argument(0)
	const name = "TLSSocket.setServername"
	return js.Value{}, l.ws.f.Method(name, 1103, 3, this, js.Value{}, func() error {
		if err := nerrors.ValidateString(l.r, servername, "name"); err != nil {
			return err
		}
		isServer, err := l.optionOf(this, "isServer")
		if err != nil {
			return err
		}
		if isServer.ToBoolean() {
			l.ws.f.At(name, 1106, 11)
			return l.throwNew("ERR_TLS_SNI_FROM_SERVER")
		}
		_, err = l.handleCall(this, name, 1109, 16, "setServername", servername)
		return err
	})
}

// setSessionJS is setSession(session), a session to resume: a string is latin1 bytes.
func (l *tlsLib) setSessionJS(c js.FunctionCall) (js.Value, error) {
	this, session := c.This, c.Argument(0)
	const name = "TLSSocket.setSession"
	return js.Value{}, l.ws.f.Method(name, 1114, 22, this, js.Value{}, func() error {
		if session.IsString() {
			var err error
			if session, err = l.invoke(l.buffer, "from", "Buffer.from", session, l.key("latin1")); err != nil {
				return err
			}
		}
		_, err := l.handleCall(this, name, 1115, 16, "setSession", session)
		return err
	})
}

// peerCertificateOf is `common.translatePeerCertificate(this._handle.method(...args)) || {}`, or
// null without a handle, the calls on line and the next of the function name.
func (l *tlsLib) peerCertificateOf(c js.FunctionCall, name string, line int, method string, args ...js.Value) (out js.Value, err error) {
	this := c.This
	return out, l.ws.f.Method(name, line-1, 7, this, js.Value{}, func() error {
		h, err := l.handleOf(this)
		if err != nil {
			return err
		}
		if !h.ToBoolean() {
			out = l.null
			return nil
		}
		translate, err := l.get(l.ws.common, "translatePeerCertificate")
		if err != nil {
			return err
		}
		cert, err := l.handleCall(this, name, line+1, 20, method, args...)
		if err != nil {
			return err
		}
		l.ws.f.At(name, line, 19)
		if out, err = l.call(translate, l.ws.common, "common.translatePeerCertificate", cert); err != nil {
			return err
		}
		if !out.ToBoolean() {
			out, err = l.r.NewObject()
		}
		return err
	})
}

// getPeerCertificateJS is getPeerCertificate(detailed), the peer's certificate as node shows one.
func (l *tlsLib) getPeerCertificateJS(c js.FunctionCall) (js.Value, error) {
	return l.peerCertificateOf(c, "getPeerCertificate", 1120, "getPeerCertificate", c.Argument(0))
}

// getCertificateJS is getCertificate(), the local certificate, shown as a peer's is.
func (l *tlsLib) getCertificateJS(c js.FunctionCall) (js.Value, error) {
	return l.peerCertificateOf(c, "getCertificate", 1130, "getCertificate")
}

// x509Of is `const cert = this._handle?.method(); return cert ? new InternalX509Certificate(cert)
// : undefined;`, the calls on line and the next.
func (l *tlsLib) x509Of(c js.FunctionCall, name string, line int, method string) (out js.Value, err error) {
	this := c.This
	return out, l.ws.f.Method(name, line, 30, this, js.Value{}, func() error {
		h, err := l.handleOf(this)
		if err != nil || h.IsNullish() {
			return err
		}
		cert, err := l.callOn(name, line, 30, h, method, "this._handle?."+method)
		if err != nil || !cert.ToBoolean() {
			return err
		}
		l.ws.f.At(name, line+1, 17)
		out, err = l.r.Construct(l.ws.x509, l.ws.x509, cert)
		return err
	})
}

// getPeerX509CertificateJS is getPeerX509Certificate(), the peer's certificate as an X509Certificate.
func (l *tlsLib) getPeerX509CertificateJS(c js.FunctionCall) (js.Value, error) {
	return l.x509Of(c, "getPeerX509Certificate", 1138, "getPeerX509Certificate")
}

// getX509CertificateJS is getX509Certificate(), the local certificate as an X509Certificate.
func (l *tlsLib) getX509CertificateJS(c js.FunctionCall) (js.Value, error) {
	return l.x509Of(c, "getX509Certificate", 1143, "getX509Certificate")
}

// setKeyCertJS is setKeyCert(context): the key and certificate of context (a SecureContext, or
// options to make one) for the session.
func (l *tlsLib) setKeyCertJS(c js.FunctionCall) (js.Value, error) {
	this, context := c.This, c.Argument(0)
	const name = "TLSSocket.setKeyCert"
	return js.Value{}, l.ws.f.Method(name, 1148, 3, this, js.Value{}, func() error {
		h, err := l.handleOf(this)
		if err != nil || !h.ToBoolean() {
			return err
		}
		ctor, err := l.get(l.ws.common, "SecureContext")
		if err != nil {
			return err
		}
		is, err := l.r.InstanceOf(context, ctor)
		if err != nil {
			return err
		}
		secureContext := context
		if !is {
			tlsExports, err := l.tls()
			if err != nil {
				return err
			}
			if secureContext, err = l.callOn(name, 1153, 27, tlsExports, "createSecureContext", "tls.createSecureContext", context); err != nil {
				return err
			}
		}
		native, err := l.get(secureContext, "context")
		if err != nil {
			return err
		}
		_, err = l.handleCall(this, name, 1154, 18, "setKeyCert", native)
		return err
	})
}
