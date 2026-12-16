package http

import (
	"errors"
	"math"
	"strings"

	"github.com/samyfodil/warp/js"
	nutil "github.com/samyfodil/warp/nodejs/util"
)

// construct is ClientRequest(input, options, cb), as a constructor and as ClientRequest.call(this, ...).
func (c *clientMod) construct(call js.FunctionCall) (js.Value, error) {
	return js.Value{}, c.r.InFrame(c.fr[cNew], js.Value{}, func() error {
		return c.build(call.This, call.Argument(0), call.Argument(1), call.Argument(2))
	})
}

func (c *clientMod) mv(s csite) { c.r.MoveFrame(c.fr[s]) }

// callIn is f(...args) in the frame of site s, without a receiver.
func (c *clientMod) callIn(s csite, this, f js.Value, args ...js.Value) (ret js.Value, err error) {
	err = c.r.InFrame(c.fr[s], this, func() (err error) {
		ret, err = f.Call(js.Value{}, args...)
		return err
	})
	return ret, err
}

// call is o[k](...args) in the frame of site s.
func (c *clientMod) call(s csite, this, o js.Value, k js.PropKey, args ...js.Value) (ret js.Value, err error) {
	err = c.r.InFrame(c.fr[s], this, func() (err error) {
		ret, err = invoke(c.r, o, k, args...)
		return err
	})
	return ret, err
}

// emit is o.emit(...args) in the frame of site s.
func (c *clientMod) emit(s csite, this, o js.Value, args ...js.Value) (ret js.Value, err error) {
	err = c.r.InFrame(c.fr[s], this, func() (err error) {
		ret, err = c.ee.Emit(o, args...)
		return err
	})
	return ret, err
}

// newErr is new ctor(...args) in the frame of site s.
func (c *clientMod) newErr(s csite, this, ctor js.Value, args ...js.Value) (e js.Value, err error) {
	err = c.r.InFrame(c.fr[s], this, func() (err error) {
		e, err = c.r.New(ctor, args...)
		return err
	})
	return e, err
}

// throw is throw new ctor(...args) in the frame of site s.
func (c *clientMod) throw(s csite, this, ctor js.Value, args ...js.Value) error {
	e, err := c.newErr(s, this, ctor, args...)
	if err != nil {
		return err
	}
	return c.r.Throw(e)
}

// assert is internal/assert's assert(ok) in the frame of site s.
func (c *clientMod) assert(s csite, this js.Value, ok bool) error {
	if ok {
		return nil
	}
	var e js.Value
	err := c.r.InFrame(c.fr[s], this, func() error {
		return c.r.InFrame(c.asr, js.Value{}, func() (err error) {
			e, err = c.r.New(c.o.e.assertion, js.Value{})
			return err
		})
	})
	if err != nil {
		return err
	}
	return c.r.Throw(e)
}

// debug is debug(...args) when NODE_DEBUG asks for it; the arguments are made by args.
func (c *clientMod) debug(args func() ([]js.Value, error)) error {
	if !c.dbg.On() {
		return nil
	}
	a, err := args()
	if err != nil {
		return err
	}
	return c.dbg.Log(a...)
}

func (c *clientMod) debugf(msg string) error {
	if !c.dbg.On() {
		return nil
	}
	return c.dbg.Log(mustKey(c.r, msg))
}

// hasSubscribers is channel.hasSubscribers: false, without calling the getter, for a channel that still has
// the prototype of one nobody subscribed to, whose getter is a constant.
func (c *clientMod) hasSubscribers(channel js.Value) (bool, error) {
	if p, err := channel.Prototype(); err == nil && p.StrictEquals(c.inactive) {
		return false, nil
	}
	v, err := channel.GetProp(c.k.hasSubscribers)
	return v.ToBoolean(), err
}

