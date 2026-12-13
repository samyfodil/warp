package http

import (
	"math"
	"strings"

	"github.com/samyfodil/warp/js"
)

// checkName is validateHeaderName(name, label): ERR_INVALID_HTTP_TOKEN for what is no token. hide is
// the exported wrapper's call, whose error's stack starts at its caller.
func (m *outgoingMod) checkName(name, label js.Value, hide bool) error {
	return m.validateNameAt(0, false, js.Value{}, name, label, hide)
}

// validateNameAt is validateHeaderName(name, label) called at site s of this (at false: from JS).
func (m *outgoingMod) validateNameAt(s osite, at bool, this, name, label js.Value, hide bool) error {
	if name.IsString() && token(name.String()) {
		return nil
	}
	if !label.ToBoolean() {
		label = m.str.headerName
	}
	if !hide {
		e, err := m.r.New(m.e.hiddenToken, label, name)
		if err != nil {
			return err
		}
		return m.r.Throw(e)
	}
	return m.throwHidden(s, at, this, m.e.hiddenToken, label, name)
}

// checkValue is validateHeaderValue(name, value).
func (m *outgoingMod) checkValue(name, value js.Value, hide bool) error {
	return m.validateValueAt(0, false, js.Value{}, name, value, hide)
}

// validateValueAt is validateHeaderValue(name, value) called at site s of this (at false: from JS):
// ERR_HTTP_INVALID_HEADER_VALUE for undefined, ERR_INVALID_CHAR for a character no field value may
// hold.
func (m *outgoingMod) validateValueAt(s osite, at bool, this, name, value js.Value, hide bool) error {
	ctor := m.e.hiddenValue
	args := []js.Value{value, name}
	if !value.IsUndefined() {
		bad, err := invalidChar(value)
		if err != nil || !bad {
			return err
		}
		if m.dbg.On() {
			f, err := m.r.ToValue(`Header "%s" contains invalid characters`)
			if err != nil {
				return err
			}
			if err := m.dbg.Log(f, name); err != nil {
				return err
			}
		}
		ctor, args = m.e.hiddenChar, []js.Value{m.str.headerContent, name}
	}
	if !hide {
		e, err := m.r.New(ctor, args...)
		if err != nil {
			return err
		}
		return m.r.Throw(e)
	}
	return m.throwHidden(s, at, this, ctor, args...)
}

// validString is validateString(v, 'name') at site s of this.
func (m *outgoingMod) validString(s osite, this, v js.Value) error {
	if v.IsString() {
		return nil
	}
	return m.throwHidden(s, true, this, m.e.hiddenArgType, m.str.name, m.str.string, v)
}

// headerSent throws ERR_HTTP_HEADERS_SENT(arg) at site s when this._header is set.
func (m *outgoingMod) headerSent(s osite, this, arg js.Value) error {
	h, err := getStrict(m.r, this, m.k.header)
	if err != nil || !h.ToBoolean() {
		return err
	}
	return m.throw(s, this, m.e.headersSent, arg)
}

// outHeaders is this[kOutHeaders].
func (m *outgoingMod) outHeaders(this js.Value) (js.Value, error) { return m.sym(this, m.kOutHeaders) }

// setHeaderJS is setHeader(name, value).
func (m *outgoingMod) setHeaderJS(c js.FunctionCall) (js.Value, error) {
	this, name, value := c.This, c.Argument(0), c.Argument(1)
	if err := m.headerSent(oSetSent, this, m.str.set); err != nil {
		return js.Value{}, err
	}
	if err := m.validateNameAt(oSetName, true, this, name, js.Value{}, true); err != nil {
		return js.Value{}, err
	}
	if err := m.validateValueAt(oSetValue, true, this, name, value, true); err != nil {
		return js.Value{}, err
	}
	headers, err := m.outHeaders(this)
	if err != nil {
		return js.Value{}, err
	}
	if headers.IsNull() {
		if headers, err = m.r.NewObjectWithPrototype(m.null); err != nil {
			return js.Value{}, err
		}
		if err := setKey(m.r, this, m.kOutHeaders, headers); err != nil {
			return js.Value{}, err
		}
	}
	return this, m.store(headers, name, value)
}

// store is headers[name.toLowerCase()] = [name, value].
func (m *outgoingMod) store(headers, name, value js.Value) error {
	key, err := m.lower(name)
	if err != nil {
		return err
	}
	entry, err := m.r.NewArray(name, value)
	if err != nil {
		return err
	}
	return setKey(m.r, headers, key, entry)
}

