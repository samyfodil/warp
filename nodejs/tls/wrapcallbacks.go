package tls

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// The functions _tls_wrap hands the TLSWrap binding, which runs them with the handle as this on a
// session's events, and the closures they make.

// msg is a debug line's constant text.
func (l *tlsLib) msg(s ...string) func() ([]js.Value, error) {
	return func() ([]js.Value, error) {
		vs := make([]js.Value, len(s))
		for i, x := range s {
			vs[i] = l.key(x)
		}
		return vs, nil
	}
}

// onHandshakeStart is onhandshakestart(now): the server times its handshakes, and a client that
// renegotiates too often, or at all where renegotiation is disabled, is an error.
func (l *tlsLib) onHandshakeStart(c js.FunctionCall) (js.Value, error) {
	ws, this, now := l.ws, c.This, c.Argument(0)
	const name = "onhandshakestart"
	return js.Value{}, ws.f.Method(name, 122, 3, this, ws.onhandshakestart, func() error {
		if err := l.debugLog(l.msg("server onhandshakestart")); err != nil {
			return err
		}
		ws.f.At(name, 124, 11)
		last, err := l.get(this, "lastHandshakeTime")
		if err != nil {
			return err
		}
		ws.f.At(name, 125, 3)
		late, err := lessEq(last, now)
		if err != nil {
			return err
		}
		if !late {
			n, err := now.ToString()
			if err != nil {
				return err
			}
			p, err := last.ToString()
			if err != nil {
				return err
			}
			return l.assertOK(false, l.str("now ("+n+") < lastHandshakeTime ("+p+")"))
		}
		if err := l.set(this, "lastHandshakeTime", now); err != nil {
			return err
		}
		if last.StrictEquals(l.num(0)) {
			return nil
		}
		tlsExports, err := l.tls()
		if err != nil {
			return err
		}
		window, err := l.get(tlsExports, "CLIENT_RENEG_WINDOW")
		if err != nil {
			return err
		}
		n, err := now.ToNumber()
		if err != nil {
			return err
		}
		p, err := last.ToNumber()
		if err != nil {
			return err
		}
		w, err := window.ToNumber()
		if err != nil {
			return err
		}
		if n-p >= w*1000 {
			err = l.set(this, "handshakes", l.num(1))
		} else {
			err = l.increment(this, "handshakes")
		}
		if err != nil {
			return err
		}
		owner, err := l.owner(this)
		if err != nil {
			return err
		}
		ws.f.At(name, 141, 3)
		server, err := l.serverSide(owner)
		if err != nil {
			return err
		}
		if err := l.assertOK(server.ToBoolean(), js.Value{}); err != nil {
			return err
		}
		ws.f.At(name, 143, 29)
		count, err := l.get(this, "handshakes")
		if err != nil {
			return err
		}
		limit, err := l.get(tlsExports, "CLIENT_RENEG_LIMIT")
		if err != nil {
			return err
		}
		if over, err := less(limit, count); err != nil {
			return err
		} else if over {
			return l.emitTLSErrorOf(owner, name, 144, 25, 11, "ERR_TLS_SESSION_ATTACK")
		}
		disabled, err := l.sym(owner, ws.disableRenegotiation)
		if err != nil || !disabled.ToBoolean() {
			return err
		}
		return l.emitTLSErrorOf(owner, name, 149, 25, 11, "ERR_TLS_RENEGOTIATION_DISABLED")
	})
}

// emitTLSErrorOf is `owner._emitTLSError(new code())` on line of the function name, its new at
// newCol and the call at callCol.
func (l *tlsLib) emitTLSErrorOf(owner js.Value, name string, line, newCol, callCol int, code string) error {
	l.ws.f.At(name, line, newCol)
	e, err := l.codeError(code)
	if err != nil {
		return err
	}
	l.ws.f.At(name, line, callCol)
	_, err = l.invoke(owner, "_emitTLSError", "owner._emitTLSError", e)
	return err
}

// increment is o[key]++.
func (l *tlsLib) increment(o js.Value, key string) error {
	v, err := l.get(o, key)
	if err != nil {
		return err
	}
	n, err := v.ToNumber()
	if err != nil {
		return err
	}
	return l.set(o, key, l.num(n+1))
}

// serverSide is socket._tlsOptions.isServer.
func (l *tlsLib) serverSide(sock js.Value) (js.Value, error) {
	opts, err := l.get(sock, "_tlsOptions")
	if err != nil {
		return js.Value{}, err
	}
	return l.get(opts, "isServer")
}