// publish is channel.publish({ k: v, ... }) when the channel has subscribers, at site s.
func (c *clientMod) publish(s csite, this, channel js.Value, keys []js.PropKey, values ...js.Value) error {
	obj, err := c.r.NewObject()
	if err != nil {
		return err
	}
	for i, k := range keys {
		if err := obj.SetProp(k, values[i]); err != nil {
			return err
		}
	}
	_, err = c.call(s, this, channel, c.k.publish, obj)
	return err
}

// emitErrorEvent is emitErrorEvent(request, error).
func (c *clientMod) emitErrorEvent(request, e js.Value) error {
	has, err := c.hasSubscribers(c.errCh)
	if err != nil {
		return err
	}
	if has {
		if err := c.publish(cPublishError, js.Value{}, c.errCh, []js.PropKey{c.k.requestKey, c.k.errorKey}, request, e); err != nil {
			return err
		}
	}
	_, err = c.emit(cEmitError, js.Value{}, request, c.str.error, e)
	return err
}

// validateHost is validateHost(host, name).
func (c *clientMod) validateHost(host js.Value, name string) (js.Value, error) {
	if host.IsNullish() || host.IsString() {
		return host, nil
	}
	types, err := c.r.ToValue([]string{"string", "undefined", "null"})
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, c.throw(cValidateHost, js.Value{}, c.e.argType, mustKey(c.r, "options."+name), types, host)
}

// pathInvalid is INVALID_PATH_REGEX.test(path): a character outside U+0021 to U+00FF.
func pathInvalid(s string) bool {
	for i := 0; i < len(s); i++ {
		switch b := s[i]; {
		case b < 0x21:
			return true
		case b < 0x80:
		case b == 0xC2 || b == 0xC3:
			i++
		default:
			return true
		}
	}
	return false
}

// lateFields are the keys the constructor sets after its signal, from method to protocol: the five
// it gives validated options, then the ones it gives defaults, then host and protocol.
func (c *clientMod) lateFields() []js.PropKey {
	k := &c.k
	return []js.PropKey{k.method, k.maxHeaderSize, k.insecureHTTPParser, k.joinDuplicate, k.path,
		k.ended, k.res, k.aborted, k.timeoutCb, k.upgradeOrConnect, k.parser, k.maxHeadersCount, k.reusedSocket,
		k.host, k.protocol}
}

// nLateFields is len(lateFields()), nValidated how many of them the constructor sets from validated
// options.
const nLateFields, nValidated = 15, 5

// appendLate appends the values of lateFields, the validated ones undefined until set.
func (c *clientMod) appendLate(dst []js.Value, host, protocol js.Value) []js.Value {
	var u js.Value
	f, null := c.r.Bool(false), c.null
	return append(dst, u, u, u, u, u, f, null, f, null, f, null, null, f, host, protocol)
}

// fields are a request's own keys in the order node's constructor leaves them: OutgoingMessage's,
// agent, socketPath, timeout when given, then, late, lateFields.
func (c *clientMod) fields(withTimeout, late bool) []messageField {
	fs := append(c.o.fields[:len(c.o.fields):len(c.o.fields)], messageField{k: c.o.k.agent}, messageField{k: c.k.socketPath})
	if withTimeout {
		fs = append(fs, messageField{k: c.k.timeout})
	}
	if late {
		for _, p := range c.lateFields() {
			fs = append(fs, messageField{k: p})
		}
	}
	return fs
}

func (c *clientMod) templates() error {
	for t := range 2 {
		for l := range 2 {
			var err error
			c.requestFields[t][l] = c.fields(t == 1, l == 1)
			if c.request[t][l], err = c.o.newTemplate(c.requestFields[t][l]); err != nil {
				return err
			}
		}
	}
	var err error
	c.resource, err = c.o.newTemplate([]messageField{{k: c.k.typeKey}, {k: c.k.req}})
	return err
}