// setHeadersJS is setHeaders(headers), headers a Headers or a Map: each entry set, the set-cookie
// values together last.
func (m *outgoingMod) setHeadersJS(c js.FunctionCall) (js.Value, error) {
	r, this, headers := m.r, c.This, c.Argument(0)
	if err := m.headerSent(oSetsSent, this, m.str.set); err != nil {
		return js.Value{}, err
	}
	ok := headers.ToBoolean() && !headers.IsArray()
	for _, k := range []js.PropKey{m.k.keys, m.k.get} {
		if !ok {
			break
		}
		f, err := headers.GetProp(k)
		if err != nil {
			return js.Value{}, err
		}
		ok = f.IsFunction()
	}
	if !ok {
		return js.Value{}, m.throw(oSetsType, this, m.e.argType, m.str.headers, m.str.headerTypes, headers)
	}
	cookies, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	at := js.ForOfSites{Iterator: m.fr[oSetsIter], Next: m.fr[oSetsNext], Close: m.fr[oSetsClose]}
	err = m.in(oSetsIter, this, func() error {
		return r.ForOfAt(headers, at, func(entry js.Value) error {
			if entry.IsNullish() {
				r.MoveFrame(m.fr[oSetsEntry])
				what := "undefined"
				if entry.IsNull() {
					what = "null"
				}
				return r.ThrowTypeError("Cannot destructure property '0' of '.for' as it is %s.", what)
			}
			key, err := entry.GetIndex(0)
			if err != nil {
				return err
			}
			value, err := entry.GetIndex(1)
			if err != nil {
				return err
			}
			if key.IsString() && key.String() == "set-cookie" {
				if !value.IsArray() {
					return cookies.Push(value)
				}
				items, err := r.Iterate(value)
				if err != nil {
					return err
				}
				return cookies.Push(items...)
			}
			r.MoveFrame(m.fr[oSetsHeader])
			_, err = m.callOwnHere(m.setHeader, this, key, value)
			return err
		})
	})
	if err != nil {
		return js.Value{}, err
	}
	if n, err := m.length(cookies); err != nil || n == 0 {
		return this, err
	}
	if _, err := m.callOwn(oSetsCookies, this, m.setHeader, this, m.str.setCookie, cookies); err != nil {
		return js.Value{}, err
	}
	return this, nil
}

// appendHeaderJS is appendHeader(name, value): value added to the header's values.
func (m *outgoingMod) appendHeaderJS(c js.FunctionCall) (js.Value, error) {
	r, this, name, value := m.r, c.This, c.Argument(0), c.Argument(1)
	if err := m.headerSent(oAppendSent, this, m.str.append); err != nil {
		return js.Value{}, err
	}
	if err := m.validateNameAt(oAppendName, true, this, name, js.Value{}, true); err != nil {
		return js.Value{}, err
	}
	if err := m.validateValueAt(oAppendValue, true, this, name, value, true); err != nil {
		return js.Value{}, err
	}
	field, err := m.lower(name)
	if err != nil {
		return js.Value{}, err
	}
	headers, err := m.outHeaders(this)
	if err != nil {
		return js.Value{}, err
	}
	var entry js.Value
	if !headers.IsNull() {
		if headers.IsUndefined() {
			return js.Value{}, throwRead(r, headers, field.String())
		}
		if entry, err = headers.GetKey(field); err != nil {
			return js.Value{}, err
		}
	}
	if !entry.ToBoolean() {
		return m.callOwn(oAppendSet, this, m.setHeader, this, name, value)
	}
	existing, err := entry.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	if !existing.IsArray() {
		if existing, err = r.NewArray(existing); err != nil {
			return js.Value{}, err
		}
		if err := entry.SetIndex(1, existing); err != nil {
			return js.Value{}, err
		}
	}
	if !value.IsArray() {
		return this, existing.Push(value)
	}
	for i := int64(0); ; i++ {
		n, err := m.length(value)
		if err != nil {
			return js.Value{}, err
		}
		if i >= n {
			return this, nil
		}
		v, err := value.GetIndex(i)
		if err != nil {
			return js.Value{}, err
		}
		if err := existing.Push(v); err != nil {
			return js.Value{}, err
		}
	}
}

// entryOf is headers[name.toLowerCase()] for getHeader and hasHeader; undefined when this has no
// headers.
func (m *outgoingMod) entryOf(this, name js.Value) (js.Value, error) {
	headers, err := m.outHeaders(this)
	if err != nil || headers.IsNull() {
		return js.Value{}, err
	}
	key, err := m.lower(name)
	if err != nil {
		return js.Value{}, err
	}
	if headers.IsUndefined() {
		return js.Value{}, throwRead(m.r, headers, key.String())
	}
	return headers.GetKey(key)
}

// getHeaderJS is getHeader(name): the header's value.
func (m *outgoingMod) getHeaderJS(c js.FunctionCall) (js.Value, error) {
	this, name := c.This, c.Argument(0)
	if err := m.validString(oGetName, this, name); err != nil {
		return js.Value{}, err
	}
	entry, err := m.entryOf(this, name)
	if err != nil || entry.IsNullish() {
		return js.Value{}, err
	}
	return entry.GetIndex(1)
}

// hasHeaderJS is hasHeader(name).
func (m *outgoingMod) hasHeaderJS(c js.FunctionCall) (js.Value, error) {
	this, name := c.This, c.Argument(0)
	if err := m.validString(oHasName, this, name); err != nil {
		return js.Value{}, err
	}
	headers, err := m.outHeaders(this)
	if err != nil || headers.IsNull() {
		return m.r.Bool(false), err
	}
	entry, err := m.entryOf(this, name)
	return m.r.Bool(entry.ToBoolean()), err
}

