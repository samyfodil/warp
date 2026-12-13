package http

import (
	"math"
	"strconv"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
)

// corkJS is cork(): this[kCorked]++, and the socket corked.
func (m *outgoingMod) corkJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	if err := m.bump(this, m.kCorked, 1); err != nil {
		return js.Value{}, err
	}
	sock, err := this.GetKey(m.kSocket)
	if err != nil || !sock.ToBoolean() {
		return js.Value{}, err
	}
	_, err = m.call(oCork, this, sock, m.k.cork)
	return js.Value{}, err
}

// bump is o[key] += by, for a numeric o[key] (its ++ and --).
func (m *outgoingMod) bump(o, key js.Value, by float64) error {
	v, err := m.sym(o, key)
	if err != nil {
		return err
	}
	f, err := number(v)
	if err != nil {
		return err
	}
	return setKey(m.r, o, key, m.r.Number(f+by))
}

// uncorkJS is uncork(): this[kCorked]--, the socket uncorked, and once the message is no longer
// corked, the chunks corked writes held sent as one chunk.
func (m *outgoingMod) uncorkJS(c js.FunctionCall) (js.Value, error) {
	r, this := m.r, c.This
	if err := m.bump(this, m.kCorked, -1); err != nil {
		return js.Value{}, err
	}
	sock, err := this.GetKey(m.kSocket)
	if err != nil {
		return js.Value{}, err
	}
	if sock.ToBoolean() {
		if _, err := m.call(oUncork, this, sock, m.k.uncork); err != nil {
			return js.Value{}, err
		}
	}
	corked, err := this.GetKey(m.kCorked)
	if err != nil || corked.ToBoolean() {
		return js.Value{}, err
	}
	buf, err := this.GetKey(m.kChunkedBuffer)
	if err != nil {
		return js.Value{}, err
	}
	if n, err := getStrict(r, buf, m.k.length); err != nil || isNumber(n, 0) {
		return js.Value{}, err
	}
	length, err := this.GetKey(m.kChunkedLength)
	if err != nil {
		return js.Value{}, err
	}
	chunked, err := this.GetProp(m.k.chunkedEncoding)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.assert(oUncorkAssert, this, chunked.ToBoolean()); err != nil {
		return js.Value{}, err
	}
	hex, err := m.hex(length)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := m.callOwn(oUncorkLen, this, m.send, this, hex, m.latin1, m.null); err != nil {
		return js.Value{}, err
	}
	if _, err := m.callOwn(oUncorkCRLF, this, m.send, this, m.crlf, m.null, m.null); err != nil {
		return js.Value{}, err
	}
	var callbacks js.Value
	for i := int64(0); ; i += 3 {
		n, err := m.length(buf)
		if err != nil {
			return js.Value{}, err
		}
		if i >= n {
			break
		}
		chunk, err := buf.GetIndex(i)
		if err != nil {
			return js.Value{}, err
		}
		encoding, err := buf.GetIndex(i + 1)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := m.callOwn(oUncorkChunk, this, m.send, this, chunk, encoding, m.null); err != nil {
			return js.Value{}, err
		}
		cb, err := buf.GetIndex(i + 2)
		if err != nil {
			return js.Value{}, err
		}
		if cb.ToBoolean() {
			if callbacks.Runtime() == nil {
				if callbacks, err = r.NewArray(); err != nil {
					return js.Value{}, err
				}
			}
			if err := callbacks.Push(cb); err != nil {
				return js.Value{}, err
			}
		}
	}
	if callbacks.Runtime() == nil {
		return js.Value{}, m.in(oUncorkLength, this, func() error { return throwRead(r, callbacks, "length") })
	}
	done := m.null
	if n, err := m.length(callbacks); err != nil {
		return js.Value{}, err
	} else if n > 0 {
		if done, err = r.Bind(m.runCallbacks, 1, callbacks); err != nil {
			return js.Value{}, err
		}
	}
	if _, err := m.callOwn(oUncorkEnd, this, m.send, this, m.crlf, m.null, done); err != nil {
		return js.Value{}, err
	}
	if buf, err = this.GetKey(m.kChunkedBuffer); err != nil {
		return js.Value{}, err
	}
	if err := setProp(r, buf, m.k.length, r.Number(0)); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, setKey(r, this, m.kChunkedLength, r.Number(0))
}

// runCallbacksJS is the arrow uncork gives the chunk it sends: each corked write's callback called
// with the write's error.
func (m *outgoingMod) runCallbacksJS(c js.FunctionCall) (js.Value, error) {
	callbacks, e := c.Argument(0), c.Argument(1)
	return js.Value{}, m.r.ForOf(callbacks, func(cb js.Value) error {
		return m.in(oCallbacks, js.Value{}, func() error {
			_, err := callMethod(m.r, cb, js.Value{}, "callback", e)
			return err
		})
	})
}

