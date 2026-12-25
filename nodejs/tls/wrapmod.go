package tls

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// node 23.11.1's lib/_tls_wrap.js in Go: TLSSocket over the TLSWrap binding, the TLS Server and
// connect, and the callbacks the binding runs on a session's events, each in the frame node's has.

const wrapScript = "node:_tls_wrap"

func init() { builtin.RegisterInternal("_tls_wrap", loadWrap) }

// wrapState is _tls_wrap's: what it requires, its symbols and flags, and its functions.
type wrapState struct {
	f     *goutil.Frames
	debug *builtin.Debug

	tlsSocket, server                            js.Value
	net, common, jsStreamSocket                  js.Value
	tcp, pipe, tcpConstants, pipeConstants       js.Value
	tlsWrapBinding, tlsWrapProto                 js.Value
	ownerSymbol, reinitializeHandle, onPskSymbol js.Value
	captureRejection                             js.Value
	nativeSecureContext, x509, connReset         js.Value
	assert, setImmediate, appendFile, crypto     js.Value
	getAllowUnauthorized                         js.Value
	reflectApply, objectAssign, regExpCtor       js.Value
	traceTLS                                     bool
	tlsKeylog                                    js.Value

	connectOptions, disableRenegotiation, errorEmitted, handshakeTimeout js.Value
	res, sniCallback, alpnCallback, enableTrace, pskCallback             js.Value
	pskIdentityHint, pendingSession, isVerified                          js.Value

	ipServernameWarned, tlsTracingWarned    bool
	keylogWarned, keylogErrorWarned         bool
	noop, onhandshakestart, onhandshakedone js.Value
	loadSession, loadSNI, callALPN          js.Value
	onnewsessionclient, onnewsession        js.Value
	onPskServer, onPskClient                js.Value
	onkeylog, onocspresponse, onerror       js.Value
	keylogNewListener, newListener          js.Value
	onSocketCloseDestroySSL, destroySSL     js.Value
	initRead                                js.Value
	onServerSocketSecure, onSocketTLSError  js.Value
	onSocketKeylog, onSocketClose           js.Value
	tlsConnectionListener, defaultSNI       js.Value
	onConnectSecure, onConnectEnd           js.Value
	tlsSocketProto, serverProto             js.Value
	tlsWrapClose                            js.Value

	// templates of the closures node's functions make per call
	onSessionT, sniDoneT, ocspDoneT, newSessionDoneT, handshakeDoneT, keylogLineT, appendDoneT *js.FunctionTemplate
	closeDoneT, parentConnectT, wrapErrorT, writeDoneT, renegotiatedT, wrapCloseT              *js.FunctionTemplate
	readingGetT, readingSetT                                                                   *js.FunctionTemplate
}

func loadWrap(r *js.Runtime, module js.Value) error {
	l, err := libOf(r)
	if err != nil {
		return err
	}
	ws := &wrapState{f: goutil.NewFrames(r, wrapScript), debug: builtin.Debuglog(r, "tls")}
	l.ws = ws
	exports, err := module.Get("exports")
	if err != nil {
		return err
	}
	util, err := builtin.Require(r, "internal/util")
	if err != nil {
		return err
	}
	if _, err := l.invoke(util, "assertCrypto", "assertCrypto"); err != nil {
		return err
	}
	if err := l.wrapRequires(); err != nil {
		return err
	}
	if err := l.wrapSymbols(); err != nil {
		return err
	}
	if err := l.wrapFunctions(); err != nil {
		return err
	}
	if err := l.defineTLSSocket(exports); err != nil {
		return err
	}
	if err := l.proxyTLSWrap(); err != nil {
		return err
	}
	if err := l.defineTLSSocketMethods(); err != nil {
		return err
	}
	if err := l.defineServer(exports, util); err != nil {
		return err
	}
	return l.defineConnect(exports)
}

// keep is v kept past the scope it was made in, into *dst.
func keep(dst *js.Value, v js.Value, err error) error {
	if err == nil {
		*dst = v.Keep()
	}
	return err
}