// getHeaderNamesJS is getHeaderNames(): the lower-cased names.
func (m *outgoingMod) getHeaderNamesJS(c js.FunctionCall) (js.Value, error) {
	headers, err := m.outHeaders(c.This)
	if err != nil {
		return js.Value{}, err
	}
	if headers.IsNull() {
		return m.r.NewArray()
	}
	return m.objectKeys.Call(js.Value{}, headers)
}

// getRawHeaderNamesJS is getRawHeaderNames(): the names as they were set.
func (m *outgoingMod) getRawHeaderNamesJS(c js.FunctionCall) (js.Value, error) {
	headers, err := m.outHeaders(c.This)
	if err != nil {
		return js.Value{}, err
	}
	if headers.IsNull() {
		return m.r.NewArray()
	}
	values, err := m.objectValues.Call(js.Value{}, headers)
	if err != nil {
		return js.Value{}, err
	}
	n, err := m.length(values)
	if err != nil {
		return js.Value{}, err
	}
	out, err := m.r.NewArrayLength(float64(n))
	if err != nil {
		return js.Value{}, err
	}
	for i := int64(0); i < n; i++ {
		v, err := values.GetIndex(i)
		if err != nil {
			return js.Value{}, err
		}
		name, err := m.index(v, 0)
		if err != nil {
			return js.Value{}, err
		}
		if err := out.SetIndex(i, name); err != nil {
			return js.Value{}, err
		}
	}
	return out, nil
}

// eachHeader runs fn on each of headers' own enumerable string keys (ObjectKeys) and its entry.
func (m *outgoingMod) eachHeader(headers js.Value, fn func(key, entry js.Value) error) error {
	keys, err := m.objectKeys.Call(js.Value{}, headers)
	if err != nil {
		return err
	}
	n, err := m.length(keys)
	if err != nil {
		return err
	}
	for i := int64(0); i < n; i++ {
		key, err := keys.GetIndex(i)
		if err != nil {
			return err
		}
		entry, err := headers.GetKey(key)
		if err != nil {
			return err
		}
		if err := fn(key, entry); err != nil {
			return err
		}
	}
	return nil
}

// getHeadersJS is getHeaders(): a null-prototype copy, lower-cased name to value.
func (m *outgoingMod) getHeadersJS(c js.FunctionCall) (js.Value, error) {
	headers, err := m.outHeaders(c.This)
	if err != nil {
		return js.Value{}, err
	}
	ret, err := m.r.NewObjectWithPrototype(m.null)
	if err != nil {
		return js.Value{}, err
	}
	if !headers.ToBoolean() {
		return ret, nil
	}
	return ret, m.eachHeader(headers, func(key, entry js.Value) error {
		v, err := m.index(entry, 1)
		if err != nil {
			return err
		}
		return ret.SetKeyValue(key, v)
	})
}

// renderHeadersJS is _renderHeaders(): an object of the names as they were set to their values.
func (m *outgoingMod) renderHeadersJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	if err := m.headerSent(oRenderSent, this, m.str.render); err != nil {
		return js.Value{}, err
	}
	headers, err := m.outHeaders(this)
	if err != nil {
		return js.Value{}, err
	}
	ret, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if headers.IsNull() {
		return ret, nil
	}
	return ret, m.eachHeader(headers, func(_, entry js.Value) error {
		name, err := m.index(entry, 0)
		if err != nil {
			return err
		}
		v, err := entry.GetIndex(1)
		if err != nil {
			return err
		}
		return setKey(m.r, ret, name, v)
	})
}

// removeHeaderJS is removeHeader(name).
func (m *outgoingMod) removeHeaderJS(c js.FunctionCall) (js.Value, error) {
	r, this, name := m.r, c.This, c.Argument(0)
	if err := m.validString(oRemoveName, this, name); err != nil {
		return js.Value{}, err
	}
	if err := m.headerSent(oRemoveSent, this, m.str.remove); err != nil {
		return js.Value{}, err
	}
	key, err := m.lower(name)
	if err != nil {
		return js.Value{}, err
	}
	if key.IsString() {
		var k js.PropKey
		v := r.Bool(true)
		switch key.String() {
		case "connection":
			k = m.k.removedConnection
		case "content-length":
			k = m.k.removedContLen
		case "transfer-encoding":
			k = m.k.removedTE
		case "date":
			k, v = m.k.sendDate, r.Bool(false)
		}
		if k != (js.PropKey{}) {
			if err := setProp(r, this, k, v); err != nil {
				return js.Value{}, err
			}
		}
	}
	headers, err := this.GetKey(m.kOutHeaders)
	if err != nil || headers.IsNull() {
		return js.Value{}, err
	}
	if headers.IsUndefined() {
		return js.Value{}, r.ThrowTypeError("Cannot convert undefined or null to object")
	}
	return js.Value{}, headers.DeleteKey(key)
}

func (m *outgoingMod) implicitHeaderJS(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, m.throw(oImplicit, c.This, m.e.notImplemented, m.str.implicit)
}

// headerState is _storeHeader's state: which headers it met, and the block so far. The block's
// buffer is the module's, taken for the call, as JS it runs may store another message's headers.
type headerState struct {
	connection, contLen, te, date, expect, trailer bool
	buf                                            []byte
}