// hex is n.toString(16).
func (m *outgoingMod) hex(n js.Value) (js.Value, error) {
	if n.IsNumber() {
		if f, _ := n.ToNumber(); f == math.Trunc(f) && math.Abs(f) < 1<<53 {
			return m.r.ToValue(strconv.FormatInt(int64(f), 16))
		}
	}
	return invoke(m.r, n, m.k.toString, m.r.Number(16))
}

// listener is a function bound to state, named name, for a 'socket' listener node makes per call.
func (m *outgoingMod) listener(fn js.Value, name string, state ...js.Value) (js.Value, error) {
	f, err := m.r.Bind(fn, 1, state...)
	if err != nil {
		return js.Value{}, err
	}
	n, err := m.r.ToValue(name)
	if err != nil {
		return js.Value{}, err
	}
	return f, f.DefineDataProperty("name", n, false, false, true)
}

// setTimeoutJS is setTimeout(msecs, callback): callback a 'timeout' listener, and the socket's
// timeout set, once there is a socket.
func (m *outgoingMod) setTimeoutJS(c js.FunctionCall) (js.Value, error) {
	this, msecs, callback := c.This, c.Argument(0), c.Argument(1)
	if callback.ToBoolean() {
		if _, err := m.call(oTimeoutOn, this, this, m.k.on, m.str.timeout, callback); err != nil {
			return js.Value{}, err
		}
	}
	sock, err := m.sym(this, m.kSocket)
	if err != nil {
		return js.Value{}, err
	}
	if sock.ToBoolean() {
		_, err := m.call(oTimeoutSocket, this, sock, m.k.setTimeout, msecs)
		return this, err
	}
	fn, err := m.listener(m.timeoutOnConnect, "socketSetTimeoutOnConnect", this, msecs)
	if err != nil {
		return js.Value{}, err
	}
	_, err = m.call(oTimeoutOnce, this, this, m.k.once, m.str.socket, fn)
	return this, err
}

// timeoutOnConnectJS is socketSetTimeoutOnConnect(socket), bound to its message and msecs.
func (m *outgoingMod) timeoutOnConnectJS(c js.FunctionCall) (js.Value, error) {
	_, err := m.call(oTimeoutLater, c.Argument(0), c.Argument(2), m.k.setTimeout, c.Argument(1))
	return js.Value{}, err
}

// destroyJS is destroy(error): the socket destroyed with error, now or once there is one.
func (m *outgoingMod) destroyJS(c js.FunctionCall) (js.Value, error) {
	r, this, e := m.r, c.This, c.Argument(0)
	d, err := getStrict(r, this, m.k.destroyed)
	if err != nil || d.ToBoolean() {
		return this, err
	}
	if err := this.SetProp(m.k.destroyed, r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	if err := this.SetKeyValue(m.kErrored, e); err != nil {
		return js.Value{}, err
	}
	sock, err := this.GetKey(m.kSocket)
	if err != nil {
		return js.Value{}, err
	}
	if sock.ToBoolean() {
		_, err := m.call(oDestroySocket, this, sock, m.k.destroy, e)
		return this, err
	}
	fn, err := m.listener(m.destroyOnConnect, "socketDestroyOnConnect", this, e)
	if err != nil {
		return js.Value{}, err
	}
	_, err = m.call(oDestroyOnce, this, this, m.k.once, m.str.socket, fn)
	return this, err
}

// destroyOnConnectJS is socketDestroyOnConnect(socket), bound to its message and error.
func (m *outgoingMod) destroyOnConnectJS(c js.FunctionCall) (js.Value, error) {
	_, err := m.call(oDestroyLater, c.Argument(0), c.Argument(2), m.k.destroy, c.Argument(1))
	return js.Value{}, err
}

// sendJS is _send(data, encoding, callback, byteLength): data written, with the header block first
// when it is not sent yet (joined to a string, queued ahead of anything else).
func (m *outgoingMod) sendJS(c js.FunctionCall) (js.Value, error) {
	r, k, this := m.r, &m.k, c.This
	data, encoding, callback, byteLength := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3)
	sent, err := getStrict(r, this, k.headerSent)
	if err != nil {
		return js.Value{}, err
	}
	if !sent.ToBoolean() {
		header, err := this.GetProp(k.header)
		if err != nil {
			return js.Value{}, err
		}
		if !header.IsNull() {
			if data.IsString() && (isString(encoding, "utf8") || isString(encoding, "latin1") || !encoding.ToBoolean()) {
				if data, err = m.add(header, data); err != nil {
					return js.Value{}, err
				}
			} else {
				entry, err := r.NewObjectWith(js.Value{}, []js.PropKey{k.data, k.encoding, k.callback},
					[]js.Value{header, m.latin1, m.null})
				if err != nil {
					return js.Value{}, err
				}
				outputData, err := this.GetProp(k.outputData)
				if err != nil {
					return js.Value{}, err
				}
				if _, err := invoke(r, outputData, k.unshift, entry); err != nil {
					return js.Value{}, err
				}
				hl, err := getStrict(r, header, k.length)
				if err != nil {
					return js.Value{}, err
				}
				if err := m.addProp(this, k.outputSize, hl); err != nil {
					return js.Value{}, err
				}
				if _, err := m.call(oSendPending, this, this, k.onPendingData, hl); err != nil {
					return js.Value{}, err
				}
			}
			if err := this.SetProp(k.headerSent, r.Bool(true)); err != nil {
				return js.Value{}, err
			}
		}
	}
	return m.callOwn(oSendRaw, this, m.writeRaw, this, data, encoding, callback, byteLength)
}