// initRequest is OutgoingMessage.call(this) and the fields ClientRequest's constructor gives next:
// agent, socketPath and timeout (when withTimeout), and, when late, lateFields with host and
// protocol, the validated ones set once known.
func (c *clientMod) initRequest(this, agent, socketPath, timeout, host, protocol js.Value, withTimeout, late bool) error {
	var buf [nMessageFields + 3 + nLateFields]js.Value
	values, err := c.o.fieldValues(buf[:0], js.Value{})
	if err != nil {
		return err
	}
	values = append(values, agent, socketPath)
	if withTimeout {
		values = append(values, timeout)
	}
	if late {
		values = c.appendLate(values, host, protocol)
	}
	t, l := 0, 0
	if withTimeout {
		t = 1
	}
	if late {
		l = 1
	}
	return c.o.configure(this, c.request[t][l], c.requestFields[t][l], values, false)
}

// setLate sets the lateFields past the validated ones, for a request initRequest left without them.
func (c *clientMod) setLate(this, host, protocol js.Value) error {
	var buf [nLateFields]js.Value
	values := c.appendLate(buf[:0], host, protocol)
	for i, k := range c.lateFields()[nValidated:] {
		if err := this.SetProp(k, values[nValidated+i]); err != nil {
			return err
		}
	}
	return nil
}

func (c *clientMod) get(o js.Value, k js.PropKey) (js.Value, error) { return getStrict(c.r, o, k) }

func (c *clientMod) isFunction(o js.Value, k js.PropKey) (bool, error) {
	v, err := c.get(o, k)
	return v.IsFunction(), err
}