// storeHeaderJS is _storeHeader(firstLine, headers): the header block, from the first line and the
// headers (this[kOutHeaders], unchecked, or anything else, checked), in this._header.
func (m *outgoingMod) storeHeaderJS(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, m.storeHeader(c.This, c.Argument(0), c.Argument(1))
}

func (m *outgoingMod) storeHeader(this, firstLine, headers js.Value) error {
	r, k := m.r, &m.k
	st := headerState{buf: m.buf[:0]}
	m.buf = nil
	defer func() { m.buf = st.buf[:0] }()
	var err error
	if st.buf, err = m.appendPlus(st.buf, firstLine); err != nil {
		return err
	}
	if headers.ToBoolean() {
		own, err := this.GetKey(m.kOutHeaders)
		if err != nil {
			return err
		}
		if err := m.storeHeaders(this, &st, headers, headers.StrictEquals(own)); err != nil {
			return err
		}
	}
	sendDate, err := getStrict(r, this, k.sendDate)
	if err != nil {
		return err
	}
	if sendDate.ToBoolean() && !st.date {
		d, ok := m.ih.cached()
		if !ok {
			if err := m.in(oStoreDate, this, func() (err error) {
				d, err = m.ih.utcDate()
				return err
			}); err != nil {
				return err
			}
		}
		st.buf = append(st.buf, "Date: "...)
		if st.buf, err = m.appendPlus(st.buf, d); err != nil {
			return err
		}
		st.buf = append(st.buf, "\r\n"...)
	}
	chunked, err := this.GetProp(k.chunkedEncoding)
	if err != nil {
		return err
	}
	if chunked.ToBoolean() {
		code, err := this.GetProp(k.statusCode)
		if err != nil {
			return err
		}
		if isNumber(code, 204) || isNumber(code, 304) {
			if m.dbg.On() {
				msg, err := m.add(code, mustKey(r, " response should not use chunked encoding, closing connection."))
				if err != nil {
					return err
				}
				if err := m.dbg.Log(msg); err != nil {
					return err
				}
			}
			if err := this.SetProp(k.chunkedEncoding, r.Bool(false)); err != nil {
				return err
			}
			if err := this.SetProp(k.shouldKeepAlive, r.Bool(false)); err != nil {
				return err
			}
		}
	}
	if err := m.keepAlive(this, &st); err != nil {
		return err
	}
	if !st.contLen && !st.te {
		if err := m.bodyFraming(this, &st); err != nil {
			return err
		}
	}
	if chunked, err = this.GetProp(k.chunkedEncoding); err != nil {
		return err
	}
	if !(chunked.IsBool() && chunked.ToBoolean()) && st.trailer {
		return m.throw(oStoreTrailer, this, m.e.trailerInvalid)
	}
	st.buf = append(st.buf, "\r\n"...)
	header, err := r.ToValue(string(st.buf))
	if err != nil {
		return err
	}
	if err := this.SetProp(k.header, header); err != nil {
		return err
	}
	if err := this.SetProp(k.headerSent, r.Bool(false)); err != nil {
		return err
	}
	if st.expect {
		_, err := m.callOwn(oStoreExpect, this, m.send, this, m.empty)
		return err
	}
	return nil
}

// storeHeaders processes each of _storeHeader's headers: this[kOutHeaders]'s entries (own), an array
// of [name, value] entries or of names and values in turn, or an object's own names.
func (m *outgoingMod) storeHeaders(this js.Value, st *headerState, headers js.Value, own bool) error {
	process := func(s osite, key, value js.Value, validate bool) error {
		if !validate && !value.IsObject() {
			return m.processHeader(this, st, key, value, false)
		}
		return m.in(s, this, func() error { return m.processHeader(this, st, key, value, validate) })
	}
	if own {
		keys, err := headers.OwnPropertyNames(js.OnlyEnumerable|js.SkipSymbols, false)
		if err != nil {
			return err
		}
		for _, key := range keys {
			entry, err := headers.GetKey(key)
			if err != nil {
				return err
			}
			name, err := m.index(entry, 0)
			if err != nil {
				return err
			}
			value, err := entry.GetIndex(1)
			if err != nil {
				return err
			}
			if err := process(oStoreOwn, name, value, false); err != nil {
				return err
			}
		}
		return nil
	}
	if headers.IsArray() {
		n, err := m.length(headers)
		if err != nil {
			return err
		}
		var first js.Value
		if n > 0 {
			if first, err = headers.GetIndex(0); err != nil {
				return err
			}
		}
		if first.IsArray() {
			for i := int64(0); ; i++ {
				if n, err = m.length(headers); err != nil || i >= n {
					return err
				}
				entry, err := headers.GetIndex(i)
				if err != nil {
					return err
				}
				name, err := m.index(entry, 0)
				if err != nil {
					return err
				}
				value, err := entry.GetIndex(1)
				if err != nil {
					return err
				}
				if err := process(oStoreEntries, name, value, true); err != nil {
					return err
				}
			}
		}
		if n%2 != 0 {
			return m.throw(oStoreArgValue, this, m.e.argValue, m.str.headers, headers)
		}
		for i := int64(0); ; i += 2 {
			if n, err = m.length(headers); err != nil || i >= n {
				return err
			}
			name, err := headers.GetIndex(i)
			if err != nil {
				return err
			}
			value, err := headers.GetIndex(i + 1)
			if err != nil {
				return err
			}
			if err := process(oStorePairs, name, value, true); err != nil {
				return err
			}
		}
	}
	keys, err := headers.OwnPropertyNames(js.OnlyEnumerable|js.SkipSymbols, false)
	if err != nil {
		return err
	}
	for _, key := range keys {
		value, err := headers.GetKey(key)
		if err != nil {
			return err
		}
		if err := process(oStoreObject, key, value, true); err != nil {
			return err
		}
	}
	return nil
}

