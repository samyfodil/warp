package tls

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// _tls_wrap's Server: a net.Server whose connections are TLSSockets of its shared secure context,
// with SNI contexts, session ticket keys and the server-side socket listeners.

// defineServer makes Server and createServer and exports them, then Server's prototype.
func (l *tlsLib) defineServer(exports, util js.Value) error {
	r, ws := l.r, l.ws
	ctor, err := r.NewLentConstructor("Server", l.serverCtor)
	if err != nil {
		return err
	}
	if err := ctor.DefineDataProperty("length", r.Number(2), false, false, true); err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	ws.server, ws.serverProto = ctor.Keep(), proto.Keep()
	netServer, err := l.get(ws.net, "Server")
	if err != nil {
		return err
	}
	netProto, err := l.get(netServer, "prototype")
	if err != nil {
		return err
	}
	if err := proto.SetPrototype(netProto); err != nil {
		return err
	}
	if err := ctor.SetPrototype(netServer); err != nil {
		return err
	}
	if err := l.set(exports, "Server", ctor); err != nil {
		return err
	}
	var createServer js.Value
	createServer, err = goutil.LentFunction(r, "createServer", 2, func(c js.FunctionCall) (out js.Value, err error) {
		return out, ws.f.Method("createServer", 1389, 10, c.This, createServer, func() error {
			out, err = r.Construct(ws.server, ws.server, c.Argument(0), c.Argument(1))
			return err
		})
	})
	if err != nil {
		return err
	}
	createServer = createServer.Keep()
	if err := l.set(exports, "createServer", createServer); err != nil {
		return err
	}
	for _, m := range []struct {
		key    string
		name   string
		length int
		fn     js.Func
	}{
		{"setSecureContext", "", 1, l.setSecureContextJS},
		{"_getServerData", "", 0, l.getServerDataJS},
		{"_setServerData", "", 1, l.setServerDataJS},
		{"getTicketKeys", "getTicketKeys", 0, l.getTicketKeysJS},
		{"setTicketKeys", "setTicketKeys", 1, l.setTicketKeysJS},
	} {
		f, err := goutil.LentFunction(r, m.name, m.length, m.fn)
		if err != nil {
			return err
		}
		if err := l.set(proto, m.key, f); err != nil {
			return err
		}
	}
	setOptions, err := goutil.LentFunction(r, "", 1, l.setOptionsJS)
	if err != nil {
		return err
	}
	deprecated, err := l.invoke(util, "deprecate", "deprecate", setOptions,
		l.key("Server.prototype.setOptions() is deprecated"), l.key("DEP0122"))
	if err != nil {
		return err
	}
	if err := l.set(proto, "setOptions", deprecated); err != nil {
		return err
	}
	addContext, err := goutil.LentFunction(r, "", 2, l.addContextJS)
	if err != nil {
		return err
	}
	if err := l.set(proto, "addContext", addContext); err != nil {
		return err
	}
	rejection, err := goutil.LentFunction(r, "", 3, l.serverRejectionJS)
	if err != nil {
		return err
	}
	return l.setSym(proto, ws.captureRejection, rejection)
}

