package tls

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// _tls_wrap's TLSSocket: a net.Socket over a TLSWrap, whose handle is the session over the stream
// handle underneath (a TCP or pipe handle, or JSStreamSocket's for a JS duplex).

// handleOf is this._handle.
func (l *tlsLib) handleOf(this js.Value) (js.Value, error) { return l.get(this, "_handle") }

// handleCall is this._handle.method(...args), the call at line:col of the function name.
func (l *tlsLib) handleCall(this js.Value, name string, line, col int, method string, args ...js.Value) (js.Value, error) {
	h, err := l.handleOf(this)
	if err != nil {
		return js.Value{}, err
	}
	l.ws.f.At(name, line, col)
	return l.invoke(h, method, "this._handle."+method, args...)
}

// callOn is o.method(...args), the call at line:col of the function name.
func (l *tlsLib) callOn(name string, line, col int, o js.Value, method, expr string, args ...js.Value) (js.Value, error) {
	l.ws.f.At(name, line, col)
	return l.invoke(o, method, expr, args...)
}

// optionOf is this._tlsOptions[key].
func (l *tlsLib) optionOf(this js.Value, key string) (js.Value, error) {
	opts, err := l.get(this, "_tlsOptions")
	if err != nil {
		return js.Value{}, err
	}
	return l.get(opts, key)
}

// apply is ReflectApply(fn, this, args): a call, or for no function Reflect.apply's own TypeError.
func (l *tlsLib) apply(fn, this js.Value, args ...js.Value) (js.Value, error) {
	if fn.IsFunction() {
		return l.r.Call(fn, this, args...)
	}
	list, err := l.r.NewArray(args...)
	if err != nil {
		return js.Value{}, err
	}
	return l.r.Call(l.ws.reflectApply, js.Value{}, fn, this, list)
}

// truthy is v's ToBoolean as a JS value.
func (l *tlsLib) truthy(v js.Value) js.Value { return l.r.Bool(v.ToBoolean()) }

// defineTLSSocket makes TLSSocket, a net.Socket, and exports it.
func (l *tlsLib) defineTLSSocket(exports js.Value) error {
	r, ws := l.r, l.ws
	ctor, err := r.NewLentConstructor("TLSSocket", l.tlsSocketCtor)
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
	ws.tlsSocket, ws.tlsSocketProto = ctor.Keep(), proto.Keep()
	netSocket, err := l.get(ws.net, "Socket")
	if err != nil {
		return err
	}
	netProto, err := l.get(netSocket, "prototype")
	if err != nil {
		return err
	}
	if err := proto.SetPrototype(netProto); err != nil {
		return err
	}
	if err := ctor.SetPrototype(netSocket); err != nil {
		return err
	}
	return l.set(exports, "TLSSocket", ctor)
}

// defineTLSSocketMethods puts TLSSocket's methods on its prototype, in node's order.
func (l *tlsLib) defineTLSSocketMethods() error {
	r, ws := l.r, l.ws
	for _, m := range []struct {
		key    any
		name   string
		length int
		fn     js.Func
	}{
		{"disableRenegotiation", "disableRenegotiation", 0, l.disableRenegotiationJS},
		{"_wrapHandle", "", 3, l.wrapHandleJS},
		{ws.reinitializeHandle, "reinitializeHandle", 1, l.reinitializeHandleJS},
		{"_destroySSL", "_destroySSL", 0, l.destroySSLJS},
		{"_init", "", 2, l.initJS},
		{"renegotiate", "", 2, l.renegotiateJS},
		{"exportKeyingMaterial", "", 3, l.exportKeyingMaterialJS},
		{"setMaxSendFragment", "setMaxSendFragment", 1, l.setMaxSendFragmentJS},
		{"_handleTimeout", "", 0, l.handleTimeoutJS},
		{"_emitTLSError", "", 1, l.emitTLSErrorJS},
		{"_tlsError", "", 1, l.tlsErrorJS},
		{"_releaseControl", "", 0, l.releaseControlJS},
		{"_finishInit", "", 0, l.finishInitJS},
		{"_start", "", 0, l.startJS},
		{"setServername", "", 1, l.setServernameJS},
		{"setSession", "", 1, l.setSessionJS},
		{"getPeerCertificate", "", 1, l.getPeerCertificateJS},
		{"getCertificate", "", 0, l.getCertificateJS},
		{"getPeerX509Certificate", "", 1, l.getPeerX509CertificateJS},
		{"getX509Certificate", "", 0, l.getX509CertificateJS},
		{"setKeyCert", "", 1, l.setKeyCertJS},
	} {
		f, err := goutil.LentFunction(r, m.name, m.length, m.fn)
		if err != nil {
			return err
		}
		key, ok := m.key.(js.Value)
		if !ok {
			key = l.key(m.key.(string))
		}
		if err := goutil.Set(r, ws.tlsSocketProto, key, f); err != nil {
			return err
		}
	}
	for _, name := range []string{
		"getCipher", "getSharedSigalgs", "getEphemeralKeyInfo", "getFinished", "getPeerFinished",
		"getProtocol", "getSession", "getTLSTicket", "isSessionReused", "enableTrace",
	} {
		key := l.key(name)
		var proxy js.Value
		proxy, err := goutil.LentFunction(r, "socketMethodProxy", 0, func(c js.FunctionCall) (out js.Value, err error) {
			return out, ws.f.Method("socketMethodProxy", 1161, 9, c.This, proxy, func() error {
				h, err := l.handleOf(c.This)
				if err != nil || !h.ToBoolean() {
					out = l.null
					return err
				}
				method, err := goutil.Get(r, h, key)
				if err != nil {
					return err
				}
				ws.f.At("socketMethodProxy", 1162, 14)
				out, err = l.apply(method, h, c.Arguments...)
				return err
			})
		})
		if err != nil {
			return err
		}
		proxy = proxy.Keep()
		if err := goutil.Set(r, ws.tlsSocketProto, key, proxy); err != nil {
			return err
		}
	}
	return nil
}

