package tls

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// _tls_wrap's connect: a client TLSSocket over a new connection or a given socket, whose server
// is verified when the handshake ends.

// defineConnect makes connect and exports it.
func (l *tlsLib) defineConnect(exports js.Value) error {
	var connect js.Value
	connect, err := goutil.LentFunction(l.r, "connect", 0, func(c js.FunctionCall) (out js.Value, err error) {
		return out, l.ws.f.Method("connect", 1745, 10, c.This, connect, func() error {
			out, err = l.connectJS(c.Arguments)
			return err
		})
	})
	if err != nil {
		return err
	}
	connect = connect.Keep()
	return l.set(exports, "connect", connect)
}

// isObjectType is typeof v === 'object' && v !== null.
func isObjectType(v js.Value) bool { return v.IsObject() && !v.IsFunction() }

// normalizeConnectArgs is normalizeConnectArgs(listArgs): net's [options, cb] of connect's
// arguments, with the TLS options of an options argument after a port or host merged in.
func (l *tlsLib) normalizeConnectArgs(listArgs []js.Value) (options, cb js.Value, err error) {
	r, ws := l.r, l.ws
	const name = "normalizeConnectArgs"
	return options, cb, ws.f.In(name, 1647, 20, func() error {
		list, err := r.NewArray(listArgs...)
		if err != nil {
			return err
		}
		args, err := l.invoke(ws.net, "_normalizeArgs", "net._normalizeArgs", list)
		if err != nil {
			return err
		}
		if options, err = goutil.Get(r, args, l.num(0)); err != nil {
			return err
		}
		if cb, err = goutil.Get(r, args, l.num(1)); err != nil {
			return err
		}
		arg := func(i int) js.Value {
			if i < len(listArgs) {
				return listArgs[i]
			}
			return js.Value{}
		}
		source, line := arg(2), 1659
		if isObjectType(arg(1)) {
			source, line = arg(1), 1657
		}
		ws.f.At(name, line, 5)
		_, err = r.Call(ws.objectAssign, js.Value{}, options, source)
		return err
	})
}