// processHeader is node's processHeader(self, state, key, value, validate).
func (m *outgoingMod) processHeader(self js.Value, st *headerState, key, value js.Value, validate bool) error {
	r := m.r
	if validate {
		if err := m.validateNameAt(oProcessName, true, js.Value{}, key, js.Value{}, true); err != nil {
			return err
		}
	}
	cd, err := m.isField(key, "content-disposition")
	if err != nil {
		return err
	}
	if cd {
		cl, err := getStrict(r, self, m.k.contentLength)
		if err != nil {
			return err
		}
		if cl.ToBoolean() {
			if value.IsArray() {
				for i := int64(0); ; i++ {
					n, err := m.length(value)
					if err != nil {
						return err
					}
					if i >= n {
						break
					}
					v, err := value.GetIndex(i)
					if err != nil {
						return err
					}
					var b js.Value
					if err := m.in(oProcessFromEach, js.Value{}, func() (err error) {
						b, err = m.bufferFrom.Call(js.Value{}, v, m.latin1)
						return err
					}); err != nil {
						return err
					}
					if err := value.SetIndex(i, b); err != nil {
						return err
					}
				}
			} else if err := m.in(oProcessFrom, js.Value{}, func() (err error) {
				value, err = m.bufferFrom.Call(js.Value{}, value, m.latin1)
				return err
			}); err != nil {
				return err
			}
		}
	}
	if value.IsArray() {
		n, err := m.length(value)
		if err != nil {
			return err
		}
		each := n < 2
		if !each {
			cookie, err := m.isField(key, "cookie")
			if err != nil {
				return err
			}
			each = !cookie
		}
		if each {
			unique, err := m.unique(oProcessUnique, js.Value{}, self, key)
			if err != nil {
				return err
			}
			if !unique {
				for i := int64(0); ; i++ {
					if n, err = m.length(value); err != nil || i >= n {
						return err
					}
					v, err := value.GetIndex(i)
					if err != nil {
						return err
					}
					if err := m.storeField(oProcessEach, self, st, key, v, validate); err != nil {
						return err
					}
				}
			}
		}
		if value, err = m.call(oProcessJoin, js.Value{}, value, m.k.join, m.str.sep); err != nil {
			return err
		}
	}
	return m.storeField(oProcessStore, self, st, key, value, validate)
}

// unique is `self[kUniqueHeaders] && self[kUniqueHeaders].has(key.toLowerCase())`, the has call at
// site s, in a frame with receiver this.
func (m *outgoingMod) unique(s osite, this, self, key js.Value) (bool, error) {
	set, err := self.GetKey(m.kUniqueHeaders)
	if err != nil || !set.ToBoolean() {
		return false, err
	}
	l, err := m.lower(key)
	if err != nil {
		return false, err
	}
	has, err := m.call(s, this, set, m.k.has, l)
	return has.ToBoolean(), err
}

// storeField is storeHeader(self, state, key, value, validate) called at site s of processHeader:
// the line added to the block, then matchHeader.
func (m *outgoingMod) storeField(s osite, self js.Value, st *headerState, key, value js.Value, validate bool) error {
	if validate {
		err := m.in(s, js.Value{}, func() error {
			return m.validateValueAt(oStoreValue, true, js.Value{}, key, value, true)
		})
		if err != nil {
			return err
		}
	}
	b, err := m.appendPlus(st.buf, key)
	if err != nil {
		return err
	}
	b = append(b, ": "...)
	if b, err = m.appendPlus(b, value); err != nil {
		return err
	}
	st.buf = append(b, "\r\n"...)
	return m.matchHeader(self, st, key, value)
}

