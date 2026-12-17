package http

import (
	"math"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/events"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nutil "github.com/samyfodil/warp/nodejs/util"
)

// agentMod is node's "_http_agent" (lib/_http_agent.js, docs/85 step 4): Agent and globalAgent in Go.
// An agent's state stays in its own properties (requests, sockets, freeSockets, ...) where
// ClientRequest and https's Agent read it.
type agentMod struct {
	r   *js.Runtime
	dbg *builtin.Debug
	ee  events.Emitter

	ctor, proto, net, eventEmitter, null, emptyObject, asyncResource, reusedProto js.Value
	kOnKeylog, kRequestOptions, kRequestAsyncResource, asyncID                    js.Value
	schedulings                                                                   js.Value
	freeErrorListener, maybeKeylog                                                js.Value
	str                                                                           agentStrings

	freeT, keylogT, oncreateT, addCbT, removeCbT, scopeT, onFreeT, onCloseT, onTimeoutT, onRemoveT *js.FunctionTemplate

	getName, reuseSocket, createSocket, removeSocket, keepSocketAlive goutil.HostFn
	eeInit                                                            js.Func
	template, reusedT                                                 *js.ObjectTemplate
	fields                                                            []js.PropKey

	k    agentKeys
	fr   [2 * nASiteCount]js.FrameSite // the sites, then the same for a constructor called by new
	once js.FrameSite                  // internal/util's once wrapper calling createSocket's oncreate
}

type agentStrings struct {
	free, newListener, errorEvent, keylog, agentRemove, closeEvent, timeoutEvent, scheduling, maxTotalSockets js.Value
	httpProtocol, lifo, fifo, queued, hostHeader, host, keepAlive, empty, bracket                             js.Value
}

type agentKeys struct {
	defaultPort, protocol, options, requests, sockets, freeSockets, keepAliveMsecs, keepAlive, maxSockets  js.PropKey
	maxFreeSockets, scheduling, maxTotalSockets, totalSocketCount, noDelay, path, timeout, socketPath      js.PropKey
	servername, host, port, localAddress, family, agentKey, encoding, keepAliveInitialDelay, destroyed     js.PropKey
	writable, httpMessage, shouldKeepAlive, res, headers, reusedSocket, onSocket, getHeader, destroy       js.PropKey
	emit, on, once, removeListener, setKeepAlive, unref, ref, setTimeout, handle, asyncReset               js.PropKey
	getProviderType, getAsyncID, length, push, pop, indexOf, includes, runInAsyncScope, createConnection   js.PropKey
	getNameKey, reuseSocketKey, createSocketKey, removeSocketKey, keepSocketAliveKey, isIP, type_, handle_ js.PropKey
	splice, message, stack                                                                                 js.PropKey
}

type agentKey struct{}

// agentKeepAliveBuffer is how much sooner than the server's keep-alive timeout a socket's timer
// expires, in milliseconds.
const agentKeepAliveBuffer = 1000

func init() {
	builtin.RegisterInternal("_http_agent", loadAgent)
}

type asite uint8

const (
	asNew asite = iota
	asValidOne
	asValidNum
	asOn
	asOnNL
	asSpreadInit
	asAddSpread
	asAddSpread2
	asCreateSpread
	asCreateSpread2
	asAddNorm
	asCreateNorm
	asNormCalc
	asFreeWritable
	asRemoveWritable
	asFreeMessage
	asFreeStack
	asFreeDestroy
	asFreeEmit
	asKeylogRemove
	asKeylogOn
	asKeylogEmit
	asNameHost
	asAddName
	asAddReuse
	asAddReset
	asAddSetReq
	asAddCreate
	asAddAsyncRes
	asAddCbOnSocket
	asAddCbSetReq
	asServerHeader
	asServerValidate
	asServerIsIP
	asCreateName
	asCreateConn
	asCreateOncreate
	asOncreateErr
	asOncreateInstall
	asOncreateCb
	asFreeName
	asFreeDestroyW
	asFreeScope
	asFreeScopeReset
	asFreeScopeSet
	asFreeSet
	asFreeDestroyK
	asFreeKeep
	asFreeDestroyL
	asFreeRemove
	asFreeOnce
	asResetAsync
	asResetProvider
	asResetID
	asSetReqOnSocket
	asSetReqTimeout
	asInstFree
	asInstClose
	asInstTimeout
	asInstRemove
	asInstKeylog
	asOnFreeEmit
	asOnCloseRemove
	asOnTimeoutDestroy
	asOnRemoveRemove
	asOnRemoveClose
	asOnRemoveFree
	asOnRemoveTimeout
	asOnRemoveAgent
	asRemoveName
	asRemoveCreate
	asRemoveCbOnSocket
	asRemoveCbEmit
	asKeepKeep
	asKeepUnref
	asKeepTimeout
	asReuseRemove
	asReuseSet
	asReuseRef
	asDestroyDestroy
	nASiteCount
)

// agentSites are the sites' functions and positions in node v23.11.1's lib/_http_agent.js.
var agentSites = [nASiteCount]struct {
	name         string
	line, column int
}{
	asNew: {"Agent", 83, 12}, asValidOne: {"Agent", 108, 3}, asValidNum: {"Agent", 111, 5},
	asOn: {"Agent", 116, 8}, asOnNL: {"Agent", 182, 8}, asSpreadInit: {"Agent", 90, 40},
	asAddSpread: {"addRequest", 241, 35}, asAddSpread2: {"addRequest", 241, 47}, asCreateSpread: {"createSocket", 297, 35},
	asCreateSpread2: {"createSocket", 297, 47}, asAddNorm: {"addRequest", 246, 3}, asCreateNorm: {"createSocket", 301, 3},
	asNormCalc: {"normalizeServerName", 331, 26}, asFreeWritable: {"", 125, 17}, asRemoveWritable: {"removeSocket", 412, 46},
	asFreeMessage: {"freeSocketErrorListener", 76, 45}, asFreeStack: {"freeSocketErrorListener", 76, 58},
	asFreeDestroy: {"freeSocketErrorListener", 77, 10}, asFreeEmit: {"freeSocketErrorListener", 78, 10},
	asKeylogRemove: {"maybeEnableKeylog", 189, 10}, asKeylogOn: {"maybeEnableKeylog", 198, 18},
	asKeylogEmit: {"onkeylog", 193, 13}, asNameHost: {"getName", 209, 22},
	asAddName: {"addRequest", 248, 21}, asAddReset: {"addRequest", 268, 5}, asAddReuse: {"addRequest", 269, 10}, asAddSetReq: {"addRequest", 270, 5},
	asAddCreate: {"addRequest", 276, 10}, asAddAsyncRes: {"addRequest", 290, 34},
	asAddCbOnSocket: {"", 278, 13}, asAddCbSetReq: {"", 280, 9},
	asServerHeader: {"calculateServerName", 336, 26}, asServerValidate: {"calculateServerName", 338, 5},
	asServerIsIP: {"calculateServerName", 357, 11},
	asCreateName: {"createSocket", 303, 21}, asCreateConn: {"createSocket", 324, 26},
	asCreateOncreate: {"createSocket", 326, 5},
	asOncreateErr:    {"", 311, 14}, asOncreateInstall: {"", 316, 5}, asOncreateCb: {"", 317, 5},
	asFreeName: {"", 117, 23}, asFreeDestroyW: {"", 126, 14}, asFreeScope: {"", 136, 21},
	asFreeScopeReset: {"", 137, 11}, asFreeScopeSet: {"", 138, 11}, asFreeSet: {"", 142, 9},
	asFreeDestroyK: {"", 154, 14}, asFreeKeep: {"", 167, 15}, asFreeDestroyL: {"", 168, 14},
	asFreeRemove: {"", 175, 10}, asFreeOnce: {"", 177, 12},
	asResetAsync: {"asyncResetHandle", 539, 12}, asResetProvider: {"asyncResetHandle", 539, 47},
	asResetID:        {"asyncResetHandle", 540, 38},
	asSetReqOnSocket: {"setRequestSocket", 526, 7}, asSetReqTimeout: {"setRequestSocket", 531, 10},
	asInstFree: {"installListeners", 367, 5}, asInstClose: {"installListeners", 377, 5},
	asInstTimeout: {"installListeners", 389, 5}, asInstRemove: {"installListeners", 403, 5},
	asInstKeylog: {"installListeners", 406, 7},
	asOnFreeEmit: {"onFree", 365, 11}, asOnCloseRemove: {"onClose", 375, 11},
	asOnTimeoutDestroy: {"onTimeout", 386, 16}, asOnRemoveRemove: {"onRemove", 397, 11},
	asOnRemoveClose: {"onRemove", 398, 7}, asOnRemoveFree: {"onRemove", 399, 7},
	asOnRemoveTimeout: {"onRemove", 400, 7}, asOnRemoveAgent: {"onRemove", 401, 7},
	asRemoveName: {"removeSocket", 411, 21}, asRemoveCreate: {"removeSocket", 458, 10},
	asRemoveCbOnSocket: {"", 460, 13}, asRemoveCbEmit: {"", 462, 16},
	asKeepKeep: {"keepSocketAlive", 469, 10}, asKeepUnref: {"keepSocketAlive", 470, 10},
	asKeepTimeout: {"keepSocketAlive", 498, 12},
	asReuseRemove: {"reuseSocket", 506, 10}, asReuseSet: {"reuseSocket", 507, 20}, asReuseRef: {"reuseSocket", 508, 10},
	asDestroyDestroy: {"destroy", 519, 20},
}

