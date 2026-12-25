package tls

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// node 23.11.1's lib/https.js in Go: the HTTPS Server, a tls.Server with http's connection listener
// and options; the Agent, http's with a cache of TLS sessions; request and get. Each runs in the frame
// node's function has.

const httpsScript = "node:https"

func init() { builtin.RegisterInternal("https", loadHTTPS) }

// httpsState is https's: what it requires and the functions it made.
type httpsState struct {
	f     *goutil.Frames
	debug *builtin.Debug

	exports, server, agent                          js.Value
	httpAgent, clientRequest, connectionListener    js.Value
	storeHTTPOptions, setupTracking, preClose       js.Value
	url, urlToHTTPOptions, isURL, promisify         js.Value
	shift, push, indexOf, splice, jsonStringify     js.Value
	createServer, createConnection, getName         js.Value
	getSession, cacheSession, evictSession          js.Value
	request, get                                    js.Value
	tlsClientErrorT, cacheOnSessionT, evictOnCloseT *js.FunctionTemplate
}

func loadHTTPS(r *js.Runtime, module js.Value) error {
	l, err := libOf(r)
	if err != nil {
		return err
	}
	hs := &httpsState{f: goutil.NewFrames(r, httpsScript)}
	l.hs = hs
	p, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	for _, x := range []struct {
		dst  *js.Value
		name string
	}{
		{&hs.shift, "ArrayPrototypeShift"}, {&hs.push, "ArrayPrototypePush"},
		{&hs.indexOf, "ArrayPrototypeIndexOf"}, {&hs.splice, "ArrayPrototypeSplice"},
		{&hs.jsonStringify, "JSONStringify"},
	} {
		v, err := p.Get(x.name)
		if err := keep(x.dst, v, err); err != nil {
			return err
		}
	}
	asyncDispose, err := p.Get("SymbolAsyncDispose")
	if err != nil {
		return err
	}
	util, err := builtin.Require(r, "internal/util")
	if err != nil {
		return err
	}
	if err := l.getKept(&hs.promisify, util, "promisify"); err != nil {
		return err
	}
	if _, err := l.invoke(util, "assertCrypto", "assertCrypto"); err != nil {
		return err
	}
	if _, err := l.tls(); err != nil {
		return err
	}
	if err := l.requireKept(&hs.httpAgent, "_http_agent", "Agent"); err != nil {
		return err
	}
	server, err := builtin.Require(r, "_http_server")
	if err != nil {
		return err
	}
	for _, x := range []struct {
		dst  *js.Value
		name string
	}{
		{&hs.preClose, "httpServerPreClose"}, {&hs.setupTracking, "setupConnectionsTracking"},
		{&hs.storeHTTPOptions, "storeHTTPOptions"}, {&hs.connectionListener, "_connectionListener"},
	} {
		if err := l.getKept(x.dst, server, x.name); err != nil {
			return err
		}
	}
	httpServer, err := l.get(server, "Server")
	if err != nil {
		return err
	}
	if err := l.requireKept(&hs.clientRequest, "_http_client", "ClientRequest"); err != nil {
		return err
	}
	hs.debug = builtin.Debuglog(r, "https")
	url, err := builtin.Require(r, "internal/url")
	if err != nil {
		return err
	}
	for _, x := range []struct {
		dst  *js.Value
		name string
	}{{&hs.url, "URL"}, {&hs.urlToHTTPOptions, "urlToHttpOptions"}, {&hs.isURL, "isURL"}} {
		if err := l.getKept(x.dst, url, x.name); err != nil {
			return err
		}
	}
	if _, err := builtin.Require(r, "internal/validators"); err != nil {
		return err
	}
	if err := l.defineHTTPSServer(httpServer, asyncDispose); err != nil {
		return err
	}
	if err := l.defineHTTPSAgent(); err != nil {
		return err
	}
	globalAgent, err := l.newGlobalAgent()
	if err != nil {
		return err
	}
	for _, f := range []struct {
		dst    *js.Value
		name   string
		length int
		fn     js.Func
	}{{&hs.request, "request", 0, l.httpsRequestJS}, {&hs.get, "get", 3, l.httpsGetJS}} {
		v, err := goutil.LentFunction(r, f.name, f.length, f.fn)
		if err := keep(f.dst, v, err); err != nil {
			return err
		}
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	hs.exports = exports.Keep()
	for _, e := range []struct {
		name string
		v    js.Value
	}{
		{"Agent", hs.agent}, {"globalAgent", globalAgent}, {"Server", hs.server},
		{"createServer", hs.createServer}, {"get", hs.get}, {"request", hs.request},
	} {
		if err := l.define(exports, e.name, e.v); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

// getKept is *dst = o[key], kept.
func (l *tlsLib) getKept(dst *js.Value, o js.Value, key string) error {
	v, err := l.get(o, key)
	return keep(dst, v, err)
}

// requireKept is *dst = require(id)[key], kept.
func (l *tlsLib) requireKept(dst *js.Value, id, key string) error {
	m, err := builtin.Require(l.r, id)
	if err != nil {
		return err
	}
	return l.getKept(dst, m, key)
}

// hcall is `o.method(...args)` at line:col of https's function name.
func (l *tlsLib) hcall(name string, line, col int, o js.Value, method, expr string, args ...js.Value) (js.Value, error) {
	l.hs.f.At(name, line, col)
	return l.invoke(o, method, expr, args...)
}

// defineHTTPSServer makes Server, a tls.Server, its prototype's methods (three of http's Server's),
// and createServer.
func (l *tlsLib) defineHTTPSServer(httpServer, asyncDispose js.Value) error {
	r, hs := l.r, l.hs
	ctor, err := r.NewLentConstructor("Server", l.httpsServerCtor)
	if err != nil {
		return err
	}
	if err := ctor.DefineDataProperty("length", r.Number(2), false, false, true); err != nil {
		return err
	}
	hs.server = ctor.Keep()
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	tls, err := l.tls()
	if err != nil {
		return err
	}
	tlsServer, err := l.get(tls, "Server")
	if err != nil {
		return err
	}
	tlsProto, err := l.get(tlsServer, "prototype")
	if err != nil {
		return err
	}
	if err := proto.SetPrototype(tlsProto); err != nil {
		return err
	}
	if err := ctor.SetPrototype(tlsServer); err != nil {
		return err
	}
	httpProto, err := l.get(httpServer, "prototype")
	if err != nil {
		return err
	}
	for _, name := range []string{"closeAllConnections", "closeIdleConnections", "setTimeout"} {
		v, err := l.get(httpProto, name)
		if err != nil {
			return err
		}
		if err := l.set(proto, name, v); err != nil {
			return err
		}
	}
	closeFn, err := goutil.LentFunction(r, "", 0, l.httpsCloseJS)
	if err != nil {
		return err
	}
	if err := l.set(proto, "close", closeFn); err != nil {
		return err
	}
	dispose, err := goutil.AsyncFunction(r, "", 0, l.httpsAsyncDisposeJS)
	if err != nil {
		return err
	}
	if err := proto.SetKey(asyncDispose, dispose); err != nil {
		return err
	}
	createServer, err := goutil.LentFunction(r, "createServer", 2, func(c js.FunctionCall) (out js.Value, err error) {
		return out, hs.f.Method("createServer", 135, 10, c.This, hs.createServer, func() error {
			out, err = r.Construct(hs.server, hs.server, c.Argument(0), c.Argument(1))
			return err
		})
	})
	return keep(&hs.createServer, createServer, err)
}

// httpsServerCtor is Server(opts, requestListener): `new` or not, a tls.Server whose connections
// http's connection listener serves, with http's options, ALPN http/1.1 unless opts chose its own,
// and the server's clientError taking its tlsClientErrors.
func (l *tlsLib) httpsServerCtor(c js.FunctionCall) (out js.Value, err error) {
	r, hs, this := l.r, l.hs, c.This
	opts, listener := c.Argument(0), c.Argument(1)
	const name = "Server"
	is, err := r.InstanceOf(this, hs.server)
	if err != nil {
		return js.Value{}, err
	}
	if !is {
		return out, hs.f.Method(name, 63, 41, this, hs.server, func() error {
			out, err = r.Construct(hs.server, hs.server, opts, listener)
			return err
		})
	}
	constructed := !c.NewTarget.IsUndefined()
	at := func(line, col int) {
		if constructed {
			hs.f.ConstructAt(name, line, col)
		} else {
			hs.f.At(name, line, col)
		}
	}
	body := func() error {
		alpn, err := r.NewArray(l.key("http/1.1"))
		if err != nil {
			return err
		}
		switch {
		case opts.IsFunction():
			listener, opts = opts, l.emptyObject
		case opts.IsNullish():
			opts = l.emptyObject
		default:
			at(72, 5)
			if err := nerrors.ValidateObject(r, opts, "options", 0); err != nil {
				return err
			}
			at(75, 14)
			chosen, err := l.get(opts, "ALPNProtocols")
			if err != nil {
				return err
			}
			if !chosen.ToBoolean() {
				at(75, 36)
				if chosen, err = l.get(opts, "ALPNCallback"); err != nil {
					return err
				}
			}
			if chosen.ToBoolean() {
				alpn = js.Value{}
			}
		}
		at(79, 3)
		if _, err := l.call(hs.storeHTTPOptions, this, "storeHTTPOptions", opts); err != nil {
			return err
		}
		tls, err := l.tls()
		if err != nil {
			return err
		}
		at(80, 29)
		tlsServer, err := l.get(tls, "Server")
		if err != nil {
			return err
		}
		options, err := r.NewObject()
		if err != nil {
			return err
		}
		if err := l.define(options, "noDelay", r.Bool(true)); err != nil {
			return err
		}
		if err := l.define(options, "ALPNProtocols", alpn); err != nil {
			return err
		}
		at(84, 30)
		if err := options.CopyDataProperties(opts); err != nil {
			return err
		}
		at(80, 3)
		if _, err := l.call(tlsServer, this, "tls.Server", options, hs.connectionListener); err != nil {
			return err
		}
		if err := l.set(this, "httpAllowHalfOpen", r.Bool(false)); err != nil {
			return err
		}
		if listener.ToBoolean() {
			at(91, 10)
			if _, err := l.invoke(this, "addListener", "this.addListener", l.key("request"), listener); err != nil {
				return err
			}
		}
		onError, err := l.fnClosure(&hs.tlsClientErrorT, "addListener", 2, l.httpsTLSClientError, l.emptyObject)
		if err != nil {
			return err
		}
		at(94, 8)
		if _, err := l.invoke(this, "addListener", "this.addListener", l.key("tlsClientError"), onError); err != nil {
			return err
		}
		if err := l.set(this, "timeout", l.num(0)); err != nil {
			return err
		}
		if err := l.set(this, "maxHeadersCount", l.null); err != nil {
			return err
		}
		at(101, 8)
		_, err = l.invoke(this, "on", "this.on", l.key("listening"), hs.setupTracking)
		return err
	}
	if constructed {
		return js.Value{}, hs.f.Construct(name, 65, 3, this, body)
	}
	return js.Value{}, hs.f.Method(name, 65, 3, this, hs.server, body)
}

// httpsTLSClientError is the server's tlsClientError listener, function addListener(err, conn): the
// error is the server's clientError, or destroys the connection when nothing listens for that.
func (l *tlsLib) httpsTLSClientError(c js.FunctionCall) (js.Value, error) {
	this, e, conn := c.This, c.Argument(0), c.Argument(1)
	const name = "addListener"
	return js.Value{}, l.hs.f.Method(name, 95, 15, this, js.Value{}, func() error {
		emitted, err := l.invoke(this, "emit", "this.emit", l.key("clientError"), e, conn)
		if err != nil || emitted.ToBoolean() {
			return err
		}
		_, err = l.hcall(name, 96, 12, conn, "destroy", "conn.destroy", e)
		return err
	})
}

// httpsCloseJS is Server.prototype.close(...args): http's connection bookkeeping closed first, then
// tls.Server.prototype.close's; the server returned.
func (l *tlsLib) httpsCloseJS(c js.FunctionCall) (js.Value, error) {
	hs, this := l.hs, c.This
	const name = "Server.close"
	return this, hs.f.Method(name, 114, 3, this, js.Value{}, func() error {
		if _, err := l.call(hs.preClose, js.Value{}, "httpServerPreClose", this); err != nil {
			return err
		}
		tls, err := l.tls()
		if err != nil {
			return err
		}
		closeFn := tls
		for _, p := range []struct {
			key string
			col int
		}{{"Server", 20}, {"prototype", 27}, {"close", 37}} {
			hs.f.At(name, 115, p.col)
			if closeFn, err = l.get(closeFn, p.key); err != nil {
				return err
			}
		}
		hs.f.At(name, 115, 3)
		_, err = l.apply(closeFn, this, c.Arguments...)
		return err
	})
}

// httpsAsyncDisposeJS is Server.prototype[Symbol.asyncDispose], an async function: the promise of
// the server's close, promisified.
func (l *tlsLib) httpsAsyncDisposeJS(c js.FunctionCall) (js.Value, error) {
	hs, this := l.hs, c.This
	const name = "Server.<computed>"
	var out js.Value
	err := hs.f.Method(name, 120, 47, this, js.Value{}, func() error {
		closeFn, err := l.get(this, "close")
		if err != nil {
			return err
		}
		hs.f.At(name, 120, 32)
		closer, err := l.call(hs.promisify, js.Value{}, "promisify", closeFn)
		if err != nil {
			return err
		}
		hs.f.At(name, 120, 10)
		out, err = l.apply(closer, this)
		return err
	})
	return goutil.Settle(l.r, out, err)
}

// defineHTTPSAgent makes Agent, an http Agent, with createConnection, getName and its session
// cache's methods.
func (l *tlsLib) defineHTTPSAgent() error {
	r, hs := l.r, l.hs
	ctor, err := r.NewLentConstructor("Agent", l.httpsAgentCtor)
	if err != nil {
		return err
	}
	if err := ctor.DefineDataProperty("length", r.Number(1), false, false, true); err != nil {
		return err
	}
	hs.agent = ctor.Keep()
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	httpProto, err := l.get(hs.httpAgent, "prototype")
	if err != nil {
		return err
	}
	if err := proto.SetPrototype(httpProto); err != nil {
		return err
	}
	if err := ctor.SetPrototype(hs.httpAgent); err != nil {
		return err
	}
	for _, m := range []struct {
		dst    *js.Value
		name   string
		length int
		fn     js.Func
	}{
		{&hs.createConnection, "createConnection", 3, l.httpsCreateConnectionJS},
		{&hs.getName, "getName", 0, l.httpsGetNameJS},
		{&hs.getSession, "_getSession", 1, l.httpsGetSessionJS},
		{&hs.cacheSession, "_cacheSession", 2, l.httpsCacheSessionJS},
		{&hs.evictSession, "_evictSession", 1, l.httpsEvictSessionJS},
	} {
		f, err := goutil.LentFunction(r, m.name, m.length, m.fn)
		if err := keep(m.dst, f, err); err != nil {
			return err
		}
		if err := l.set(proto, m.name, f); err != nil {
			return err
		}
	}
	return nil
}

// httpsAgentCtor is Agent(options): `new` or not, an http Agent for port 443 and https:, keeping
// up to options.maxCachedSessions (100 unless given) TLS sessions.
func (l *tlsLib) httpsAgentCtor(c js.FunctionCall) (out js.Value, err error) {
	r, hs, this, options := l.r, l.hs, c.This, c.Argument(0)
	const name = "Agent"
	is, err := r.InstanceOf(this, hs.agent)
	if err != nil {
		return js.Value{}, err
	}
	if !is {
		return out, hs.f.Method(name, 208, 12, this, hs.agent, func() error {
			out, err = r.Construct(hs.agent, hs.agent, options)
			return err
		})
	}
	constructed := !c.NewTarget.IsUndefined()
	at := func(line, col int) {
		if constructed {
			hs.f.ConstructAt(name, line, col)
		} else {
			hs.f.At(name, line, col)
		}
	}
	body := func() error {
		if _, err := l.call(hs.httpAgent, this, "HttpAgent", options); err != nil {
			return err
		}
		if err := l.set(this, "defaultPort", l.num(443)); err != nil {
			return err
		}
		if err := l.set(this, "protocol", l.key("https:")); err != nil {
			return err
		}
		at(213, 33)
		opts, err := l.get(this, "options")
		if err != nil {
			return err
		}
		at(213, 41)
		max, err := l.get(opts, "maxCachedSessions")
		if err != nil {
			return err
		}
		if err := l.set(this, "maxCachedSessions", max); err != nil {
			return err
		}
		at(214, 12)
		if max, err = l.get(this, "maxCachedSessions"); err != nil {
			return err
		}
		if max.IsUndefined() {
			if err := l.set(this, "maxCachedSessions", l.num(100)); err != nil {
				return err
			}
		}
		cache, err := r.NewObject()
		if err != nil {
			return err
		}
		m, err := r.NewObject()
		if err != nil {
			return err
		}
		if err := l.define(cache, "map", m); err != nil {
			return err
		}
		list, err := r.NewArray()
		if err != nil {
			return err
		}
		if err := l.define(cache, "list", list); err != nil {
			return err
		}
		return l.set(this, "_sessionCache", cache)
	}
	if constructed {
		return js.Value{}, hs.f.Construct(name, 210, 3, this, body)
	}
	return js.Value{}, hs.f.Method(name, 210, 3, this, hs.agent, body)
}

// newGlobalAgent is https.globalAgent: new Agent({ keepAlive: true, scheduling: 'lifo', timeout: 5000 }).
func (l *tlsLib) newGlobalAgent() (js.Value, error) {
	r := l.r
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, p := range []struct {
		key string
		v   js.Value
	}{{"keepAlive", r.Bool(true)}, {"scheduling", l.key("lifo")}, {"timeout", l.num(5000)}} {
		if err := l.define(o, p.key, p.v); err != nil {
			return js.Value{}, err
		}
	}
	return r.Construct(l.hs.agent, l.hs.agent, o)
}

// httpsCreateConnectionJS is Agent.prototype.createConnection(port, host, options): tls.connect of
// the options, given the agent's cached session for options._agentKey, whose new sessions the
// agent caches and whose failure evicts it.
func (l *tlsLib) httpsCreateConnectionJS(c js.FunctionCall) (out js.Value, err error) {
	r, hs, this := l.r, l.hs, c.This
	port, host, options := c.Argument(0), c.Argument(1), c.Argument(2)
	const name = "createConnection"
	return out, hs.f.Method(name, 142, 3, this, hs.createConnection, func() error {
		spread := func(from js.Value) (js.Value, error) {
			o, err := r.NewObject()
			if err != nil {
				return js.Value{}, err
			}
			return o, o.CopyDataProperties(from)
		}
		var err error
		switch {
		case !port.IsNull() && isObjectType(port):
			options = port
		case !host.IsNull() && isObjectType(host):
			hs.f.At(name, 145, 5)
			options, err = spread(host)
		case options.IsNull() || !isObjectType(options):
			options, err = r.NewObject()
		default:
			hs.f.At(name, 149, 5)
			options, err = spread(options)
		}
		if err != nil {
			return err
		}
		if port.IsNumber() {
			if err := l.set(options, "port", port); err != nil {
				return err
			}
		}
		if host.IsString() {
			if err := l.set(options, "host", host); err != nil {
				return err
			}
		}
		if hs.debug.On() {
			hs.f.At(name, 160, 3)
			if err := hs.debug.Log(l.key("createConnection"), options); err != nil {
				return err
			}
		}
		hs.f.At(name, 162, 15)
		agentKey, err := l.get(options, "_agentKey")
		if err != nil {
			return err
		}
		if agentKey.ToBoolean() {
			hs.f.At(name, 163, 46)
			if agentKey, err = l.get(options, "_agentKey"); err != nil {
				return err
			}
			session, err := l.hcall(name, 163, 26, this, "_getSession", "this._getSession", agentKey)
			if err != nil {
				return err
			}
			if session.ToBoolean() {
				if hs.debug.On() {
					hs.f.At(name, 165, 7)
					key, err := l.get(options, "_agentKey")
					if err != nil {
						return err
					}
					if err := hs.debug.Log(l.key("reuse session for %j"), key); err != nil {
						return err
					}
				}
				o, err := r.NewObject()
				if err != nil {
					return err
				}
				if err := l.define(o, "session", session); err != nil {
					return err
				}
				hs.f.At(name, 168, 12)
				if err := o.CopyDataProperties(options); err != nil {
					return err
				}
				options = o
			}
		}
		tls, err := l.tls()
		if err != nil {
			return err
		}
		if out, err = l.hcall(name, 173, 22, tls, "connect", "tls.connect", options); err != nil {
			return err
		}
		hs.f.At(name, 175, 15)
		if agentKey, err = l.get(options, "_agentKey"); err != nil || !agentKey.ToBoolean() {
			return err
		}
		pair, err := r.NewArray(this, options)
		if err != nil {
			return err
		}
		onSession, err := l.closure(&hs.cacheOnSessionT, "", 1, l.httpsCacheOnSession, pair)
		if err != nil {
			return err
		}
		if _, err := l.hcall(name, 177, 12, out, "on", "socket.on", l.key("session"), onSession); err != nil {
			return err
		}
		onClose, err := l.closure(&hs.evictOnCloseT, "", 1, l.httpsEvictOnClose, pair)
		if err != nil {
			return err
		}
		_, err = l.hcall(name, 182, 12, out, "once", "socket.once", l.key("close"), onClose)
		return err
	})
}

// agentAndOptions are the agent and options createConnection's closures hold.
func agentAndOptions(data js.Value) (agent, options js.Value, err error) {
	if agent, err = data.GetIndex(0); err != nil {
		return
	}
	options, err = data.GetIndex(1)
	return
}

// httpsCacheOnSession is createConnection's (session) => this._cacheSession(options._agentKey,
// session).
func (l *tlsLib) httpsCacheOnSession(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, l.hs.f.Method("", 178, 34, c.This, js.Value{}, func() error {
		agent, options, err := agentAndOptions(c.Data)
		if err != nil {
			return err
		}
		key, err := l.get(options, "_agentKey")
		if err != nil {
			return err
		}
		_, err = l.hcall("", 178, 12, agent, "_cacheSession", "this._cacheSession", key, c.Argument(0))
		return err
	})
}

// httpsEvictOnClose is createConnection's (err) => { if (err) this._evictSession(options._agentKey); }.
func (l *tlsLib) httpsEvictOnClose(c js.FunctionCall) (js.Value, error) {
	if !c.Argument(0).ToBoolean() {
		return js.Value{}, nil
	}
	return js.Value{}, l.hs.f.Method("", 184, 36, c.This, js.Value{}, func() error {
		agent, options, err := agentAndOptions(c.Data)
		if err != nil {
			return err
		}
		key, err := l.get(options, "_agentKey")
		if err != nil {
			return err
		}
		_, err = l.hcall("", 184, 14, agent, "_evictSession", "this._evictSession", key)
		return err
	})
}

// getNameFields are the options getName appends to http's name, each after a ':' (line is that of
// its test): those of defined set if not undefined, the others if truthy.
var getNameFields = []struct {
	key     string
	line    int
	defined bool
}{
	{"ca", 240, false}, {"cert", 244, false}, {"clientCertEngine", 248, false}, {"ciphers", 252, false},
	{"key", 256, false}, {"pfx", 260, false}, {"rejectUnauthorized", 264, true}, {"servername", 268, false},
	{"minVersion", 272, false}, {"maxVersion", 276, false}, {"secureProtocol", 280, false},
	{"crl", 284, false}, {"honorCipherOrder", 288, true}, {"ecdhCurve", 292, false},
	{"dhparam", 296, false}, {"secureOptions", 300, true}, {"sessionIdContext", 304, false},
	{"sigalgs", 308, false}, {"privateKeyIdentifier", 312, false}, {"privateKeyEngine", 316, false},
}

// httpsGetNameJS is Agent.prototype.getName(options = kEmptyObject): http's name of the options,
// then each TLS option that tells connections apart.
func (l *tlsLib) httpsGetNameJS(c js.FunctionCall) (out js.Value, err error) {
	hs, this, options := l.hs, c.This, c.Argument(0)
	if options.IsUndefined() {
		options = l.emptyObject
	}
	const name = "getName"
	return out, hs.f.Method(name, 237, 14, this, hs.getName, func() error {
		fn, err := l.path(hs.httpAgent, "prototype", "getName")
		if err != nil {
			return err
		}
		if out, err = l.call(fn, this, "HttpAgent.prototype.getName", options); err != nil {
			return err
		}
		colon := l.key(":")
		for _, f := range getNameFields {
			hs.f.At(name, f.line-1, 8)
			if out, err = l.plus(out, colon); err != nil {
				return err
			}
			hs.f.At(name, f.line, 15)
			v, err := l.get(options, f.key)
			if err != nil {
				return err
			}
			include := v.ToBoolean()
			if f.defined {
				include = !v.IsUndefined()
			}
			if include && f.key == "servername" {
				hs.f.At(name, f.line, 37)
				if v, err = l.get(options, f.key); err != nil {
					return err
				}
				hs.f.At(name, f.line, 60)
				host, err := l.get(options, "host")
				if err != nil {
					return err
				}
				include = !v.StrictEquals(host)
			}
			if !include {
				continue
			}
			if f.key == "sigalgs" {
				hs.f.At(name, f.line+1, 35)
				if v, err = l.get(options, f.key); err != nil {
					return err
				}
				hs.f.At(name, f.line+1, 13)
				if v, err = l.r.Call(hs.jsonStringify, js.Value{}, v); err != nil {
					return err
				}
			} else {
				hs.f.At(name, f.line+1, 21)
				if v, err = l.get(options, f.key); err != nil {
					return err
				}
			}
			if out, err = l.plus(out, v); err != nil {
				return err
			}
		}
		return nil
	})
}

// plus is a + b where one of the two is a string, as getName's += has it: both to primitives, then
// both to strings, joined.
func (l *tlsLib) plus(a, b js.Value) (js.Value, error) {
	r := l.r
	pa, err := r.ToPrimitive(a)
	if err != nil {
		return js.Value{}, err
	}
	pb, err := r.ToPrimitive(b)
	if err != nil {
		return js.Value{}, err
	}
	str := func(v js.Value) (js.Value, error) {
		if v.IsString() {
			return v, nil
		}
		s, err := v.ToString()
		if err != nil {
			return js.Value{}, err
		}
		return r.ToValue(s)
	}
	if pa, err = str(pa); err != nil {
		return js.Value{}, err
	}
	if pb, err = str(pb); err != nil {
		return js.Value{}, err
	}
	return r.Concat(pa, pb)
}

// cachePart is this._sessionCache[part] on line of the agent's method name: _sessionCache read at
// col, part at partCol.
func (l *tlsLib) cachePart(this js.Value, name string, line, col, partCol int, part string) (js.Value, error) {
	l.hs.f.At(name, line, col)
	cache, err := l.get(this, "_sessionCache")
	if err != nil {
		return js.Value{}, err
	}
	l.hs.f.At(name, line, partCol)
	return l.get(cache, part)
}

// httpsGetSessionJS is Agent.prototype._getSession(key): this._sessionCache.map[key].
func (l *tlsLib) httpsGetSessionJS(c js.FunctionCall) (out js.Value, err error) {
	this := c.This
	const name = "_getSession"
	return out, l.hs.f.Method(name, 323, 15, this, l.hs.getSession, func() error {
		m, err := l.cachePart(this, name, 323, 15, 29, "map")
		if err != nil {
			return err
		}
		l.hs.f.At(name, 323, 32)
		out, err = m.GetKey(c.Argument(0))
		return err
	})
}

// httpsCacheSessionJS is Agent.prototype._cacheSession(key, session): the session is key's, the
// oldest key's evicted first when the cache is full; with maxCachedSessions 0 nothing is kept.
func (l *tlsLib) httpsCacheSessionJS(c js.FunctionCall) (js.Value, error) {
	r, hs, this := l.r, l.hs, c.This
	key, session := c.Argument(0), c.Argument(1)
	const name = "_cacheSession"
	return js.Value{}, hs.f.Method(name, 328, 12, this, hs.cacheSession, func() error {
		max, err := l.get(this, "maxCachedSessions")
		if err != nil {
			return err
		}
		if max.StrictEquals(l.num(0)) {
			return nil
		}
		m, err := l.cachePart(this, name, 332, 12, 26, "map")
		if err != nil {
			return err
		}
		hs.f.At(name, 332, 29)
		cur, err := m.GetKey(key)
		if err != nil {
			return err
		}
		if cur.ToBoolean() {
			if m, err = l.cachePart(this, name, 333, 10, 24, "map"); err != nil {
				return err
			}
			hs.f.At(name, 333, 27)
			return m.SetKey(key, session)
		}
		list, err := l.cachePart(this, name, 338, 12, 26, "list")
		if err != nil {
			return err
		}
		hs.f.At(name, 338, 31)
		n, err := l.get(list, "length")
		if err != nil {
			return err
		}
		hs.f.At(name, 338, 46)
		if max, err = l.get(this, "maxCachedSessions"); err != nil {
			return err
		}
		hs.f.At(name, 338, 38)
		full, err := r.GreaterThanOrEqual(n, max)
		if err != nil {
			return err
		}
		if full {
			if list, err = l.cachePart(this, name, 339, 45, 59, "list"); err != nil {
				return err
			}
			hs.f.At(name, 339, 20)
			oldKey, err := r.Call(hs.shift, js.Value{}, list)
			if err != nil {
				return err
			}
			if hs.debug.On() {
				hs.f.At(name, 340, 5)
				if err := hs.debug.Log(l.key("evicting %j"), oldKey); err != nil {
					return err
				}
			}
			if m, err = l.cachePart(this, name, 341, 17, 31, "map"); err != nil {
				return err
			}
			hs.f.At(name, 341, 34)
			if err := m.DeleteKey(oldKey); err != nil {
				return err
			}
		}
		if list, err = l.cachePart(this, name, 344, 27, 41, "list"); err != nil {
			return err
		}
		hs.f.At(name, 344, 3)
		if _, err := r.Call(hs.push, js.Value{}, list, key); err != nil {
			return err
		}
		if m, err = l.cachePart(this, name, 345, 8, 22, "map"); err != nil {
			return err
		}
		hs.f.At(name, 345, 25)
		return m.SetKey(key, session)
	})
}

// httpsEvictSessionJS is Agent.prototype._evictSession(key): key's session, if cached, dropped.
func (l *tlsLib) httpsEvictSessionJS(c js.FunctionCall) (js.Value, error) {
	r, hs, this, key := l.r, l.hs, c.This, c.Argument(0)
	const name = "_evictSession"
	return js.Value{}, hs.f.Method(name, 349, 44, this, hs.evictSession, func() error {
		list, err := l.cachePart(this, name, 349, 44, 58, "list")
		if err != nil {
			return err
		}
		hs.f.At(name, 349, 17)
		index, err := r.Call(hs.indexOf, js.Value{}, list, key)
		if err != nil {
			return err
		}
		if index.StrictEquals(l.num(-1)) {
			return nil
		}
		if list, err = l.cachePart(this, name, 353, 29, 43, "list"); err != nil {
			return err
		}
		hs.f.At(name, 353, 3)
		if _, err := r.Call(hs.splice, js.Value{}, list, index, l.num(1)); err != nil {
			return err
		}
		m, err := l.cachePart(this, name, 354, 15, 29, "map")
		if err != nil {
			return err
		}
		hs.f.At(name, 354, 32)
		return m.DeleteKey(key)
	})
}

// httpsRequestJS is request(...args): a ClientRequest of a URL string or URL and options, by default
// on https.globalAgent.
func (l *tlsLib) httpsRequestJS(c js.FunctionCall) (out js.Value, err error) {
	return out, l.hs.f.Method("request", 365, 3, c.This, l.hs.request, func() (err error) {
		out, err = l.httpsRequest(c.Arguments)
		return err
	})
}

// httpsRequest is request's body, run in its frame.
func (l *tlsLib) httpsRequest(args []js.Value) (js.Value, error) {
	r, hs := l.r, l.hs
	const name = "request"
	args = append([]js.Value(nil), args...)
	first := func() js.Value {
		if len(args) == 0 {
			return js.Value{}
		}
		return args[0]
	}
	options, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if first().IsString() {
		u := args[0]
		args = args[1:]
		hs.f.At(name, 369, 32)
		parsed, err := r.Construct(hs.url, hs.url, u)
		if err != nil {
			return js.Value{}, err
		}
		hs.f.At(name, 369, 15)
		if options, err = l.call(hs.urlToHTTPOptions, js.Value{}, "urlToHttpOptions", parsed); err != nil {
			return js.Value{}, err
		}
	} else {
		hs.f.At(name, 370, 14)
		is, err := l.call(hs.isURL, js.Value{}, "isURL", first())
		if err != nil {
			return js.Value{}, err
		}
		if is.ToBoolean() {
			u := args[0]
			args = args[1:]
			hs.f.At(name, 371, 15)
			if options, err = l.call(hs.urlToHTTPOptions, js.Value{}, "urlToHttpOptions", u); err != nil {
				return js.Value{}, err
			}
		}
	}
	if a := first(); a.ToBoolean() && !a.IsFunction() {
		args = args[1:]
		hs.f.At(name, 375, 5)
		if _, err := r.Call(l.ws.objectAssign, js.Value{}, options, a); err != nil {
			return js.Value{}, err
		}
	}
	hs.f.At(name, 378, 42)
	agent, err := l.get(hs.exports, "globalAgent")
	if err != nil {
		return js.Value{}, err
	}
	if err := l.set(options, "_defaultAgent", agent); err != nil {
		return js.Value{}, err
	}
	hs.f.At(name, 381, 10)
	return r.Construct(hs.clientRequest, hs.clientRequest, append([]js.Value{options}, args...)...)
}

// httpsGetJS is get(input, options, cb): request's, ended.
func (l *tlsLib) httpsGetJS(c js.FunctionCall) (req js.Value, err error) {
	hs := l.hs
	const name = "get"
	return req, hs.f.Method(name, 417, 15, c.This, hs.get, func() error {
		err := hs.f.In("request", 365, 3, func() (err error) {
			req, err = l.httpsRequest([]js.Value{c.Argument(0), c.Argument(1), c.Argument(2)})
			return err
		})
		if err != nil {
			return err
		}
		_, err = l.hcall(name, 418, 7, req, "end", "req.end")
		return err
	})
}