// serverCtor is Server(options, listener): `new` or not, a server of options' secure context whose
// connections become TLSSockets, listener its 'secureConnection' listener.
func (l *tlsLib) serverCtor(c js.FunctionCall) (out js.Value, err error) {
	r, ws, this := l.r, l.ws, c.This
	options, listener := c.Argument(0), c.Argument(1)
	const name = "Server"
	is, err := r.InstanceOf(this, ws.server)
	if err != nil {
		return js.Value{}, err
	}
	if !is {
		return out, ws.f.Method(name, 1325, 12, this, ws.server, func() error {
			out, err = r.Construct(ws.server, ws.server, options, listener)
			return err
		})
	}
	// Called as a function on a Server (https.Server's FunctionPrototypeCall), it is a method frame.
	constructed := !c.NewTarget.IsUndefined()
	at := func(line, col int) {
		if constructed {
			ws.f.ConstructAt(name, line, col)
		} else {
			ws.f.At(name, line, col)
		}
	}
	body := func() error {
		switch {
		case options.IsFunction():
			listener, options = options, l.emptyObject
		case options.IsNullish():
			options = l.emptyObject
		case !options.IsObject():
			at(1333, 11)
			return nerrors.ArgType(r, "options", []string{"Object"}, options)
		}
		contexts, err := r.NewArray()
		if err != nil {
			return err
		}
		if err := l.set(this, "_contexts", contexts); err != nil {
			return err
		}
		requestCert, err := l.get(options, "requestCert")
		if err != nil {
			return err
		}
		if err := l.set(this, "requestCert", r.Bool(requestCert.StrictEquals(r.Bool(true)))); err != nil {
			return err
		}
		reject, err := l.get(options, "rejectUnauthorized")
		if err != nil {
			return err
		}
		if err := l.set(this, "rejectUnauthorized", r.Bool(!reject.StrictEquals(r.Bool(false)))); err != nil {
			return err
		}
		alpnCallback, err := l.get(options, "ALPNCallback")
		if err != nil {
			return err
		}
		if err := l.set(this, "ALPNCallback", alpnCallback); err != nil {
			return err
		}
		if alpnCallback, err = l.get(this, "ALPNCallback"); err != nil {
			return err
		}
		if alpnCallback.ToBoolean() {
			protocols, err := l.get(options, "ALPNProtocols")
			if err != nil {
				return err
			}
			if protocols.ToBoolean() {
				at(1342, 11)
				return l.throwNew("ERR_TLS_ALPN_CALLBACK_WITH_PROTOCOLS")
			}
		}
		if err := l.copyTruthy(this, options, "sessionTimeout", "ticketKeys"); err != nil {
			return err
		}
		protocols, err := l.get(options, "ALPNProtocols")
		if err != nil {
			return err
		}
		if protocols.ToBoolean() {
			if err := l.convertALPNInto(this, options, func() { at(1352, 9) }); err != nil {
				return err
			}
		}
		at(1354, 8)
		if _, err := l.invoke(this, "setSecureContext", "this.setSecureContext", options); err != nil {
			return err
		}
		timeout, err := l.get(options, "handshakeTimeout")
		if err != nil {
			return err
		}
		if !timeout.ToBoolean() {
			timeout = l.num(120 * 1000)
		}
		if err := l.setSym(this, ws.handshakeTimeout, timeout); err != nil {
			return err
		}
		for _, p := range []struct {
			sym js.Value
			key string
		}{{ws.sniCallback, "SNICallback"}, {ws.pskCallback, "pskCallback"}, {ws.pskIdentityHint, "pskIdentityHint"}} {
			v, err := l.get(options, p.key)
			if err != nil {
				return err
			}
			if err := l.setSym(this, p.sym, v); err != nil {
				return err
			}
		}
		if timeout, err = l.sym(this, ws.handshakeTimeout); err != nil {
			return err
		}
		at(1361, 3)
		if err := nerrors.ValidateNumber(r, timeout, "options.handshakeTimeout", nil, nil); err != nil {
			return err
		}
		for _, p := range []struct {
			sym    js.Value
			arg    string
			line   int
			string bool
		}{
			{ws.sniCallback, "options.SNICallback", 1364, false}, {ws.pskCallback, "options.pskCallback", 1368, false},
			{ws.pskIdentityHint, "options.pskIdentityHint", 1372, true},
		} {
			v, err := l.sym(this, p.sym)
			if err != nil {
				return err
			}
			if !v.ToBoolean() {
				continue
			}
			if v, err = l.sym(this, p.sym); err != nil {
				return err
			}
			at(p.line, 5)
			if p.string {
				err = nerrors.ValidateString(r, v, p.arg)
			} else {
				err = nerrors.ValidateFunction(r, v, p.arg)
			}
			if err != nil {
				return err
			}
		}
		netServer, err := l.get(ws.net, "Server")
		if err != nil {
			return err
		}
		at(1376, 3)
		if _, err := l.apply(netServer, this, options, ws.tlsConnectionListener); err != nil {
			return err
		}
		if listener.ToBoolean() {
			at(1379, 10)
			if _, err := l.invoke(this, "on", "this.on", l.key("secureConnection"), listener); err != nil {
				return err
			}
		}
		trace, err := l.get(options, "enableTrace")
		if err != nil {
			return err
		}
		return l.setSym(this, ws.enableTrace, trace)
	}
	if constructed {
		return js.Value{}, ws.f.Construct(name, 1327, 3, this, body)
	}
	return js.Value{}, ws.f.Method(name, 1327, 3, this, ws.server, body)
}