// tlsSocketCtor is TLSSocket(socket, opts): the options copied, the TLSWrap made over socket's
// handle (or a new TCP or pipe handle, or JSStreamSocket's for a JS stream), net.Socket's
// constructor run on it, the session set up (_init), and on the next tick the reading started.
func (l *tlsLib) tlsSocketCtor(c js.FunctionCall) (js.Value, error) {
	r, ws, this := l.r, l.ws, c.This
	socket, opts := c.Argument(0), c.Argument(1)
	const name = "TLSSocket"
	constructed := !c.NewTarget.IsUndefined()
	at := func(line, col int) {
		if constructed {
			ws.f.ConstructAt(name, line, col)
		} else {
			ws.f.At(name, line, col)
		}
	}
	body := func() error {
		tlsOptions, err := r.NewObject()
		if err != nil {
			return err
		}
		if err := tlsOptions.CopyDataProperties(opts); err != nil {
			return err
		}
		enableTrace, err := l.get(tlsOptions, "enableTrace")
		if err != nil {
			return err
		}
		trace := ws.traceTLS
		if enableTrace.IsNullish() {
			if trace && !ws.tlsTracingWarned {
				ws.tlsTracingWarned = true
				at(514, 15)
				if _, err := l.invoke(l.process, "emitWarning", "process.emitWarning",
					l.key("Enabling --trace-tls can expose sensitive data in the resulting log.")); err != nil {
					return err
				}
			}
		} else {
			at(518, 5)
			if err := nerrors.ValidateBoolean(r, enableTrace, "options.enableTrace"); err != nil {
				return err
			}
			trace = enableTrace.ToBoolean()
		}
		protocols, err := l.get(tlsOptions, "ALPNProtocols")
		if err != nil {
			return err
		}
		if protocols.ToBoolean() {
			tlsExports, err := l.tls()
			if err != nil {
				return err
			}
			at(522, 9)
			if _, err := l.invoke(tlsExports, "convertALPNProtocols", "tls.convertALPNProtocols", protocols, tlsOptions); err != nil {
				return err
			}
		}
		fls, null := r.Bool(false), l.null
		for _, p := range []struct {
			key string
			v   js.Value
		}{
			{"_tlsOptions", tlsOptions}, {"_secureEstablished", fls}, {"_securePending", fls},
			{"_newSessionPending", fls}, {"_controlReleased", fls}, {"secureConnecting", r.Bool(true)},
			{"_SNICallback", null},
		} {
			if err := l.set(this, p.key, p.v); err != nil {
				return err
			}
		}
		if err := l.setSym(this, ws.alpnCallback, null); err != nil {
			return err
		}
		for _, p := range []struct {
			key string
			v   js.Value
		}{{"servername", null}, {"alpnProtocol", null}, {"authorized", fls}, {"authorizationError", null}} {
			if err := l.set(this, p.key, p.v); err != nil {
				return err
			}
		}
		for _, p := range []struct{ key, v js.Value }{{ws.res, null}, {ws.isVerified, fls}, {ws.pendingSession, null}} {
			if err := l.setSym(this, p.key, p.v); err != nil {
				return err
			}
		}

		wrap, handle := null, js.Value{}
		activeWrite := false
		if socket.ToBoolean() {
			netSocket, err := l.get(ws.net, "Socket")
			if err != nil {
				return err
			}
			isSocket, err := r.InstanceOf(socket, netSocket)
			if err != nil {
				return err
			}
			if isSocket {
				h, err := l.handleOf(socket)
				if err != nil {
					return err
				}
				isSocket = h.ToBoolean()
			}
			if isSocket {
				wrap = socket
			} else {
				at(554, 14)
				if wrap, err = r.Construct(ws.jsStreamSocket, ws.jsStreamSocket, socket); err != nil {
					return err
				}
			}
			if handle, err = l.handleOf(wrap); err != nil {
				return err
			}
			pending, err := l.get(wrap, "writableLength")
			if err != nil {
				return err
			}
			if activeWrite, err = less(l.num(0), pending); err != nil {
				return err
			}
		}
		if err := l.set(this, "encrypted", r.Bool(true)); err != nil {
			return err
		}

		netSocket, err := l.get(ws.net, "Socket")
		if err != nil {
			return err
		}
		at(570, 18)
		res, err := l.invoke(this, "_wrapHandle", "this._wrapHandle", wrap, handle, r.Bool(activeWrite))
		if err != nil {
			return err
		}
		var allowHalfOpen js.Value
		if socket.ToBoolean() {
			allowHalfOpen, err = l.get(socket, "allowHalfOpen")
		} else {
			allowHalfOpen, err = l.get(tlsOptions, "allowHalfOpen")
		}
		if err != nil {
			return err
		}
		socketOpts, err := r.NewObject()
		if err != nil {
			return err
		}
		for _, p := range []struct {
			key, from string
			v         js.Value
		}{
			{"handle", "", res}, {"allowHalfOpen", "", allowHalfOpen}, {"pauseOnCreate", "pauseOnConnect", js.Value{}},
			{"manualStart", "", r.Bool(true)}, {"highWaterMark", "highWaterMark", js.Value{}}, {"onread", "onread", js.Value{}},
			{"signal", "signal", js.Value{}},
		} {
			v := p.v
			if p.from != "" {
				if p.key == "onread" && socket.ToBoolean() {
					v = null
				} else if v, err = l.get(tlsOptions, p.from); err != nil {
					return err
				}
			}
			if err := socketOpts.DefineDataProperty(p.key, v, true, true, true); err != nil {
				return err
			}
		}
		at(569, 3)
		if _, err := l.apply(netSocket, this, socketOpts); err != nil {
			return err
		}
		h, err := l.handleOf(this)
		if err != nil {
			return err
		}
		if err := l.set(this, "ssl", h); err != nil {
			return err
		}
		tlsError, err := l.get(this, "_tlsError")
		if err != nil {
			return err
		}
		at(582, 8)
		if _, err := l.invoke(this, "on", "this.on", l.key("error"), tlsError); err != nil {
			return err
		}
		at(584, 8)
		if _, err := l.invoke(this, "_init", "this._init", socket, wrap); err != nil {
			return err
		}
		if trace {
			if h, err = l.handleOf(this); err != nil {
				return err
			}
			if h.ToBoolean() {
				at(587, 18)
				if _, err := l.invoke(h, "enableTrace", "this._handle.enableTrace"); err != nil {
					return err
				}
			}
		}
		if activeWrite {
			done, err := l.closure(&ws.writeDoneT, "", 1, l.prevWritesDone, this)
			if err != nil {
				return err
			}
			at(593, 10)
			if _, err := l.invoke(wrap, "write", "wrap.write", l.key(""), done); err != nil {
				return err
			}
		}
		at(605, 11)
		_, err = l.invoke(l.process, "nextTick", "process.nextTick", ws.initRead, this, socket)
		return err
	}
	if constructed {
		return js.Value{}, ws.f.Construct(name, 506, 22, this, body)
	}
	return js.Value{}, ws.f.Method(name, 506, 22, this, ws.tlsSocket, body)
}