// wrapRequires takes what _tls_wrap requires, in its order.
func (l *tlsLib) wrapRequires() error {
	r, ws := l.r, l.ws
	get := func(dst *js.Value, from js.Value, keys ...string) error {
		v, err := l.path(from, keys...)
		return keep(dst, v, err)
	}
	require := func(dst *js.Value, id string) (js.Value, error) {
		v, err := builtin.Require(r, id)
		if err == nil && dst != nil {
			*dst = v.Keep()
		}
		return v, err
	}
	binding := func(name string) (js.Value, error) { return builtin.Binding(r, name) }
	p, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	for _, x := range []struct {
		dst  *js.Value
		name string
	}{{&ws.objectAssign, "ObjectAssign"}, {&ws.reflectApply, "ReflectApply"}, {&ws.regExpCtor, "RegExp"}} {
		if err := get(x.dst, p, x.name); err != nil {
			return err
		}
	}
	timers, err := require(nil, "timers")
	if err != nil {
		return err
	}
	if err := get(&ws.setImmediate, timers, "setImmediate"); err != nil {
		return err
	}
	if _, err := require(&ws.assert, "internal/assert"); err != nil {
		return err
	}
	if _, err := require(&ws.crypto, "crypto"); err != nil {
		return err
	}
	events, err := require(nil, "events")
	if err != nil {
		return err
	}
	if err := get(&ws.captureRejection, events, "captureRejectionSymbol"); err != nil {
		return err
	}
	if _, err := require(&ws.net, "net"); err != nil {
		return err
	}
	if _, err := l.tls(); err != nil {
		return err
	}
	if _, err := require(&ws.common, "_tls_common"); err != nil {
		return err
	}
	inet, err := require(nil, "internal/net")
	if err != nil {
		return err
	}
	if err := get(&ws.reinitializeHandle, inet, "kReinitializeHandle"); err != nil {
		return err
	}
	if _, err := require(&ws.jsStreamSocket, "internal/js_stream_socket"); err != nil {
		return err
	}
	tcp, err := binding("tcp_wrap")
	if err != nil {
		return err
	}
	if err := get(&ws.tcp, tcp, "TCP"); err != nil {
		return err
	}
	if err := get(&ws.tcpConstants, tcp, "constants"); err != nil {
		return err
	}
	tlsWrap, err := binding("tls_wrap")
	if err != nil {
		return err
	}
	ws.tlsWrapBinding = tlsWrap.Keep()
	if err := get(&ws.tlsWrapProto, tlsWrap, "TLSWrap", "prototype"); err != nil {
		return err
	}
	pipe, err := binding("pipe_wrap")
	if err != nil {
		return err
	}
	if err := get(&ws.pipe, pipe, "Pipe"); err != nil {
		return err
	}
	if err := get(&ws.pipeConstants, pipe, "constants"); err != nil {
		return err
	}
	hooks, err := require(nil, "internal/async_hooks")
	if err != nil {
		return err
	}
	if err := get(&ws.ownerSymbol, hooks, "symbols", "owner_symbol"); err != nil {
		return err
	}
	if err := get(&ws.nativeSecureContext, l.cryptoBindingOf(), "SecureContext"); err != nil {
		return err
	}
	ierrors, err := require(nil, "internal/errors")
	if err != nil {
		return err
	}
	if err := get(&ws.connReset, ierrors, "ConnResetException"); err != nil {
		return err
	}
	symbols, err := binding("symbols")
	if err != nil {
		return err
	}
	if err := get(&ws.onPskSymbol, symbols, "onpskexchange"); err != nil {
		return err
	}
	options, err := require(nil, "internal/options")
	if err != nil {
		return err
	}
	if err := get(&ws.getAllowUnauthorized, options, "getAllowUnauthorized"); err != nil {
		return err
	}
	getOptionValue, err := l.get(options, "getOptionValue")
	if err != nil {
		return err
	}
	x509, err := require(nil, "internal/crypto/x509")
	if err != nil {
		return err
	}
	if err := get(&ws.x509, x509, "InternalX509Certificate"); err != nil {
		return err
	}
	trace, err := r.Call(getOptionValue, js.Value{}, l.key("--trace-tls"))
	if err != nil {
		return err
	}
	ws.traceTLS = trace.ToBoolean()
	keylog, err := r.Call(getOptionValue, js.Value{}, l.key("--tls-keylog"))
	if err := keep(&ws.tlsKeylog, keylog, err); err != nil {
		return err
	}
	fs, err := require(nil, "fs")
	if err != nil {
		return err
	}
	return get(&ws.appendFile, fs, "appendFile")
}