// addProp is o.k += v.
func (m *outgoingMod) addProp(o js.Value, k js.PropKey, v js.Value) error {
	old, err := getStrict(m.r, o, k)
	if err != nil {
		return err
	}
	sum, err := m.add(old, v)
	if err != nil {
		return err
	}
	return o.SetProp(k, sum)
}

// isString is v === s.
func isString(v js.Value, s string) bool { return v.IsString() && v.String() == s }

// writeRawJS is _writeRaw(data, encoding, callback, size): data written to the socket when the
// message is the socket's current one, queued in outputData otherwise.
func (m *outgoingMod) writeRawJS(c js.FunctionCall) (js.Value, error) {
	r, k, this := m.r, &m.k, c.This
	data, encoding, callback := c.Argument(0), c.Argument(1), c.Argument(2)
	conn, err := m.sym(this, m.kSocket)
	if err != nil {
		return js.Value{}, err
	}
	if !conn.IsNullish() {
		d, err := conn.GetProp(k.destroyed)
		if err != nil || d.ToBoolean() {
			return r.Bool(false), err
		}
	}
	if encoding.IsFunction() {
		callback, encoding = encoding, m.null
	}
	if conn.ToBoolean() {
		owner, err := conn.GetProp(k.httpMessage)
		if err != nil {
			return js.Value{}, err
		}
		if owner.StrictEquals(this) {
			w, err := conn.GetProp(k.writable)
			if err != nil {
				return js.Value{}, err
			}
			if w.ToBoolean() {
				outputData, err := this.GetProp(k.outputData)
				if err != nil {
					return js.Value{}, err
				}
				n, err := getStrict(r, outputData, k.length)
				if err != nil {
					return js.Value{}, err
				}
				if n.ToBoolean() {
					if _, err := m.callOwn(oRawFlush, this, m.flushOutput, this, conn); err != nil {
						return js.Value{}, err
					}
				}
				return m.call(oRawWrite, this, conn, k.write, data, encoding, callback)
			}
		}
	}
	entry, err := r.NewObjectWith(js.Value{}, []js.PropKey{k.data, k.encoding, k.callback},
		[]js.Value{data, encoding, callback})
	if err != nil {
		return js.Value{}, err
	}
	outputData, err := this.GetProp(k.outputData)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := invoke(r, outputData, k.push, entry); err != nil {
		return js.Value{}, err
	}
	dl, err := getStrict(r, data, k.length)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.addProp(this, k.outputSize, dl); err != nil {
		return js.Value{}, err
	}
	if _, err := m.call(oRawPending, this, this, k.onPendingData, dl); err != nil {
		return js.Value{}, err
	}
	size, err := this.GetProp(k.outputSize)
	if err != nil {
		return js.Value{}, err
	}
	hwm, err := this.GetKey(m.kHighWaterMark)
	if err != nil {
		return js.Value{}, err
	}
	below, err := lessThan(m.r, size, hwm)
	return r.Bool(below), err
}

// writeJS is write(chunk, encoding, callback).
func (m *outgoingMod) writeJS(c js.FunctionCall) (js.Value, error) {
	this, chunk, encoding, callback := c.This, c.Argument(0), c.Argument(1), c.Argument(2)
	if encoding.IsFunction() {
		callback, encoding = encoding, m.null
	}
	var ret js.Value
	err := m.in(oWrite, this, func() (err error) {
		ret, err = m.writeChunk(this, chunk, encoding, callback, false)
		return err
	})
	if err != nil {
		return js.Value{}, err
	}
	if !ret.ToBoolean() {
		if err := setKey(m.r, this, m.kNeedDrain, m.r.Bool(true)); err != nil {
			return js.Value{}, err
		}
	}
	return ret, nil
}