// matchHeader notes the headers that shape the message: Connection, Transfer-Encoding,
// Content-Length, Date, Expect, Trailer and Keep-Alive.
func (m *outgoingMod) matchHeader(self js.Value, st *headerState, field, value js.Value) error {
	r, k := m.r, &m.k
	var name string
	if field.IsString() {
		s := field.String()
		if n := unitLength(s); n < 4 || n > 17 {
			return nil
		}
		if n := matchedField(s); n != "" || len(s) == unitLength(s) {
			name = n
		} else {
			l, err := m.lower(field)
			if err != nil {
				return err
			}
			name = l.String()
		}
	} else {
		n, err := getStrict(r, field, k.length)
		if err != nil {
			return err
		}
		if lt, err := lessThan(m.r, n, r.Number(4)); err != nil || lt {
			return err
		}
		if gt, err := lessThan(m.r, r.Number(17), n); err != nil || gt {
			return err
		}
		l, err := m.lower(field)
		if err != nil {
			return err
		}
		if !l.IsString() {
			return nil
		}
		name = l.String()
	}
	switch name {
	case "connection":
		st.connection = true
		if err := self.SetProp(k.removedConnection, r.Bool(false)); err != nil {
			return err
		}
		has, err := hasWord(value, "close")
		if err != nil {
			return err
		}
		if has {
			return self.SetProp(k.last, r.Bool(true))
		}
		return self.SetProp(k.shouldKeepAlive, r.Bool(true))
	case "transfer-encoding":
		st.te = true
		if err := self.SetProp(k.removedTE, r.Bool(false)); err != nil {
			return err
		}
		has, err := hasWord(value, "chunked")
		if err != nil || !has {
			return err
		}
		return self.SetProp(k.chunkedEncoding, r.Bool(true))
	case "content-length":
		st.contLen = true
		n, err := number(value)
		if err != nil {
			return err
		}
		if err := self.SetProp(k.contentLength, r.Number(n)); err != nil {
			return err
		}
		return self.SetProp(k.removedContLen, r.Bool(false))
	case "date":
		st.date = true
	case "expect":
		st.expect = true
	case "trailer":
		st.trailer = true
	case "keep-alive":
		return self.SetProp(k.defaultKeepAlive, r.Bool(false))
	}
	return nil
}

// matchedFields are the lower-cased names matchHeader acts on.
var matchedFields = [...]string{"connection", "transfer-encoding", "content-length", "date", "expect",
	"trailer", "keep-alive"}

// matchedField is the matched field s names when lower-cased, for an ASCII s; "" for any other.
func matchedField(s string) string {
	for _, f := range matchedFields {
		if len(f) == len(s) && strings.EqualFold(f, s) {
			return f
		}
	}
	return ""
}

// hasWord is /(?:^|\W)word(?:$|\W)/i.test(value) for a lower-case ASCII word: RE_CONN_CLOSE and
// RE_TE_CHUNKED. Without the u flag, i folds no character outside ASCII onto one in it, and every byte
// of a character outside ASCII is a \W.
func hasWord(value js.Value, word string) (bool, error) {
	var s string
	if value.IsString() {
		s = value.String()
	} else {
		var err error
		if s, err = value.ToString(); err != nil {
			return false, err
		}
	}
	for i := 0; i+len(word) <= len(s); i++ {
		if !strings.EqualFold(s[i:i+len(word)], word) {
			continue
		}
		if (i == 0 || !wordByte(s[i-1])) && (i+len(word) == len(s) || !wordByte(s[i+len(word)])) {
			return true, nil
		}
	}
	return false, nil
}