// copyTruthy is `if (options.key) this.key = options.key;` for each key.
func (l *tlsLib) copyTruthy(this, options js.Value, keys ...string) error {
	for _, k := range keys {
		v, err := l.get(options, k)
		if err != nil {
			return err
		}
		if !v.ToBoolean() {
			continue
		}
		if v, err = l.get(options, k); err != nil {
			return err
		}
		if err := l.set(this, k, v); err != nil {
			return err
		}
	}
	return nil
}

// convertALPNInto is tls.convertALPNProtocols(options.ALPNProtocols, this), at moving the frame to
// the call.
func (l *tlsLib) convertALPNInto(this, options js.Value, at func()) error {
	tlsExports, err := l.tls()
	if err != nil {
		return err
	}
	convert, err := l.get(tlsExports, "convertALPNProtocols")
	if err != nil {
		return err
	}
	protocols, err := l.get(options, "ALPNProtocols")
	if err != nil {
		return err
	}
	at()
	_, err = l.call(convert, tlsExports, "tls.convertALPNProtocols", protocols, this)
	return err
}

// sessionIDContext is crypto.createHash('sha1').update(process.argv.join(' ')).digest('hex')
// .slice(0, 32), the calls on line (createHash), line+1 (update, join), line+2 and line+3.
func (l *tlsLib) sessionIDContext(name string, line int, at func(line, col int)) (js.Value, error) {
	at(line, 36)
	hash, err := l.invoke(l.ws.crypto, "createHash", "crypto.createHash", l.key("sha1"))
	if err != nil {
		return js.Value{}, err
	}
	argv, err := l.get(l.process, "argv")
	if err != nil {
		return js.Value{}, err
	}
	at(line+1, 28)
	joined, err := l.invoke(argv, "join", "process.argv.join", l.key(" "))
	if err != nil {
		return js.Value{}, err
	}
	at(line+1, 8)
	if hash, err = l.invoke(hash, "update", "crypto.createHash(...).update", joined); err != nil {
		return js.Value{}, err
	}
	at(line+2, 8)
	digest, err := l.invoke(hash, "digest", "crypto.createHash(...).update(...).digest", l.key("hex"))
	if err != nil {
		return js.Value{}, err
	}
	at(line+3, 8)
	return l.invoke(digest, "slice", "crypto.createHash(...).update(...).digest(...).slice", l.num(0), l.num(32))
}

// setSecureContextJS is setSecureContext(options): the server's TLS options, and the shared secure
// context its connections use.
func (l *tlsLib) setSecureContextJS(c js.FunctionCall) (js.Value, error) {
	r, ws, this, options := l.r, l.ws, c.This, c.Argument(0)
	const name = "Server.setSecureContext"
	return js.Value{}, ws.f.Method(name, 1394, 3, this, js.Value{}, func() error {
		if err := nerrors.ValidateObject(r, options, "options", 0); err != nil {
			return err
		}
		for _, p := range []struct {
			key   string
			plain bool
		}{
			{"pfx", false}, {"key", false}, {"passphrase", false}, {"cert", false}, {"clientCertEngine", false},
			{"ca", false}, {"minVersion", false}, {"maxVersion", false}, {"secureProtocol", false}, {"crl", false},
			{"sigalgs", true}, {"ciphers", false}, {"ecdhCurve", true}, {"dhparam", false},
		} {
			v, err := l.get(options, p.key)
			if err != nil {
				return err
			}
			if !p.plain {
				if !v.ToBoolean() {
					v = js.Value{}
				} else if v, err = l.get(options, p.key); err != nil {
					return err
				}
			}
			if err := l.set(this, p.key, v); err != nil {
				return err
			}
		}
		if err := l.honorCipherOrder(this, options); err != nil {
			return err
		}
		secureOptions, err := l.get(options, "secureOptions")
		if err != nil {
			return err
		}
		if !secureOptions.ToBoolean() {
			secureOptions = js.Value{}
		}
		if err := l.set(this, "secureOptions", secureOptions); err != nil {
			return err
		}
		if err := l.setSessionIDContext(this, options, name, 1475, func(line, col int) { ws.f.At(name, line, col) }); err != nil {
			return err
		}
		if err := l.copyTruthy(this, options, "sessionTimeout", "ticketKeys"); err != nil {
			return err
		}
		for _, k := range []string{"privateKeyIdentifier", "privateKeyEngine"} {
			v, err := l.get(options, k)
			if err != nil {
				return err
			}
			if err := l.set(this, k, v); err != nil {
				return err
			}
		}
		creds, err := r.NewObject()
		if err != nil {
			return err
		}
		for _, k := range []string{
			"pfx", "key", "passphrase", "cert", "clientCertEngine", "ca", "ciphers", "sigalgs", "ecdhCurve", "dhparam",
			"minVersion", "maxVersion", "secureProtocol", "secureOptions", "honorCipherOrder", "crl", "sessionIdContext",
			"ticketKeys", "sessionTimeout", "privateKeyIdentifier", "privateKeyEngine",
		} {
			v, err := l.get(this, k)
			if err != nil {
				return err
			}
			if err := creds.DefineDataProperty(k, v, true, true, true); err != nil {
				return err
			}
		}
		tlsExports, err := l.tls()
		if err != nil {
			return err
		}
		shared, err := l.callOn(name, 1490, 27, tlsExports, "createSecureContext", "tls.createSecureContext", creds)
		if err != nil {
			return err
		}
		return l.set(this, "_sharedCreds", shared)
	})
}