// agentCallees are the callees of the sites' calls as node's source writes them, which V8's TypeError
// for one that is no function names.
var agentCallees = [nASiteCount]string{
	asOn: "this.on", asOnNL: "this.on", asFreeDestroy: "socket.destroy", asFreeEmit: "socket.emit",
	asKeylogRemove: "this.removeListener", asAddName: "this.getName", asAddReuse: "this.reuseSocket",
	asAddCreate: "this.createSocket", asAddCbOnSocket: "req.onSocket", asServerHeader: "req.getHeader",
	asServerIsIP: "net.isIP", asCreateName: "this.getName", asCreateConn: "this.createConnection",
	asFreeName: "this.getName", asFreeDestroyW: "socket.destroy", asFreeScope: "reqAsyncRes.runInAsyncScope",
	asFreeDestroyK: "socket.destroy", asFreeKeep: "this.keepSocketAlive", asFreeDestroyL: "socket.destroy",
	asFreeRemove: "this.removeSocket", asFreeOnce: "socket.once", asResetAsync: "handle.asyncReset",
	asResetProvider: "handle.getProviderType", asResetID: "handle.getAsyncId", asSetReqOnSocket: "req.onSocket",
	asSetReqTimeout: "socket.setTimeout", asInstFree: "s.on", asInstClose: "s.on", asInstTimeout: "s.on",
	asInstRemove: "s.on", asInstKeylog: "s.on", asOnCloseRemove: "agent.removeSocket",
	asOnTimeoutDestroy: "s.destroy", asOnRemoveRemove: "agent.removeSocket", asOnRemoveClose: "s.removeListener",
	asOnRemoveFree: "s.removeListener", asOnRemoveTimeout: "s.removeListener", asOnRemoveAgent: "s.removeListener",
	asRemoveName: "this.getName", asRemoveCreate: "this.createSocket", asRemoveCbOnSocket: "req.onSocket",
	asRemoveCbEmit: "socket.emit", asKeepKeep: "socket.setKeepAlive", asKeepUnref: "socket.unref",
	asKeepTimeout: "socket.setTimeout", asReuseRemove: "socket.removeListener", asReuseRef: "socket.ref",
	asDestroyDestroy: "setName[n].destroy",
}

func loadAgent(r *js.Runtime, module js.Value) error {
	m := &agentMod{r: r, dbg: builtin.Debuglog(r, "http"), once: r.FrameSite("", "node:internal/util", 545, 20)}
	for i, s := range agentSites {
		m.fr[i] = r.FrameSite(s.name, "node:_http_agent", s.line, s.column)
		name := s.name
		if name == "Agent" {
			name = "new Agent"
		}
		m.fr[nASiteCount+asite(i)] = r.FrameSite(name, "node:_http_agent", s.line, s.column)
	}
	if err := m.lookups(); err != nil {
		return err
	}
	if err := m.templates(); err != nil {
		return err
	}
	if err := m.class(); err != nil {
		return err
	}
	r.SetData(agentKey{}, m)
	opts, err := r.NewObjectWith(js.Value{}, []js.PropKey{m.k.keepAlive, m.k.scheduling, m.k.timeout},
		[]js.Value{r.Bool(true), m.str.lifo, r.Number(5000)})
	if err != nil {
		return err
	}
	global, err := r.New(m.ctor, opts)
	if err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := exports.Set("Agent", m.ctor); err != nil {
		return err
	}
	if err := exports.Set("globalAgent", global); err != nil {
		return err
	}
	return module.Set("exports", exports)
}

func (m *agentMod) lookups() error {
	r := m.r
	var err error
	if m.net, err = builtin.Require(r, "net"); err != nil {
		return err
	}
	m.net = m.net.Keep()
	if m.eventEmitter, err = builtin.Require(r, "events"); err != nil {
		return err
	}
	m.eventEmitter = m.eventEmitter.Keep()
	var ok bool
	if m.eeInit, ok = events.Method(r, m.eventEmitter); !ok {
		return r.ThrowTypeError("http: events not loaded")
	}
	m.ee = events.Of(r)
	util, err := builtin.Require(r, "internal/util")
	if err != nil {
		return err
	}
	hooks, err := builtin.Require(r, "internal/async_hooks")
	if err != nil {
		return err
	}
	symbols, err := hooks.Get("symbols")
	if err != nil {
		return err
	}
	asyncHooks, err := builtin.Require(r, "async_hooks")
	if err != nil {
		return err
	}
	for _, g := range []struct {
		dst  *js.Value
		o    js.Value
		name string
	}{
		{&m.emptyObject, util, "kEmptyObject"},
		{&m.asyncID, symbols, "async_id_symbol"}, {&m.asyncResource, asyncHooks, "AsyncResource"},
	} {
		v, err := g.o.Get(g.name)
		if err != nil {
			return err
		}
		*g.dst = v.Keep()
	}
	if m.null, err = r.ToValue(nil); err != nil {
		return err
	}
	for _, s := range []struct {
		dst  *js.Value
		desc string
	}{{&m.kOnKeylog, "onkeylog"}, {&m.kRequestOptions, "requestOptions"}, {&m.kRequestAsyncResource, "requestAsyncResource"}} {
		sym, err := r.NewSymbol(s.desc)
		if err != nil {
			return err
		}
		*s.dst = sym.Keep()
	}
	st := &m.str
	for _, s := range []struct {
		dst *js.Value
		s   string
	}{
		{&st.free, "free"}, {&st.newListener, "newListener"}, {&st.errorEvent, "error"}, {&st.keylog, "keylog"},
		{&st.agentRemove, "agentRemove"}, {&st.closeEvent, "close"}, {&st.timeoutEvent, "timeout"},
		{&st.scheduling, "scheduling"}, {&st.maxTotalSockets, "maxTotalSockets"}, {&st.httpProtocol, "http:"},
		{&st.lifo, "lifo"}, {&st.fifo, "fifo"}, {&st.queued, "QueuedRequest"},
		{&st.hostHeader, "options.headers.host"}, {&st.host, "host"}, {&st.keepAlive, "keep-alive"},
		{&st.empty, ""}, {&st.bracket, "["},
	} {
		v, err := r.Key(s.s)
		if err != nil {
			return err
		}
		*s.dst = v.Keep()
	}
	if m.schedulings, err = r.ToValue([]string{"fifo", "lifo"}); err != nil {
		return err
	}
	m.schedulings = m.schedulings.Keep()
	k := &m.k
	for _, p := range []struct {
		dst  *js.PropKey
		name string
	}{
		{&k.defaultPort, "defaultPort"}, {&k.protocol, "protocol"}, {&k.options, "options"},
		{&k.requests, "requests"}, {&k.sockets, "sockets"}, {&k.freeSockets, "freeSockets"},
		{&k.keepAliveMsecs, "keepAliveMsecs"}, {&k.keepAlive, "keepAlive"}, {&k.maxSockets, "maxSockets"},
		{&k.maxFreeSockets, "maxFreeSockets"}, {&k.scheduling, "scheduling"},
		{&k.maxTotalSockets, "maxTotalSockets"}, {&k.totalSocketCount, "totalSocketCount"},
		{&k.noDelay, "noDelay"}, {&k.path, "path"}, {&k.timeout, "timeout"}, {&k.socketPath, "socketPath"},
		{&k.servername, "servername"}, {&k.host, "host"}, {&k.port, "port"}, {&k.localAddress, "localAddress"},
		{&k.family, "family"}, {&k.agentKey, "_agentKey"}, {&k.encoding, "encoding"},
		{&k.keepAliveInitialDelay, "keepAliveInitialDelay"}, {&k.destroyed, "destroyed"},
		{&k.writable, "writable"}, {&k.httpMessage, "_httpMessage"}, {&k.shouldKeepAlive, "shouldKeepAlive"},
		{&k.res, "res"}, {&k.headers, "headers"}, {&k.reusedSocket, "reusedSocket"},
		{&k.onSocket, "onSocket"}, {&k.getHeader, "getHeader"}, {&k.destroy, "destroy"}, {&k.emit, "emit"},
		{&k.on, "on"}, {&k.once, "once"}, {&k.removeListener, "removeListener"},
		{&k.setKeepAlive, "setKeepAlive"}, {&k.unref, "unref"}, {&k.ref, "ref"},
		{&k.setTimeout, "setTimeout"}, {&k.handle, "_handle"}, {&k.asyncReset, "asyncReset"},
		{&k.getProviderType, "getProviderType"}, {&k.getAsyncID, "getAsyncId"}, {&k.length, "length"},
		{&k.push, "push"}, {&k.pop, "pop"}, {&k.indexOf, "indexOf"}, {&k.includes, "includes"},
		{&k.runInAsyncScope, "runInAsyncScope"}, {&k.createConnection, "createConnection"},
		{&k.getNameKey, "getName"}, {&k.reuseSocketKey, "reuseSocket"}, {&k.createSocketKey, "createSocket"},
		{&k.removeSocketKey, "removeSocket"}, {&k.keepSocketAliveKey, "keepSocketAlive"}, {&k.isIP, "isIP"},
		{&k.type_, "type"}, {&k.handle_, "handle"}, {&k.splice, "splice"}, {&k.message, "message"},
		{&k.stack, "stack"},
	} {
		var err error
		if *p.dst, err = r.PropKey(p.name); err != nil {
			return err
		}
	}
	return nil
}