// build is the body of ClientRequest(input, options, cb) on this.
func (c *clientMod) build(this, input, options, cb js.Value) error {
	r, k := c.r, &c.k
	var err error
	if input.IsString() {
		c.mv(cURLNew)
		u, err := r.New(c.urlCtor, input)
		if err != nil {
			return err
		}
		c.mv(cURLOptions)
		if input, err = c.urlToHTTPOptions.Call(js.Value{}, u); err != nil {
			return err
		}
	} else {
		c.mv(cIsURL)
		is, err := c.isURLLike(input)
		if err != nil {
			return err
		}
		if is {
			c.mv(cURLOptionsOf)
			if input, err = c.urlToHTTPOptions.Call(js.Value{}, input); err != nil {
				return err
			}
		} else {
			cb, options, input = options, input, c.null
		}
	}
	if options.IsFunction() {
		cb = options
		if input.ToBoolean() {
			options = input
		} else {
			options = c.emptyObject
		}
	} else {
		target := input
		if !target.ToBoolean() {
			if target, err = r.NewObject(); err != nil {
				return err
			}
		}
		c.mv(cAssign)
		if options, err = c.objectAssign.Call(js.Value{}, target, options); err != nil {
			return err
		}
	}

	agent, err := c.get(options, c.o.k.agent)
	if err != nil {
		return err
	}
	defaultAgent, err := c.get(options, k.defaultAgent)
	if err != nil {
		return err
	}
	if !defaultAgent.ToBoolean() {
		if defaultAgent, err = c.agentMod.GetProp(k.globalAgent); err != nil {
			return err
		}
	}
	switch {
	case agent.IsBool() && !agent.ToBoolean():
		ctor, err := c.get(defaultAgent, k.constructor)
		if err != nil {
			return err
		}
		c.mv(cNewAgent)
		if agent, err = r.New(ctor); err != nil {
			return err
		}
	case agent.IsNullish():
		fn, err := c.isFunction(options, k.createConnection)
		if err != nil {
			return err
		}
		if !fn {
			agent = defaultAgent
		}
	default:
		fn, err := c.isFunction(agent, k.addRequest)
		if err != nil {
			return err
		}
		if !fn {
			types, err := r.ToValue([]string{"Agent-like Object", "undefined", "false"})
			if err != nil {
				return err
			}
			return c.throwAt(cAgentType, c.e.argType, mustKey(r, "options.agent"), types, agent)
		}
	}

	protocol, err := c.get(options, k.protocol)
	if err != nil {
		return err
	}
	defaultProtocol, err := c.get(defaultAgent, k.protocol)
	if err != nil {
		return err
	}
	if !protocol.ToBoolean() {
		protocol = defaultProtocol
	}
	expected := defaultProtocol
	if !agent.IsNullish() {
		p, err := agent.GetProp(k.protocol)
		if err != nil {
			return err
		}
		if p.ToBoolean() {
			expected = p
		}
	}
	path, err := c.get(options, k.path)
	if err != nil {
		return err
	}
	if path.ToBoolean() {
		path, err := c.get(options, k.path)
		if err != nil {
			return err
		}
		s := path
		if !path.IsSymbol() {
			if s, err = c.o.toStr(path); err != nil {
				return err
			}
		}
		if pathInvalid(s.String()) {
			if c.dbg.On() {
				if err := c.dbg.Log(mustKey(r, "Path contains unescaped characters: \"%s\""), s); err != nil {
					return err
				}
			}
			return c.throwAt(cPathThrow, c.e.unescaped, mustKey(r, "Request path"))
		}
	}
	if !protocol.StrictEquals(expected) {
		return c.throwAt(cProtocolThrow, c.e.invalidProtocol, protocol, expected)
	}

	defaultPort, err := c.get(options, k.defaultPort)
	if err != nil {
		return err
	}
	if !defaultPort.ToBoolean() {
		defaultPort = js.Value{}
		if !agent.IsNullish() {
			if defaultPort, err = agent.GetProp(k.defaultPort); err != nil {
				return err
			}
		}
	}

	optsWithoutSignal, err := r.NewObjectWithPrototype(c.null)
	if err != nil {
		return err
	}
	if _, err := c.objectAssign.Call(js.Value{}, optsWithoutSignal, options); err != nil {
		return err
	}
	port, err := c.get(options, k.port)
	if err != nil {
		return err
	}
	if !port.ToBoolean() {
		port = defaultPort
	}
	if !port.ToBoolean() {
		port = r.Number(80)
	}
	if err := optsWithoutSignal.SetProp(k.port, port); err != nil {
		return err
	}
	hostname, err := c.get(options, k.hostname)
	if err != nil {
		return err
	}
	c.mv(cValidateHostname)
	host, err := c.validateHost(hostname, "hostname")
	if err != nil {
		return err
	}
	if !host.ToBoolean() {
		h, err := c.get(options, k.host)
		if err != nil {
			return err
		}
		c.mv(cValidateHost2)
		if host, err = c.validateHost(h, "host"); err != nil {
			return err
		}
		if !host.ToBoolean() {
			host = c.str.localhost
		}
	}
	if err := optsWithoutSignal.SetProp(k.host, host); err != nil {
		return err
	}

	setHostOpt, err := c.get(options, k.setHost)
	if err != nil {
		return err
	}
	var setHost bool
	if !setHostOpt.IsUndefined() {
		setHost = setHostOpt.ToBoolean()
	} else {
		sdh, err := c.get(options, k.setDefaultHeaders)
		if err != nil {
			return err
		}
		setHost = !(sdh.IsBool() && !sdh.ToBoolean())
	}
	sdh, err := c.get(options, k.setDefaultHeaders)
	if err != nil {
		return err
	}
	removed := r.Bool(sdh.IsBool() && !sdh.ToBoolean())

	socketPath, err := c.get(options, k.socketPath)
	if err != nil {
		return err
	}
	timeoutOpt, err := c.get(options, k.timeout)
	if err != nil {
		return err
	}
	withTimeout := !timeoutOpt.IsUndefined()
	var timeout js.Value
	if withTimeout {
		c.mv(cTimeout)
		if timeout, err = c.tm.TimerDuration(timeoutOpt, "timeout"); err != nil {
			return err
		}
	}
	signal, err := c.get(options, k.signal)
	if err != nil {
		return err
	}
	// A signal comes before the fields from method on: an aborted one destroys the request at once.
	late := !signal.ToBoolean()
	if err := c.initRequest(this, agent, socketPath, timeout, host, protocol, withTimeout, late); err != nil {
		return err
	}
	for _, p := range []js.PropKey{c.o.k.removedConnection, c.o.k.removedContLen, c.o.k.removedTE} {
		if err := this.SetProp(p, removed); err != nil {
			return err
		}
	}
	if !late {
		c.mv(cAbortSignal)
		if _, err := c.addAbortSignal.Call(js.Value{}, signal, this); err != nil {
			return err
		}
		if err := optsWithoutSignal.Delete("signal"); err != nil {
			return err
		}
	}
	method, err := c.get(options, k.method)
	if err != nil {
		return err
	}
	if !method.IsNullish() && !method.IsString() {
		return c.throwAt(cMethodType, c.e.argType, mustKey(r, "options.method"), mustKey(r, "string"), method)
	}
	if method.IsString() && method.ToBoolean() {
		s := method.String()
		if !token(s) {
			return c.throwAt(cMethodToken, c.e.invalidToken, mustKey(r, "Method"), method)
		}
		method = mustKey(r, strings.ToUpper(s))
	} else {
		method = c.str.get
	}
	if err := this.SetProp(k.method, method); err != nil {
		return err
	}

	maxHeaderSize, err := c.get(options, k.maxHeaderSize)
	if err != nil {
		return err
	}
	if !maxHeaderSize.IsUndefined() {
		c.mv(cMaxHeaderSize)
		if _, err := nutil.Validate(c.r, nutil.ValidateInteger, maxHeaderSize, c.str.maxHeaderSizeName, r.Number(0)); err != nil {
			return err
		}
	}
	if err := this.SetProp(k.maxHeaderSize, maxHeaderSize); err != nil {
		return err
	}
	insecure, err := c.get(options, k.insecureHTTPParser)
	if err != nil {
		return err
	}
	if !insecure.IsUndefined() {
		c.mv(cInsecure)
		if _, err := nutil.Validate(c.r, nutil.ValidateBoolean, insecure, mustKey(r, "options.insecureHTTPParser")); err != nil {
			return err
		}
	}
	if err := this.SetProp(k.insecureHTTPParser, insecure); err != nil {
		return err
	}
	join, err := c.get(options, k.joinDuplicate)
	if err != nil {
		return err
	}
	if !join.IsUndefined() {
		join, err = c.get(options, k.joinDuplicate)
		if err != nil {
			return err
		}
		c.mv(cJoin)
		if _, err := nutil.Validate(c.r, nutil.ValidateBoolean, join, mustKey(r, "options.joinDuplicateHeaders")); err != nil {
			return err
		}
	}
	if err := this.SetProp(k.joinDuplicate, join); err != nil {
		return err
	}

	opath, err := c.get(options, k.path)
	if err != nil {
		return err
	}
	if !opath.ToBoolean() {
		opath = c.str.dflt
	}
	if err := this.SetProp(k.path, opath); err != nil {
		return err
	}
	if cb.ToBoolean() {
		c.mv(cOnceResponse)
		if _, err := invoke(r, this, c.o.k.once, c.str.response, cb); err != nil {
			return err
		}
	}
	chunked := true
	switch method.String() {
	case "GET", "HEAD", "DELETE", "OPTIONS", "TRACE", "CONNECT":
		chunked = false
	}
	if err := this.SetProp(c.o.k.useChunked, r.Bool(chunked)); err != nil {
		return err
	}
	if !late {
		if err := c.setLate(this, host, protocol); err != nil {
			return err
		}
	}

	if agent.ToBoolean() {
		ka, err := agent.GetProp(k.keepAlive)
		if err != nil {
			return err
		}
		finite := false
		if !ka.ToBoolean() {
			ms, err := agent.GetProp(k.maxSockets)
			if err != nil {
				return err
			}
			if ms.IsNumber() {
				f, _ := ms.ToNumber()
				finite = !math.IsInf(f, 0) && !math.IsNaN(f)
			}
			if !finite {
				if err := c.setLast(this, true); err != nil {
					return err
				}
			}
		}
		if ka.ToBoolean() || finite {
			if err := c.setLast(this, false); err != nil {
				return err
			}
		}
	}

	headersArray, err := c.headersOf(options)
	if err != nil {
		return err
	}
	if !headersArray.IsArray() {
		if err := c.setDefaultHeaders(this, options, host, port, defaultPort, setHost, method, opath); err != nil {
			return err
		}
	} else {
		first, err := c.firstLine(method, opath)
		if err != nil {
			return err
		}
		c.mv(cStoreArray)
		if _, err := invoke(r, this, k.storeHeader, first, headersArray); err != nil {
			return err
		}
	}

	uh, err := c.get(options, k.uniqueHeaders)
	if err != nil {
		return err
	}
	c.mv(cUnique)
	unique, err := c.o.parseUniqueJS(js.FunctionCall{Arguments: []js.Value{uh}})
	if err != nil {
		return err
	}
	if err := setKey(r, this, c.kUniqueHeaders, unique); err != nil {
		return err
	}

	if agent.ToBoolean() {
		c.mv(cAddRequest)
		if _, err := invoke(r, agent, k.addRequest, this, optsWithoutSignal); err != nil {
			return err
		}
	} else if err := c.connect(this, optsWithoutSignal); err != nil {
		return err
	}
	has, err := c.hasSubscribers(c.created)
	if err != nil || !has {
		return err
	}
	return c.publish(cCreated, js.Value{}, c.created, []js.PropKey{k.requestKey}, this)
}