// honorCipherOrder is `this.honorCipherOrder = options.honorCipherOrder !== undefined ?
// !!options.honorCipherOrder : true`.
func (l *tlsLib) honorCipherOrder(this, options js.Value) error {
	v, err := l.get(options, "honorCipherOrder")
	if err != nil {
		return err
	}
	honor := true
	if !v.IsUndefined() {
		if v, err = l.get(options, "honorCipherOrder"); err != nil {
			return err
		}
		honor = v.ToBoolean()
	}
	return l.set(this, "honorCipherOrder", l.r.Bool(honor))
}

// setSessionIDContext is `this.sessionIdContext = options.sessionIdContext || <the hash of argv>`,
// the hash's calls from line.
func (l *tlsLib) setSessionIDContext(this, options js.Value, name string, line int, at func(line, col int)) error {
	id, err := l.get(options, "sessionIdContext")
	if err != nil {
		return err
	}
	if id.ToBoolean() {
		id, err = l.get(options, "sessionIdContext")
	} else {
		id, err = l.sessionIDContext(name, line, at)
	}
	if err != nil {
		return err
	}
	return l.set(this, "sessionIdContext", id)
}

// getServerDataJS is _getServerData(): { ticketKeys } as hex.
func (l *tlsLib) getServerDataJS(c js.FunctionCall) (out js.Value, err error) {
	this := c.This
	const name = "Server._getServerData"
	return out, l.ws.f.Method(name, 1518, 22, this, js.Value{}, func() error {
		keys, err := l.invoke(this, "getTicketKeys", "this.getTicketKeys")
		if err != nil {
			return err
		}
		hex, err := l.callOn(name, 1518, 38, keys, "toString", "this.getTicketKeys(...).toString", l.key("hex"))
		if err != nil {
			return err
		}
		if out, err = l.r.NewObject(); err != nil {
			return err
		}
		return out.DefineDataProperty("ticketKeys", hex, true, true, true)
	})
}

// setServerDataJS is _setServerData(data): the ticket keys of data's hex.
func (l *tlsLib) setServerDataJS(c js.FunctionCall) (js.Value, error) {
	this, data := c.This, c.Argument(0)
	const name = "Server._setServerData"
	return js.Value{}, l.ws.f.Method(name, 1524, 29, this, js.Value{}, func() error {
		hex, err := l.get(data, "ticketKeys")
		if err != nil {
			return err
		}
		keys, err := l.invoke(l.buffer, "from", "Buffer.from", hex, l.key("hex"))
		if err != nil {
			return err
		}
		_, err = l.callOn(name, 1524, 8, this, "setTicketKeys", "this.setTicketKeys", keys)
		return err
	})
}

// getTicketKeysJS is getTicketKeys(), the shared context's session ticket keys.
func (l *tlsLib) getTicketKeysJS(c js.FunctionCall) (out js.Value, err error) {
	this := c.This
	return out, l.ws.f.Method("getTicketKeys", 1529, 36, this, js.Value{}, func() error {
		ctx, err := l.path(this, "_sharedCreds", "context")
		if err != nil {
			return err
		}
		out, err = l.invoke(ctx, "getTicketKeys", "this._sharedCreds.context.getTicketKeys")
		return err
	})
}