// writeChunk is node's write_(msg, chunk, encoding, callback, fromEnd): the checks, the header block
// made when there is none yet, then the chunk sent, framed as a chunk when the body is chunked.
func (m *outgoingMod) writeChunk(msg, chunk, encoding, callback js.Value, fromEnd bool) (js.Value, error) {
	r, k := m.r, &m.k
	var none js.Value
	if !callback.IsFunction() {
		callback = m.nop
	}
	if chunk.IsNull() {
		return js.Value{}, m.throw(oWNull, none, m.e.nullValues)
	}
	if !chunk.IsString() && r.TypedArrayName(chunk) != "Uint8Array" {
		return js.Value{}, m.throw(oWType, none, m.e.argType, m.str.chunk, m.str.chunkTypes, chunk)
	}
	if e, err := m.writeError(msg); err != nil || e.Runtime() != nil {
		if err != nil {
			return js.Value{}, err
		}
		d, err := msg.GetProp(k.destroyed)
		if err != nil {
			return js.Value{}, err
		}
		if !d.ToBoolean() {
			err = m.onError(msg, e, callback)
		} else {
			err = m.nextTick(callback, e)
		}
		return r.Bool(false), err
	}
	n, have := 0, false
	length := func() (err error) {
		if !have {
			n, err = m.byteLength(chunk, encoding)
			have = err == nil
		}
		return err
	}
	strict, err := msg.GetProp(k.strictContentLength)
	if err != nil {
		return js.Value{}, err
	}
	if strict.ToBoolean() {
		if err := length(); err != nil {
			return js.Value{}, err
		}
		var check bool
		if err := m.in(oWStrict, none, func() (err error) {
			check, err = m.strictContentLength(msg)
			return err
		}); err != nil {
			return js.Value{}, err
		}
		if check {
			written, err := msg.GetKey(m.kBytesWritten)
			if err != nil {
				return js.Value{}, err
			}
			cl, err := msg.GetProp(k.contentLength)
			if err != nil {
				return js.Value{}, err
			}
			sum, err := m.add(written, r.Number(float64(n)))
			if err != nil {
				return js.Value{}, err
			}
			bad := !sum.StrictEquals(cl)
			if !fromEnd {
				if bad, err = lessThan(m.r, cl, sum); err != nil {
					return js.Value{}, err
				}
			}
			if bad {
				total, err := m.add(r.Number(float64(n)), written)
				if err != nil {
					return js.Value{}, err
				}
				return js.Value{}, m.throw(oWMismatch, none, m.e.lengthMismatch, total, cl)
			}
		}
		written, err := msg.GetKey(m.kBytesWritten)
		if err != nil {
			return js.Value{}, err
		}
		sum, err := m.add(written, r.Number(float64(n)))
		if err != nil {
			return js.Value{}, err
		}
		if err := msg.SetKeyValue(m.kBytesWritten, sum); err != nil {
			return js.Value{}, err
		}
	}
	header, err := msg.GetProp(k.header)
	if err != nil {
		return js.Value{}, err
	}
	if !header.ToBoolean() {
		if fromEnd {
			if err := length(); err != nil {
				return js.Value{}, err
			}
			if err := msg.SetProp(k.contentLength, r.Number(float64(n))); err != nil {
				return js.Value{}, err
			}
		}
		if _, err := m.call(oWImplicit, none, msg, k.implicitHeader); err != nil {
			return js.Value{}, err
		}
	}
	hasBody, err := msg.GetProp(k.hasBody)
	if err != nil {
		return js.Value{}, err
	}
	if !hasBody.ToBoolean() {
		reject, err := msg.GetKey(m.kReject)
		if err != nil {
			return js.Value{}, err
		}
		if reject.ToBoolean() {
			return js.Value{}, m.throw(oWNotAllowed, none, m.e.bodyNotAllowed)
		}
		if err := m.debug("This type of response MUST NOT have a body. Ignoring write() calls."); err != nil {
			return js.Value{}, err
		}
		return r.Bool(true), m.nextTick(callback)
	}
	if !fromEnd {
		sock, err := msg.GetProp(k.socket)
		if err != nil {
			return js.Value{}, err
		}
		if sock.ToBoolean() {
			corked, err := sock.GetProp(k.writableCorked)
			if err != nil {
				return js.Value{}, err
			}
			if !corked.ToBoolean() {
				if _, err := m.call(oWCork, none, sock, k.cork); err != nil {
					return js.Value{}, err
				}
				if err := m.nextTick(m.corkNT, sock); err != nil {
					return js.Value{}, err
				}
			}
		}
	}
	chunked, err := msg.GetProp(k.chunkedEncoding)
	if err != nil {
		return js.Value{}, err
	}
	var ret js.Value
	if chunked.ToBoolean() {
		empty, err := m.emptyChunk(chunk)
		if err != nil {
			return js.Value{}, err
		}
		chunked = r.Bool(!empty)
	}
	if chunked.ToBoolean() {
		if err := length(); err != nil {
			return js.Value{}, err
		}
		corked, err := msg.GetKey(m.kCorked)
		if err != nil {
			return js.Value{}, err
		}
		var sent js.Value
		if corked.ToBoolean() {
			if sent, err = msg.GetProp(k.headerSent); err != nil {
				return js.Value{}, err
			}
		}
		if sent.ToBoolean() {
			buf, err := msg.GetKey(m.kChunkedBuffer)
			if err != nil {
				return js.Value{}, err
			}
			if _, err := invoke(r, buf, k.push, chunk, encoding, callback); err != nil {
				return js.Value{}, err
			}
			if err := m.bump(msg, m.kChunkedLength, float64(n)); err != nil {
				return js.Value{}, err
			}
			cl, err := msg.GetKey(m.kChunkedLength)
			if err != nil {
				return js.Value{}, err
			}
			hwm, err := msg.GetKey(m.kHighWaterMark)
			if err != nil {
				return js.Value{}, err
			}
			below, err := lessThan(m.r, cl, hwm)
			if err != nil {
				return js.Value{}, err
			}
			ret = r.Bool(below)
		} else {
			hex, err := m.hex(r.Number(float64(n)))
			if err != nil {
				return js.Value{}, err
			}
			for _, s := range []struct {
				site osite
				args []js.Value
			}{
				{oWLen, []js.Value{hex, m.latin1, m.null}}, {oWCRLF, []js.Value{m.crlf, m.null, m.null}},
				{oWChunk, []js.Value{chunk, encoding, m.null, r.Number(float64(n))}},
			} {
				if _, err := m.callOwn(s.site, none, m.send, msg, s.args...); err != nil {
					return js.Value{}, err
				}
			}
			if ret, err = m.callOwn(oWEnd, none, m.send, msg, m.crlf, m.null, callback); err != nil {
				return js.Value{}, err
			}
		}
	} else {
		var lenv js.Value
		if have {
			lenv = r.Number(float64(n))
		}
		if ret, err = m.callOwn(oWSend, none, m.send, msg, chunk, encoding, callback, lenv); err != nil {
			return js.Value{}, err
		}
	}
	if m.dbg.On() {
		line, err := m.add(mustKey(r, "write ret = "), ret)
		if err != nil {
			return js.Value{}, err
		}
		if err := m.dbg.Log(line); err != nil {
			return js.Value{}, err
		}
	}
	return ret, nil
}