func (c *clientMod) setLast(this js.Value, last bool) error {
	if err := this.SetProp(c.o.k.last, c.r.Bool(last)); err != nil {
		return err
	}
	return this.SetProp(c.o.k.shouldKeepAlive, c.r.Bool(!last))
}

// headersOf is options.headers.
func (c *clientMod) headersOf(options js.Value) (js.Value, error) {
	return c.get(options, c.k.headers)
}

// firstLine is this.method + ' ' + this.path + ' HTTP/1.1\r\n'.
func (c *clientMod) firstLine(method, path js.Value) (js.Value, error) {
	b, err := c.o.appendPlus(nil, method)
	if err != nil {
		return js.Value{}, err
	}
	b = append(b, ' ')
	if b, err = c.o.appendPlus(b, path); err != nil {
		return js.Value{}, err
	}
	b = append(b, " HTTP/1.1\r\n"...)
	return c.r.ToValue(string(b))
}

// setDefaultHeaders is the constructor's headers branch for headers that are not an array: the
// options' headers, the Host and Authorization defaults and the Expect header's block.
func (c *clientMod) setDefaultHeaders(this, options, host, port, defaultPort js.Value, setHost bool, method, path js.Value) error {
	r, k := c.r, &c.k
	if hs, err := c.headersOf(options); err != nil || hs.ToBoolean() {
		if err != nil {
			return err
		}
		hs, err = c.headersOf(options)
		if err != nil {
			return err
		}
		c.mv(cObjectKeys)
		keys, err := c.o.objectKeys.Call(js.Value{}, hs)
		if err != nil {
			return err
		}
		n, err := c.o.length(keys)
		if err != nil {
			return err
		}
		for i := int64(0); i < n; i++ {
			key, err := keys.GetIndex(i)
			if err != nil {
				return err
			}
			hs, err := c.headersOf(options)
			if err != nil {
				return err
			}
			v, err := hs.GetKey(key)
			if err != nil {
				return err
			}
			c.mv(cSetHeader)
			if _, err := c.o.callOwnHere(c.o.setHeader, this, key, v); err != nil {
				return err
			}
		}
	}
	if host.ToBoolean() {
		c.mv(cGetHostHeader)
		h, err := c.o.callOwnHere(c.getHeader, this, c.str.host)
		if err != nil {
			return err
		}
		if !h.ToBoolean() && setHost {
			hostHeader := host
			if s := host.String(); strings.Count(s, ":") > 1 && s[0] != '[' {
				hostHeader = mustKey(r, "["+s+"]")
			}
			if port.ToBoolean() {
				num, err := port.ToNumber()
				if err != nil {
					return err
				}
				if !(defaultPort.IsNumber() && num == mustNumber(defaultPort)) {
					suffix, err := c.o.add(c.str.colon, port)
					if err != nil {
						return err
					}
					if hostHeader, err = r.Concat(hostHeader, suffix); err != nil {
						return err
					}
				}
			}
			c.mv(cSetHostHeader)
			if _, err := c.o.callOwnHere(c.o.setHeader, this, c.str.hostHeader, hostHeader); err != nil {
				return err
			}
		}
	}
	auth, err := c.get(options, k.auth)
	if err != nil {
		return err
	}
	if auth.ToBoolean() {
		c.mv(cGetAuth)
		h, err := c.o.callOwnHere(c.getHeader, this, c.str.authorization)
		if err != nil {
			return err
		}
		if !h.ToBoolean() {
			auth, err = c.get(options, k.auth)
			if err != nil {
				return err
			}
			c.mv(cBufferFrom)
			b, err := c.o.bufferFrom.Call(js.Value{}, auth)
			if err != nil {
				return err
			}
			c.mv(cBase64)
			enc, err := invoke(r, b, k.toString, c.str.base64)
			if err != nil {
				return err
			}
			v, err := c.o.add(c.str.basic, enc)
			if err != nil {
				return err
			}
			c.mv(cSetAuth)
			if _, err := c.o.callOwnHere(c.o.setHeader, this, c.str.authorization, v); err != nil {
				return err
			}
		}
	}
	c.mv(cGetExpect)
	e, err := c.o.callOwnHere(c.getHeader, this, c.str.expect)
	if err != nil {
		return err
	}
	if !e.ToBoolean() {
		return nil
	}
	header, err := this.GetProp(c.o.k.header)
	if err != nil {
		return err
	}
	if header.ToBoolean() {
		return c.throwAt(cExpectSent, c.e.headersSent, c.str.render)
	}
	first, err := c.firstLine(method, path)
	if err != nil {
		return err
	}
	out, err := this.GetKey(c.kOutHeaders)
	if err != nil {
		return err
	}
	c.mv(cStoreExpect)
	_, err = invoke(r, this, k.storeHeader, first, out)
	return err
}