// prevWritesDone is the constructor's (err) => ... on the empty write queued behind what the
// stream's previous owner wrote: TLS may write from then on.
func (l *tlsLib) prevWritesDone(c js.FunctionCall) (js.Value, error) {
	this, errArg := c.Data, c.Argument(0)
	return js.Value{}, l.ws.f.Method("", 594, 11, c.This, js.Value{}, func() error {
		if errArg.ToBoolean() {
			l.ws.f.At("", 595, 9)
			if err := l.debugLog(l.msg("error got before writing any tls data to the underlying stream")); err != nil {
				return err
			}
			l.ws.f.At("", 596, 14)
			_, err := l.invoke(this, "destroy", "this.destroy", errArg)
			return err
		}
		_, err := l.handleCall(this, "", 600, 20, "writesIssuedByPrevListenerDone")
		return err
	})
}

// disableRenegotiationJS is disableRenegotiation(): a renegotiation the client asks for is an error.
func (l *tlsLib) disableRenegotiationJS(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, l.setSym(c.This, l.ws.disableRenegotiation, l.r.Bool(true))
}

// wrapHandleJS is _wrapHandle(wrap, handle, wrapHasActiveWriteFromPrevOwner): the TLSWrap over
// handle (a new TCP or pipe handle when there is none) for the socket's secure context.
func (l *tlsLib) wrapHandleJS(c js.FunctionCall) (out js.Value, err error) {
	r, ws, this := l.r, l.ws, c.This
	wrap, handle, activeWrite := c.Argument(0), c.Argument(1), c.Argument(2)
	const name = "TLSSocket._wrapHandle"
	return out, ws.f.Method(name, 682, 19, this, js.Value{}, func() error {
		options, err := l.get(this, "_tlsOptions")
		if err != nil {
			return err
		}
		if !handle.ToBoolean() {
			pipe, err := l.get(options, "pipe")
			if err != nil {
				return err
			}
			ctor, constants, line := ws.tcp, ws.tcpConstants, 686
			if pipe.ToBoolean() {
				ctor, constants, line = ws.pipe, ws.pipeConstants, 685
			}
			kind, err := l.get(constants, "SOCKET")
			if err != nil {
				return err
			}
			ws.f.At(name, line, 7)
			if handle, err = r.Construct(ctor, ctor, kind); err != nil {
				return err
			}
			if err := l.setSym(handle, ws.ownerSymbol, this); err != nil {
				return err
			}
		}
		context, err := l.get(options, "secureContext")
		if err != nil {
			return err
		}
		if !context.ToBoolean() {
			if context, err = l.get(options, "credentials"); err != nil {
				return err
			}
		}
		if !context.ToBoolean() {
			tlsExports, err := l.tls()
			if err != nil {
				return err
			}
			ws.f.At(name, 693, 23)
			if context, err = l.invoke(tlsExports, "createSecureContext", "tls.createSecureContext", options); err != nil {
				return err
			}
		}
		streamBase, err := l.get(handle, "isStreamBase")
		if err != nil {
			return err
		}
		ws.f.At(name, 694, 3)
		if err := l.assertOK(streamBase.ToBoolean(), l.key("handle must be a StreamBase")); err != nil {
			return err
		}
		native, err := l.get(context, "context")
		if err != nil {
			return err
		}
		ok, err := r.InstanceOf(native, ws.nativeSecureContext)
		if err != nil {
			return err
		}
		if !ok {
			ws.f.At(name, 696, 11)
			return l.throwNew("ERR_TLS_INVALID_CONTEXT", "context")
		}
		if native, err = l.get(context, "context"); err != nil {
			return err
		}
		isServer, err := l.get(options, "isServer")
		if err != nil {
			return err
		}
		ws.f.At(name, 699, 24)
		res, err := l.invoke(ws.tlsWrapBinding, "wrap", "tls_wrap.wrap", handle, native, l.truthy(isServer), activeWrite)
		if err != nil {
			return err
		}
		reading, err := l.get(handle, "reading")
		if err != nil {
			return err
		}
		for _, p := range []struct {
			key string
			v   js.Value
		}{{"_parent", handle}, {"_parentWrap", wrap}, {"_secureContext", context}, {"reading", reading}} {
			if err := l.set(res, p.key, p.v); err != nil {
				return err
			}
		}
		if err := l.setSym(this, ws.res, res); err != nil {
			return err
		}
		ws.f.At(name, 707, 3)
		if err := l.defineHandleReading(this, handle); err != nil {
			return err
		}
		ws.f.At(name, 711, 12)
		count, err := l.invoke(this, "listenerCount", "this.listenerCount", l.key("close"), ws.onSocketCloseDestroySSL)
		if err != nil {
			return err
		}
		if count.StrictEquals(l.num(0)) {
			ws.f.At(name, 712, 10)
			if _, err := l.invoke(this, "on", "this.on", l.key("close"), ws.onSocketCloseDestroySSL); err != nil {
				return err
			}
		}
		if wrap.ToBoolean() {
			destroy, err := l.closure(&ws.wrapCloseT, "", 0, l.wrapClosed, this)
			if err != nil {
				return err
			}
			ws.f.At(name, 716, 10)
			if _, err := l.invoke(wrap, "on", "wrap.on", l.key("close"), destroy); err != nil {
				return err
			}
		}
		out = res
		return nil
	})
}