// writeError is the error write_ gives a write to a finished or destroyed message, at its site.
func (m *outgoingMod) writeError(msg js.Value) (js.Value, error) {
	finished, err := getStrict(m.r, msg, m.k.finished)
	if err != nil {
		return js.Value{}, err
	}
	if finished.ToBoolean() {
		return m.newErr(oWAfterEnd, js.Value{}, m.e.writeAfterEnd)
	}
	d, err := msg.GetProp(m.k.destroyed)
	if err != nil || !d.ToBoolean() {
		return js.Value{}, err
	}
	return m.newErr(oWDestroyed, js.Value{}, m.e.destroyed, m.str.write)
}

// debug is debug(line) for a constant line.
func (m *outgoingMod) debug(line string) error {
	if !m.dbg.On() {
		return nil
	}
	return m.dbg.Log(mustKey(m.r, line))
}

// emptyChunk is chunk.length === 0, for a string or a Uint8Array.
func (m *outgoingMod) emptyChunk(chunk js.Value) (bool, error) {
	if chunk.IsString() {
		n, err := m.r.UTF8Length(chunk)
		return n == 0, err
	}
	n, err := getStrict(m.r, chunk, m.k.length)
	return isNumber(n, 0), err
}

// byteLength is `typeof chunk === 'string' ? Buffer.byteLength(chunk, encoding) : chunk.byteLength`.
func (m *outgoingMod) byteLength(chunk, encoding js.Value) (int, error) {
	if !chunk.IsString() {
		if _, _, n, ok := m.r.ViewInfo(chunk); ok {
			return n, nil
		}
		v, err := getStrict(m.r, chunk, m.k.byteLength)
		if err != nil {
			return 0, err
		}
		f, err := number(v)
		return int(f), err
	}
	n, err := m.r.UTF8Length(chunk)
	if err != nil || n == 0 || !encoding.ToBoolean() || isString(encoding, "utf8") {
		return n, err
	}
	s := chunk.String()
	if isString(encoding, "ascii") {
		return unitLength(s), nil
	}
	enc, err := encoding.ToString()
	if err != nil {
		return 0, err
	}
	return buffer.ByteLength(s, enc), nil
}

// strictContentLength is node's strictContentLength(msg): whether the body must be as long as the
// Content-Length header said.
func (m *outgoingMod) strictContentLength(msg js.Value) (bool, error) {
	k := &m.k
	for _, c := range []struct {
		k    js.PropKey
		want bool
		null bool
	}{
		{k: k.strictContentLength, want: true}, {k: k.contentLength, null: true}, {k: k.hasBody, want: true},
		{k: k.removedContLen}, {k: k.chunkedEncoding},
	} {
		v, err := getStrict(m.r, msg, c.k)
		if err != nil {
			return false, err
		}
		if c.null {
			if v.IsNullish() {
				return false, nil
			}
		} else if v.ToBoolean() != c.want {
			return false, nil
		}
	}
	has, err := m.callOwn(oStrictHas, js.Value{}, m.hasHeader, msg, m.str.transferEncoding)
	return !has.ToBoolean(), err
}