func mustNumber(v js.Value) float64 {
	f, _ := v.ToNumber()
	return f
}

// connect is the constructor's branch for a request with no agent: Connection: close, and a socket
// from createConnection or net.createConnection.
func (c *clientMod) connect(this, optsWithoutSignal js.Value) error {
	r, k := c.r, &c.k
	if err := c.setLast(this, true); err != nil {
		return err
	}
	opts := optsWithoutSignal
	path, err := c.get(opts, k.path)
	if err != nil {
		return err
	}
	socketPath, err := c.get(opts, k.socketPath)
	if err != nil {
		return err
	}
	if path.ToBoolean() || socketPath.ToBoolean() {
		if opts, err = r.NewObject(); err != nil {
			return err
		}
		if _, err := c.objectAssign.Call(js.Value{}, opts, optsWithoutSignal); err != nil {
			return err
		}
		if socketPath, err = c.get(opts, k.socketPath); err != nil {
			return err
		}
		if socketPath.ToBoolean() {
			if err := opts.SetProp(k.path, socketPath); err != nil {
				return err
			}
		} else {
			p, err := opts.GetProp(k.path)
			if err != nil {
				return err
			}
			if p.ToBoolean() {
				if err := opts.SetProp(k.path, js.Value{}); err != nil {
					return err
				}
			}
		}
	}
	create, err := c.get(opts, k.createConnection)
	if err != nil {
		return err
	}
	if !create.IsFunction() {
		if err := c.debug(func() ([]js.Value, error) {
			return []js.Value{mustKey(r, "CLIENT use net.createConnection"), opts}, nil
		}); err != nil {
			return err
		}
		c.mv(cNetCreate)
		socket, err := invoke(r, c.net, k.createConnection, opts)
		if err != nil {
			return err
		}
		c.mv(cOnSocketNew)
		_, err = invoke(r, this, k.onSocket, socket)
		return err
	}
	oncreate, err := c.makeOncreate(this)
	if err != nil {
		return err
	}
	c.mv(cCreateConnection)
	newSocket, err := create.Call(opts, opts, oncreate)
	if err == nil && newSocket.ToBoolean() {
		c.mv(cOncreateNext)
		_, err = oncreate.Call(js.Value{}, c.null, newSocket)
	}
	if err != nil {
		var ex *js.Exception
		if !errors.As(err, &ex) {
			return err
		}
		c.mv(cOncreateErr)
		_, err = oncreate.Call(js.Value{}, ex.Value())
	}
	return err
}