// templates makes the functions node makes per call: closures over an agent, a request or a socket,
// as function templates whose data holds what the closure captured.
func (m *agentMod) templates() error {
	r := m.r
	for _, t := range []struct {
		dst    **js.FunctionTemplate
		name   string
		length int
		fn     js.Func
	}{
		{&m.freeT, "", 2, m.onFreeJS}, {&m.keylogT, "onkeylog", 1, m.onkeylogJS},
		{&m.oncreateT, "", 0, m.oncreateJS}, {&m.addCbT, "", 2, m.addCbJS},
		{&m.removeCbT, "", 2, m.removeCbJS}, {&m.scopeT, "", 0, m.scopeJS},
		{&m.onFreeT, "onFree", 0, m.onSocketFreeJS}, {&m.onCloseT, "onClose", 1, m.onCloseJS},
		{&m.onTimeoutT, "onTimeout", 0, m.onTimeoutJS}, {&m.onRemoveT, "onRemove", 0, m.onRemoveJS},
	} {
		var err error
		if *t.dst, err = r.NewFunctionTemplate(t.name, t.length, t.fn); err != nil {
			return err
		}
	}
	free, err := goutil.LentFunction(r, "freeSocketErrorListener", 1, m.freeSocketErrorListenerJS)
	if err != nil {
		return err
	}
	m.freeErrorListener = free.Keep()
	keylog, err := goutil.LentFunction(r, "maybeEnableKeylog", 1, m.maybeEnableKeylogJS)
	if err != nil {
		return err
	}
	m.maybeKeylog = keylog.Keep()
	reused, err := goutil.LentFunction(r, "ReusedHandle", 2, func(c js.FunctionCall) (js.Value, error) {
		if err := setProp(r, c.This, m.k.type_, c.Argument(0)); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, setProp(r, c.This, m.k.handle_, c.Argument(1))
	})
	if err != nil {
		return err
	}
	if m.reusedProto, err = reused.Get("prototype"); err != nil {
		return err
	}
	m.reusedProto = m.reusedProto.Keep()
	m.reusedT = r.NewObjectTemplate()
	for _, k := range []js.PropKey{m.k.type_, m.k.handle_} {
		if err := m.reusedT.Set(k.Value(), js.Value{}); err != nil {
			return err
		}
	}
	return nil
}

// class makes Agent, its prototype and its static, in node's order.
func (m *agentMod) class() error {
	r := m.r
	ctor, err := r.NewLentConstructor("Agent", m.construct)
	if err != nil {
		return err
	}
	if err := ctor.DefineDataProperty("length", r.Number(1), false, false, true); err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	m.ctor, m.proto = ctor.Keep(), proto.Keep()
	eeProto, err := m.eventEmitter.Get("prototype")
	if err != nil {
		return err
	}
	if err := proto.SetPrototype(eeProto); err != nil {
		return err
	}
	if err := ctor.SetPrototype(m.eventEmitter); err != nil {
		return err
	}
	if err := ctor.DefineDataProperty("defaultMaxSockets", r.Number(math.Inf(1)), true, true, true); err != nil {
		return err
	}
	connect, err := m.net.Get("createConnection")
	if err != nil {
		return err
	}
	if err := proto.DefineDataProperty("createConnection", connect, true, true, true); err != nil {
		return err
	}
	for _, mt := range []struct {
		name   string
		length int
		fn     js.Func
		host   *goutil.HostFn
		key    js.PropKey
	}{
		{"getName", 0, m.getNameJS, &m.getName, m.k.getNameKey},
		{"addRequest", 4, m.addRequestJS, nil, js.PropKey{}},
		{"createSocket", 3, m.createSocketJS, &m.createSocket, m.k.createSocketKey},
		{"removeSocket", 2, m.removeSocketJS, &m.removeSocket, m.k.removeSocketKey},
		{"keepSocketAlive", 1, m.keepSocketAliveJS, &m.keepSocketAlive, m.k.keepSocketAliveKey},
		{"reuseSocket", 2, m.reuseSocketJS, &m.reuseSocket, m.k.reuseSocketKey},
		{"destroy", 0, m.destroyJS, nil, js.PropKey{}},
	} {
		f, err := goutil.LentFunction(r, mt.name, mt.length, mt.fn)
		if err != nil {
			return err
		}
		if mt.host != nil {
			*mt.host = goutil.HostFn{V: f.Keep(), Fn: mt.fn, K: mt.key}
		}
		if err := proto.DefineDataProperty(mt.name, f, true, true, true); err != nil {
			return err
		}
	}
	return m.agentTemplate()
}

// agentTemplate makes the template of an agent's own properties in the order node's constructor
// leaves them: EventEmitter's, then the agent's.
func (m *agentMod) agentTemplate() error {
	r := m.r
	shapeMode, capture, ok := events.InstanceSymbols(r)
	if !ok {
		return r.ThrowTypeError("http: _http_agent loaded before events")
	}
	k := &m.k
	m.fields = []js.PropKey{k.defaultPort, k.protocol, k.options, k.requests, k.sockets, k.freeSockets,
		k.keepAliveMsecs, k.keepAlive, k.maxSockets, k.maxFreeSockets, k.scheduling, k.maxTotalSockets,
		k.totalSocketCount}
	m.template = r.NewObjectTemplate()
	for _, name := range []string{"_events", "_eventsCount", "_maxListeners"} {
		key, err := r.Key(name)
		if err != nil {
			return err
		}
		if err := m.template.Set(key, js.Value{}); err != nil {
			return err
		}
	}
	for _, s := range []js.Value{shapeMode, capture} {
		if err := m.template.Set(s, js.Value{}); err != nil {
			return err
		}
	}
	for _, f := range m.fields {
		if err := m.template.Set(f.Value(), js.Value{}); err != nil {
			return err
		}
	}
	return nil
}

func (m *agentMod) in(s asite, this js.Value, fn func() error) error {
	return m.r.InFrame(m.fr[s], this, fn)
}

// call is o[k](...args) at site s.
func (m *agentMod) call(s asite, this, o js.Value, k js.PropKey, args ...js.Value) (ret js.Value, err error) {
	err = m.in(s, this, func() error {
		f, err := getStrict(m.r, o, k)
		if err != nil {
			return err
		}
		ret, err = callMethod(m.r, f, o, agentCallees[s%nASiteCount], args...)
		return err
	})
	return ret, err
}

// callFn is fn(...args) at site s, fn called with no receiver.
func (m *agentMod) callFn(s asite, this, fn js.Value, args ...js.Value) (ret js.Value, err error) {
	err = m.in(s, this, func() (err error) {
		ret, err = fn.Call(js.Value{}, args...)
		return err
	})
	return ret, err
}

// validateAt is internal/validators' v(...args) at site s.
func (m *agentMod) validateAt(s asite, this js.Value, v nutil.Validator, args ...js.Value) (ret js.Value, err error) {
	err = m.in(s, this, func() (err error) {
		ret, err = nutil.Validate(m.r, v, args...)
		return err
	})
	return ret, err
}

// callOwn is o[h.K](...args) at site s, for a method of Agent.prototype: its Go body runs with no JS
// call in between while o's method is still it.
func (m *agentMod) callOwn(s asite, this js.Value, h goutil.HostFn, o js.Value, args ...js.Value) (ret js.Value, err error) {
	err = m.in(s, this, func() error {
		f, err := getStrict(m.r, o, h.K)
		if err != nil {
			return err
		}
		if f.StrictEquals(h.V) {
			ret, err = h.Fn(js.FunctionCall{This: o, Arguments: args})
			return err
		}
		ret, err = callMethod(m.r, f, o, agentCallees[s], args...)
		return err
	})
	return ret, err
}

func (m *agentMod) emit(s asite, this, o js.Value, args ...js.Value) (ret js.Value, err error) {
	err = m.in(s, this, func() (err error) {
		ret, err = m.ee.Emit(o, args...)
		return err
	})
	return ret, err
}

func (m *agentMod) log(args ...any) error {
	if !m.dbg.On() {
		return nil
	}
	vs := make([]js.Value, len(args))
	for i, a := range args {
		var err error
		switch x := a.(type) {
		case js.Value:
			vs[i] = x
		default:
			if vs[i], err = m.r.ToValue(x); err != nil {
				return err
			}
		}
	}
	return m.dbg.Log(vs...)
}

// orDefault is o[k] || def.
func orDefault(o js.Value, k js.PropKey, def js.Value) (js.Value, error) {
	v, err := o.GetProp(k)
	if err != nil || v.ToBoolean() {
		return v, err
	}
	return def, nil
}

// plus is the string `+ v` adds to a string: v's ToPrimitive, as a string.
func plus(r *js.Runtime, v js.Value) (string, error) {
	if v.IsString() {
		return v.String(), nil
	}
	p, err := r.ToPrimitive(v)
	if err != nil {
		return "", err
	}
	return p.ToString()
}