// onError is node's onError(msg, err, callback): emitErrorNt queued, unless msg is destroyed, with the
// socket's async id as the default trigger.
func (m *outgoingMod) onError(msg, e, callback js.Value) error {
	d, err := getStrict(m.r, msg, m.k.destroyed)
	if err != nil || d.ToBoolean() {
		return err
	}
	queue := func() error { return m.nextTick(m.emitErrorNT, msg, e, callback) }
	sock, err := msg.GetProp(m.k.socket)
	if err != nil {
		return err
	}
	if !sock.ToBoolean() {
		return queue()
	}
	id, err := sock.GetKey(m.asyncID)
	if err != nil || id.IsUndefined() {
		if err != nil {
			return err
		}
		return queue()
	}
	f, err := number(id)
	if err != nil {
		return err
	}
	return m.loop.WithDefaultTrigger(f, queue)
}

// emitErrorNTJS is emitErrorNt(msg, err, callback): callback(err), then 'error' on msg unless it is
// destroyed by then.
func (m *outgoingMod) emitErrorNTJS(c js.FunctionCall) (js.Value, error) {
	msg, e, callback := c.Argument(0), c.Argument(1), c.Argument(2)
	if err := m.in(oErrorNTCallback, js.Value{}, func() error {
		_, err := callMethod(m.r, callback, js.Value{}, "callback", e)
		return err
	}); err != nil {
		return js.Value{}, err
	}
	emit, err := getStrict(m.r, msg, m.k.emit)
	if err != nil || !emit.IsFunction() {
		return js.Value{}, err
	}
	d, err := msg.GetProp(m.k.destroyed)
	if err != nil || d.ToBoolean() {
		return js.Value{}, err
	}
	_, err = m.emit(oErrorNTEmit, js.Value{}, msg, m.str.error, e)
	return js.Value{}, err
}

// corkNTJS is connectionCorkNT(conn): conn.uncork().
func (m *outgoingMod) corkNTJS(c js.FunctionCall) (js.Value, error) {
	_, err := m.call(oCorkNT, js.Value{}, c.Argument(0), m.k.uncork)
	return js.Value{}, err
}

// onFinishJS is onFinish(outmsg), bound to the message end() sends: 'finish', unless its socket had
// an error.
func (m *outgoingMod) onFinishJS(c js.FunctionCall) (js.Value, error) {
	outmsg := c.Argument(0)
	if !outmsg.IsNullish() {
		sock, err := outmsg.GetProp(m.k.socket)
		if err != nil {
			return js.Value{}, err
		}
		if !sock.IsNullish() {
			had, err := sock.GetProp(m.k.hadError)
			if err != nil || had.ToBoolean() {
				return js.Value{}, err
			}
		}
	}
	_, err := m.emit(oOnFinish, js.Value{}, outmsg, m.str.finish)
	return js.Value{}, err
}