// setTicketKeysJS is setTicketKeys(keys), 48 bytes of session ticket keys.
func (l *tlsLib) setTicketKeysJS(c js.FunctionCall) (js.Value, error) {
	this, keys := c.This, c.Argument(0)
	const name = "setTicketKeys"
	return js.Value{}, l.ws.f.Method(name, 1534, 3, this, js.Value{}, func() error {
		if err := nerrors.ValidateBuffer(l.r, keys, "buffer"); err != nil {
			return err
		}
		n, err := l.get(keys, "byteLength")
		if err != nil {
			return err
		}
		l.ws.f.At(name, 1535, 3)
		if err := l.assertOK(n.StrictEquals(l.num(48)), l.key("Session ticket keys must be a 48-byte buffer")); err != nil {
			return err
		}
		ctx, err := l.path(this, "_sharedCreds", "context")
		if err != nil {
			return err
		}
		_, err = l.callOn(name, 1537, 29, ctx, "setTicketKeys", "this._sharedCreds.context.setTicketKeys", keys)
		return err
	})
}

// setOptionsJS is the deprecated setOptions(options): options over the server's, without a new
// secure context.
func (l *tlsLib) setOptionsJS(c js.FunctionCall) (js.Value, error) {
	r, ws, this, options := l.r, l.ws, c.This, c.Argument(0)
	const name = ""
	return js.Value{}, ws.f.Method(name, 1542, 30, this, js.Value{}, func() error {
		requestCert, err := l.get(options, "requestCert")
		if err != nil {
			return err
		}
		if err := l.set(this, "requestCert", r.Bool(requestCert.StrictEquals(r.Bool(true)))); err != nil {
			return err
		}
		reject, err := l.get(options, "rejectUnauthorized")
		if err != nil {
			return err
		}
		if err := l.set(this, "rejectUnauthorized", r.Bool(!reject.StrictEquals(r.Bool(false)))); err != nil {
			return err
		}
		if err := l.copyTruthy(this, options, "pfx", "key", "passphrase", "cert", "clientCertEngine", "ca",
			"minVersion", "maxVersion", "secureProtocol", "crl", "ciphers"); err != nil {
			return err
		}
		if err := l.copyDefined(this, options, "ecdhCurve"); err != nil {
			return err
		}
		if err := l.copyTruthy(this, options, "dhparam", "sessionTimeout", "ticketKeys"); err != nil {
			return err
		}
		secureOptions, err := l.get(options, "secureOptions")
		if err != nil {
			return err
		}
		if err := l.honorCipherOrder(this, options); err != nil {
			return err
		}
		if secureOptions.ToBoolean() {
			if err := l.set(this, "secureOptions", secureOptions); err != nil {
				return err
			}
		}
		protocols, err := l.get(options, "ALPNProtocols")
		if err != nil {
			return err
		}
		if protocols.ToBoolean() {
			if err := l.convertALPNInto(this, options, func() { ws.f.At(name, 1569, 9) }); err != nil {
				return err
			}
		}
		if err := l.setSessionIDContext(this, options, name, 1573, func(line, col int) { ws.f.At(name, line, col) }); err != nil {
			return err
		}
		for _, p := range []struct {
			sym js.Value
			key string
		}{{ws.pskCallback, "pskCallback"}, {ws.pskIdentityHint, "pskIdentityHint"}} {
			v, err := l.get(options, p.key)
			if err != nil {
				return err
			}
			if !v.ToBoolean() {
				continue
			}
			if v, err = l.get(options, p.key); err != nil {
				return err
			}
			if err := l.setSym(this, p.sym, v); err != nil {
				return err
			}
		}
		if err := l.copyTruthy(this, options, "sigalgs"); err != nil {
			return err
		}
		return l.copyDefined(this, options, "privateKeyIdentifier", "privateKeyEngine")
	})
}

// copyDefined is `if (options.key !== undefined) this.key = options.key;` for each key.
func (l *tlsLib) copyDefined(this, options js.Value, keys ...string) error {
	for _, k := range keys {
		v, err := l.get(options, k)
		if err != nil {
			return err
		}
		if v.IsUndefined() {
			continue
		}
		if v, err = l.get(options, k); err != nil {
			return err
		}
		if err := l.set(this, k, v); err != nil {
			return err
		}
	}
	return nil
}