// merged is {__proto__: null, ...a, ...b} at sites sa and sb: b is read by get after a is copied.
func (m *agentMod) merged(this js.Value, sa, sb asite, a js.Value, b func() (js.Value, error)) (js.Value, error) {
	o, err := m.nullObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := m.in(sa, this, func() error { return o.CopyDataProperties(a) }); err != nil {
		return js.Value{}, err
	}
	if b != nil {
		src, err := b()
		if err != nil {
			return js.Value{}, err
		}
		if err := m.in(sb, this, func() error { return o.CopyDataProperties(src) }); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

func (m *agentMod) construct(c js.FunctionCall) (js.Value, error) {
	this, options := c.This, c.Argument(0)
	ok, err := m.r.InstanceOf(this, m.ctor)
	if err != nil {
		return js.Value{}, err
	}
	if !ok {
		var agent js.Value
		err := m.in(asNew, this, func() (err error) {
			agent, err = m.r.New(m.ctor, options)
			return err
		})
		return agent, err
	}
	return js.Value{}, m.init(this, options, !c.NewTarget.IsUndefined())
}

// nullObject is {__proto__: null}, born as an object literal is.
func (m *agentMod) nullObject() (js.Value, error) { return m.r.NewObjectWith(m.null, nil, nil) }

// init is the body of Agent(options) on this.
func (m *agentMod) init(this, options js.Value, isNew bool) error {
	site := func(s asite) asite {
		if isNew {
			return s + nASiteCount
		}
		return s
	}
	r, k := m.r, &m.k
	opts, err := m.merged(js.Value{}, site(asSpreadInit), 0, options, nil)
	if err != nil {
		return err
	}
	if nd, err := opts.GetProp(k.noDelay); err != nil {
		return err
	} else if nd.IsUndefined() {
		if err := opts.SetProp(k.noDelay, r.Bool(true)); err != nil {
			return err
		}
	}
	if err := opts.SetProp(k.path, m.null); err != nil {
		return err
	}
	var requests, sockets, free js.Value
	for _, dst := range []*js.Value{&requests, &sockets, &free} {
		if *dst, err = m.nullObject(); err != nil {
			return err
		}
	}
	keepAliveMsecs, err := orDefault(opts, k.keepAliveMsecs, r.Number(1000))
	if err != nil {
		return err
	}
	keepAlive, err := orDefault(opts, k.keepAlive, r.Bool(false))
	if err != nil {
		return err
	}
	maxSockets, err := m.maxSocketsDefault(opts)
	if err != nil {
		return err
	}
	maxFree, err := orDefault(opts, k.maxFreeSockets, r.Number(256))
	if err != nil {
		return err
	}
	scheduling, err := orDefault(opts, k.scheduling, m.str.lifo)
	if err != nil {
		return err
	}
	maxTotal, err := opts.GetProp(k.maxTotalSockets)
	if err != nil {
		return err
	}
	var u js.Value
	values := [...]js.Value{u, u, u, u, u, r.Number(80), m.str.httpProtocol, opts, requests, sockets, free,
		keepAliveMsecs, keepAlive, maxSockets, maxFree, scheduling, maxTotal, r.Number(0)}
	ok, err := m.template.Configure(this, values[:]...)
	if err != nil {
		return err
	}
	if ok {
		_, err = m.eeInit(js.FunctionCall{This: this})
	} else {
		if _, err = m.eeInit(js.FunctionCall{This: this}); err == nil {
			for i, f := range m.fields {
				if err = setProp(r, this, f, values[5+i]); err != nil {
					break
				}
			}
		}
	}
	if err != nil {
		return err
	}
	if _, err := m.validateAt(site(asValidOne), js.Value{}, nutil.ValidateOneOf, scheduling, m.str.scheduling, m.schedulings); err != nil {
		return err
	}
	if !maxTotal.IsUndefined() {
		if _, err := m.validateAt(site(asValidNum), js.Value{}, nutil.ValidateNumber, maxTotal, m.str.maxTotalSockets, r.Number(1)); err != nil {
			return err
		}
	} else if err := setProp(r, this, k.maxTotalSockets, r.Number(math.Inf(1))); err != nil {
		return err
	}
	data, err := r.NewArray(this)
	if err != nil {
		return err
	}
	onFree, err := m.freeT.New(data)
	if err != nil {
		return err
	}
	if _, err := m.call(site(asOn), js.Value{}, this, k.on, m.str.free, onFree); err != nil {
		return err
	}
	_, err = m.call(site(asOnNL), js.Value{}, this, k.on, m.str.newListener, m.maybeKeylog)
	return err
}

// maxSocketsDefault is options.maxSockets || Agent.defaultMaxSockets.
func (m *agentMod) maxSocketsDefault(opts js.Value) (js.Value, error) {
	v, err := opts.GetProp(m.k.maxSockets)
	if err != nil || v.ToBoolean() {
		return v, err
	}
	return m.ctor.Get("defaultMaxSockets")
}

// getNameJS is getName(options = kEmptyObject): host:port:localAddress[:family][:socketPath].
func (m *agentMod) getNameJS(c js.FunctionCall) (js.Value, error) {
	r, k := m.r, &m.k
	options := c.Argument(0)
	if options.IsUndefined() {
		options = m.emptyObject
	}
	if options.IsNullish() {
		return m.read(asNameHost, c.This, options, k.host)
	}
	host, err := options.GetProp(k.host)
	if err != nil {
		return js.Value{}, err
	}
	var b strings.Builder
	if host.ToBoolean() {
		s, err := plus(r, host)
		if err != nil {
			return js.Value{}, err
		}
		b.WriteString(s)
	} else {
		b.WriteString("localhost")
	}
	b.WriteByte(':')
	port, err := getStrict(r, options, k.port)
	if err != nil {
		return js.Value{}, err
	}
	if port.ToBoolean() {
		s, err := plus(r, port)
		if err != nil {
			return js.Value{}, err
		}
		b.WriteString(s)
	}
	b.WriteByte(':')
	local, err := getStrict(r, options, k.localAddress)
	if err != nil {
		return js.Value{}, err
	}
	if local.ToBoolean() {
		s, err := plus(r, local)
		if err != nil {
			return js.Value{}, err
		}
		b.WriteString(s)
	}
	family, err := getStrict(r, options, k.family)
	if err != nil {
		return js.Value{}, err
	}
	if isNumber(family, 4) {
		b.WriteString(":4")
	} else if isNumber(family, 6) {
		b.WriteString(":6")
	}
	path, err := getStrict(r, options, k.socketPath)
	if err != nil {
		return js.Value{}, err
	}
	if path.ToBoolean() {
		s, err := path.ToString()
		if err != nil {
			return js.Value{}, err
		}
		b.WriteByte(':')
		b.WriteString(s)
	}
	return r.ToValue(b.String())
}

// group is this[set][name].
func (m *agentMod) group(this js.Value, set js.PropKey, name js.Value) (js.Value, error) {
	o, err := getStrict(m.r, this, set)
	if err != nil {
		return js.Value{}, err
	}
	return getKeyStrict(m.r, o, name)
}

func getKeyStrict(r *js.Runtime, o, key js.Value) (js.Value, error) {
	if o.IsNullish() {
		return js.Value{}, throwRead(r, o, key.String())
	}
	return o.GetKey(key)
}

// ensure is this[set][name] ||= [].
func (m *agentMod) ensure(this js.Value, set js.PropKey, name js.Value) error {
	o, err := getStrict(m.r, this, set)
	if err != nil {
		return err
	}
	cur, err := getKeyStrict(m.r, o, name)
	if err != nil || cur.ToBoolean() {
		return err
	}
	arr, err := m.r.NewArray()
	if err != nil {
		return err
	}
	return o.SetKeyValue(name, arr)
}

// groupPush is this[set][name].push(item).
func (m *agentMod) groupPush(this js.Value, set js.PropKey, name, item js.Value) error {
	arr, err := m.group(this, set, name)
	if err != nil {
		return err
	}
	if arr.IsArray() {
		return arr.Push(item)
	}
	_, err = invoke(m.r, arr, m.k.push, item)
	return err
}

func (m *agentMod) addRequestJS(c js.FunctionCall) (js.Value, error) {
	r, k, this := m.r, &m.k, c.This
	req, options := c.Argument(0), c.Argument(1)
	var err error
	if options.IsString() {
		if options, err = r.NewObjectWith(m.null, []js.PropKey{k.host, k.port, k.localAddress},
			[]js.Value{options, c.Argument(2), c.Argument(3)}); err != nil {
			return js.Value{}, err
		}
	}
	options, err = m.merged(this, asAddSpread, asAddSpread2, options, func() (js.Value, error) { return getStrict(r, this, k.options) })
	if err != nil {
		return js.Value{}, err
	}
	if err := m.socketPathOption(options); err != nil {
		return js.Value{}, err
	}
	if err := m.in(asAddNorm, this, func() error { return m.normalizeServerName(options, req) }); err != nil {
		return js.Value{}, err
	}
	name, err := m.callOwn(asAddName, this, m.getName, this, options)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.ensure(this, k.sockets, name); err != nil {
		return js.Value{}, err
	}
	freeSockets, err := m.group(this, k.freeSockets, name)
	if err != nil {
		return js.Value{}, err
	}
	var socket js.Value
	if freeSockets.ToBoolean() {
		if socket, err = m.takeFree(this, freeSockets, name); err != nil {
			return js.Value{}, err
		}
	}
	var freeLen int64
	if freeSockets.ToBoolean() {
		if freeLen, err = freeSockets.Length(); err != nil {
			return js.Value{}, err
		}
	}
	current, err := m.group(this, k.sockets, name)
	if err != nil {
		return js.Value{}, err
	}
	n, err := getStrict(r, current, k.length)
	if err != nil {
		return js.Value{}, err
	}
	sockLen, err := plusNumber(r, r.Number(float64(freeLen)), n)
	if err != nil {
		return js.Value{}, err
	}
	if socket.ToBoolean() {
		if err := m.in(asAddReset, this, func() error { return m.resetHandle(socket) }); err != nil {
			return js.Value{}, err
		}
		if _, err := m.callOwn(asAddReuse, this, m.reuseSocket, this, socket, req); err != nil {
			return js.Value{}, err
		}
		if err := m.in(asAddSetReq, this, func() error { return m.setRequestSocket(this, req, socket) }); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, m.groupPush(this, k.sockets, name, socket)
	}
	maxSockets, err := getStrict(r, this, k.maxSockets)
	if err != nil {
		return js.Value{}, err
	}
	less, err := lessThan(r, sockLen, maxSockets)
	if err != nil {
		return js.Value{}, err
	}
	if less {
		total, err := getStrict(r, this, k.totalSocketCount)
		if err != nil {
			return js.Value{}, err
		}
		maxTotal, err := getStrict(r, this, k.maxTotalSockets)
		if err != nil {
			return js.Value{}, err
		}
		less, err = lessThan(r, total, maxTotal)
		if err != nil {
			return js.Value{}, err
		}
	}
	if less {
		if m.dbg.On() {
			if err := m.log("call onSocket", sockLen, r.Number(float64(freeLen))); err != nil {
				return js.Value{}, err
			}
		}
		data, err := r.NewArray(this, req)
		if err != nil {
			return js.Value{}, err
		}
		cb, err := m.addCbT.New(data)
		if err != nil {
			return js.Value{}, err
		}
		_, err = m.callOwn(asAddCreate, this, m.createSocket, this, req, options, cb)
		return js.Value{}, err
	}
	if err := m.log("wait for socket"); err != nil {
		return js.Value{}, err
	}
	if err := m.ensure(this, k.requests, name); err != nil {
		return js.Value{}, err
	}
	if err := req.SetKeyValue(m.kRequestOptions, options); err != nil {
		return js.Value{}, err
	}
	var res js.Value
	err = m.in(asAddAsyncRes, this, func() (err error) {
		res, err = r.New(m.asyncResource, m.str.queued)
		return err
	})
	if err != nil {
		return js.Value{}, err
	}
	if err := req.SetKeyValue(m.kRequestAsyncResource, res); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, m.groupPush(this, k.requests, name, req)
}

// plusNumber is a + b for numbers, or whatever + makes of others.
func plusNumber(r *js.Runtime, a, b js.Value) (js.Value, error) {
	if a.IsNumber() && b.IsNumber() {
		x, _ := a.ToNumber()
		y, _ := b.ToNumber()
		return r.Number(x + y), nil
	}
	pa, err := r.ToPrimitive(a)
	if err != nil {
		return js.Value{}, err
	}
	pb, err := r.ToPrimitive(b)
	if err != nil {
		return js.Value{}, err
	}
	if pa.IsString() || pb.IsString() {
		sa, err := pa.ToString()
		if err != nil {
			return js.Value{}, err
		}
		sb, err := pb.ToString()
		if err != nil {
			return js.Value{}, err
		}
		return r.ToValue(sa + sb)
	}
	x, err := pa.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	y, err := pb.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	return r.Number(x + y), nil
}

// takeFree is addRequest's pick from this.freeSockets[name]: destroyed sockets dropped, then the
// first (fifo) or the last, the name deleted once the list is empty.
func (m *agentMod) takeFree(this, freeSockets, name js.Value) (js.Value, error) {
	r, k := m.r, &m.k
	for {
		n, err := freeSockets.Length()
		if err != nil || n == 0 {
			return js.Value{}, m.dropEmpty(this, freeSockets, name, err)
		}
		first, err := freeSockets.GetIndex(0)
		if err != nil {
			return js.Value{}, err
		}
		d, err := getStrict(r, first, k.destroyed)
		if err != nil {
			return js.Value{}, err
		}
		if !d.ToBoolean() {
			break
		}
		if _, err := freeSockets.Shift(); err != nil {
			return js.Value{}, err
		}
	}
	scheduling, err := getStrict(r, this, k.scheduling)
	if err != nil {
		return js.Value{}, err
	}
	var socket js.Value
	if scheduling.IsString() && scheduling.String() == "fifo" {
		socket, err = freeSockets.Shift()
	} else {
		socket, err = m.pop(freeSockets)
	}
	if err != nil {
		return js.Value{}, err
	}
	return socket, m.dropEmpty(this, freeSockets, name, nil)
}

// dropEmpty is `if (!freeSockets.length) delete this.freeSockets[name]`, after err.
func (m *agentMod) dropEmpty(this, freeSockets, name js.Value, err error) error {
	if err != nil {
		return err
	}
	n, err := freeSockets.Length()
	if err != nil || n != 0 {
		return err
	}
	set, err := getStrict(m.r, this, m.k.freeSockets)
	if err != nil {
		return err
	}
	return set.DeleteKey(name)
}

func (m *agentMod) pop(arr js.Value) (js.Value, error) {
	if !arr.IsArray() {
		return invoke(m.r, arr, m.k.pop)
	}
	n, err := arr.Length()
	if err != nil || n == 0 {
		return js.Value{}, err
	}
	v, err := arr.GetIndex(n - 1)
	if err != nil {
		return js.Value{}, err
	}
	return v, arr.SetProp(m.k.length, m.r.Number(float64(n-1)))
}

func (m *agentMod) socketPathOption(options js.Value) error {
	sp, err := options.GetProp(m.k.socketPath)
	if err != nil || !sp.ToBoolean() {
		return err
	}
	return options.SetProp(m.k.path, sp)
}

// normalizeServerName is options.servername ||= calculateServerName(options, req), unless it is the empty string.
func (m *agentMod) normalizeServerName(options, req js.Value) error {
	sn, err := options.GetProp(m.k.servername)
	if err != nil {
		return err
	}
	if sn.ToBoolean() || (sn.IsString() && sn.String() == "") {
		return nil
	}
	var name js.Value
	err = m.in(asNormCalc, js.Value{}, func() (err error) {
		name, err = m.calculateServerName(options, req)
		return err
	})
	if err != nil {
		return err
	}
	return options.SetProp(m.k.servername, name)
}

func (m *agentMod) calculateServerName(options, req js.Value) (js.Value, error) {
	r := m.r
	servername, err := options.GetProp(m.k.host)
	if err != nil {
		return js.Value{}, err
	}
	header, err := m.call(asServerHeader, js.Value{}, req, m.k.getHeader, m.str.host)
	if err != nil {
		return js.Value{}, err
	}
	if header.ToBoolean() {
		if _, err := m.validateAt(asServerValidate, js.Value{}, nutil.ValidateString, header, m.str.hostHeader); err != nil {
			return js.Value{}, err
		}
		h := header.String()
		switch {
		case strings.HasPrefix(h, "["):
			if i := strings.IndexByte(h, ']'); i == -1 {
				servername = header
			} else if servername, err = r.ToValue(h[1:i]); err != nil {
				return js.Value{}, err
			}
		default:
			host, _, _ := strings.Cut(h, ":")
			if servername, err = r.ToValue(host); err != nil {
				return js.Value{}, err
			}
		}
	}
	ip, err := m.call(asServerIsIP, js.Value{}, m.net, m.k.isIP, servername)
	if err != nil {
		return js.Value{}, err
	}
	if ip.ToBoolean() {
		return m.str.empty, nil
	}
	return servername, nil
}

func (m *agentMod) createSocketJS(c js.FunctionCall) (js.Value, error) {
	r, k, this := m.r, &m.k, c.This
	req, options, cb := c.Argument(0), c.Argument(1), c.Argument(2)
	options, err := m.merged(this, asCreateSpread, asCreateSpread2, options, func() (js.Value, error) { return getStrict(r, this, k.options) })
	if err != nil {
		return js.Value{}, err
	}
	if err := m.socketPathOption(options); err != nil {
		return js.Value{}, err
	}
	if err := m.in(asCreateNorm, this, func() error { return m.normalizeServerName(options, req) }); err != nil {
		return js.Value{}, err
	}
	name, err := m.callOwn(asCreateName, this, m.getName, this, options)
	if err != nil {
		return js.Value{}, err
	}
	if err := options.SetProp(k.agentKey, name); err != nil {
		return js.Value{}, err
	}
	if m.dbg.On() {
		if err := m.log("createConnection", name, options); err != nil {
			return js.Value{}, err
		}
	}
	if err := options.SetProp(k.encoding, m.null); err != nil {
		return js.Value{}, err
	}
	data, err := r.NewArray(this, name, options, cb, r.Bool(false))
	if err != nil {
		return js.Value{}, err
	}
	oncreate, err := m.oncreateT.New(data)
	if err != nil {
		return js.Value{}, err
	}
	keepAlive, err := getStrict(r, this, k.keepAlive)
	if err != nil {
		return js.Value{}, err
	}
	if keepAlive.ToBoolean() {
		if err := options.SetProp(k.keepAlive, keepAlive); err != nil {
			return js.Value{}, err
		}
		msecs, err := getStrict(r, this, k.keepAliveMsecs)
		if err != nil {
			return js.Value{}, err
		}
		if err := options.SetProp(k.keepAliveInitialDelay, msecs); err != nil {
			return js.Value{}, err
		}
	}
	newSocket, err := m.call(asCreateConn, this, this, k.createConnection, options, oncreate)
	if err != nil {
		return js.Value{}, err
	}
	if newSocket.ToBoolean() {
		_, err = m.callFn(asCreateOncreate, this, oncreate, m.null, newSocket)
	}
	return js.Value{}, err
}

// oncreateJS is internal/util's once wrapper around createSocket's (err, s) => ...: data is [agent,
// name, options, cb, called].
func (m *agentMod) oncreateJS(c js.FunctionCall) (ret js.Value, err error) {
	called, err := c.Data.GetIndex(4)
	if err != nil || called.ToBoolean() {
		return js.Value{}, err
	}
	if err := c.Data.SetIndex(4, m.r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	err = m.r.InFrame(m.once, c.This, func() (err error) {
		ret, err = m.oncreate(c.This, c.Data, c.Argument(0), c.Argument(1))
		return err
	})
	return ret, err
}

// oncreate is createSocket's (err, s) => ..., called with receiver this.
func (m *agentMod) oncreate(this, data, failure, s js.Value) (js.Value, error) {
	r, k := m.r, &m.k
	agent, err := data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	name, err := data.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	options, err := data.GetIndex(2)
	if err != nil {
		return js.Value{}, err
	}
	cb, err := data.GetIndex(3)
	if err != nil {
		return js.Value{}, err
	}
	if failure.ToBoolean() {
		return m.callNamed(asOncreateErr, this, "cb", cb, failure)
	}
	if err := m.ensure(agent, k.sockets, name); err != nil {
		return js.Value{}, err
	}
	if err := m.groupPush(agent, k.sockets, name, s); err != nil {
		return js.Value{}, err
	}
	if err := m.addCount(agent, 1); err != nil {
		return js.Value{}, err
	}
	if m.dbg.On() {
		arr, err := m.group(agent, k.sockets, name)
		if err != nil {
			return js.Value{}, err
		}
		n, err := getStrict(r, arr, k.length)
		if err != nil {
			return js.Value{}, err
		}
		total, err := getStrict(r, agent, k.totalSocketCount)
		if err != nil {
			return js.Value{}, err
		}
		if err := m.log("sockets", name, n, total); err != nil {
			return js.Value{}, err
		}
	}
	if err := m.in(asOncreateInstall, this, func() error { return m.installListeners(agent, s, options) }); err != nil {
		return js.Value{}, err
	}
	_, err = m.callNamed(asOncreateCb, this, "cb", cb, m.null, s)
	return js.Value{}, err
}

// addCount is this.totalSocketCount += d.
func (m *agentMod) addCount(agent js.Value, d float64) error {
	v, err := getStrict(m.r, agent, m.k.totalSocketCount)
	if err != nil {
		return err
	}
	n, err := number(v)
	if err != nil {
		return err
	}
	return agent.SetProp(m.k.totalSocketCount, m.r.Number(n+d))
}

// addCbJS is the callback addRequest gives createSocket: data is [agent, req].
func (m *agentMod) addCbJS(c js.FunctionCall) (js.Value, error) {
	agent, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	req, err := c.Data.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	e, socket := c.Argument(0), c.Argument(1)
	if e.ToBoolean() {
		_, err = m.call(asAddCbOnSocket, js.Value{}, req, m.k.onSocket, socket, e)
		return js.Value{}, err
	}
	return js.Value{}, m.in(asAddCbSetReq, js.Value{}, func() error { return m.setRequestSocket(agent, req, socket) })
}

// removeCbJS is the callback removeSocket gives createSocket: data is [req].
func (m *agentMod) removeCbJS(c js.FunctionCall) (js.Value, error) {
	req, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	e, socket := c.Argument(0), c.Argument(1)
	if e.ToBoolean() {
		_, err = m.call(asRemoveCbOnSocket, js.Value{}, req, m.k.onSocket, socket, e)
		return js.Value{}, err
	}
	_, err = m.call(asRemoveCbEmit, js.Value{}, socket, m.k.emit, m.str.free)
	return js.Value{}, err
}

// setRequestSocket is node's setRequestSocket(agent, req, socket).
func (m *agentMod) setRequestSocket(agent, req, socket js.Value) error {
	r, k := m.r, &m.k
	if _, err := m.call(asSetReqOnSocket, js.Value{}, req, k.onSocket, socket); err != nil {
		return err
	}
	opts, err := getStrict(r, agent, k.options)
	if err != nil {
		return err
	}
	agentTimeout, err := orGet(r, opts, k.timeout)
	if err != nil {
		return err
	}
	timeout, err := getStrict(r, req, k.timeout)
	if err != nil {
		return err
	}
	if timeout.IsUndefined() || timeout.StrictEquals(agentTimeout) {
		return nil
	}
	_, err = m.call(asSetReqTimeout, js.Value{}, socket, k.setTimeout, timeout)
	return err
}

// orGet is o[k] || 0.
func orGet(r *js.Runtime, o js.Value, k js.PropKey) (js.Value, error) {
	v, err := getStrict(r, o, k)
	if err != nil || v.ToBoolean() {
		return v, err
	}
	return r.Number(0), nil
}

// resetHandle is node's asyncResetHandle(socket).
func (m *agentMod) resetHandle(socket js.Value) error {
	r, k := m.r, &m.k
	handle, err := getStrict(r, socket, k.handle)
	if err != nil || !handle.ToBoolean() {
		return err
	}
	reset, err := handle.GetProp(k.asyncReset)
	if err != nil || reset.TypeOf() != "function" {
		return err
	}
	var typ js.Value
	if typ, err = m.call(asResetProvider, js.Value{}, handle, k.getProviderType); err != nil {
		return err
	}
	var res js.Value
	if res, err = m.reusedT.NewInstanceWith(m.reusedProto, typ, handle); err != nil {
		return err
	}
	if _, err = m.call(asResetAsync, js.Value{}, handle, k.asyncReset, res); err != nil {
		return err
	}
	id, err := m.call(asResetID, js.Value{}, handle, k.getAsyncID)
	if err != nil {
		return err
	}
	return socket.SetKeyValue(m.asyncID, id)
}

// installListeners is node's installListeners(agent, s, options).
func (m *agentMod) installListeners(agent, s, options js.Value) error {
	r := m.r
	var u js.Value
	data, err := r.NewArray(agent, s, options, u, u, u, u)
	if err != nil {
		return err
	}
	var fns [4]js.Value
	for i, t := range []*js.FunctionTemplate{m.onFreeT, m.onCloseT, m.onTimeoutT, m.onRemoveT} {
		if fns[i], err = t.New(data); err != nil {
			return err
		}
		if err := data.SetIndex(int64(3+i), fns[i]); err != nil {
			return err
		}
	}
	for _, e := range []struct {
		site asite
		name js.Value
		fn   js.Value
	}{
		{asInstFree, m.str.free, fns[0]}, {asInstClose, m.str.closeEvent, fns[1]},
		{asInstTimeout, m.str.timeoutEvent, fns[2]}, {asInstRemove, m.str.agentRemove, fns[3]},
	} {
		if _, err := m.call(e.site, js.Value{}, s, m.k.on, e.name, e.fn); err != nil {
			return err
		}
	}
	keylog, err := agent.GetKey(m.kOnKeylog)
	if err != nil || !keylog.ToBoolean() {
		return err
	}
	_, err = m.call(asInstKeylog, js.Value{}, s, m.k.on, m.str.keylog, keylog)
	return err
}

// onSocketFreeJS is installListeners' onFree: data is [agent, s, options, ...].
func (m *agentMod) onSocketFreeJS(c js.FunctionCall) (js.Value, error) {
	if err := m.log("CLIENT socket onFree"); err != nil {
		return js.Value{}, err
	}
	agent, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	s, err := c.Data.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	options, err := c.Data.GetIndex(2)
	if err != nil {
		return js.Value{}, err
	}
	_, err = m.emit(asOnFreeEmit, c.This, agent, m.str.free, s, options)
	return js.Value{}, err
}

func (m *agentMod) onCloseJS(c js.FunctionCall) (js.Value, error) {
	if err := m.log("CLIENT socket onClose"); err != nil {
		return js.Value{}, err
	}
	agent, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	s, err := c.Data.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	options, err := c.Data.GetIndex(2)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.addCount(agent, -1); err != nil {
		return js.Value{}, err
	}
	_, err = m.callOwn(asOnCloseRemove, c.This, m.removeSocket, agent, s, options)
	return js.Value{}, err
}

func (m *agentMod) onTimeoutJS(c js.FunctionCall) (js.Value, error) {
	r := m.r
	if err := m.log("CLIENT socket onTimeout"); err != nil {
		return js.Value{}, err
	}
	agent, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	s, err := c.Data.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	sockets, err := getStrict(r, agent, m.k.freeSockets)
	if err != nil {
		return js.Value{}, err
	}
	names, err := sockets.OwnPropertyNames(js.OnlyEnumerable|js.SkipSymbols, false)
	if err != nil {
		return js.Value{}, err
	}
	for _, name := range names {
		list, err := getKeyStrict(r, sockets, name)
		if err != nil {
			return js.Value{}, err
		}
		found, err := m.includes(list, s)
		if err != nil {
			return js.Value{}, err
		}
		if found {
			return m.call(asOnTimeoutDestroy, c.This, s, m.k.destroy)
		}
	}
	return js.Value{}, nil
}

// includes is list.includes(v).
func (m *agentMod) includes(list, v js.Value) (bool, error) {
	if list.IsNullish() {
		return false, throwRead(m.r, list, "includes")
	}
	if !list.IsArray() {
		res, err := invoke(m.r, list, m.k.includes, v)
		return res.ToBoolean(), err
	}
	n, err := list.Length()
	if err != nil {
		return false, err
	}
	for i := int64(0); i < n; i++ {
		e, err := list.GetIndex(i)
		if err != nil {
			return false, err
		}
		if e.StrictEquals(v) || (isNaNValue(e) && isNaNValue(v)) {
			return true, nil
		}
	}
	return false, nil
}

func isNaNValue(v js.Value) bool {
	if !v.IsNumber() {
		return false
	}
	f, _ := v.ToNumber()
	return math.IsNaN(f)
}

func (m *agentMod) onRemoveJS(c js.FunctionCall) (js.Value, error) {
	if err := m.log("CLIENT socket onRemove"); err != nil {
		return js.Value{}, err
	}
	d := c.Data
	agent, err := d.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	s, err := d.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	options, err := d.GetIndex(2)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.addCount(agent, -1); err != nil {
		return js.Value{}, err
	}
	if _, err := m.callOwn(asOnRemoveRemove, c.This, m.removeSocket, agent, s, options); err != nil {
		return js.Value{}, err
	}
	for _, e := range []struct {
		site asite
		name js.Value
		idx  int64
	}{
		{asOnRemoveClose, m.str.closeEvent, 4}, {asOnRemoveFree, m.str.free, 3},
		{asOnRemoveTimeout, m.str.timeoutEvent, 5}, {asOnRemoveAgent, m.str.agentRemove, 6},
	} {
		fn, err := d.GetIndex(e.idx)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := m.call(e.site, c.This, s, m.k.removeListener, e.name, fn); err != nil {
			return js.Value{}, err
		}
	}
	return js.Value{}, nil
}

// onFreeJS is the 'free' listener of an agent, data [agent]: the socket is handed to a queued request
// or kept in freeSockets, or destroyed.
func (m *agentMod) onFreeJS(c js.FunctionCall) (js.Value, error) {
	r, k := m.r, &m.k
	agent, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	socket, options := c.Argument(0), c.Argument(1)
	name, err := m.callOwn(asFreeName, agent, m.getName, agent, options)
	if err != nil {
		return js.Value{}, err
	}
	if m.dbg.On() {
		if err := m.log("agent.on(free)", name); err != nil {
			return js.Value{}, err
		}
	}
	writable, err := m.read(asFreeWritable, agent, socket, k.writable)
	if err != nil {
		return js.Value{}, err
	}
	if !writable.ToBoolean() {
		_, err = m.call(asFreeDestroyW, agent, socket, k.destroy)
		return js.Value{}, err
	}
	requests, err := m.group(agent, k.requests, name)
	if err != nil {
		return js.Value{}, err
	}
	if !requests.IsNullish() {
		n, err := getStrict(r, requests, k.length)
		if err != nil {
			return js.Value{}, err
		}
		if n.ToBoolean() {
			return js.Value{}, m.handOver(agent, requests, name, socket)
		}
	}
	req, err := getStrict(r, socket, k.httpMessage)
	if err != nil {
		return js.Value{}, err
	}
	keep := false
	if req.ToBoolean() {
		sk, err := getStrict(r, req, k.shouldKeepAlive)
		if err != nil {
			return js.Value{}, err
		}
		if sk.ToBoolean() {
			ka, err := getStrict(r, agent, k.keepAlive)
			if err != nil {
				return js.Value{}, err
			}
			keep = ka.ToBoolean()
		}
	}
	if !keep {
		_, err = m.call(asFreeDestroyK, agent, socket, k.destroy)
		return js.Value{}, err
	}
	freeSockets, err := m.group(agent, k.freeSockets, name)
	if err != nil {
		return js.Value{}, err
	}
	if !freeSockets.ToBoolean() {
		if freeSockets, err = r.NewArray(); err != nil {
			return js.Value{}, err
		}
	}
	freeLen, err := freeSockets.Length()
	if err != nil {
		return js.Value{}, err
	}
	count := r.Number(float64(freeLen))
	current, err := m.group(agent, k.sockets, name)
	if err != nil {
		return js.Value{}, err
	}
	if current.ToBoolean() {
		again, err := m.group(agent, k.sockets, name)
		if err != nil {
			return js.Value{}, err
		}
		n, err := getStrict(r, again, k.length)
		if err != nil {
			return js.Value{}, err
		}
		if count, err = plusNumber(r, count, n); err != nil {
			return js.Value{}, err
		}
	}
	destroy, err := m.overLimit(agent, socket, count, freeLen)
	if err != nil {
		return js.Value{}, err
	}
	if destroy {
		_, err = m.call(asFreeDestroyL, agent, socket, k.destroy)
		return js.Value{}, err
	}
	set, err := getStrict(r, agent, k.freeSockets)
	if err != nil {
		return js.Value{}, err
	}
	if err := set.SetKeyValue(name, freeSockets); err != nil {
		return js.Value{}, err
	}
	if err := socket.SetKeyValue(m.asyncID, r.Number(-1)); err != nil {
		return js.Value{}, err
	}
	if err := socket.SetProp(k.httpMessage, m.null); err != nil {
		return js.Value{}, err
	}
	if _, err := m.callOwn(asFreeRemove, agent, m.removeSocket, agent, socket, options); err != nil {
		return js.Value{}, err
	}
	if _, err := m.call(asFreeOnce, agent, socket, k.once, m.str.errorEvent, m.freeErrorListener); err != nil {
		return js.Value{}, err
	}
	if freeSockets.IsArray() {
		return js.Value{}, freeSockets.Push(socket)
	}
	_, err = invoke(r, freeSockets, k.push, socket)
	return js.Value{}, err
}

// overLimit is the condition under which the free listener destroys a socket instead of keeping it:
// this.totalSocketCount > this.maxTotalSockets || count > this.maxSockets || freeLen >=
// this.maxFreeSockets || !this.keepSocketAlive(socket).
func (m *agentMod) overLimit(agent, socket, count js.Value, freeLen int64) (bool, error) {
	r, k := m.r, &m.k
	total, err := getStrict(r, agent, k.totalSocketCount)
	if err != nil {
		return false, err
	}
	maxTotal, err := getStrict(r, agent, k.maxTotalSockets)
	if err != nil {
		return false, err
	}
	if over, err := lessThan(r, maxTotal, total); err != nil || over {
		return over, err
	}
	maxSockets, err := getStrict(r, agent, k.maxSockets)
	if err != nil {
		return false, err
	}
	if over, err := lessThan(r, maxSockets, count); err != nil || over {
		return over, err
	}
	maxFree, err := getStrict(r, agent, k.maxFreeSockets)
	if err != nil {
		return false, err
	}
	if full, err := atLeast(r, r.Number(float64(freeLen)), maxFree); err != nil || full {
		return full, err
	}
	alive, err := m.callOwn(asFreeKeep, agent, m.keepSocketAlive, agent, socket)
	return !alive.ToBoolean(), err
}

// handOver gives socket to the first of the requests waiting for name, in the async context it was
// queued in.
func (m *agentMod) handOver(agent, requests, name, socket js.Value) error {
	r, k := m.r, &m.k
	req, err := requests.Shift()
	if err != nil {
		return err
	}
	res, err := getKeyStrict(r, req, m.kRequestAsyncResource)
	if err != nil {
		return err
	}
	if res.ToBoolean() {
		data, err := r.NewArray(agent, req, socket)
		if err != nil {
			return err
		}
		scope, err := m.scopeT.New(data)
		if err != nil {
			return err
		}
		if _, err := m.call(asFreeScope, agent, res, k.runInAsyncScope, scope); err != nil {
			return err
		}
		if err := req.SetKeyValue(m.kRequestAsyncResource, m.null); err != nil {
			return err
		}
	} else if err := m.in(asFreeSet, agent, func() error { return m.setRequestSocket(agent, req, socket) }); err != nil {
		return err
	}
	n, err := getStrict(r, requests, k.length)
	if err != nil || !isNumber(n, 0) {
		return err
	}
	set, err := getStrict(r, agent, k.requests)
	if err != nil {
		return err
	}
	return set.DeleteKey(name)
}

// scopeJS is the function a handed-over request runs in its async context, data [agent, req,
// socket]: the socket's handle reset, the socket given to the request.
func (m *agentMod) scopeJS(c js.FunctionCall) (js.Value, error) {
	agent, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	req, err := c.Data.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	socket, err := c.Data.GetIndex(2)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.in(asFreeScopeReset, js.Value{}, func() error { return m.resetHandle(socket) }); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, m.in(asFreeScopeSet, js.Value{}, func() error { return m.setRequestSocket(agent, req, socket) })
}

func (m *agentMod) freeSocketErrorListenerJS(c js.FunctionCall) (js.Value, error) {
	k, socket, e := &m.k, c.This, c.Argument(0)
	message, err := m.read(asFreeMessage, socket, e, k.message)
	if err != nil {
		return js.Value{}, err
	}
	stack, err := m.read(asFreeStack, socket, e, k.stack)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.log("SOCKET ERROR on FREE socket:", message, stack); err != nil {
		return js.Value{}, err
	}
	if _, err := m.call(asFreeDestroy, socket, socket, k.destroy); err != nil {
		return js.Value{}, err
	}
	_, err = m.call(asFreeEmit, socket, socket, k.emit, m.str.agentRemove)
	return js.Value{}, err
}

func (m *agentMod) maybeEnableKeylogJS(c js.FunctionCall) (js.Value, error) {
	r, k, this := m.r, &m.k, c.This
	if ev := c.Argument(0); !ev.IsString() || ev.String() != "keylog" {
		return js.Value{}, nil
	}
	if _, err := m.call(asKeylogRemove, this, this, k.removeListener, m.str.newListener, m.maybeKeylog); err != nil {
		return js.Value{}, err
	}
	data, err := r.NewArray(this)
	if err != nil {
		return js.Value{}, err
	}
	onkeylog, err := m.keylogT.New(data)
	if err != nil {
		return js.Value{}, err
	}
	if err := setKey(r, this, m.kOnKeylog, onkeylog); err != nil {
		return js.Value{}, err
	}
	sockets, err := getStrict(r, this, k.sockets)
	if err != nil {
		return js.Value{}, err
	}
	names, err := sockets.OwnPropertyNames(js.OnlyEnumerable|js.SkipSymbols, false)
	if err != nil {
		return js.Value{}, err
	}
	for _, name := range names {
		set, err := sockets.GetKey(name)
		if err != nil {
			return js.Value{}, err
		}
		fn, err := this.GetKey(m.kOnKeylog)
		if err != nil {
			return js.Value{}, err
		}
		err = m.in(asKeylogOn, this, func() error {
			on, err := getStrict(r, set, k.on)
			if err != nil {
				return err
			}
			_, err = callMethod(r, on, set, "sockets[i].on", m.str.keylog, fn)
			return err
		})
		if err != nil {
			return js.Value{}, err
		}
	}
	return js.Value{}, nil
}

// onkeylogJS is the listener of 'keylog' on an agent's sockets, data [agent]: this is the socket.
func (m *agentMod) onkeylogJS(c js.FunctionCall) (js.Value, error) {
	agent, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	_, err = m.emit(asKeylogEmit, c.This, agent, m.str.keylog, c.Argument(0), c.This)
	return js.Value{}, err
}

func (m *agentMod) removeSocketJS(c js.FunctionCall) (js.Value, error) {
	r, k, this := m.r, &m.k, c.This
	s, options := c.Argument(0), c.Argument(1)
	name, err := m.callOwn(asRemoveName, this, m.getName, this, options)
	if err != nil {
		return js.Value{}, err
	}
	writable, err := m.read(asRemoveWritable, this, s, k.writable)
	if err != nil {
		return js.Value{}, err
	}
	if m.dbg.On() {
		if err := m.log("removeSocket", name, "writable:", writable); err != nil {
			return js.Value{}, err
		}
	}
	sockets, err := getStrict(r, this, k.sockets)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.removeFrom(sockets, name, s); err != nil {
		return js.Value{}, err
	}
	if !writable.ToBoolean() {
		free, err := getStrict(r, this, k.freeSockets)
		if err != nil {
			return js.Value{}, err
		}
		if err := m.removeFrom(free, name, s); err != nil {
			return js.Value{}, err
		}
	}
	req, options, err := m.nextRequest(this, name, options)
	if err != nil || !req.ToBoolean() || !options.ToBoolean() {
		return js.Value{}, err
	}
	if err := req.SetKeyValue(m.kRequestOptions, js.Value{}); err != nil {
		return js.Value{}, err
	}
	data, err := r.NewArray(req)
	if err != nil {
		return js.Value{}, err
	}
	cb, err := m.removeCbT.New(data)
	if err != nil {
		return js.Value{}, err
	}
	_, err = m.callOwn(asRemoveCreate, this, m.createSocket, this, req, options, cb)
	return js.Value{}, err
}

// nextRequest is the request removeSocket makes a socket for: the first one waiting for name, else
// the first one waiting for an origin that has no socket, with its options.
func (m *agentMod) nextRequest(this, name, options js.Value) (js.Value, js.Value, error) {
	r, k := m.r, &m.k
	none := js.Value{}
	waiting, err := m.group(this, k.requests, name)
	if err != nil {
		return none, none, err
	}
	if !waiting.IsNullish() {
		n, err := getStrict(r, waiting, k.length)
		if err != nil {
			return none, none, err
		}
		if n.ToBoolean() {
			if err := m.log("removeSocket, have a request, make a socket"); err != nil {
				return none, none, err
			}
			list, err := m.group(this, k.requests, name)
			if err != nil {
				return none, none, err
			}
			req, err := list.GetIndex(0)
			return req, options, err
		}
	}
	requests, err := getStrict(r, this, k.requests)
	if err != nil {
		return none, none, err
	}
	keys, err := requests.OwnPropertyNames(js.OnlyEnumerable|js.SkipSymbols, false)
	if err != nil {
		return none, none, err
	}
	for _, prop := range keys {
		sockets, err := m.group(this, k.sockets, prop)
		if err != nil {
			return none, none, err
		}
		if !sockets.IsNullish() {
			n, err := getStrict(r, sockets, k.length)
			if err != nil {
				return none, none, err
			}
			if n.ToBoolean() {
				break
			}
		}
		if err := m.log("removeSocket, have a request with different origin, make a socket"); err != nil {
			return none, none, err
		}
		list, err := m.group(this, k.requests, prop)
		if err != nil {
			return none, none, err
		}
		req, err := list.GetIndex(0)
		if err != nil {
			return none, none, err
		}
		options, err := getKeyStrict(r, req, m.kRequestOptions)
		return req, options, err
	}
	return none, options, nil
}

// removeFrom is node's removeSocket's step on one set: set[name] without s, and name deleted from
// the set when that leaves it empty.
func (m *agentMod) removeFrom(set, name, s js.Value) error {
	r, k := m.r, &m.k
	list, err := getKeyStrict(r, set, name)
	if err != nil || !list.ToBoolean() {
		return err
	}
	index, err := m.indexOf(list, s)
	if err != nil || index == -1 {
		return err
	}
	if err := m.splice(list, index); err != nil {
		return err
	}
	list, err = getKeyStrict(r, set, name)
	if err != nil {
		return err
	}
	n, err := getStrict(r, list, k.length)
	if err != nil || !isNumber(n, 0) {
		return err
	}
	return set.DeleteKey(name)
}

// indexOf is list.indexOf(v).
func (m *agentMod) indexOf(list, v js.Value) (int64, error) {
	if !list.IsArray() {
		res, err := invoke(m.r, list, m.k.indexOf, v)
		if err != nil {
			return 0, err
		}
		n, err := number(res)
		return int64(n), err
	}
	n, err := list.Length()
	if err != nil {
		return 0, err
	}
	for i := int64(0); i < n; i++ {
		e, err := list.GetIndex(i)
		if err != nil {
			return 0, err
		}
		if e.StrictEquals(v) {
			return i, nil
		}
	}
	return -1, nil
}

// splice is list.splice(index, 1).
func (m *agentMod) splice(list js.Value, index int64) error {
	r := m.r
	if !list.IsArray() {
		_, err := invoke(r, list, m.k.splice, r.Number(float64(index)), r.Number(1))
		return err
	}
	n, err := list.Length()
	if err != nil {
		return err
	}
	for i := index; i < n-1; i++ {
		next, err := list.GetIndex(i + 1)
		if err != nil {
			return err
		}
		if err := list.SetIndex(i, next); err != nil {
			return err
		}
	}
	return list.SetProp(m.k.length, r.Number(float64(n-1)))
}

// keepSocketAliveJS is keepSocketAlive(socket): the socket kept alive and unreffed, its timeout the
// agent's or the server's keep-alive hint; false when the hint leaves no time to reuse it.
func (m *agentMod) keepSocketAliveJS(c js.FunctionCall) (js.Value, error) {
	r, k, this, socket := m.r, &m.k, c.This, c.Argument(0)
	msecs, err := getStrict(r, this, k.keepAliveMsecs)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := m.call(asKeepKeep, this, socket, k.setKeepAlive, r.Bool(true), msecs); err != nil {
		return js.Value{}, err
	}
	if _, err := m.call(asKeepUnref, this, socket, k.unref); err != nil {
		return js.Value{}, err
	}
	options, err := getStrict(r, this, k.options)
	if err != nil {
		return js.Value{}, err
	}
	agentTimeout, err := orGet(r, options, k.timeout)
	if err != nil {
		return js.Value{}, err
	}
	canKeep := true
	msg, err := getStrict(r, socket, k.httpMessage)
	if err != nil {
		return js.Value{}, err
	}
	if !msg.IsNullish() {
		res, err := msg.GetProp(k.res)
		if err != nil {
			return js.Value{}, err
		}
		if res.ToBoolean() {
			if canKeep, agentTimeout, err = m.keepAliveHint(msg, agentTimeout); err != nil {
				return js.Value{}, err
			}
		}
	}
	timeout, err := getStrict(r, socket, k.timeout)
	if err != nil {
		return js.Value{}, err
	}
	if !timeout.StrictEquals(agentTimeout) {
		if _, err := m.call(asKeepTimeout, this, socket, k.setTimeout, agentTimeout); err != nil {
			return js.Value{}, err
		}
	}
	return r.Bool(canKeep), nil
}

// keepAliveHint reads the 'keep-alive' header of msg's response: whether the socket can be kept,
// and the timeout it is to have.
func (m *agentMod) keepAliveHint(msg, agentTimeout js.Value) (bool, js.Value, error) {
	r := m.r
	res, err := msg.GetProp(m.k.res)
	if err != nil {
		return false, js.Value{}, err
	}
	headers, err := getStrict(r, res, m.k.headers)
	if err != nil {
		return false, js.Value{}, err
	}
	hint, err := getKeyStrict(r, headers, m.str.keepAlive)
	if err != nil || !hint.ToBoolean() {
		return true, agentTimeout, err
	}
	text, err := hint.ToString()
	if err != nil {
		return false, js.Value{}, err
	}
	digits, ok := strings.CutPrefix(text, "timeout=")
	if !ok {
		return true, agentTimeout, nil
	}
	n := 0
	for n < len(digits) && digits[n] >= '0' && digits[n] <= '9' {
		n++
	}
	if n == 0 {
		return true, agentTimeout, nil
	}
	seconds, err := strconv.ParseFloat(digits[:n], 64)
	if err != nil && !math.IsInf(seconds, 0) {
		return false, js.Value{}, err
	}
	wait := seconds*1000 - agentKeepAliveBuffer
	if !(wait > 0) {
		wait = 0
	}
	if wait == 0 {
		return false, agentTimeout, nil
	}
	waitValue := r.Number(wait)
	less, err := lessThan(r, waitValue, agentTimeout)
	if err != nil || !less {
		return true, agentTimeout, err
	}
	return true, waitValue, nil
}

func (m *agentMod) reuseSocketJS(c js.FunctionCall) (js.Value, error) {
	r, k, this := m.r, &m.k, c.This
	socket, req := c.Argument(0), c.Argument(1)
	if err := m.log("have free socket"); err != nil {
		return js.Value{}, err
	}
	if _, err := m.call(asReuseRemove, this, socket, k.removeListener, m.str.errorEvent, m.freeErrorListener); err != nil {
		return js.Value{}, err
	}
	if req.IsNullish() {
		return js.Value{}, m.in(asReuseSet, this, func() error { return setProp(r, req, k.reusedSocket, r.Bool(true)) })
	}
	if err := req.SetProp(k.reusedSocket, r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	_, err := m.call(asReuseRef, this, socket, k.ref)
	return js.Value{}, err
}

func (m *agentMod) destroyJS(c js.FunctionCall) (js.Value, error) {
	r, k, this := m.r, &m.k, c.This
	free, err := getStrict(r, this, k.freeSockets)
	if err != nil {
		return js.Value{}, err
	}
	sockets, err := getStrict(r, this, k.sockets)
	if err != nil {
		return js.Value{}, err
	}
	for _, set := range []js.Value{free, sockets} {
		names, err := set.OwnPropertyNames(js.OnlyEnumerable|js.SkipSymbols, false)
		if err != nil {
			return js.Value{}, err
		}
		for _, name := range names {
			list, err := set.GetKey(name)
			if err != nil {
				return js.Value{}, err
			}
			for n := int64(0); ; n++ {
				length, err := getStrict(r, list, k.length)
				if err != nil {
					return js.Value{}, err
				}
				more, err := lessThan(r, r.Number(float64(n)), length)
				if err != nil {
					return js.Value{}, err
				}
				if !more {
					break
				}
				s, err := list.GetIndex(n)
				if err != nil {
					return js.Value{}, err
				}
				if _, err := m.call(asDestroyDestroy, this, s, k.destroy); err != nil {
					return js.Value{}, err
				}
			}
		}
	}
	return js.Value{}, nil
}

// callNamed is callFn for a function node calls by the name it holds it under (cb): a TypeError names
// it when it is not a function.
func (m *agentMod) callNamed(s asite, this js.Value, name string, fn js.Value, args ...js.Value) (ret js.Value, err error) {
	err = m.in(s, this, func() (err error) {
		ret, err = callMethod(m.r, fn, js.Value{}, name, args...)
		return err
	})
	return ret, err
}

// read is o[k] at site s.
func (m *agentMod) read(s asite, this, o js.Value, k js.PropKey) (v js.Value, err error) {
	err = m.in(s, this, func() (err error) {
		v, err = getStrict(m.r, o, k)
		return err
	})
	return v, err
}