// endJS is end(chunk, encoding, callback): the last chunk written, the body ended (the last chunk and
// trailers of a chunked one), the socket uncorked, and the message finished.
func (m *outgoingMod) endJS(c js.FunctionCall) (js.Value, error) {
	r, k, this := m.r, &m.k, c.This
	chunk, encoding, callback := c.Argument(0), c.Argument(1), c.Argument(2)
	if chunk.IsFunction() {
		callback, chunk, encoding = chunk, m.null, m.null
	} else if encoding.IsFunction() {
		callback, encoding = encoding, m.null
	}
	finished, err := getStrict(r, this, k.finished)
	if err != nil {
		return js.Value{}, err
	}
	if chunk.ToBoolean() {
		if finished.ToBoolean() {
			e, err := m.newErr(oEndAfterEnd, this, m.e.writeAfterEnd)
			if err != nil {
				return js.Value{}, err
			}
			cb := callback
			if !cb.IsFunction() {
				cb = m.nop
			}
			return this, m.onError(this, e, cb)
		}
		if err := m.corkSocket(oEndCork, this); err != nil {
			return js.Value{}, err
		}
		if err := m.in(oEndWrite, this, func() error {
			_, err := m.writeChunk(this, chunk, encoding, m.null, true)
			return err
		}); err != nil {
			return js.Value{}, err
		}
	} else if finished.ToBoolean() {
		if !callback.IsFunction() {
			return this, nil
		}
		wf, err := this.GetProp(k.writableFinished)
		if err != nil {
			return js.Value{}, err
		}
		if !wf.ToBoolean() {
			_, err := m.call(oEndOn, this, this, k.on, m.str.finish, callback)
			return this, err
		}
		e, err := m.newErr(oEndFinishedNew, this, m.e.alreadyFinished, m.str.end)
		if err != nil {
			return js.Value{}, err
		}
		return this, m.callFn(oEndFinishedCb, this, callback, e)
	} else {
		header, err := this.GetProp(k.header)
		if err != nil {
			return js.Value{}, err
		}
		if !header.ToBoolean() {
			if err := m.corkSocket(oEndCorkHeader, this); err != nil {
				return js.Value{}, err
			}
			if err := this.SetProp(k.contentLength, r.Number(0)); err != nil {
				return js.Value{}, err
			}
			if _, err := m.call(oEndImplicit, this, this, k.implicitHeader); err != nil {
				return js.Value{}, err
			}
		}
	}
	if callback.IsFunction() {
		if _, err := m.call(oEndOnce, this, this, k.once, m.str.finish, callback); err != nil {
			return js.Value{}, err
		}
	}
	var strict bool
	if err := m.in(oEndStrict, this, func() (err error) {
		strict, err = m.strictContentLength(this)
		return err
	}); err != nil {
		return js.Value{}, err
	}
	if strict {
		written, err := this.GetKey(m.kBytesWritten)
		if err != nil {
			return js.Value{}, err
		}
		cl, err := this.GetProp(k.contentLength)
		if err != nil {
			return js.Value{}, err
		}
		if !written.StrictEquals(cl) {
			return js.Value{}, m.throw(oEndMismatch, this, m.e.lengthMismatch, written, cl)
		}
	}
	finish, err := r.Bind(m.onFinish, 0, this)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.endBody(this, chunk, finish); err != nil {
		return js.Value{}, err
	}
	sock, err := this.GetKey(m.kSocket)
	if err != nil {
		return js.Value{}, err
	}
	if sock.ToBoolean() {
		ws, err := getStrict(r, sock, k.writableState)
		if err != nil {
			return js.Value{}, err
		}
		if err := setProp(r, ws, k.corked, r.Number(1)); err != nil {
			return js.Value{}, err
		}
		if _, err := m.call(oEndUncorkSocket, this, sock, k.uncork); err != nil {
			return js.Value{}, err
		}
	}
	if err := this.SetKeyValue(m.kCorked, r.Number(1)); err != nil {
		return js.Value{}, err
	}
	if _, err := m.callOwn(oEndUncork, this, m.uncork, this); err != nil {
		return js.Value{}, err
	}
	if err := this.SetProp(k.finished, r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	if err := m.debug("outgoing message end."); err != nil {
		return js.Value{}, err
	}
	outputData, err := this.GetProp(k.outputData)
	if err != nil {
		return js.Value{}, err
	}
	n, err := getStrict(r, outputData, k.length)
	if err != nil || !isNumber(n, 0) {
		return this, err
	}
	if sock, err = this.GetKey(m.kSocket); err != nil || !sock.ToBoolean() {
		return this, err
	}
	owner, err := sock.GetProp(k.httpMessage)
	if err != nil || !owner.StrictEquals(this) {
		return this, err
	}
	_, err = m.callOwn(oEndFinish, this, m.finish, this)
	return this, err
}

// corkSocket is `if (this[kSocket]) this[kSocket].cork()` at site s.
func (m *outgoingMod) corkSocket(s osite, this js.Value) error {
	sock, err := this.GetKey(m.kSocket)
	if err != nil || !sock.ToBoolean() {
		return err
	}
	_, err = m.call(s, this, sock, m.k.cork)
	return err
}

// endBody is how end() ends the body, finish called once it is written: the last chunk and the
// trailers of a chunked body, an empty write when something is still to go, or finish on the next
// tick.
func (m *outgoingMod) endBody(this, chunk, finish js.Value) error {
	k := &m.k
	hasBody, err := this.GetProp(k.hasBody)
	if err != nil {
		return err
	}
	if hasBody.ToBoolean() {
		chunked, err := this.GetProp(k.chunkedEncoding)
		if err != nil {
			return err
		}
		if chunked.ToBoolean() {
			trailer, err := this.GetProp(k.trailer)
			if err != nil {
				return err
			}
			last, err := m.add(m.str.zeroChunk, trailer)
			if err != nil {
				return err
			}
			if last, err = m.add(last, m.str.crlf); err != nil {
				return err
			}
			_, err = m.callOwn(oEndChunked, this, m.send, this, last, m.latin1, finish)
			return err
		}
	}
	sent, err := this.GetProp(k.headerSent)
	if err != nil {
		return err
	}
	pending := !sent.ToBoolean()
	if !pending {
		n, err := this.GetProp(k.writableLength)
		if err != nil {
			return err
		}
		pending = n.ToBoolean() || chunk.ToBoolean()
	}
	if pending {
		_, err := m.callOwn(oEndSend, this, m.send, this, m.empty, m.latin1, finish)
		return err
	}
	return m.nextTick(finish)
}

// finishJS is _finish(): 'prefinish', once all of the message is on its socket.
func (m *outgoingMod) finishJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	sock, err := m.sym(this, m.kSocket)
	if err != nil {
		return js.Value{}, err
	}
	if err := m.assert(oFinishAssert, this, sock.ToBoolean()); err != nil {
		return js.Value{}, err
	}
	_, err = m.emit(oFinishEmit, this, this, m.str.prefinish)
	return js.Value{}, err
}