// wrapClosed is _wrapHandle's () => this.destroy(), the stream underneath having closed.
func (l *tlsLib) wrapClosed(c js.FunctionCall) (out js.Value, err error) {
	this := c.Data
	return out, l.ws.f.Method("", 716, 33, c.This, js.Value{}, func() error {
		out, err = l.invoke(this, "destroy", "this.destroy")
		return err
	})
}

// defineHandleReading makes handle.reading an accessor of socket[kRes].reading, so the TLSWrap
// holds no reference back to the handle through it.
func (l *tlsLib) defineHandleReading(socket, handle js.Value) error {
	ws := l.ws
	get, err := l.closure(&ws.readingGetT, "get", 0, l.readingGet, socket)
	if err != nil {
		return err
	}
	set, err := l.closure(&ws.readingSetT, "set", 1, l.readingSet, socket)
	if err != nil {
		return err
	}
	if !handle.IsObject() {
		return l.r.ThrowTypeError("Object.defineProperty called on non-object")
	}
	return handle.DefineAccessorProperty("reading", get, set, false, false)
}

// readingGet is defineHandleReading's get: socket[kRes].reading.
func (l *tlsLib) readingGet(c js.FunctionCall) (out js.Value, err error) {
	return out, l.ws.f.Method("get", 751, 27, c.This, js.Value{}, func() error {
		res, err := l.sym(c.Data, l.ws.res)
		if err != nil {
			return err
		}
		out, err = l.get(res, "reading")
		return err
	})
}