// onHandshakeDone is the server's onhandshakedone: the socket finishes its setup, unless a
// newSession listener still holds the session.
func (l *tlsLib) onHandshakeDone(c js.FunctionCall) (js.Value, error) {
	ws, this := l.ws, c.This
	const name = "onhandshakedone"
	return js.Value{}, ws.f.Method(name, 153, 3, this, ws.onhandshakedone, func() error {
		if err := l.debugLog(l.msg("server onhandshakedone")); err != nil {
			return err
		}
		owner, err := l.owner(this)
		if err != nil {
			return err
		}
		ws.f.At(name, 156, 3)
		server, err := l.serverSide(owner)
		if err != nil {
			return err
		}
		if err := l.assertOK(server.ToBoolean(), js.Value{}); err != nil {
			return err
		}
		pending, err := l.get(owner, "_newSessionPending")
		if err != nil {
			return err
		}
		if pending.ToBoolean() {
			return l.set(owner, "_securePending", l.r.Bool(true))
		}
		ws.f.At(name, 164, 9)
		_, err = l.invoke(owner, "_finishInit", "owner._finishInit")
		return err
	})
}

// loadSessionCb is loadSession(hello), the client hello callback: a server's resumeSession
// listeners get the session id, with onSession to answer; without one the parser ends at once.
func (l *tlsLib) loadSessionCb(c js.FunctionCall) (js.Value, error) {
	r, ws, this, hello := l.r, l.ws, c.This, c.Argument(0)
	const name = "loadSession"
	return js.Value{}, ws.f.Method(name, 169, 3, this, ws.loadSession, func() error {
		id, err := l.get(hello, "sessionId")
		if err != nil {
			return err
		}
		ws.f.At(name, 170, 42)
		idLen, err := l.get(id, "length")
		if err != nil {
			return err
		}
		ticket, err := l.get(hello, "tlsTicket")
		if err != nil {
			return err
		}
		if err := l.debugLog(func() ([]js.Value, error) {
			return []js.Value{l.key("server onclienthello"), l.key("sessionid.len"), idLen, l.key("ticket?"), ticket}, nil
		}); err != nil {
			return err
		}
		owner, err := l.owner(this)
		if err != nil {
			return err
		}
		state, err := r.NewArray(owner, r.Bool(false))
		if err != nil {
			return err
		}
		onSession, err := l.fnClosure(&ws.onSessionT, "onSession", 2, l.onSession, state)
		if err != nil {
			return err
		}
		ws.f.At(name, 193, 23)
		if idLen, err = l.get(id, "length"); err != nil {
			return err
		}
		end, err := lessEq(idLen, l.num(0))
		if err != nil {
			return err
		}
		if !end {
			ws.f.At(name, 194, 13)
			if ticket, err = l.get(hello, "tlsTicket"); err != nil {
				return err
			}
			end = ticket.ToBoolean()
		}
		if !end {
			ws.f.At(name, 195, 14)
			server, err := l.get(owner, "server")
			if err != nil {
				return err
			}
			if server.ToBoolean() {
				ws.f.At(name, 196, 21)
				emitted, err := l.invoke(server, "emit", "owner.server.emit", l.key("resumeSession"), id, onSession)
				if err != nil {
					return err
				}
				end = !emitted.ToBoolean()
			}
		}
		if !end {
			return nil
		}
		handle, err := l.get(owner, "_handle")
		if err != nil {
			return err
		}
		ws.f.At(name, 202, 19)
		_, err = l.invoke(handle, "endParser", "owner._handle.endParser")
		return err
	})
}

// once reports whether the closure whose state holds its once flag at index i ran before, and
// marks it run.
func (l *tlsLib) once(state js.Value, i int64) (bool, error) {
	ran, err := state.GetIndex(i)
	if err != nil {
		return false, err
	}
	if ran.ToBoolean() {
		return true, nil
	}
	return false, state.SetIndex(i, l.r.Bool(true))
}

// destroyWith is `return owner.destroy(new code())` (code empty: destroy(err)) on line of the
// function name, its new at newCol and the call at callCol.
func (l *tlsLib) destroyWith(owner js.Value, expr, name string, line, newCol, callCol int, code string, err0 js.Value) (js.Value, error) {
	f := l.ws.f
	e := err0
	if code != "" {
		f.At(name, line, newCol)
		var err error
		if e, err = l.codeError(code); err != nil {
			return js.Value{}, err
		}
	}
	f.At(name, line, callCol)
	return l.invoke(owner, "destroy", expr, e)
}