// addContextJS is addContext(servername, context): the SNI context for servername, a pattern
// whose '*' matches one label.
func (l *tlsLib) addContextJS(c js.FunctionCall) (js.Value, error) {
	r, ws, this := l.r, l.ws, c.This
	servername, context := c.Argument(0), c.Argument(1)
	const name = "Server.addContext"
	return js.Value{}, ws.f.Method(name, 1589, 3, this, js.Value{}, func() error {
		if !servername.ToBoolean() {
			ws.f.At(name, 1590, 11)
			return l.throwNew("ERR_TLS_REQUIRED_SERVER_NAME")
		}
		special, err := l.regExp(`([.^$+?\-\\[\]{}])`, "g")
		if err != nil {
			return err
		}
		escaped, err := l.callOn(name, 1595, 8, servername, "replace", "servername.replace", special, l.key(`\$1`))
		if err != nil {
			return err
		}
		wild, err := l.callOn(name, 1596, 8, escaped, "replaceAll", "servername.replace(...).replaceAll", l.key("*"), l.key("[^.]*"))
		if err != nil {
			return err
		}
		body, err := wild.ToString()
		if err != nil {
			return err
		}
		ws.f.At(name, 1593, 14)
		re, err := r.Construct(ws.regExpCtor, ws.regExpCtor, l.str("^"+body+"$"))
		if err != nil {
			return err
		}
		ctor, err := l.get(ws.common, "SecureContext")
		if err != nil {
			return err
		}
		ws.f.At(name, 1600, 13)
		is, err := r.InstanceOf(context, ctor)
		if err != nil {
			return err
		}
		secureContext := context
		if !is {
			tlsExports, err := l.tls()
			if err != nil {
				return err
			}
			if secureContext, err = l.callOn(name, 1600, 61, tlsExports, "createSecureContext", "tls.createSecureContext", context); err != nil {
				return err
			}
		}
		contexts, err := l.get(this, "_contexts")
		if err != nil {
			return err
		}
		native, err := l.get(secureContext, "context")
		if err != nil {
			return err
		}
		entry, err := r.NewArray(re, native)
		if err != nil {
			return err
		}
		_, err = l.callOn(name, 1601, 18, contexts, "push", "this._contexts.push", entry)
		return err
	})
}

// serverRejectionJS is Server.prototype[captureRejectionSymbol](err, event, sock): a rejected
// 'secureConnection' listener destroys its socket; others go to net.Server's.
func (l *tlsLib) serverRejectionJS(c js.FunctionCall) (out js.Value, err error) {
	ws, this := l.ws, c.This
	e, event, sock := c.Argument(0), c.Argument(1), c.Argument(2)
	return out, ws.f.Method("Server.<computed>", 1607, 3, this, js.Value{}, func() error {
		if event.StrictEquals(l.key("secureConnection")) {
			_, err := l.callOn("Server.<computed>", 1609, 12, sock, "destroy", "sock.destroy", e)
			return err
		}
		netProto, err := l.path(ws.net, "Server", "prototype")
		if err != nil {
			return err
		}
		fn, err := l.sym(netProto, ws.captureRejection)
		if err != nil {
			return err
		}
		ws.f.At("Server.<computed>", 1612, 7)
		_, err = l.apply(fn, this, e, event, sock)
		return err
	})
}

// sniCallbackCb is the default SNICallback(servername, callback): the context of the last pattern
// of the server's that matches servername.
func (l *tlsLib) sniCallbackCb(c js.FunctionCall) (js.Value, error) {
	ws, this := l.ws, c.This
	servername, callback := c.Argument(0), c.Argument(1)
	const name = "SNICallback"
	return js.Value{}, ws.f.Method(name, 1618, 32, this, ws.defaultSNI, func() error {
		contexts, err := l.path(this, "server", "_contexts")
		if err != nil {
			return err
		}
		n, err := l.get(contexts, "length")
		if err != nil {
			return err
		}
		count, err := n.ToNumber()
		if err != nil {
			return err
		}
		for i := count - 1; i >= 0; i-- {
			elem, err := goutil.Get(l.r, contexts, l.num(i))
			if err != nil {
				return err
			}
			re, err := goutil.Get(l.r, elem, l.num(0))
			if err != nil {
				return err
			}
			matched, err := l.callOn(name, 1622, 17, re, "test", "elem[0].test", servername)
			if err != nil {
				return err
			}
			if matched.ToBoolean() {
				ctx, err := goutil.Get(l.r, elem, l.num(1))
				if err != nil {
					return err
				}
				ws.f.At(name, 1623, 7)
				_, err = l.call(callback, js.Value{}, "callback", l.null, ctx)
				return err
			}
		}
		ws.f.At(name, 1628, 3)
		_, err = l.call(callback, js.Value{}, "callback", l.null, js.Value{})
		return err
	})
}