// readingSet is defineHandleReading's set: socket[kRes].reading = value.
func (l *tlsLib) readingSet(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, l.ws.f.Method("set", 754, 20, c.This, js.Value{}, func() error {
		res, err := l.sym(c.Data, l.ws.res)
		if err != nil {
			return err
		}
		return l.set(res, "reading", c.Argument(0))
	})
}

// reinitializeHandleJS is TLSSocket.prototype[kReinitializeHandle](handle): a connection that
// autoSelectFamily moved to another handle keeps its servername and session over a new TLSWrap.
func (l *tlsLib) reinitializeHandleJS(c js.FunctionCall) (js.Value, error) {
	ws, this, handle := l.ws, c.This, c.Argument(0)
	const name = "reinitializeHandle"
	return js.Value{}, ws.f.Method(name, 723, 30, this, js.Value{}, func() error {
		saved := [2]js.Value{l.null, l.null}
		for i, m := range []struct {
			method string
			col    int
		}{{"getServername", 54}, {"getSession", 51}} {
			ssl, err := l.get(this, "ssl")
			if err != nil {
				return err
			}
			if ssl.ToBoolean() {
				if saved[i], err = l.handleCall(this, name, 723+i, m.col, m.method); err != nil {
					return err
				}
			}
		}
		ws.f.At(name, 726, 22)
		wrapped, err := l.invoke(this, "_wrapHandle", "this._wrapHandle", l.null, handle, l.r.Bool(false))
		if err != nil {
			return err
		}
		if err := l.set(this, "handle", wrapped); err != nil {
			return err
		}
		h, err := l.handleOf(this)
		if err != nil {
			return err
		}
		if err := l.set(this, "ssl", h); err != nil {
			return err
		}
		netProto, err := l.path(ws.net, "Socket", "prototype")
		if err != nil {
			return err
		}
		reinit, err := l.sym(netProto, ws.reinitializeHandle)
		if err != nil {
			return err
		}
		wrapped, err = l.get(this, "handle")
		if err != nil {
			return err
		}
		ws.f.At(name, 729, 45)
		if _, err := l.invoke(reinit, "call", "net.Socket.prototype[kReinitializeHandle].call", this, wrapped); err != nil {
			return err
		}
		ws.f.At(name, 730, 8)
		if _, err := l.invoke(this, "_init", "this._init"); err != nil {
			return err
		}
		trace, err := l.optionOf(this, "enableTrace")
		if err != nil {
			return err
		}
		if trace.ToBoolean() {
			if _, err := l.handleCall(this, name, 733, 18, "enableTrace"); err != nil {
				return err
			}
		}
		if saved[1].ToBoolean() {
			if _, err := l.callOn(name, 737, 10, this, "setSession", "this.setSession", saved[1]); err != nil {
				return err
			}
		}
		if saved[0].ToBoolean() {
			_, err := l.callOn(name, 741, 10, this, "setServername", "this.setServername", saved[0])
			return err
		}
		return nil
	})
}