// makeOncreate is once((err, socket) => { ... }) of the constructor: the socket onto the request,
// or the error, once.
func (c *clientMod) makeOncreate(this js.Value) (js.Value, error) {
	r := c.r
	this = this.Keep()
	f, err := r.NewLentMethod("", 2, func(call js.FunctionCall) (js.Value, error) {
		e, socket := call.Argument(0), call.Argument(1)
		if e.ToBoolean() {
			e = e.Keep()
			tick, err := r.NewLentMethod("", 0, func(call js.FunctionCall) (js.Value, error) {
				return js.Value{}, c.r.InFrame(c.fr[cOncreateTick], call.This, func() error { return c.emitErrorEvent(this, e) })
			})
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, c.o.nextTick(tick)
		}
		_, err := c.call(cOncreate, call.This, this, c.k.onSocket, socket)
		return js.Value{}, err
	})
	if err != nil {
		return js.Value{}, err
	}
	return c.once.Call(js.Value{}, f)
}

// throwAt is throw new ctor(...args) at site s, in the frame of the function running.
func (c *clientMod) throwAt(s csite, ctor js.Value, args ...js.Value) error {
	c.mv(s)
	e, err := c.r.New(ctor, args...)
	if err != nil {
		return err
	}
	return c.r.Throw(e)
}