// onSession is loadSession's onSession(err, session): the session a resumeSession listener found,
// loaded into the handle, whose parser then ends.
func (l *tlsLib) onSession(c js.FunctionCall) (out js.Value, err error) {
	ws, state := l.ws, c.Data
	const name = "onSession"
	errArg, session := c.Argument(0), c.Argument(1)
	return out, ws.f.In(name, 177, 5, func() error {
		if err := l.debugLog(func() ([]js.Value, error) {
			return []js.Value{l.key("server resumeSession callback(err %j, sess? %s)"), errArg, l.r.Bool(session.ToBoolean())}, nil
		}); err != nil {
			return err
		}
		owner, err := state.GetIndex(0)
		if err != nil {
			return err
		}
		ran, err := l.once(state, 1)
		if err != nil {
			return err
		}
		if ran {
			out, err = l.destroyWith(owner, "owner.destroy", name, 179, 28, 20, "ERR_MULTIPLE_CALLBACK", js.Value{})
			return err
		}
		if errArg.ToBoolean() {
			out, err = l.destroyWith(owner, "owner.destroy", name, 183, 0, 20, "", errArg)
			return err
		}
		handle, err := l.get(owner, "_handle")
		if err != nil {
			return err
		}
		if handle.IsNull() {
			out, err = l.destroyWith(owner, "owner.destroy", name, 186, 28, 20, "ERR_SOCKET_CLOSED", js.Value{})
			return err
		}
		ws.f.At(name, 188, 19)
		if _, err := l.invoke(handle, "loadSession", "owner._handle.loadSession", session); err != nil {
			return err
		}
		if handle, err = l.get(owner, "_handle"); err != nil {
			return err
		}
		ws.f.At(name, 190, 19)
		_, err = l.invoke(handle, "endParser", "owner._handle.endParser")
		return err
	})
}

// loadSNICb is loadSNI(info), the certificate callback: the socket's SNICallback picks the
// context for the servername, then OCSP is asked for.
func (l *tlsLib) loadSNICb(c js.FunctionCall) (out js.Value, err error) {
	r, ws, this, info := l.r, l.ws, c.This, c.Argument(0)
	const name = "loadSNI"
	return out, ws.f.Method(name, 208, 17, this, ws.loadSNI, func() error {
		owner, err := l.owner(this)
		if err != nil {
			return err
		}
		ws.f.At(name, 209, 27)
		servername, err := l.get(info, "servername")
		if err != nil {
			return err
		}
		var cb js.Value
		if servername.ToBoolean() {
			if cb, err = l.get(owner, "_SNICallback"); err != nil {
				return err
			}
		}
		if !cb.ToBoolean() {
			ws.f.At(name, 211, 12)
			out, err = l.requestOCSP(owner, info)
			return err
		}
		state, err := r.NewArray(owner, info, r.Bool(false))
		if err != nil {
			return err
		}
		done, err := l.closure(&ws.sniDoneT, "", 2, l.sniDone, state)
		if err != nil {
			return err
		}
		ws.f.At(name, 214, 9)
		_, err = l.invoke(owner, "_SNICallback", "owner._SNICallback", servername, done)
		return err
	})
}

// sniDone is loadSNI's (err, context) => ...: the context the SNICallback chose becomes the
// handle's sni_context.
func (l *tlsLib) sniDone(c js.FunctionCall) (out js.Value, err error) {
	ws, state := l.ws, c.Data
	errArg, context := c.Argument(0), c.Argument(1)
	return out, ws.f.In("", 215, 9, func() error {
		owner, err := state.GetIndex(0)
		if err != nil {
			return err
		}
		info, err := state.GetIndex(1)
		if err != nil {
			return err
		}
		ran, err := l.once(state, 2)
		if err != nil {
			return err
		}
		if ran {
			out, err = l.destroyWith(owner, "owner.destroy", "", 216, 28, 20, "ERR_MULTIPLE_CALLBACK", js.Value{})
			return err
		}
		if errArg.ToBoolean() {
			out, err = l.destroyWith(owner, "owner.destroy", "", 220, 0, 20, "", errArg)
			return err
		}
		handle, err := l.get(owner, "_handle")
		if err != nil {
			return err
		}
		if handle.IsNull() {
			out, err = l.destroyWith(owner, "owner.destroy", "", 223, 28, 20, "ERR_SOCKET_CLOSED", js.Value{})
			return err
		}
		if context.ToBoolean() {
			ws.f.At("", 227, 50)
			chosen, err := l.get(context, "context")
			if err != nil {
				return err
			}
			if !chosen.ToBoolean() {
				chosen = context
			}
			if err := l.set(handle, "sni_context", chosen); err != nil {
				return err
			}
		}
		ws.f.At("", 229, 5)
		_, err = l.requestOCSP(owner, info)
		return err
	})
}