// wrapSymbols makes the module's symbols.
func (l *tlsLib) wrapSymbols() error {
	ws := l.ws
	for _, s := range []struct {
		dst  *js.Value
		desc string
	}{
		{&ws.connectOptions, "connect-options"}, {&ws.disableRenegotiation, "disable-renegotiation"},
		{&ws.errorEmitted, "error-emitted"}, {&ws.handshakeTimeout, "handshake-timeout"}, {&ws.res, "res"},
		{&ws.sniCallback, "snicallback"}, {&ws.alpnCallback, "alpncallback"}, {&ws.enableTrace, "enableTrace"},
		{&ws.pskCallback, "pskcallback"}, {&ws.pskIdentityHint, "pskidentityhint"},
		{&ws.pendingSession, "pendingSession"}, {&ws.isVerified, "verified"},
	} {
		v, err := l.r.NewSymbol(s.desc)
		if err := keep(s.dst, v, err); err != nil {
			return err
		}
	}
	return nil
}

// wrapFunctions makes the module's function declarations the binding and the sockets are handed.
func (l *tlsLib) wrapFunctions() error {
	ws := l.ws
	noop, err := l.arrow("noop", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
	if err := keep(&ws.noop, noop, err); err != nil {
		return err
	}
	for _, d := range []struct {
		dst    *js.Value
		name   string
		length int
		fn     js.Func
	}{
		{&ws.onhandshakestart, "onhandshakestart", 1, l.onHandshakeStart},
		{&ws.onhandshakedone, "onhandshakedone", 0, l.onHandshakeDone},
		{&ws.loadSession, "loadSession", 1, l.loadSessionCb},
		{&ws.loadSNI, "loadSNI", 1, l.loadSNICb},
		{&ws.callALPN, "callALPNCallback", 1, l.callALPNCallback},
		{&ws.onnewsessionclient, "onnewsessionclient", 2, l.onNewSessionClient},
		{&ws.onnewsession, "onnewsession", 2, l.onNewSession},
		{&ws.onPskServer, "onPskServerCallback", 2, l.onPskServerCallback},
		{&ws.onPskClient, "onPskClientCallback", 3, l.onPskClientCallback},
		{&ws.onkeylog, "onkeylog", 1, l.onKeylog},
		{&ws.onocspresponse, "onocspresponse", 1, l.onOCSPResponse},
		{&ws.onerror, "onerror", 1, l.onError},
		{&ws.initRead, "initRead", 2, l.initReadCb},
		{&ws.onSocketCloseDestroySSL, "onSocketCloseDestroySSL", 0, l.onSocketCloseDestroySSLCb},
		{&ws.destroySSL, "destroySSL", 1, l.destroySSLCb},
		{&ws.keylogNewListener, "keylogNewListener", 1, l.keylogNewListenerCb},
		{&ws.newListener, "newListener", 1, l.newListenerCb},
		{&ws.onServerSocketSecure, "onServerSocketSecure", 0, l.onServerSocketSecureCb},
		{&ws.onSocketTLSError, "onSocketTLSError", 1, l.onSocketTLSErrorCb},
		{&ws.onSocketKeylog, "onSocketKeylog", 1, l.onSocketKeylogCb},
		{&ws.onSocketClose, "onSocketClose", 1, l.onSocketCloseCb},
		{&ws.tlsConnectionListener, "tlsConnectionListener", 1, l.tlsConnectionListenerCb},
		{&ws.defaultSNI, "SNICallback", 2, l.sniCallbackCb},
		{&ws.onConnectSecure, "onConnectSecure", 0, l.onConnectSecureCb},
		{&ws.onConnectEnd, "onConnectEnd", 0, l.onConnectEndCb},
	} {
		v, err := l.fn(d.name, d.length, d.fn)
		if err := keep(d.dst, v, err); err != nil {
			return err
		}
	}
	return nil
}

// cryptoBindingOf is internalBinding('crypto').
func (l *tlsLib) cryptoBindingOf() js.Value {
	if !l.cryptoBinding.IsObject() {
		if b, err := builtin.Binding(l.r, "crypto"); err == nil {
			l.cryptoBinding = b.Keep()
		}
	}
	return l.cryptoBinding
}

// owner is handle[owner_symbol].
func (l *tlsLib) owner(handle js.Value) (js.Value, error) {
	return goutil.Get(l.r, handle, l.ws.ownerSymbol)
}

// sym is o[s], strict.
func (l *tlsLib) sym(o, s js.Value) (js.Value, error) { return goutil.Get(l.r, o, s) }

// setSym is o[s] = v, strict.
func (l *tlsLib) setSym(o, s, v js.Value) error { return goutil.Set(l.r, o, s, v) }

// codeError is `new codes[code](...args)`, made where the running frame stands.
func (l *tlsLib) codeError(code string, args ...js.Value) (js.Value, error) {
	return nerrors.New(l.r, "", code, args...)
}

// assertOK is internal/assert's assert(ok, message): a call node makes whatever ok is, which
// throws only when ok is false.
func (l *tlsLib) assertOK(ok bool, message js.Value) error {
	if ok {
		return nil
	}
	args := []js.Value{l.r.Bool(false)}
	if !message.IsUndefined() {
		args = append(args, message)
	}
	_, err := l.r.Call(l.ws.assert, js.Value{}, args...)
	return err
}

// debugLog is debug(...args) when NODE_DEBUG names tls; args makes the arguments only then.
func (l *tlsLib) debugLog(args func() ([]js.Value, error)) error {
	if !l.ws.debug.On() {
		return nil
	}
	vs, err := args()
	if err != nil {
		return err
	}
	return l.ws.debug.Log(vs...)
}

// side is 'server' or 'client', as node's debug lines name a socket by its options' isServer.
func (l *tlsLib) side(sock js.Value) (js.Value, error) {
	opts, err := l.get(sock, "_tlsOptions")
	if err != nil {
		return js.Value{}, err
	}
	server, err := l.get(opts, "isServer")
	if err != nil {
		return js.Value{}, err
	}
	if server.ToBoolean() {
		return l.key("server"), nil
	}
	return l.key("client"), nil
}

// proxyTLSWrap puts the handle methods a TLSWrap forwards to the stream under it on
// TLSWrap.prototype (makeMethodProxy), then its close.
func (l *tlsLib) proxyTLSWrap() error {
	r, ws := l.r, l.ws
	for _, name := range []string{
		"ref", "unref", "open", "bind", "listen", "connect", "bind6", "connect6", "getsockname",
		"getpeername", "setNoDelay", "setKeepAlive", "setSimultaneousAccepts", "setBlocking",
		"setPendingInstances",
	} {
		key := l.key(name)
		var proxy js.Value
		proxy, err := l.fn("methodProxy", 0, func(c js.FunctionCall) (out js.Value, err error) {
			return out, ws.f.Method("methodProxy", 623, 14, c.This, proxy, func() error {
				parent, err := l.get(c.This, "_parent")
				if err != nil {
					return err
				}
				method, err := goutil.Get(r, parent, key)
				if err != nil || !method.ToBoolean() {
					return err
				}
				ws.f.At("methodProxy", 624, 14)
				out, err = r.Call(method, parent, c.Arguments...)
				return err
			})
		})
		if err != nil {
			return err
		}
		proxy = proxy.Keep()
		if err := goutil.Set(r, ws.tlsWrapProto, key, proxy); err != nil {
			return err
		}
	}
	closeFn, err := l.fn("close", 1, l.tlsWrapClose)
	if err := keep(&ws.tlsWrapClose, closeFn, err); err != nil {
		return err
	}
	return goutil.Set(r, ws.tlsWrapProto, l.key("close"), ws.tlsWrapClose)
}

// tlsWrapClose is TLSWrap.prototype.close(cb): the stream under the session closes, then the
// session's SSL goes (destroySSL, and a single-use context's close), then cb.
func (l *tlsLib) tlsWrapClose(c js.FunctionCall) (out js.Value, err error) {
	r, ws, this := l.r, l.ws, c.This
	return out, ws.f.Method("close", 634, 12, this, ws.tlsWrapClose, func() error {
		ssl := js.Value{}
		owner, err := l.owner(this)
		if err != nil {
			return err
		}
		if owner.ToBoolean() {
			ws.f.At("close", 635, 5)
			if ssl, err = l.get(owner, "ssl"); err != nil {
				return err
			}
			if err := l.set(owner, "ssl", l.null); err != nil {
				return err
			}
		}
		state, err := r.NewArray(ssl, c.Argument(0))
		if err != nil {
			return err
		}
		done, err := l.closure(&ws.closeDoneT, "done", 0, l.tlsWrapCloseDone, state)
		if err != nil {
			return err
		}
		ws.f.At("close", 653, 12)
		parentWrap, err := l.get(this, "_parentWrap")
		if err != nil {
			return err
		}
		if parentWrap.ToBoolean() {
			ws.f.At("close", 654, 26)
			handle, err := l.get(parentWrap, "_handle")
			if err != nil {
				return err
			}
			if handle.IsNull() {
				_, err := r.Call(done, js.Value{})
				return err
			}
			parent, err := l.get(this, "_parent")
			if err != nil {
				return err
			}
			if handle.StrictEquals(parent) {
				ws.f.At("close", 661, 24)
				if _, err := l.invoke(parentWrap, "once", "this._parentWrap.once", l.key("close"), done); err != nil {
					return err
				}
				ws.f.At("close", 662, 24)
				_, err := l.invoke(parentWrap, "destroy", "this._parentWrap.destroy")
				return err
			}
		}
		parent, err := l.get(this, "_parent")
		if err != nil {
			return err
		}
		ws.f.At("close", 667, 23)
		out, err = l.invoke(parent, "close", "this._parent.close", done)
		return err
	})
}

// tlsWrapCloseDone is close's done: [ssl, cb] its state.
func (l *tlsLib) tlsWrapCloseDone(c js.FunctionCall) (js.Value, error) {
	ws := l.ws
	ssl, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	cb, err := c.Data.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, ws.f.In("done", 642, 5, func() error {
		if ssl.ToBoolean() {
			ws.f.At("done", 643, 11)
			if _, err := l.invoke(ssl, "destroySSL", "ssl.destroySSL"); err != nil {
				return err
			}
			if err := l.closeSingleUse(ssl, "done", 644, 30, 645, 36); err != nil {
				return err
			}
		}
		if cb.ToBoolean() {
			ws.f.At("done", 650, 7)
			_, err := l.call(cb, js.Value{}, "cb")
			return err
		}
		return nil
	})
}

// closeSingleUse is `if (ssl._secureContext.singleUse) { ssl._secureContext.context.close();
// ssl._secureContext.context = null; }`, the reads at line:col and the close at closeLine:closeCol of
// the function name.
func (l *tlsLib) closeSingleUse(ssl js.Value, name string, line, col, closeLine, closeCol int) error {
	f := l.ws.f
	f.At(name, line, col)
	sc, err := l.get(ssl, "_secureContext")
	if err != nil {
		return err
	}
	single, err := l.get(sc, "singleUse")
	if err != nil || !single.ToBoolean() {
		return err
	}
	ctx, err := l.get(sc, "context")
	if err != nil {
		return err
	}
	f.At(name, closeLine, closeCol)
	if _, err := l.invoke(ctx, "close", "ssl._secureContext.context.close"); err != nil {
		return err
	}
	return l.set(sc, "context", l.null)
}

// path is v[k0][k1]...: what node reads off a binding or a module.
func (l *tlsLib) path(v js.Value, keys ...string) (js.Value, error) {
	for _, k := range keys {
		var err error
		if v, err = l.get(v, k); err != nil {
			return js.Value{}, err
		}
	}
	return v, nil
}