// connectJS is connect(...args): a client TLSSocket for the options, connected (or over
// options.socket), its server's identity checked once the handshake ends.
func (l *tlsLib) connectJS(args []js.Value) (js.Value, error) {
	r, ws := l.r, l.ws
	const name = "connect"
	given, cb, err := l.normalizeConnectArgs(args)
	if err != nil {
		return js.Value{}, err
	}
	ws.f.At(name, 1748, 29)
	allow, err := r.Call(ws.getAllowUnauthorized, js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	tlsExports, err := l.tls()
	if err != nil {
		return js.Value{}, err
	}
	options, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	ciphers, err := l.get(tlsExports, "DEFAULT_CIPHERS")
	if err != nil {
		return js.Value{}, err
	}
	identity, err := l.get(tlsExports, "checkServerIdentity")
	if err != nil {
		return js.Value{}, err
	}
	for _, p := range []struct {
		key string
		v   js.Value
	}{
		{"rejectUnauthorized", r.Bool(!allow.ToBoolean())}, {"ciphers", ciphers},
		{"checkServerIdentity", identity}, {"minDHSize", l.num(1024)},
	} {
		if err := options.DefineDataProperty(p.key, p.v, true, true, true); err != nil {
			return js.Value{}, err
		}
	}
	if err := options.CopyDataProperties(given); err != nil {
		return js.Value{}, err
	}
	opt := func(key string) (js.Value, error) { return l.get(options, key) }
	keepAlive, err := opt("keepAlive")
	if err != nil {
		return js.Value{}, err
	}
	if !keepAlive.ToBoolean() {
		if err := l.set(options, "singleUse", r.Bool(true)); err != nil {
			return js.Value{}, err
		}
	}
	if identity, err = opt("checkServerIdentity"); err != nil {
		return js.Value{}, err
	}
	ws.f.At(name, 1761, 3)
	if err := nerrors.ValidateFunction(r, identity, "options.checkServerIdentity"); err != nil {
		return js.Value{}, err
	}
	minDH, err := opt("minDHSize")
	if err != nil {
		return js.Value{}, err
	}
	one := 1.0
	ws.f.At(name, 1762, 3)
	if err := nerrors.ValidateNumber(r, minDH, "options.minDHSize", &one, nil); err != nil {
		return js.Value{}, err
	}
	context, err := opt("secureContext")
	if err != nil {
		return js.Value{}, err
	}
	if !context.ToBoolean() {
		if context, err = l.callOn(name, 1764, 48, tlsExports, "createSecureContext", "tls.createSecureContext", options); err != nil {
			return js.Value{}, err
		}
	}
	socket, err := opt("socket")
	if err != nil {
		return js.Value{}, err
	}
	sockOpts, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, p := range []struct {
		key  string
		from string
		v    func(js.Value) js.Value
	}{
		{"allowHalfOpen", "allowHalfOpen", nil}, {"pipe", "path", l.truthy}, {"secureContext", "", nil},
		{"isServer", "", nil}, {"requestCert", "", nil}, {"rejectUnauthorized", "rejectUnauthorized", l.notFalse},
		{"session", "session", nil}, {"ALPNProtocols", "ALPNProtocols", nil}, {"requestOCSP", "requestOCSP", nil},
		{"enableTrace", "enableTrace", nil}, {"pskCallback", "pskCallback", nil},
		{"highWaterMark", "highWaterMark", nil}, {"onread", "onread", nil}, {"signal", "signal", nil},
	} {
		var v js.Value
		switch p.key {
		case "secureContext":
			v = context
		case "isServer":
			v = r.Bool(false)
		case "requestCert":
			v = r.Bool(true)
		default:
			if v, err = opt(p.from); err != nil {
				return js.Value{}, err
			}
			if p.v != nil {
				v = p.v(v)
			}
		}
		if err := sockOpts.DefineDataProperty(p.key, v, true, true, true); err != nil {
			return js.Value{}, err
		}
	}
	ws.f.At(name, 1766, 19)
	tlssock, err := r.Construct(ws.tlsSocket, ws.tlsSocket, socket, sockOpts)
	if err != nil {
		return js.Value{}, err
	}
	reject, err := opt("rejectUnauthorized")
	if err != nil {
		return js.Value{}, err
	}
	if err := l.set(options, "rejectUnauthorized", l.notFalse(reject)); err != nil {
		return js.Value{}, err
	}
	if err := l.setSym(tlssock, ws.connectOptions, options); err != nil {
		return js.Value{}, err
	}
	if cb.ToBoolean() {
		if _, err := l.callOn(name, 1793, 13, tlssock, "once", "tlssock.once", l.key("secureConnect"), cb); err != nil {
			return js.Value{}, err
		}
	}
	if socket, err = opt("socket"); err != nil {
		return js.Value{}, err
	}
	if !socket.ToBoolean() {
		timeout, err := opt("timeout")
		if err != nil {
			return js.Value{}, err
		}
		if timeout.ToBoolean() {
			if timeout, err = opt("timeout"); err != nil {
				return js.Value{}, err
			}
			if _, err := l.callOn(name, 1799, 15, tlssock, "setTimeout", "tlssock.setTimeout", timeout); err != nil {
				return js.Value{}, err
			}
		}
		start, err := l.get(tlssock, "_start")
		if err != nil {
			return js.Value{}, err
		}
		if _, err := l.callOn(name, 1802, 13, tlssock, "connect", "tlssock.connect", options, start); err != nil {
			return js.Value{}, err
		}
	}
	if _, err := l.callOn(name, 1805, 11, tlssock, "_releaseControl", "tlssock._releaseControl"); err != nil {
		return js.Value{}, err
	}
	session, err := opt("session")
	if err != nil {
		return js.Value{}, err
	}
	if session.ToBoolean() {
		if session, err = opt("session"); err != nil {
			return js.Value{}, err
		}
		if _, err := l.callOn(name, 1808, 13, tlssock, "setSession", "tlssock.setSession", session); err != nil {
			return js.Value{}, err
		}
	}
	servername, err := opt("servername")
	if err != nil {
		return js.Value{}, err
	}
	if servername.ToBoolean() {
		if !ws.ipServernameWarned {
			if servername, err = opt("servername"); err != nil {
				return js.Value{}, err
			}
			ip, err := l.callOn(name, 1811, 36, ws.net, "isIP", "net.isIP", servername)
			if err != nil {
				return js.Value{}, err
			}
			if ip.ToBoolean() {
				if _, err := l.callOn(name, 1812, 15, l.process, "emitWarning", "process.emitWarning",
					l.key("Setting the TLS ServerName to an IP address is not permitted by RFC 6066. This will be ignored in a future version."),
					l.key("DeprecationWarning"), l.key("DEP0123")); err != nil {
					return js.Value{}, err
				}
				ws.ipServernameWarned = true
			}
		}
		if servername, err = opt("servername"); err != nil {
			return js.Value{}, err
		}
		if _, err := l.callOn(name, 1820, 13, tlssock, "setServername", "tlssock.setServername", servername); err != nil {
			return js.Value{}, err
		}
	}
	if socket, err = opt("socket"); err != nil {
		return js.Value{}, err
	}
	if socket.ToBoolean() {
		if _, err := l.callOn(name, 1824, 13, tlssock, "_start", "tlssock._start"); err != nil {
			return js.Value{}, err
		}
	}
	if _, err := l.callOn(name, 1826, 11, tlssock, "on", "tlssock.on", l.key("secure"), ws.onConnectSecure); err != nil {
		return js.Value{}, err
	}
	if _, err := l.callOn(name, 1827, 11, tlssock, "prependListener", "tlssock.prependListener", l.key("end"), ws.onConnectEnd); err != nil {
		return js.Value{}, err
	}
	return tlssock, nil
}

// notFalse is v !== false.
func (l *tlsLib) notFalse(v js.Value) js.Value { return l.r.Bool(!v.StrictEquals(l.r.Bool(false))) }

// onConnectSecureCb is onConnectSecure, a client socket's 'secure' listener: the DH size, the
// certificate chain and the server's identity checked, then 'secureConnect' and a pending session.
func (l *tlsLib) onConnectSecureCb(c js.FunctionCall) (js.Value, error) {
	r, ws, this := l.r, l.ws, c.This
	const name = "onConnectSecure"
	return js.Value{}, ws.f.Method(name, 1670, 25, this, ws.onConnectSecure, func() error {
		options, err := l.sym(this, ws.connectOptions)
		if err != nil {
			return err
		}
		info, err := l.invoke(this, "getEphemeralKeyInfo", "this.getEphemeralKeyInfo")
		if err != nil {
			return err
		}
		kind, err := l.get(info, "type")
		if err != nil {
			return err
		}
		if kind.StrictEquals(l.key("DH")) {
			size, err := l.get(info, "size")
			if err != nil {
				return err
			}
			minDH, err := l.get(options, "minDHSize")
			if err != nil {
				return err
			}
			if small, err := less(size, minDH); err != nil {
				return err
			} else if small {
				if size, err = l.get(info, "size"); err != nil {
					return err
				}
				ws.f.At(name, 1672, 17)
				e, err := l.codeError("ERR_TLS_DH_PARAM_SIZE", size)
				if err != nil {
					return err
				}
				if err := l.debugLog(func() ([]js.Value, error) { return []js.Value{l.key("client emit:"), e}, nil }); err != nil {
					return err
				}
				if _, err := l.callOn(name, 1674, 10, this, "emit", "this.emit", l.key("error"), e); err != nil {
					return err
				}
				_, err = l.callOn(name, 1675, 10, this, "destroy", "this.destroy")
				return err
			}
		}
		verifyError, err := l.handleCall(this, name, 1679, 34, "verifyError")
		if err != nil {
			return err
		}
		if !verifyError.ToBoolean() {
			reused, err := l.callOn(name, 1683, 29, this, "isSessionReused", "this.isSessionReused")
			if err != nil {
				return err
			}
			if !reused.ToBoolean() {
				if verifyError, err = l.checkIdentity(this, options); err != nil {
					return err
				}
			}
		}
		if verifyError.ToBoolean() {
			if err := l.set(this, "authorized", r.Bool(false)); err != nil {
				return err
			}
			reason, err := l.get(verifyError, "code")
			if err != nil {
				return err
			}
			if !reason.ToBoolean() {
				if reason, err = l.get(verifyError, "message"); err != nil {
					return err
				}
			}
			if err := l.set(this, "authorizationError", reason); err != nil {
				return err
			}
			reject, err := l.get(options, "rejectUnauthorized")
			if err != nil {
				return err
			}
			if !reject.StrictEquals(r.Bool(false)) {
				_, err := l.callOn(name, 1705, 12, this, "destroy", "this.destroy", verifyError)
				return err
			}
			if err := l.debugLog(func() ([]js.Value, error) {
				reject, err := l.get(options, "rejectUnauthorized")
				if err != nil {
					return nil, err
				}
				reason, err := l.get(this, "authorizationError")
				return []js.Value{l.key("client emit secureConnect. rejectUnauthorized: %s, authorizationError: %s"), reject, reason}, err
			}); err != nil {
				return err
			}
		} else {
			if err := l.set(this, "authorized", r.Bool(true)); err != nil {
				return err
			}
			if err := l.debugLog(func() ([]js.Value, error) {
				authorized, err := l.get(this, "authorized")
				return []js.Value{l.key("client emit secureConnect. authorized:"), authorized}, err
			}); err != nil {
				return err
			}
		}
		if err := l.set(this, "secureConnecting", r.Bool(false)); err != nil {
			return err
		}
		if _, err := l.callOn(name, 1716, 8, this, "emit", "this.emit", l.key("secureConnect")); err != nil {
			return err
		}
		if err := l.setSym(this, ws.isVerified, r.Bool(true)); err != nil {
			return err
		}
		session, err := l.sym(this, ws.pendingSession)
		if err != nil {
			return err
		}
		if err := l.setSym(this, ws.pendingSession, l.null); err != nil {
			return err
		}
		if session.ToBoolean() {
			if _, err := l.callOn(name, 1722, 10, this, "emit", "this.emit", l.key("session"), session); err != nil {
				return err
			}
		}
		_, err = l.callOn(name, 1724, 8, this, "removeListener", "this.removeListener", l.key("end"), ws.onConnectEnd)
		return err
	})
}

// checkIdentity is options.checkServerIdentity(hostname, this.getPeerCertificate(true)) of the
// servername, host, socket's host or 'localhost'.
func (l *tlsLib) checkIdentity(this, options js.Value) (js.Value, error) {
	const name = "onConnectSecure"
	hostname := js.Value{}
	for _, k := range []string{"servername", "host"} {
		v, err := l.get(options, k)
		if err != nil {
			return js.Value{}, err
		}
		if v.ToBoolean() {
			hostname = v
			break
		}
	}
	if !hostname.ToBoolean() {
		socket, err := l.get(options, "socket")
		if err != nil {
			return js.Value{}, err
		}
		if !socket.IsNullish() {
			if hostname, err = l.get(socket, "_host"); err != nil {
				return js.Value{}, err
			}
		}
	}
	if !hostname.ToBoolean() {
		hostname = l.key("localhost")
	}
	cert, err := l.callOn(name, 1688, 23, this, "getPeerCertificate", "this.getPeerCertificate", l.r.Bool(true))
	if err != nil {
		return js.Value{}, err
	}
	return l.callOn(name, 1689, 27, options, "checkServerIdentity", "options.checkServerIdentity", hostname, cert)
}

// onConnectEndCb is onConnectEnd, a client socket's 'end' listener until it is secure: the
// connection ended before the handshake, ECONNRESET.
func (l *tlsLib) onConnectEndCb(c js.FunctionCall) (js.Value, error) {
	r, ws, this := l.r, l.ws, c.This
	const name = "onConnectEnd"
	return js.Value{}, ws.f.Method(name, 1729, 3, this, ws.onConnectEnd, func() error {
		had, err := l.get(this, "_hadError")
		if err != nil || had.ToBoolean() {
			return err
		}
		options, err := l.sym(this, ws.connectOptions)
		if err != nil {
			return err
		}
		if err := l.set(this, "_hadError", r.Bool(true)); err != nil {
			return err
		}
		ws.f.At(name, 1732, 19)
		e, err := r.Construct(ws.connReset, ws.connReset,
			l.key("Client network socket disconnected before secure TLS connection was established"))
		if err != nil {
			return err
		}
		for _, k := range []string{"path", "host", "port", "localAddress"} {
			v, err := l.get(options, k)
			if err != nil {
				return err
			}
			if err := l.set(e, k, v); err != nil {
				return err
			}
		}
		_, err = l.callOn(name, 1739, 10, this, "destroy", "this.destroy", e)
		return err
	})
}