// callALPNCallback is the handle's ALPNCallback(protocolsBuffer): the socket's ALPNCallback picks
// one of the client's protocols, whose offset in the buffer is the answer.
func (l *tlsLib) callALPNCallback(c js.FunctionCall) (out js.Value, err error) {
	r, ws, this, buf := l.r, l.ws, c.This, c.Argument(0)
	const name = "callALPNCallback"
	return out, ws.f.Method(name, 236, 18, this, ws.callALPN, func() error {
		socket, err := l.owner(this)
		if err != nil {
			return err
		}
		ws.f.At(name, 238, 29)
		servername, err := l.invoke(this, "getServername", "handle.getServername")
		if err != nil {
			return err
		}
		protocols, err := r.NewArray()
		if err != nil {
			return err
		}
		offset := 0.0
		for {
			ws.f.At(name, 243, 35)
			n, err := l.get(buf, "length")
			if err != nil {
				return err
			}
			if more, err := less(l.num(offset), n); err != nil || !more {
				if err != nil {
					return err
				}
				break
			}
			plen, err := buf.GetIndex(int64(offset))
			if err != nil {
				return err
			}
			offset++
			p, err := plen.ToNumber()
			if err != nil {
				return err
			}
			ws.f.At(name, 247, 38)
			protocol, err := l.invoke(buf, "slice", "protocolsBuffer.slice", l.num(offset), l.num(offset+p))
			if err != nil {
				return err
			}
			offset += p
			ws.f.At(name, 250, 29)
			s, err := l.invoke(protocol, "toString", "protocol.toString", l.key("ascii"))
			if err != nil {
				return err
			}
			ws.f.At(name, 250, 15)
			if _, err := l.invoke(protocols, "push", "protocols.push", s); err != nil {
				return err
			}
		}
		arg, err := r.NewObject()
		if err != nil {
			return err
		}
		if err := arg.DefineDataProperty("servername", servername, true, true, true); err != nil {
			return err
		}
		if err := arg.DefineDataProperty("protocols", protocols, true, true, true); err != nil {
			return err
		}
		cb, err := l.sym(socket, ws.alpnCallback)
		if err != nil {
			return err
		}
		ws.f.At(name, 253, 49)
		selected, err := l.call(cb, socket, "socket[kALPNCallback]", arg)
		if err != nil {
			return err
		}
		if selected.IsUndefined() {
			return nil
		}
		ws.f.At(name, 261, 35)
		index, err := l.invoke(protocols, "indexOf", "protocols.indexOf", selected)
		if err != nil {
			return err
		}
		if index.StrictEquals(l.num(-1)) {
			ws.f.At(name, 263, 11)
			return l.throwNew("ERR_TLS_ALPN_CALLBACK_INVALID_RESULT", selected, protocols)
		}
		at, err := index.ToNumber()
		if err != nil {
			return err
		}
		total := 0.0
		for i := int64(0); float64(i) < at; i++ {
			p, err := protocols.GetIndex(i)
			if err != nil {
				return err
			}
			ws.f.At(name, 267, 40)
			n, err := l.get(p, "length")
			if err != nil {
				return err
			}
			x, err := n.ToNumber()
			if err != nil {
				return err
			}
			total += 1 + x
		}
		out = l.num(total)
		return nil
	})
}

// requestOCSP asks the server's OCSPRequest listeners for the response to staple, when the client
// asked for one; requestOCSPDone answers the handle either way.
func (l *tlsLib) requestOCSP(socket, info js.Value) (out js.Value, err error) {
	ws := l.ws
	const name = "requestOCSP"
	return out, ws.f.In(name, 274, 13, func() error {
		done := func(line, col int) error {
			ws.f.At(name, line, col)
			var err error
			out, err = l.requestOCSPDone(socket)
			return err
		}
		asked, err := l.get(info, "OCSPRequest")
		if err != nil {
			return err
		}
		var server js.Value
		if asked.ToBoolean() {
			ws.f.At(name, 274, 37)
			if server, err = l.get(socket, "server"); err != nil {
				return err
			}
		}
		if !server.ToBoolean() {
			return done(275, 12)
		}
		ws.f.At(name, 277, 28)
		handle, err := l.get(socket, "_handle")
		if err != nil {
			return err
		}
		ctx, err := l.get(handle, "sni_context")
		if err != nil {
			return err
		}
		if !ctx.ToBoolean() {
			ws.f.At(name, 280, 25)
			if ctx, err = l.get(server, "_sharedCreds"); err != nil {
				return err
			}
			if !ctx.ToBoolean() {
				return done(285, 14)
			}
		}
		ws.f.At(name, 289, 11)
		inner, err := l.get(ctx, "context")
		if err != nil {
			return err
		}
		if inner.ToBoolean() {
			ctx = inner
		}
		ws.f.At(name, 292, 21)
		if server, err = l.get(socket, "server"); err != nil {
			return err
		}
		count, err := l.invoke(server, "listenerCount", "socket.server.listenerCount", l.key("OCSPRequest"))
		if err != nil {
			return err
		}
		if count.StrictEquals(l.num(0)) {
			return done(293, 12)
		}
		state, err := l.r.NewArray(socket, l.r.Bool(false))
		if err != nil {
			return err
		}
		onOCSP, err := l.closure(&ws.ocspDoneT, "onOCSP", 2, l.ocspDone, state)
		if err != nil {
			return err
		}
		if err := l.debugLog(l.msg("server oncertcb emit OCSPRequest")); err != nil {
			return err
		}
		if server, err = l.get(socket, "server"); err != nil {
			return err
		}
		emit, err := l.get(server, "emit")
		if err != nil {
			return err
		}
		ws.f.At(name, 317, 26)
		cert, err := l.invoke(ctx, "getCertificate", "ctx.getCertificate")
		if err != nil {
			return err
		}
		ws.f.At(name, 318, 26)
		issuer, err := l.invoke(ctx, "getIssuer", "ctx.getIssuer")
		if err != nil {
			return err
		}
		ws.f.At(name, 316, 17)
		_, err = l.call(emit, server, "socket.server.emit", l.key("OCSPRequest"), cert, issuer, onOCSP)
		return err
	})
}