// tlsConnectionListenerCb is tlsConnectionListener(rawSocket), the server's 'connection' listener:
// the connection becomes a server TLSSocket with the server's listeners on it.
func (l *tlsLib) tlsConnectionListenerCb(c js.FunctionCall) (js.Value, error) {
	r, ws, this, raw := l.r, l.ws, c.This, c.Argument(0)
	const name = "tlsConnectionListener"
	return js.Value{}, ws.f.Method(name, 1231, 3, this, ws.tlsConnectionListener, func() error {
		if err := l.debugLog(l.msg("net.Server.on(connection): new TLSSocket")); err != nil {
			return err
		}
		opts, err := r.NewObject()
		if err != nil {
			return err
		}
		define := func(key string, v js.Value) error { return opts.DefineDataProperty(key, v, true, true, true) }
		from := func(key string, prop string) error {
			v, err := l.get(this, prop)
			if err != nil {
				return err
			}
			return define(key, v)
		}
		fromSym := func(key string, sym js.Value) (js.Value, error) {
			v, err := l.sym(this, sym)
			if err != nil {
				return js.Value{}, err
			}
			return v, define(key, v)
		}
		if err := from("secureContext", "_sharedCreds"); err != nil {
			return err
		}
		if err := define("isServer", r.Bool(true)); err != nil {
			return err
		}
		if err := define("server", this); err != nil {
			return err
		}
		for _, k := range []string{"requestCert", "rejectUnauthorized"} {
			if err := from(k, k); err != nil {
				return err
			}
		}
		if _, err := fromSym("handshakeTimeout", ws.handshakeTimeout); err != nil {
			return err
		}
		for _, k := range []string{"ALPNProtocols", "ALPNCallback"} {
			if err := from(k, k); err != nil {
				return err
			}
		}
		sni, err := l.sym(this, ws.sniCallback)
		if err != nil {
			return err
		}
		if !sni.ToBoolean() {
			sni = ws.defaultSNI
		}
		if err := define("SNICallback", sni); err != nil {
			return err
		}
		if _, err := fromSym("enableTrace", ws.enableTrace); err != nil {
			return err
		}
		if err := from("pauseOnConnect", "pauseOnConnect"); err != nil {
			return err
		}
		if _, err := fromSym("pskCallback", ws.pskCallback); err != nil {
			return err
		}
		if _, err := fromSym("pskIdentityHint", ws.pskIdentityHint); err != nil {
			return err
		}
		ws.f.At(name, 1232, 18)
		socket, err := r.Construct(ws.tlsSocket, ws.tlsSocket, raw, opts)
		if err != nil {
			return err
		}
		if _, err := l.callOn(name, 1248, 10, socket, "on", "socket.on", l.key("secure"), ws.onServerSocketSecure); err != nil {
			return err
		}
		keylog, err := l.callOn(name, 1250, 12, this, "listenerCount", "this.listenerCount", l.key("keylog"))
		if err != nil {
			return err
		}
		if positive, err := less(l.num(0), keylog); err != nil {
			return err
		} else if positive {
			if _, err := l.callOn(name, 1251, 12, socket, "on", "socket.on", l.key("keylog"), ws.onSocketKeylog); err != nil {
				return err
			}
		}
		if err := l.setSym(socket, ws.errorEmitted, r.Bool(false)); err != nil {
			return err
		}
		if _, err := l.callOn(name, 1254, 10, socket, "on", "socket.on", l.key("close"), ws.onSocketClose); err != nil {
			return err
		}
		_, err = l.callOn(name, 1255, 10, socket, "on", "socket.on", l.key("_tlsError"), ws.onSocketTLSError)
		return err
	})
}

// serverEmit is this._tlsOptions.server.emit(event, ...args), the call at line:29 of the function
// name.
func (l *tlsLib) serverEmit(this js.Value, name string, line, col int, event string, args ...js.Value) error {
	server, err := l.optionOf(this, "server")
	if err != nil {
		return err
	}
	_, err = l.callOn(name, line, col, server, "emit", "this._tlsOptions.server.emit", append([]js.Value{l.key(event)}, args...)...)
	return err
}