// socketOf is req.socket: OutgoingMessage's getter (this[kSocket]) is read in Go, as the getter does
// it; a request class that replaced the getter is not asked.
func (c *clientMod) socketOf(req js.Value) (js.Value, error) {
	if req.IsNullish() {
		return js.Value{}, throwRead(c.r, req, "socket")
	}
	return req.GetKey(c.kSocket)
}

// callFn is f.call(recv, ...args) in the frame of site s, for an f looked up once for several calls.
func (c *clientMod) callFn(s csite, this, recv, f js.Value, k js.PropKey, args ...js.Value) (ret js.Value, err error) {
	err = c.r.InFrame(c.fr[s], this, func() (err error) {
		ret, err = callMethod(c.r, f, recv, k.Name(), args...)
		return err
	})
	return ret, err
}

// isURLLike is internal/url's isURL, a URL-like object: href and protocol set, auth and path undefined.
func (c *clientMod) isURLLike(v js.Value) (bool, error) {
	if !v.IsObject() {
		return false, nil
	}
	k := &c.k
	for _, p := range []js.PropKey{k.href, k.protocol} {
		x, err := v.GetProp(p)
		if err != nil || !x.ToBoolean() {
			return false, err
		}
	}
	for _, p := range []js.PropKey{k.auth, k.path} {
		x, err := v.GetProp(p)
		if err != nil || !x.IsUndefined() {
			return false, err
		}
	}
	return true, nil
}