// ocspDone is requestOCSP's onOCSP(err, response): the response is stapled.
func (l *tlsLib) ocspDone(c js.FunctionCall) (out js.Value, err error) {
	ws, state := l.ws, c.Data
	const name = "onOCSP"
	errArg, response := c.Argument(0), c.Argument(1)
	return out, ws.f.In(name, 298, 5, func() error {
		socket, err := state.GetIndex(0)
		if err != nil {
			return err
		}
		ran, err := state.GetIndex(1)
		if err != nil {
			return err
		}
		if err := l.debugLog(func() ([]js.Value, error) {
			handle, err := l.get(socket, "_handle")
			if err != nil {
				return nil, err
			}
			return []js.Value{l.key("server OCSPRequest done"), l.key("handle?"), l.r.Bool(handle.ToBoolean()),
				l.key("once?"), ran, l.key("response?"), l.r.Bool(response.ToBoolean()), l.key("err?"), errArg}, nil
		}); err != nil {
			return err
		}
		if ran, err := l.once(state, 1); err != nil {
			return err
		} else if ran {
			out, err = l.destroyWith(socket, "socket.destroy", name, 301, 29, 21, "ERR_MULTIPLE_CALLBACK", js.Value{})
			return err
		}
		if errArg.ToBoolean() {
			out, err = l.destroyWith(socket, "socket.destroy", name, 305, 0, 21, "", errArg)
			return err
		}
		handle, err := l.get(socket, "_handle")
		if err != nil {
			return err
		}
		if handle.IsNull() {
			out, err = l.destroyWith(socket, "socket.destroy", name, 308, 29, 21, "ERR_SOCKET_CLOSED", js.Value{})
			return err
		}
		if response.ToBoolean() {
			ws.f.At(name, 311, 22)
			if _, err := l.invoke(handle, "setOCSPResponse", "socket._handle.setOCSPResponse", response); err != nil {
				return err
			}
		}
		ws.f.At(name, 312, 5)
		_, err = l.requestOCSPDone(socket)
		return err
	})
}

// requestOCSPDone ends the certificate callback (certCbDone); what that throws destroys the socket.
func (l *tlsLib) requestOCSPDone(socket js.Value) (js.Value, error) {
	ws := l.ws
	const name = "requestOCSPDone"
	return js.Value{}, ws.f.In(name, 323, 3, func() error {
		if err := l.debugLog(l.msg("server certcb done")); err != nil {
			return err
		}
		handle, err := l.get(socket, "_handle")
		if err == nil {
			ws.f.At(name, 325, 20)
			_, err = l.invoke(handle, "certCbDone", "socket._handle.certCbDone")
		}
		if err == nil {
			return nil
		}
		e, ok := goutil.Thrown(err)
		if !ok {
			return err
		}
		if err := l.debugLog(func() ([]js.Value, error) { return []js.Value{l.key("server certcb done errored"), e}, nil }); err != nil {
			return err
		}
		ws.f.At(name, 328, 12)
		_, err = l.invoke(socket, "destroy", "socket.destroy", e)
		return err
	})
}

// onNewSessionClient is the client's onnewsession: the session goes to 'session' listeners once
// the server is verified, else waits for it.
func (l *tlsLib) onNewSessionClient(c js.FunctionCall) (js.Value, error) {
	ws, this, session := l.ws, c.This, c.Argument(1)
	const name = "onnewsessionclient"
	return js.Value{}, ws.f.Method(name, 333, 3, this, ws.onnewsessionclient, func() error {
		if err := l.debugLog(l.msg("client emit session")); err != nil {
			return err
		}
		owner, err := l.owner(this)
		if err != nil {
			return err
		}
		verified, err := l.sym(owner, ws.isVerified)
		if err != nil {
			return err
		}
		if !verified.ToBoolean() {
			return l.setSym(owner, ws.pendingSession, session)
		}
		ws.f.At(name, 336, 11)
		_, err = l.invoke(owner, "emit", "owner.emit", l.key("session"), session)
		return err
	})
}