// flushJS is _flush(): what the message queued written to its socket, then _finish() for a finished
// message, or 'drain' when a write had returned false.
func (m *outgoingMod) flushJS(c js.FunctionCall) (js.Value, error) {
	r, this := m.r, c.This
	sock, err := m.sym(this, m.kSocket)
	if err != nil || sock.IsNullish() {
		return js.Value{}, err
	}
	w, err := sock.GetProp(m.k.writable)
	if err != nil || !w.ToBoolean() {
		return js.Value{}, err
	}
	ret, err := m.callOwn(oFlushOutput, this, m.flushOutput, this, sock)
	if err != nil {
		return js.Value{}, err
	}
	finished, err := this.GetProp(m.k.finished)
	if err != nil {
		return js.Value{}, err
	}
	if finished.ToBoolean() {
		_, err := m.callOwn(oFlushFinish, this, m.finish, this)
		return js.Value{}, err
	}
	if !ret.ToBoolean() {
		return js.Value{}, nil
	}
	drain, err := this.GetKey(m.kNeedDrain)
	if err != nil || !drain.ToBoolean() {
		return js.Value{}, err
	}
	if err := this.SetKeyValue(m.kNeedDrain, r.Bool(false)); err != nil {
		return js.Value{}, err
	}
	_, err = m.emit(oFlushDrain, this, this, m.str.drain)
	return js.Value{}, err
}

// flushOutputJS is _flushOutput(socket): outputData written to socket, corked, and emptied.
func (m *outgoingMod) flushOutputJS(c js.FunctionCall) (js.Value, error) {
	r, k, this, socket := m.r, &m.k, c.This, c.Argument(0)
	outputData, err := getStrict(r, this, k.outputData)
	if err != nil {
		return js.Value{}, err
	}
	nv, err := getStrict(r, outputData, k.length)
	if err != nil {
		return js.Value{}, err
	}
	n, err := number(nv)
	if err != nil || n <= 0 {
		return js.Value{}, err
	}
	if _, err := m.call(oOutCork, this, socket, k.cork); err != nil {
		return js.Value{}, err
	}
	var ret js.Value
	for i := int64(0); float64(i) < n; i++ {
		item, err := outputData.GetIndex(i)
		if err != nil {
			return js.Value{}, err
		}
		data, err := getStrict(r, item, k.data)
		if err != nil {
			return js.Value{}, err
		}
		encoding, err := item.GetProp(k.encoding)
		if err != nil {
			return js.Value{}, err
		}
		callback, err := item.GetProp(k.callback)
		if err != nil {
			return js.Value{}, err
		}
		if err := setProp(r, item, k.data, m.null); err != nil {
			return js.Value{}, err
		}
		if ret, err = m.call(oOutWrite, this, socket, k.write, data, encoding, callback); err != nil {
			return js.Value{}, err
		}
	}
	if _, err := m.call(oOutUncork, this, socket, k.uncork); err != nil {
		return js.Value{}, err
	}
	empty, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	if err := this.SetProp(k.outputData, empty); err != nil {
		return js.Value{}, err
	}
	size, err := this.GetProp(k.outputSize)
	if err != nil {
		return js.Value{}, err
	}
	f, err := number(size)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := m.call(oOutPending, this, this, k.onPendingData, r.Number(-f)); err != nil {
		return js.Value{}, err
	}
	return ret, this.SetProp(k.outputSize, r.Number(0))
}

// flushHeadersJS is flushHeaders(): the header block made if need be, and sent.
func (m *outgoingMod) flushHeadersJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	header, err := getStrict(m.r, this, m.k.header)
	if err != nil {
		return js.Value{}, err
	}
	if !header.ToBoolean() {
		if _, err := m.call(oFlushHeadersImplicit, this, this, m.k.implicitHeader); err != nil {
			return js.Value{}, err
		}
	}
	_, err = m.callOwn(oFlushHeadersSend, this, m.send, this, m.empty)
	return js.Value{}, err
}

// pipeJS is pipe(): 'error', ERR_STREAM_CANNOT_PIPE, since a message is written, not read.
func (m *outgoingMod) pipeJS(c js.FunctionCall) (js.Value, error) {
	e, err := m.newErr(oPipeNew, c.This, m.e.cannotPipe)
	if err != nil {
		return js.Value{}, err
	}
	_, err = m.emit(oPipeEmit, c.This, c.This, m.str.error, e)
	return js.Value{}, err
}

// rejectionJS is [EE.captureRejectionSymbol](err, event): this.destroy(err).
func (m *outgoingMod) rejectionJS(c js.FunctionCall) (js.Value, error) {
	_, err := m.call(oRejection, c.This, c.This, m.k.destroy, c.Argument(0))
	return js.Value{}, err
}