// onSocketCloseDestroySSLCb is onSocketCloseDestroySSL, the socket's 'close' listener: the SSL
// goes on the next turn, off OpenSSL's stack.
func (l *tlsLib) onSocketCloseDestroySSLCb(c js.FunctionCall) (js.Value, error) {
	ws, this := l.ws, c.This
	return js.Value{}, ws.f.Method("onSocketCloseDestroySSL", 761, 3, this, ws.onSocketCloseDestroySSL, func() error {
		if _, err := l.r.Call(ws.setImmediate, js.Value{}, ws.destroySSL, this); err != nil {
			return err
		}
		return l.setSym(this, ws.res, l.null)
	})
}

// destroySSLCb is destroySSL(self): self._destroySSL().
func (l *tlsLib) destroySSLCb(c js.FunctionCall) (js.Value, error) {
	self := c.Argument(0)
	return js.Value{}, l.ws.f.In("destroySSL", 766, 8, func() error {
		_, err := l.invoke(self, "_destroySSL", "self._destroySSL")
		return err
	})
}

// destroySSLJS is _destroySSL(): the session's SSL goes, with a single-use context's.
func (l *tlsLib) destroySSLJS(c js.FunctionCall) (js.Value, error) {
	ws, this := l.ws, c.This
	const name = "_destroySSL"
	return js.Value{}, ws.f.Method(name, 770, 3, this, js.Value{}, func() error {
		ssl, err := l.get(this, "ssl")
		if err != nil || !ssl.ToBoolean() {
			return err
		}
		ws.f.At(name, 771, 12)
		if _, err := l.invoke(ssl, "destroySSL", "this.ssl.destroySSL"); err != nil {
			return err
		}
		if ssl, err = l.get(this, "ssl"); err != nil {
			return err
		}
		if err := l.closeSingleUse(ssl, name, 772, 12, 773, 37); err != nil {
			return err
		}
		if err := l.set(this, "ssl", l.null); err != nil {
			return err
		}
		if err := l.setSym(this, ws.pendingSession, l.null); err != nil {
			return err
		}
		return l.setSym(this, ws.isVerified, l.r.Bool(false))
	})
}

// keylogNewListenerCb is keylogNewListener(event): the first 'keylog' listener turns the handle's
// keylog callback on, once.
func (l *tlsLib) keylogNewListenerCb(c js.FunctionCall) (js.Value, error) {
	return l.enableOnListener(c, "keylogNewListener", "keylog", 786, "enableKeylogCallback", l.ws.keylogNewListener)
}

// newListenerCb is newListener(event): the first 'session' listener turns the handle's session
// callbacks on, once.
func (l *tlsLib) newListenerCb(c js.FunctionCall) (js.Value, error) {
	return l.enableOnListener(c, "newListener", "session", 798, "enableSessionCallbacks", l.ws.newListener)
}

// enableOnListener is a 'newListener' listener of the function name: for event, the handle's
// method (on line, the guard on the line before) and the listener's removal two lines down.
func (l *tlsLib) enableOnListener(c js.FunctionCall, name, event string, line int, method string, self js.Value) (js.Value, error) {
	this := c.This
	if !c.Argument(0).StrictEquals(l.key(event)) {
		return js.Value{}, nil
	}
	return js.Value{}, l.ws.f.Method(name, line, 3, this, self, func() error {
		h, err := l.handleOf(this)
		if err != nil || !h.ToBoolean() {
			return err
		}
		if _, err := l.callOn(name, line+1, 16, h, method, "this._handle."+method); err != nil {
			return err
		}
		_, err = l.callOn(name, line+4, 8, this, "removeListener", "this.removeListener", l.key("newListener"), self)
		return err
	})
}