// onNewSession is the server's onnewsession: newSession listeners store the session, and the
// handshake goes on when they call done.
func (l *tlsLib) onNewSession(c js.FunctionCall) (js.Value, error) {
	r, ws, this := l.r, l.ws, c.This
	sessionID, session := c.Argument(0), c.Argument(1)
	const name = "onnewsession"
	return js.Value{}, ws.f.Method(name, 343, 3, this, ws.onnewsession, func() error {
		if err := l.debugLog(l.msg("onnewsession")); err != nil {
			return err
		}
		owner, err := l.owner(this)
		if err != nil {
			return err
		}
		ws.f.At(name, 349, 13)
		server, err := l.get(owner, "server")
		if err != nil || !server.ToBoolean() {
			return err
		}
		state, err := r.NewArray(this, owner, r.Bool(false))
		if err != nil {
			return err
		}
		done, err := l.closure(&ws.newSessionDoneT, "done", 0, l.newSessionDone, state)
		if err != nil {
			return err
		}
		if err := l.set(owner, "_newSessionPending", r.Bool(true)); err != nil {
			return err
		}
		ws.f.At(name, 371, 21)
		if server, err = l.get(owner, "server"); err != nil {
			return err
		}
		emitted, err := l.invoke(server, "emit", "owner.server.emit", l.key("newSession"), sessionID, session, done)
		if err != nil || emitted.ToBoolean() {
			return err
		}
		ws.f.At(name, 372, 5)
		_, err = r.Call(done, js.Value{})
		return err
	})
}

// newSessionDone is onnewsession's done: the handle hears the session is stored, and a socket
// whose handshake finished meanwhile finishes its setup.
func (l *tlsLib) newSessionDone(c js.FunctionCall) (out js.Value, err error) {
	r, ws, state := l.r, l.ws, c.Data
	const name = "done"
	return out, ws.f.In(name, 354, 5, func() error {
		if err := l.debugLog(l.msg("onnewsession done")); err != nil {
			return err
		}
		handle, err := state.GetIndex(0)
		if err != nil {
			return err
		}
		owner, err := state.GetIndex(1)
		if err != nil {
			return err
		}
		if ran, err := l.once(state, 2); err != nil || ran {
			return err
		}
		h, err := l.get(owner, "_handle")
		if err != nil {
			return err
		}
		if h.IsNull() {
			out, err = l.destroyWith(owner, "owner.destroy", name, 360, 28, 20, "ERR_SOCKET_CLOSED", js.Value{})
			return err
		}
		ws.f.At(name, 362, 10)
		if _, err := l.invoke(handle, "newSessionDone", "this.newSessionDone"); err != nil {
			return err
		}
		if err := l.set(owner, "_newSessionPending", r.Bool(false)); err != nil {
			return err
		}
		pending, err := l.get(owner, "_securePending")
		if err != nil {
			return err
		}
		if pending.ToBoolean() {
			ws.f.At(name, 366, 13)
			if _, err := l.invoke(owner, "_finishInit", "owner._finishInit"); err != nil {
				return err
			}
		}
		return l.set(owner, "_securePending", r.Bool(false))
	})
}

// onPskServerCallback is the server's PSK callback (identity, maxPskLen): the socket's
// pskCallback gives the key, a buffer or { psk }.
func (l *tlsLib) onPskServerCallback(c js.FunctionCall) (out js.Value, err error) {
	ws, this := l.ws, c.This
	identity, maxLen := c.Argument(0), c.Argument(1)
	const name = "onPskServerCallback"
	return out, ws.f.Method(name, 376, 17, this, ws.onPskServer, func() error {
		owner, err := l.owner(this)
		if err != nil {
			return err
		}
		cb, err := l.sym(owner, ws.pskCallback)
		if err != nil {
			return err
		}
		ws.f.At(name, 377, 34)
		ret, err := l.call(cb, owner, "owner[kPskCallback]", owner, identity)
		if err != nil || ret.IsNullish() {
			return err
		}
		ws.f.At(name, 382, 7)
		view, err := l.isView(ret)
		if err != nil {
			return err
		}
		psk := ret
		if !view {
			if !ret.IsObject() || ret.IsFunction() {
				ws.f.At(name, 386, 13)
				return nerrors.ArgType(l.r, "ret", []string{"Object", "Buffer", "TypedArray", "DataView"}, ret)
			}
			if psk, err = l.get(ret, "psk"); err != nil {
				return err
			}
			ws.f.At(name, 393, 5)
			if err := nerrors.ValidateBuffer(l.r, psk, "psk"); err != nil {
				return err
			}
		}
		if err := l.checkLength(psk, maxLen, name, 397, "psk", "Pre-shared key exceeds "); err != nil {
			return err
		}
		out = psk
		return nil
	})
}

// checkLength throws ERR_INVALID_ARG_VALUE(arg, v, `${prefix}${max} bytes`), new at line:11 of the
// function name, when v's length is over max.
func (l *tlsLib) checkLength(v, max js.Value, name string, line int, arg, prefix string) error {
	n, err := l.get(v, "length")
	if err != nil {
		return err
	}
	over, err := less(max, n)
	if err != nil || !over {
		return err
	}
	m, err := max.ToString()
	if err != nil {
		return err
	}
	l.ws.f.At(name, line, 11)
	return nerrors.ArgValue(l.r, arg, v, prefix+m+" bytes")
}