// onServerSocketSecureCb is onServerSocketSecure, a server socket's 'secure' listener: the client's
// certificate verified when asked for, and 'secureConnection' unless that rejected it.
func (l *tlsLib) onServerSocketSecureCb(c js.FunctionCall) (js.Value, error) {
	r, ws, this := l.r, l.ws, c.This
	const name = "onServerSocketSecure"
	return js.Value{}, ws.f.Method(name, 1186, 3, this, ws.onServerSocketSecure, func() error {
		requestCert, err := l.get(this, "_requestCert")
		if err != nil {
			return err
		}
		if requestCert.ToBoolean() {
			verifyError, err := l.handleCall(this, name, 1187, 38, "verifyError")
			if err != nil {
				return err
			}
			if verifyError.ToBoolean() {
				code, err := l.get(verifyError, "code")
				if err != nil {
					return err
				}
				if err := l.set(this, "authorizationError", code); err != nil {
					return err
				}
				reject, err := l.get(this, "_rejectUnauthorized")
				if err != nil {
					return err
				}
				if reject.ToBoolean() {
					if _, err := l.callOn(name, 1192, 14, this, "destroy", "this.destroy"); err != nil {
						return err
					}
				}
			} else if err := l.set(this, "authorized", r.Bool(true)); err != nil {
				return err
			}
		}
		destroyed, err := l.get(this, "destroyed")
		if err != nil || destroyed.ToBoolean() {
			return err
		}
		released, err := l.callOn(name, 1198, 31, this, "_releaseControl", "this._releaseControl")
		if err != nil || !released.ToBoolean() {
			return err
		}
		if err := l.debugLog(l.msg("server emit secureConnection")); err != nil {
			return err
		}
		if err := l.set(this, "secureConnecting", r.Bool(false)); err != nil {
			return err
		}
		return l.serverEmit(this, name, 1201, 29, "secureConnection", this)
	})
}

// onSocketTLSErrorCb is onSocketTLSError(err), a server socket's '_tlsError' listener: the server's
// 'tlsClientError', once, while the socket has not released control.
func (l *tlsLib) onSocketTLSErrorCb(c js.FunctionCall) (js.Value, error) {
	ws, this, e := l.ws, c.This, c.Argument(0)
	const name = "onSocketTLSError"
	return js.Value{}, ws.f.Method(name, 1206, 3, this, ws.onSocketTLSError, func() error {
		pending, err := l.clientErrorPending(this)
		if err != nil || !pending {
			return err
		}
		if err := l.debugLog(func() ([]js.Value, error) { return []js.Value{l.key("server emit tlsClientError:"), e}, nil }); err != nil {
			return err
		}
		return l.serverEmit(this, name, 1209, 29, "tlsClientError", e, this)
	})
}

// clientErrorPending is `!this._controlReleased && !this[kErrorEmitted]`, setting kErrorEmitted
// when it is.
func (l *tlsLib) clientErrorPending(this js.Value) (bool, error) {
	released, err := l.get(this, "_controlReleased")
	if err != nil || released.ToBoolean() {
		return false, err
	}
	emitted, err := l.sym(this, l.ws.errorEmitted)
	if err != nil || emitted.ToBoolean() {
		return false, err
	}
	return true, l.setSym(this, l.ws.errorEmitted, l.r.Bool(true))
}

// onSocketKeylogCb is onSocketKeylog(line): the server's 'keylog'.
func (l *tlsLib) onSocketKeylogCb(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return js.Value{}, l.ws.f.Method("onSocketKeylog", 1214, 27, this, l.ws.onSocketKeylog, func() error {
		return l.serverEmit(this, "onSocketKeylog", 1214, 27, "keylog", c.Argument(0), this)
	})
}

// onSocketCloseCb is onSocketClose(err), a server socket's 'close' listener: a socket that closes
// before the handshake ends without an error is the server's ECONNRESET 'tlsClientError'.
func (l *tlsLib) onSocketCloseCb(c js.FunctionCall) (js.Value, error) {
	ws, this := l.ws, c.This
	const name = "onSocketClose"
	if c.Argument(0).ToBoolean() {
		return js.Value{}, nil
	}
	return js.Value{}, ws.f.Method(name, 1223, 3, this, ws.onSocketClose, func() error {
		pending, err := l.clientErrorPending(this)
		if err != nil || !pending {
			return err
		}
		ws.f.At(name, 1225, 23)
		reset, err := l.r.Construct(ws.connReset, ws.connReset, l.key("socket hang up"))
		if err != nil {
			return err
		}
		return l.serverEmit(this, name, 1226, 29, "tlsClientError", reset, this)
	})
}