// wordByte is whether c is a \w character.
func wordByte(c byte) bool {
	return c == '_' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

// keepAlive is _storeHeader's keep-alive logic: the Connection and Keep-Alive lines node adds, and
// this._last.
func (m *outgoingMod) keepAlive(this js.Value, st *headerState) error {
	r, k := m.r, &m.k
	removed, err := this.GetProp(k.removedConnection)
	if err != nil {
		return err
	}
	if removed.ToBoolean() {
		keep, err := this.GetProp(k.shouldKeepAlive)
		if err != nil {
			return err
		}
		return this.SetProp(k.last, r.Bool(!keep.ToBoolean()))
	}
	if st.connection {
		return nil
	}
	keep, err := this.GetProp(k.shouldKeepAlive)
	if err != nil {
		return err
	}
	send := keep.ToBoolean()
	if send && !st.contLen {
		chunked, err := this.GetProp(k.useChunked)
		if err != nil {
			return err
		}
		if send = chunked.ToBoolean(); !send {
			agent, err := this.GetProp(k.agent)
			if err != nil {
				return err
			}
			send = agent.ToBoolean()
		}
	}
	if !send {
		if err := this.SetProp(k.last, r.Bool(true)); err != nil {
			return err
		}
		st.buf = append(st.buf, "Connection: close\r\n"...)
		return nil
	}
	reached, err := this.GetProp(k.maxReached)
	if err != nil {
		return err
	}
	if reached.ToBoolean() {
		st.buf = append(st.buf, "Connection: close\r\n"...)
		return nil
	}
	st.buf = append(st.buf, "Connection: keep-alive\r\n"...)
	timeout, err := this.GetProp(k.keepAliveTimeout)
	if err != nil || !timeout.ToBoolean() {
		return err
	}
	def, err := this.GetProp(k.defaultKeepAlive)
	if err != nil || !def.ToBoolean() {
		return err
	}
	t, err := number(timeout)
	if err != nil {
		return err
	}
	max, err := this.GetProp(k.maxRequestsPerSocket)
	if err != nil {
		return err
	}
	n, err := max.ToInt32()
	if err != nil {
		return err
	}
	st.buf = append(st.buf, "Keep-Alive: timeout="...)
	st.buf = m.appendNumber(st.buf, math.Floor(t/1000))
	if n > 0 {
		st.buf = append(st.buf, ", max="...)
		s, err := max.ToString()
		if err != nil {
			return err
		}
		st.buf = append(st.buf, s...)
	}
	st.buf = append(st.buf, "\r\n"...)
	return nil
}

// bodyFraming is _storeHeader's choice of the body's framing when the headers set none: no body,
// until the connection closes, Content-Length, or chunked.
func (m *outgoingMod) bodyFraming(this js.Value, st *headerState) error {
	r, k := m.r, &m.k
	hasBody, err := this.GetProp(k.hasBody)
	if err != nil {
		return err
	}
	if !hasBody.ToBoolean() {
		return this.SetProp(k.chunkedEncoding, r.Bool(false))
	}
	useChunked, err := this.GetProp(k.useChunked)
	if err != nil {
		return err
	}
	if !useChunked.ToBoolean() {
		return this.SetProp(k.last, r.Bool(true))
	}
	if !st.trailer {
		removed, err := this.GetProp(k.removedContLen)
		if err != nil {
			return err
		}
		if !removed.ToBoolean() {
			cl, err := this.GetProp(k.contentLength)
			if err != nil {
				return err
			}
			if cl.IsNumber() {
				st.buf = append(st.buf, "Content-Length: "...)
				f, _ := cl.ToNumber()
				st.buf = append(m.appendNumber(st.buf, f), "\r\n"...)
				return nil
			}
		}
	}
	removedTE, err := this.GetProp(k.removedTE)
	if err != nil {
		return err
	}
	if !removedTE.ToBoolean() {
		st.buf = append(st.buf, "Transfer-Encoding: chunked\r\n"...)
		return this.SetProp(k.chunkedEncoding, r.Bool(true))
	}
	if m.dbg.On() {
		if err := m.dbg.Log(mustKey(r, "Both Content-Length and Transfer-Encoding are removed")); err != nil {
			return err
		}
	}
	return this.SetProp(k.last, r.Bool(true))
}

// mustKey is s as a string value; the empty string if the arena is full, which the next allocation
// reports.
func mustKey(r *js.Runtime, s string) js.Value {
	v, _ := r.ToValue(s)
	return v
}

// addTrailersJS is addTrailers(headers): this._trailer, the trailer lines, from an object's names and
// values or an array's [name, value] entries.
func (m *outgoingMod) addTrailersJS(c js.FunctionCall) (js.Value, error) {
	r, k, this, headers := m.r, &m.k, c.This, c.Argument(0)
	if err := setProp(r, this, k.trailer, m.empty); err != nil {
		return js.Value{}, err
	}
	var keys js.Value
	if err := m.in(oTrailersKeys, this, func() (err error) {
		keys, err = m.objectKeys.Call(js.Value{}, headers)
		return err
	}); err != nil {
		return js.Value{}, err
	}
	isArray := headers.IsArray()
	n, err := m.length(keys)
	if err != nil {
		return js.Value{}, err
	}
	for i := int64(0); i < n; i++ {
		key, err := keys.GetIndex(i)
		if err != nil {
			return js.Value{}, err
		}
		field, value := key, js.Value{}
		if isArray {
			entry, err := headers.GetKey(key)
			if err != nil {
				return js.Value{}, err
			}
			if field, err = m.index(entry, 0); err != nil {
				return js.Value{}, err
			}
			if value, err = entry.GetIndex(1); err != nil {
				return js.Value{}, err
			}
		} else if value, err = headers.GetKey(key); err != nil {
			return js.Value{}, err
		}
		if err := m.validateNameAt(oTrailersName, true, this, field, m.str.trailerName, true); err != nil {
			return js.Value{}, err
		}
		each := false
		if value.IsArray() {
			if n, err := m.length(value); err != nil {
				return js.Value{}, err
			} else if n > 1 {
				unique, err := m.unique(oTrailersUnique, this, this, field)
				if err != nil {
					return js.Value{}, err
				}
				each = !unique
			}
		}
		if each {
			for j := int64(0); ; j++ {
				n, err := m.length(value)
				if err != nil {
					return js.Value{}, err
				}
				if j >= n {
					break
				}
				v, err := value.GetIndex(j)
				if err != nil {
					return js.Value{}, err
				}
				if err := m.addTrailer(oTrailersCharEach, this, field, v); err != nil {
					return js.Value{}, err
				}
			}
			continue
		}
		if value.IsArray() {
			if value, err = m.call(oTrailersJoin, this, value, k.join, m.str.sep); err != nil {
				return js.Value{}, err
			}
		}
		if err := m.addTrailer(oTrailersChar, this, field, value); err != nil {
			return js.Value{}, err
		}
	}
	return js.Value{}, nil
}

// addTrailer checks a trailer's value, then adds its line to this._trailer.
func (m *outgoingMod) addTrailer(s osite, this, field, value js.Value) error {
	bad, err := invalidChar(value)
	if err != nil {
		return err
	}
	if bad {
		if m.dbg.On() {
			if err := m.dbg.Log(mustKey(m.r, `Trailer "%s" contains invalid characters`), field); err != nil {
				return err
			}
		}
		return m.throw(s, this, m.e.invalidChar, m.str.trailerContent, field)
	}
	trailer, err := this.GetProp(m.k.trailer)
	if err != nil {
		return err
	}
	b, err := m.appendPlus(nil, field)
	if err != nil {
		return err
	}
	b = append(b, ": "...)
	if b, err = m.appendPlus(b, value); err != nil {
		return err
	}
	line, err := m.r.ToValue(string(append(b, "\r\n"...)))
	if err != nil {
		return err
	}
	sum, err := m.add(trailer, line)
	if err != nil {
		return err
	}
	return this.SetProp(m.k.trailer, sum)
}

// parseUniqueJS is parseUniqueHeadersOption(headers): a SafeSet of the lower-cased names of an array,
// null for anything else.
func (m *outgoingMod) parseUniqueJS(c js.FunctionCall) (js.Value, error) {
	headers := c.Argument(0)
	if !headers.IsArray() {
		return m.null, nil
	}
	unique, err := m.r.New(m.safeSet)
	if err != nil {
		return js.Value{}, err
	}
	n, err := m.length(headers)
	if err != nil {
		return js.Value{}, err
	}
	for i := int64(0); i < n; i++ {
		h, err := headers.GetIndex(i)
		if err != nil {
			return js.Value{}, err
		}
		var l js.Value
		if err := m.in(oParseUniqueLower, js.Value{}, func() (err error) {
			l, err = m.lower(h)
			return err
		}); err != nil {
			return js.Value{}, err
		}
		if _, err := m.call(oParseUnique, js.Value{}, unique, m.k.add, l); err != nil {
			return js.Value{}, err
		}
	}
	return unique, nil
}

// headersGetJS is _headers' getter, before deprecate wraps it: this.getHeaders().
func (m *outgoingMod) headersGetJS(c js.FunctionCall) (js.Value, error) {
	return m.call(oHeadersGet, c.This, c.This, m.k.getHeaders)
}

// headersSetJS is _headers' setter: this[kOutHeaders] made from an object's names and values.
func (m *outgoingMod) headersSetJS(c js.FunctionCall) (js.Value, error) {
	this, val := c.This, c.Argument(0)
	if val.IsNullish() {
		return js.Value{}, setKey(m.r, this, m.kOutHeaders, m.null)
	}
	if !val.IsObject() || val.IsFunction() {
		return js.Value{}, nil
	}
	headers, err := m.r.NewObjectWithPrototype(m.null)
	if err != nil {
		return js.Value{}, err
	}
	if err := setKey(m.r, this, m.kOutHeaders, headers); err != nil {
		return js.Value{}, err
	}
	keys, err := m.objectKeys.Call(js.Value{}, val)
	if err != nil {
		return js.Value{}, err
	}
	n, err := m.length(keys)
	if err != nil {
		return js.Value{}, err
	}
	for i := int64(0); i < n; i++ {
		name, err := keys.GetIndex(i)
		if err != nil {
			return js.Value{}, err
		}
		v, err := val.GetKey(name)
		if err != nil {
			return js.Value{}, err
		}
		if err := m.store(headers, name, v); err != nil {
			return js.Value{}, err
		}
	}
	return js.Value{}, nil
}

// headerNamesGetJS is _headerNames' getter: lower-cased name to name as set.
func (m *outgoingMod) headerNamesGetJS(c js.FunctionCall) (js.Value, error) {
	headers, err := m.outHeaders(c.This)
	if err != nil {
		return js.Value{}, err
	}
	if headers.IsNull() {
		return m.null, nil
	}
	out, err := m.r.NewObjectWithPrototype(m.null)
	if err != nil {
		return js.Value{}, err
	}
	return out, m.eachHeader(headers, func(key, entry js.Value) error {
		name, err := m.index(entry, 0)
		if err != nil {
			return err
		}
		return out.SetKeyValue(key, name)
	})
}

// headerNamesSetJS is _headerNames' setter: the names of the headers an object names replaced.
func (m *outgoingMod) headerNamesSetJS(c js.FunctionCall) (js.Value, error) {
	this, val := c.This, c.Argument(0)
	if !val.IsObject() || val.IsFunction() {
		return js.Value{}, nil
	}
	headers, err := m.outHeaders(this)
	if err != nil || !headers.ToBoolean() {
		return js.Value{}, err
	}
	keys, err := m.objectKeys.Call(js.Value{}, val)
	if err != nil {
		return js.Value{}, err
	}
	n, err := m.length(keys)
	if err != nil {
		return js.Value{}, err
	}
	for i := int64(0); i < n; i++ {
		key, err := keys.GetIndex(i)
		if err != nil {
			return js.Value{}, err
		}
		header, err := headers.GetKey(key)
		if err != nil {
			return js.Value{}, err
		}
		if !header.ToBoolean() {
			continue
		}
		name, err := val.GetKey(key)
		if err != nil {
			return js.Value{}, err
		}
		if err := header.SetIndex(0, name); err != nil {
			return js.Value{}, err
		}
	}
	return js.Value{}, nil
}