// isView is isArrayBufferView(v).
func (l *tlsLib) isView(v js.Value) (bool, error) {
	is, err := l.r.Call(l.isArrayBufferView, js.Value{}, v)
	return is.ToBoolean(), err
}

// onPskClientCallback is the client's PSK callback (hint, maxPskLen, maxIdentityLen): the
// socket's pskCallback gives { psk, identity }.
func (l *tlsLib) onPskClientCallback(c js.FunctionCall) (out js.Value, err error) {
	r, ws, this := l.r, l.ws, c.This
	hint, maxPsk, maxIdentity := c.Argument(0), c.Argument(1), c.Argument(2)
	const name = "onPskClientCallback"
	return out, ws.f.Method(name, 408, 17, this, ws.onPskClient, func() error {
		owner, err := l.owner(this)
		if err != nil {
			return err
		}
		cb, err := l.sym(owner, ws.pskCallback)
		if err != nil {
			return err
		}
		ws.f.At(name, 409, 34)
		ret, err := l.call(cb, owner, "owner[kPskCallback]", hint)
		if err != nil || ret.IsNullish() {
			return err
		}
		ws.f.At(name, 413, 3)
		if err := nerrors.ValidateObject(r, ret, "ret", 0); err != nil {
			return err
		}
		psk, err := l.get(ret, "psk")
		if err != nil {
			return err
		}
		ws.f.At(name, 415, 3)
		if err := nerrors.ValidateBuffer(r, psk, "psk"); err != nil {
			return err
		}
		if psk, err = l.get(ret, "psk"); err != nil {
			return err
		}
		n, err := l.get(psk, "length")
		if err != nil {
			return err
		}
		if over, err := less(maxPsk, n); err != nil {
			return err
		} else if over {
			value, err := l.get(ret, "psk")
			if err != nil {
				return err
			}
			m, err := maxPsk.ToString()
			if err != nil {
				return err
			}
			ws.f.At(name, 417, 11)
			return nerrors.ArgValue(r, "psk", value, "Pre-shared key exceeds "+m+" bytes")
		}
		identity, err := l.get(ret, "identity")
		if err != nil {
			return err
		}
		ws.f.At(name, 424, 3)
		if err := nerrors.ValidateString(r, identity, "identity"); err != nil {
			return err
		}
		if identity, err = l.get(ret, "identity"); err != nil {
			return err
		}
		ws.f.At(name, 425, 14)
		size, err := l.invoke(l.buffer, "byteLength", "Buffer.byteLength", identity)
		if err != nil {
			return err
		}
		if over, err := less(maxIdentity, size); err != nil {
			return err
		} else if over {
			value, err := l.get(ret, "identity")
			if err != nil {
				return err
			}
			m, err := maxIdentity.ToString()
			if err != nil {
				return err
			}
			ws.f.At(name, 426, 11)
			return nerrors.ArgValue(r, "identity", value, "PSK identity exceeds "+m+" bytes")
		}
		if psk, err = l.get(ret, "psk"); err != nil {
			return err
		}
		if identity, err = l.get(ret, "identity"); err != nil {
			return err
		}
		if out, err = r.NewObject(); err != nil {
			return err
		}
		if err := out.DefineDataProperty("psk", psk, true, true, true); err != nil {
			return err
		}
		return out.DefineDataProperty("identity", identity, true, true, true)
	})
}

// onKeylog is onkeylog(line): the socket's 'keylog' event.
func (l *tlsLib) onKeylog(c js.FunctionCall) (js.Value, error) {
	return l.ownerEmit(c, "onkeylog", "onkeylog", 437, l.ws.onkeylog, "keylog")
}

// onOCSPResponse is onocspresponse(resp): the client socket's 'OCSPResponse' event.
func (l *tlsLib) onOCSPResponse(c js.FunctionCall) (js.Value, error) {
	return l.ownerEmit(c, "onocspresponse", "client onocspresponse", 442, l.ws.onocspresponse, "OCSPResponse")
}

// ownerEmit is `debug(text); this[owner_symbol].emit(event, arg)` of the function name, the debug
// call on line and the emit on the next.
func (l *tlsLib) ownerEmit(c js.FunctionCall, name, text string, line int, callee js.Value, event string) (js.Value, error) {
	ws, this, arg := l.ws, c.This, c.Argument(0)
	return js.Value{}, ws.f.Method(name, line, 3, this, callee, func() error {
		if err := l.debugLog(l.msg(text)); err != nil {
			return err
		}
		owner, err := l.owner(this)
		if err != nil {
			return err
		}
		ws.f.At(name, line+1, 22)
		_, err = l.invoke(owner, "emit", "this[owner_symbol].emit", l.key(event), arg)
		return err
	})
}

// onError is onerror(err), the session's failure: before the handshake finishes it destroys the
// socket; after, the error is the socket's, but a server ignores a client's missing certificate
// when it rejects unauthorized ones.
func (l *tlsLib) onError(c js.FunctionCall) (js.Value, error) {
	r, ws, this, e := l.r, l.ws, c.This, c.Argument(0)
	const name = "onerror"
	return js.Value{}, ws.f.Method(name, 447, 17, this, ws.onerror, func() error {
		owner, err := l.owner(this)
		if err != nil {
			return err
		}
		if err := l.debugLog(func() ([]js.Value, error) {
			opts, err := l.get(owner, "_tlsOptions")
			if err != nil {
				return nil, err
			}
			who := l.key("unknown")
			if opts.IsObject() {
				if who, err = l.side(owner); err != nil {
					return nil, err
				}
			}
			had, err := l.get(owner, "_hadError")
			return []js.Value{l.key("%s onerror %s had? %j"), who, e, had}, err
		}); err != nil {
			return err
		}
		had, err := l.get(owner, "_hadError")
		if err != nil || had.ToBoolean() {
			return err
		}
		if err := l.set(owner, "_hadError", r.Bool(true)); err != nil {
			return err
		}
		established, err := l.get(owner, "_secureEstablished")
		if err != nil {
			return err
		}
		if !established.ToBoolean() {
			if err := l.set(owner, "_closeAfterHandlingError", r.Bool(true)); err != nil {
				return err
			}
			ws.f.At(name, 467, 11)
			_, err := l.invoke(owner, "destroy", "owner.destroy", e)
			return err
		}
		ignore := false
		opts, err := l.get(owner, "_tlsOptions")
		if err != nil {
			return err
		}
		if !opts.IsNullish() {
			server, err := l.get(opts, "isServer")
			if err != nil {
				return err
			}
			if server.ToBoolean() {
				reject, err := l.get(owner, "_rejectUnauthorized")
				if err != nil {
					return err
				}
				if reject.ToBoolean() {
					re, err := l.regExp("peer did not return a certificate", "")
					if err != nil {
						return err
					}
					ws.f.At(name, 470, 61)
					message, err := l.get(e, "message")
					if err != nil {
						return err
					}
					ws.f.At(name, 470, 50)
					matched, err := l.invoke(re, "test", "/peer did not return a certificate/.test", message)
					if err != nil {
						return err
					}
					ignore = matched.ToBoolean()
				}
			}
		}
		if ignore {
			ws.f.At(name, 472, 11)
			_, err := l.invoke(owner, "destroy", "owner.destroy")
			return err
		}
		ws.f.At(name, 475, 11)
		_, err = l.invoke(owner, "_emitTLSError", "owner._emitTLSError", e)
		return err
	})
}

// initReadCb is initRead(tlsSocket, socket), on the tick after a TLSSocket is made: what the socket
// underneath had buffered goes to the session, and reading starts.
func (l *tlsLib) initReadCb(c js.FunctionCall) (js.Value, error) {
	r, ws := l.r, l.ws
	tlsSocket, socket := c.Argument(0), c.Argument(1)
	const name = "initRead"
	return js.Value{}, ws.f.In(name, 482, 3, func() error {
		if err := l.debugLog(func() ([]js.Value, error) {
			who, err := l.side(tlsSocket)
			if err != nil {
				return nil, err
			}
			handle, err := l.get(tlsSocket, "_handle")
			if err != nil {
				return nil, err
			}
			buffered := r.Bool(false)
			if socket.ToBoolean() {
				if buffered, err = l.get(socket, "readableLength"); err != nil {
					return nil, err
				}
			}
			return []js.Value{l.key("%s initRead"), who, l.key("handle?"), r.Bool(handle.ToBoolean()), l.key("buffered?"), buffered}, nil
		}); err != nil {
			return err
		}
		handle, err := l.get(tlsSocket, "_handle")
		if err != nil || !handle.ToBoolean() {
			return err
		}
		if !socket.IsNullish() {
			ws.f.At(name, 492, 15)
			buffered, err := l.get(socket, "readableLength")
			if err != nil {
				return err
			}
			if buffered.ToBoolean() {
				for {
					ws.f.At(name, 494, 26)
					buf, err := l.invoke(socket, "read", "socket.read")
					if err != nil {
						return err
					}
					if buf.IsNull() {
						break
					}
					if handle, err = l.get(tlsSocket, "_handle"); err != nil {
						return err
					}
					ws.f.At(name, 495, 25)
					if _, err := l.invoke(handle, "receive", "tlsSocket._handle.receive", buf); err != nil {
						return err
					}
				}
			}
		}
		ws.f.At(name, 498, 13)
		_, err = l.invoke(tlsSocket, "read", "tlsSocket.read", l.num(0))
		return err
	})
}
