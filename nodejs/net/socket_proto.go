package net

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// Socket.prototype's methods and accessors (node's lib/net.js, in its order).

func (m *socketMod) unrefTimerJS(c js.FunctionCall) (js.Value, error) {
	for s := c.This; !s.IsNull(); {
		t, err := s.GetKey(m.kTimeout)
		if err != nil {
			return js.Value{}, err
		}
		if t.ToBoolean() {
			if t, err = s.GetKey(m.kTimeout); err != nil {
				return js.Value{}, err
			}
			if _, err := invoke(t, m.k.refresh); err != nil {
				return js.Value{}, err
			}
		}
		var err2 error
		if s, err2 = s.GetProp(m.k.parent); err2 != nil {
			return js.Value{}, err2
		}
	}
	return js.Value{}, nil
}

// finalJS is node's _final(cb): shut the write side once connected; cb when it is done.
func (m *socketMod) finalJS(c js.FunctionCall) (js.Value, error) {
	r, this, cb := m.r, c.This, c.Argument(0)
	connecting, err := m.truthy(this, m.k.connecting)
	if err != nil {
		return js.Value{}, err
	}
	if connecting {
		if err := m.debug(m.str("_final: not yet connected")); err != nil {
			return js.Value{}, err
		}
		vars, err := r.NewArray(this, cb)
		if err != nil {
			return js.Value{}, err
		}
		fn, err := m.finalOnConnect.New(vars)
		if err != nil {
			return js.Value{}, err
		}
		return invoke(this, m.k.once, m.str("connect"), fn)
	}
	h, err := m.handle(this)
	if err != nil {
		return js.Value{}, err
	}
	if !h.ToBoolean() {
		return cb.Call(js.Value{})
	}
	if err := m.debug(m.str("_final: not ended, call shutdown()")); err != nil {
		return js.Value{}, err
	}
	req, err := r.New(m.shutdownWrap)
	if err != nil {
		return js.Value{}, err
	}
	if err := req.SetProp(m.k.oncomplete, m.afterShutdown); err != nil {
		return js.Value{}, err
	}
	if h, err = m.handle(this); err != nil {
		return js.Value{}, err
	}
	if err := req.SetProp(m.k.handle, h); err != nil {
		return js.Value{}, err
	}
	if err := req.SetProp(m.k.callback, cb); err != nil {
		return js.Value{}, err
	}
	if h, err = m.handle(this); err != nil {
		return js.Value{}, err
	}
	code, err := invoke(h, m.k.shutdown, req)
	if err != nil {
		return js.Value{}, err
	}
	n, _ := code.ToNumber()
	if code.IsNumber() && (n == 1 || n == m.uvENOTCONN) {
		return cb.Call(js.Value{})
	}
	if !code.IsNumber() || n != 0 {
		e, err := m.errno(code, "shutdown")
		if err != nil {
			return js.Value{}, err
		}
		return cb.Call(js.Value{}, e)
	}
	return js.Value{}, nil
}

func (m *socketMod) finalOnConnectJS(c js.FunctionCall) (js.Value, error) {
	self, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	cb, err := c.Data.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	return m.final.Invoke(self, cb)
}

func (m *socketMod) onTimeoutJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	h, err := m.handle(this)
	if err != nil {
		return js.Value{}, err
	}
	last, err := this.GetKey(m.kLastWriteQueueSize)
	if err != nil {
		return js.Value{}, err
	}
	if n, _ := last.ToNumber(); last.IsNumber() && n > 0 && h.ToBoolean() {
		size, err := h.GetProp(m.k.writeQueueSize)
		if err != nil {
			return js.Value{}, err
		}
		if !last.StrictEquals(size) {
			if err := this.SetKeyValue(m.kLastWriteQueueSize, size); err != nil {
				return js.Value{}, err
			}
			_, err := m.unrefTimer.Invoke(this)
			return js.Value{}, err
		}
	}
	if err := m.debug(m.str("_onTimeout")); err != nil {
		return js.Value{}, err
	}
	_, err = invoke(this, m.k.emit, m.str("timeout"))
	return js.Value{}, err
}

func (m *socketMod) setNoDelayJS(c js.FunctionCall) (js.Value, error) {
	this, enable := c.This, true
	if v := c.Argument(0); !v.IsUndefined() {
		enable = v.ToBoolean()
	}
	h, err := m.handle(this)
	if err != nil {
		return js.Value{}, err
	}
	if !h.ToBoolean() {
		return this, this.SetKeyValue(m.kSetNoDelay, m.r.Bool(enable))
	}
	has, err := m.truthy(h, m.k.setNoDelay)
	if err != nil {
		return js.Value{}, err
	}
	if has {
		cur, err := this.GetKey(m.kSetNoDelay)
		if err != nil {
			return js.Value{}, err
		}
		if !cur.StrictEquals(m.r.Bool(enable)) {
			if err := this.SetKeyValue(m.kSetNoDelay, m.r.Bool(enable)); err != nil {
				return js.Value{}, err
			}
			if h, err = m.handle(this); err != nil {
				return js.Value{}, err
			}
			if _, err := invoke(h, m.k.setNoDelay, m.r.Bool(enable)); err != nil {
				return js.Value{}, err
			}
		}
	}
	return this, nil
}

func (m *socketMod) setKeepAliveJS(c js.FunctionCall) (js.Value, error) {
	r, this := m.r, c.This
	enable := c.Argument(0).ToBoolean()
	ms, err := c.Argument(1).ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	delay := r.Number(float64(toInt32(ms / 1000)))
	h, err := m.handle(this)
	if err != nil {
		return js.Value{}, err
	}
	if !h.ToBoolean() {
		if err := this.SetKeyValue(m.kSetKeepAlive, r.Bool(enable)); err != nil {
			return js.Value{}, err
		}
		return this, this.SetKeyValue(m.kSetKeepAliveInitialDelay, delay)
	}
	if has, err := m.truthy(h, m.k.setKeepAlive); err != nil || !has {
		return this, err
	}
	cur, err := this.GetKey(m.kSetKeepAlive)
	if err != nil {
		return js.Value{}, err
	}
	change := !cur.StrictEquals(r.Bool(enable))
	if !change && enable {
		d, err := this.GetKey(m.kSetKeepAliveInitialDelay)
		if err != nil {
			return js.Value{}, err
		}
		change = !d.StrictEquals(delay)
	}
	if !change {
		return this, nil
	}
	if err := this.SetKeyValue(m.kSetKeepAlive, r.Bool(enable)); err != nil {
		return js.Value{}, err
	}
	if err := this.SetKeyValue(m.kSetKeepAliveInitialDelay, delay); err != nil {
		return js.Value{}, err
	}
	if h, err = m.handle(this); err != nil {
		return js.Value{}, err
	}
	if _, err := invoke(h, m.k.setKeepAlive, r.Bool(enable), delay); err != nil {
		return js.Value{}, err
	}
	return this, nil
}

func (m *socketMod) addressJS(c js.FunctionCall) (js.Value, error) {
	return m.getsockname.Invoke(c.This)
}

func (m *socketMod) connectingGet(c js.FunctionCall) (js.Value, error) {
	return c.This.GetProp(m.k.connecting)
}

func (m *socketMod) pendingGet(c js.FunctionCall) (js.Value, error) {
	h, err := m.handle(c.This)
	if err != nil {
		return js.Value{}, err
	}
	if !h.ToBoolean() {
		return m.r.Bool(true), nil
	}
	return c.This.GetProp(m.k.connecting)
}

func (m *socketMod) readyStateGet(c js.FunctionCall) (js.Value, error) {
	this := c.This
	connecting, err := m.truthy(this, m.k.connecting)
	if err != nil {
		return js.Value{}, err
	}
	if connecting {
		return m.str("opening"), nil
	}
	readable, err := m.truthy(this, m.k.readable)
	if err != nil {
		return js.Value{}, err
	}
	writable, err := m.truthy(this, m.k.writable)
	if err != nil {
		return js.Value{}, err
	}
	switch {
	case readable && writable:
		return m.str("open"), nil
	case readable:
		return m.str("readOnly"), nil
	}
	if writable, err = m.truthy(this, m.k.writable); err != nil {
		return js.Value{}, err
	}
	if !readable && writable {
		return m.str("writeOnly"), nil
	}
	return m.str("closed"), nil
}

func (m *socketMod) bufferSizeGet(c js.FunctionCall) (js.Value, error) {
	h, err := m.handle(c.This)
	if err != nil || !h.ToBoolean() {
		return js.Value{}, err
	}
	return c.This.GetProp(m.k.writableLength)
}

func (m *socketMod) updateTimerGet(c js.FunctionCall) (js.Value, error) {
	return c.This.GetProp(m.unrefTimer.K)
}

// tryReadStart is node's tryReadStart(socket).
func (m *socketMod) tryReadStart(socket js.Value) error {
	if err := m.debug(m.str("Socket._handle.readStart")); err != nil {
		return err
	}
	h, err := m.handle(socket)
	if err != nil {
		return err
	}
	if err := h.SetProp(m.k.reading, m.r.Bool(true)); err != nil {
		return err
	}
	if h, err = m.handle(socket); err != nil {
		return err
	}
	code, err := invoke(h, m.k.readStart)
	if err != nil || !code.ToBoolean() {
		return err
	}
	e, err := m.errno(code, "read")
	if err != nil {
		return err
	}
	_, err = invoke(socket, m.k.destroy, e)
	return err
}

// readUnderJS is node's _read(n): start the handle reading, once connected.
func (m *socketMod) readUnderJS(c js.FunctionCall) (js.Value, error) {
	r, this, n := m.r, c.This, c.Argument(0)
	if m.dbg.On() {
		connecting, err := m.truthy(this, m.k.connecting)
		if err != nil {
			return js.Value{}, err
		}
		h, err := m.handle(this)
		if err != nil {
			return js.Value{}, err
		}
		if err := m.dbg.Log(m.str("_read - n"), n, m.str("isConnecting?"), r.Bool(connecting),
			m.str("hasHandle?"), r.Bool(h.ToBoolean())); err != nil {
			return js.Value{}, err
		}
	}
	connecting, err := m.truthy(this, m.k.connecting)
	if err != nil {
		return js.Value{}, err
	}
	h, err := m.handle(this)
	if err != nil {
		return js.Value{}, err
	}
	if connecting || !h.ToBoolean() {
		if err := m.debug(m.str("_read wait for connection")); err != nil {
			return js.Value{}, err
		}
		vars, err := r.NewArray(this, n)
		if err != nil {
			return js.Value{}, err
		}
		fn, err := m.readOnConnect.New(vars)
		if err != nil {
			return js.Value{}, err
		}
		_, err = invoke(this, m.k.once, m.str("connect"), fn)
		return js.Value{}, err
	}
	if h, err = m.handle(this); err != nil {
		return js.Value{}, err
	}
	if reading, err := m.truthy(h, m.k.reading); err != nil || reading {
		return js.Value{}, err
	}
	return js.Value{}, m.tryReadStart(this)
}

func (m *socketMod) readOnConnectJS(c js.FunctionCall) (js.Value, error) {
	self, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	n, err := c.Data.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	return invoke(self, m.k.uRead, n)
}

func (m *socketMod) endJS(c js.FunctionCall) (js.Value, error) {
	end, err := m.duplexProto.GetProp(m.k.end)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := end.Call(c.This, c.Argument(0), c.Argument(1), c.Argument(2)); err != nil {
		return js.Value{}, err
	}
	return c.This, nil
}

func (m *socketMod) resetAndDestroyJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	h, err := m.handle(this)
	if err != nil {
		return js.Value{}, err
	}
	if !h.ToBoolean() {
		e, err := m.r.New(m.errSocketClosed)
		if err != nil {
			return js.Value{}, err
		}
		_, err = invoke(this, m.k.destroy, e)
		return this, err
	}
	if h, err = m.handle(this); err != nil {
		return js.Value{}, err
	}
	if ok, err := instanceOf(h, m.tcpProto); err != nil {
		return js.Value{}, err
	} else if !ok {
		return js.Value{}, m.throw(m.errInvalidHandleType)
	}
	connecting, err := m.truthy(this, m.k.connecting)
	if err != nil {
		return js.Value{}, err
	}
	if !connecting {
		_, err := m.reset.Invoke(this)
		return this, err
	}
	if err := m.debug(m.str("reset wait for connection")); err != nil {
		return js.Value{}, err
	}
	fn, err := m.resetOnConnect.New(this)
	if err != nil {
		return js.Value{}, err
	}
	_, err = invoke(this, m.k.once, m.str("connect"), fn)
	return this, err
}

func (m *socketMod) resetOnConnectJS(c js.FunctionCall) (js.Value, error) {
	return m.reset.Invoke(c.Data)
}

// readingIdle is this[kBuffer] && !this.connecting && this._handle && !this._handle.reading: a
// socket reading into the caller's buffer whose handle is not reading.
func (m *socketMod) readingIdle(this js.Value) (bool, error) {
	if buf, err := m.truthyKey(this, m.sbc.KBuffer); err != nil || !buf {
		return false, err
	}
	if connecting, err := m.truthy(this, m.k.connecting); err != nil || connecting {
		return false, err
	}
	h, err := m.handle(this)
	if err != nil || !h.ToBoolean() {
		return false, err
	}
	if h, err = m.handle(this); err != nil {
		return false, err
	}
	reading, err := m.truthy(h, m.k.reading)
	return !reading, err
}

func (m *socketMod) pauseJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	stop := false
	if buf, err := m.truthyKey(this, m.sbc.KBuffer); err != nil {
		return js.Value{}, err
	} else if buf {
		connecting, err := m.truthy(this, m.k.connecting)
		if err != nil {
			return js.Value{}, err
		}
		if !connecting {
			h, err := m.handle(this)
			if err != nil {
				return js.Value{}, err
			}
			if !h.IsNullish() {
				if stop, err = m.truthy(h, m.k.reading); err != nil {
					return js.Value{}, err
				}
			}
		}
	}
	if stop {
		h, err := m.handle(this)
		if err != nil {
			return js.Value{}, err
		}
		if err := h.SetProp(m.k.reading, m.fls); err != nil {
			return js.Value{}, err
		}
		destroyed, err := m.truthy(this, m.k.destroyed)
		if err != nil {
			return js.Value{}, err
		}
		if !destroyed {
			if h, err = m.handle(this); err != nil {
				return js.Value{}, err
			}
			code, err := invoke(h, m.k.readStop)
			if err != nil {
				return js.Value{}, err
			}
			if code.ToBoolean() {
				e, err := m.errno(code, "read")
				if err != nil {
					return js.Value{}, err
				}
				if _, err := invoke(this, m.k.destroy, e); err != nil {
					return js.Value{}, err
				}
			}
		}
	}
	pause, err := m.duplexProto.GetProp(m.k.pause)
	if err != nil {
		return js.Value{}, err
	}
	return pause.Call(this)
}

func (m *socketMod) resumeJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	if idle, err := m.readingIdle(this); err != nil {
		return js.Value{}, err
	} else if idle {
		if err := m.tryReadStart(this); err != nil {
			return js.Value{}, err
		}
	}
	resume, err := m.duplexProto.GetProp(m.k.resume)
	if err != nil {
		return js.Value{}, err
	}
	return resume.Call(this)
}

func (m *socketMod) readJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	if idle, err := m.readingIdle(this); err != nil {
		return js.Value{}, err
	} else if idle {
		if err := m.tryReadStart(this); err != nil {
			return js.Value{}, err
		}
	}
	read, err := m.duplexProto.GetProp(m.k.read)
	if err != nil {
		return js.Value{}, err
	}
	return read.Call(this, c.Argument(0))
}

func (m *socketMod) destroySoonJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	if writable, err := m.truthy(this, m.k.writable); err != nil {
		return js.Value{}, err
	} else if writable {
		if _, err := invoke(this, m.k.end); err != nil {
			return js.Value{}, err
		}
	}
	finished, err := m.truthy(this, m.k.writableFinished)
	if err != nil {
		return js.Value{}, err
	}
	if finished {
		_, err := invoke(this, m.k.destroy)
		return js.Value{}, err
	}
	destroy, err := this.GetProp(m.k.destroy)
	if err != nil {
		return js.Value{}, err
	}
	_, err = invoke(this, m.k.once, m.str("finish"), destroy)
	return js.Value{}, err
}

// destroyJS is node's _destroy(exception, cb): stop the timers, close the handle (the 'close' event
// comes when it has closed), and tell the server one connection fewer.
func (m *socketMod) destroyJS(c js.FunctionCall) (js.Value, error) {
	r, this, exception, cb := m.r, c.This, c.Argument(0), c.Argument(1)
	if err := m.debug(m.str("destroy")); err != nil {
		return js.Value{}, err
	}
	if err := this.SetProp(m.k.connecting, m.fls); err != nil {
		return js.Value{}, err
	}
	for s := this; !s.IsNull(); {
		t, err := s.GetKey(m.kTimeout)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := m.clearTimeout.Call(js.Value{}, t); err != nil {
			return js.Value{}, err
		}
		if s, err = s.GetProp(m.k.parent); err != nil {
			return js.Value{}, err
		}
	}
	if err := m.debug(m.str("close")); err != nil {
		return js.Value{}, err
	}
	h, err := m.handle(this)
	if err != nil {
		return js.Value{}, err
	}
	if h.ToBoolean() {
		if m.dbg.On() {
			stderr, err := m.process.GetProp(m.k.stderr)
			if err != nil {
				return js.Value{}, err
			}
			if !this.StrictEquals(stderr) {
				if err := m.dbg.Log(m.str("close handle")); err != nil {
					return js.Value{}, err
				}
			}
		}
		isException := exception.ToBoolean()
		for _, b := range []struct {
			sym js.Value
			k   js.PropKey
		}{{m.kBytesRead, m.k.bytesRead}, {m.kBytesWritten, m.k.bytesWritten}} {
			if h, err = m.handle(this); err != nil {
				return js.Value{}, err
			}
			n, err := h.GetProp(b.k)
			if err != nil {
				return js.Value{}, err
			}
			if err := this.SetKeyValue(b.sym, n); err != nil {
				return js.Value{}, err
			}
		}
		resetting, err := m.truthy(this, m.k.resetAndClosing)
		if err != nil {
			return js.Value{}, err
		}
		closeAfter := false
		switch {
		case resetting:
			if err := this.SetProp(m.k.resetAndClosing, m.fls); err != nil {
				return js.Value{}, err
			}
			vars, err := r.NewArray(this, r.Bool(isException))
			if err != nil {
				return js.Value{}, err
			}
			done, err := m.resetClosed.New(vars)
			if err != nil {
				return js.Value{}, err
			}
			if h, err = m.handle(this); err != nil {
				return js.Value{}, err
			}
			code, err := invoke(h, m.k.reset, done)
			if err != nil {
				return js.Value{}, err
			}
			if code.ToBoolean() {
				e, err := m.errno(code, "reset")
				if err != nil {
					return js.Value{}, err
				}
				if _, err := invoke(this, m.k.emit, m.str("error"), e); err != nil {
					return js.Value{}, err
				}
			}
		default:
			if closeAfter, err = m.truthy(this, m.k.closeAfterHandlingError); err != nil {
				return js.Value{}, err
			}
			if closeAfter {
				vars, err := r.NewArray(this, r.Bool(isException))
				if err != nil {
					return js.Value{}, err
				}
				later, err := m.closeLater.New(vars)
				if err != nil {
					return js.Value{}, err
				}
				if _, err := m.queueMicrotask.Call(js.Value{}, later); err != nil {
					return js.Value{}, err
				}
			} else if err := m.closeHandle(this, isException, false); err != nil {
				return js.Value{}, err
			}
		}
		if closeAfter, err = m.truthy(this, m.k.closeAfterHandlingError); err != nil {
			return js.Value{}, err
		}
		if !closeAfter {
			if err := m.dropHandle(this); err != nil {
				return js.Value{}, err
			}
		}
		if _, err := cb.Call(js.Value{}, exception); err != nil {
			return js.Value{}, err
		}
	} else {
		if _, err := cb.Call(js.Value{}, exception); err != nil {
			return js.Value{}, err
		}
		if err := m.loop.QueueTick(m.emitCloseNT, this); err != nil {
			return js.Value{}, err
		}
	}
	server, err := this.GetProp(m.k.uServer)
	if err != nil || !server.ToBoolean() {
		return js.Value{}, err
	}
	if err := m.debug(m.str("has server")); err != nil {
		return js.Value{}, err
	}
	if server, err = this.GetProp(m.k.uServer); err != nil {
		return js.Value{}, err
	}
	n, err := server.GetProp(m.k.connections)
	if err != nil {
		return js.Value{}, err
	}
	less, err := goutil.Sub(r, n, r.Number(1))
	if err != nil {
		return js.Value{}, err
	}
	if err := server.SetProp(m.k.connections, less); err != nil {
		return js.Value{}, err
	}
	if server, err = this.GetProp(m.k.uServer); err != nil {
		return js.Value{}, err
	}
	if drained, err := m.truthy(server, m.k.emitCloseIfDrained); err != nil || !drained {
		return js.Value{}, err
	}
	if server, err = this.GetProp(m.k.uServer); err != nil {
		return js.Value{}, err
	}
	_, err = invoke(server, m.k.emitCloseIfDrained)
	return js.Value{}, err
}

func (m *socketMod) resetClosedJS(c js.FunctionCall) (js.Value, error) {
	if err := m.debug(m.str("emit close")); err != nil {
		return js.Value{}, err
	}
	self, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	isException, err := c.Data.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	_, err = invoke(self, m.k.emit, m.str("close"), isException)
	return js.Value{}, err
}

func (m *socketMod) closeLaterJS(c js.FunctionCall) (js.Value, error) {
	self, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	isException, err := c.Data.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, m.closeHandle(self, isException.ToBoolean(), true)
}

func (m *socketMod) resetJS(c js.FunctionCall) (js.Value, error) {
	if err := m.debug(m.str("reset connection")); err != nil {
		return js.Value{}, err
	}
	if err := c.This.SetProp(m.k.resetAndClosing, m.r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	return invoke(c.This, m.k.destroy)
}

func (m *socketMod) getpeernameJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	h, err := m.handle(this)
	if err != nil {
		return js.Value{}, err
	}
	cached := !h.ToBoolean()
	if !cached {
		if h, err = m.handle(this); err != nil {
			return js.Value{}, err
		}
		has, err := m.truthy(h, m.k.getpeername)
		if err != nil {
			return js.Value{}, err
		}
		if cached = !has; !cached {
			if cached, err = m.truthy(this, m.k.connecting); err != nil {
				return js.Value{}, err
			}
		}
	}
	if cached {
		peer, err := this.GetProp(m.k.peername)
		if err != nil || peer.ToBoolean() {
			return peer, err
		}
		return m.r.NewObject()
	}
	if peer, err := this.GetProp(m.k.peername); err != nil {
		return js.Value{}, err
	} else if !peer.ToBoolean() {
		out, err := m.r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if h, err = m.handle(this); err != nil {
			return js.Value{}, err
		}
		code, err := invoke(h, m.k.getpeername, out)
		if err != nil {
			return js.Value{}, err
		}
		if code.ToBoolean() {
			return out, nil
		}
		if err := this.SetProp(m.k.peername, out); err != nil {
			return js.Value{}, err
		}
	}
	return this.GetProp(m.k.peername)
}

func (m *socketMod) bytesReadGet(c js.FunctionCall) (js.Value, error) {
	h, err := m.handle(c.This)
	if err != nil {
		return js.Value{}, err
	}
	if h.ToBoolean() {
		if h, err = m.handle(c.This); err != nil {
			return js.Value{}, err
		}
		return h.GetProp(m.k.bytesRead)
	}
	return c.This.GetKey(m.kBytesRead)
}

// peerGet is the getter of this._getpeername()[k].
func (m *socketMod) peerGet(k js.PropKey) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		peer, err := m.getpeername.Invoke(c.This)
		if err != nil {
			return js.Value{}, err
		}
		return peer.GetProp(k)
	}
}

func (m *socketMod) getsocknameJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	h, err := m.handle(this)
	if err != nil {
		return js.Value{}, err
	}
	if h.ToBoolean() {
		if h, err = m.handle(this); err != nil {
			return js.Value{}, err
		}
		has, err := m.truthy(h, m.k.getsockname)
		if err != nil {
			return js.Value{}, err
		}
		if !has {
			return m.r.NewObject()
		}
	} else {
		return m.r.NewObject()
	}
	if sock, err := this.GetProp(m.k.sockname); err != nil {
		return js.Value{}, err
	} else if !sock.ToBoolean() {
		out, err := m.r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if err := this.SetProp(m.k.sockname, out); err != nil {
			return js.Value{}, err
		}
		if h, err = m.handle(this); err != nil {
			return js.Value{}, err
		}
		if sock, err = this.GetProp(m.k.sockname); err != nil {
			return js.Value{}, err
		}
		if _, err := invoke(h, m.k.getsockname, sock); err != nil {
			return js.Value{}, err
		}
	}
	return this.GetProp(m.k.sockname)
}

// sockGet is the getter of this._getsockname()[k].
func (m *socketMod) sockGet(k js.PropKey) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		sock, err := m.getsockname.Invoke(c.This)
		if err != nil {
			return js.Value{}, err
		}
		return sock.GetProp(k)
	}
}

func (m *socketMod) afterAsyncWriteJS(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, c.This.SetKeyValue(m.kLastWriteQueueSize, m.r.Number(0))
}

// writeGenericJS is node's _writeGeneric(writev, data, encoding, cb): once connected, the write
// goes to the handle through internal/stream_base_commons.
func (m *socketMod) writeGenericJS(c js.FunctionCall) (js.Value, error) {
	r, this := m.r, c.This
	writev, data, encoding, cb := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3)
	connecting, err := m.truthy(this, m.k.connecting)
	if err != nil {
		return js.Value{}, err
	}
	if connecting {
		if err := this.SetProp(m.k.pendingData, data); err != nil {
			return js.Value{}, err
		}
		if err := this.SetProp(m.k.pendingEncoding, encoding); err != nil {
			return js.Value{}, err
		}
		onClose, err := m.writeOnClose.New(cb)
		if err != nil {
			return js.Value{}, err
		}
		vars, err := r.NewArray(writev, data, encoding, cb, onClose)
		if err != nil {
			return js.Value{}, err
		}
		connect, err := m.writeOnConnect.New(vars)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := invoke(this, m.k.once, m.str("connect"), connect); err != nil {
			return js.Value{}, err
		}
		_, err = invoke(this, m.k.once, m.str("close"), onClose)
		return js.Value{}, err
	}
	if err := this.SetProp(m.k.pendingData, m.null); err != nil {
		return js.Value{}, err
	}
	if err := this.SetProp(m.k.pendingEncoding, m.str("")); err != nil {
		return js.Value{}, err
	}
	h, err := m.handle(this)
	if err != nil {
		return js.Value{}, err
	}
	if !h.ToBoolean() {
		e, err := r.New(m.errSocketClosed)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := cb.Call(js.Value{}, e); err != nil {
			return js.Value{}, err
		}
		return m.fls, nil
	}
	if _, err := m.unrefTimer.Invoke(this); err != nil {
		return js.Value{}, err
	}
	var w struct {
		Async bool
		Bytes int32
	}
	if writev.ToBoolean() {
		x, err := m.sbc.WritevGeneric(this, data, cb)
		if err != nil {
			return js.Value{}, err
		}
		w.Async, w.Bytes = x.Async, x.Bytes
	} else {
		x, err := m.sbc.WriteGeneric(this, data, encoding, cb)
		if err != nil {
			return js.Value{}, err
		}
		w.Async, w.Bytes = x.Async, x.Bytes
	}
	if w.Async {
		return js.Value{}, this.SetKeyValue(m.kLastWriteQueueSize, r.Number(float64(w.Bytes)))
	}
	return js.Value{}, nil
}

func (m *socketMod) writeOnConnectJS(c js.FunctionCall) (js.Value, error) {
	this, vars := c.This, c.Data
	var v [5]js.Value
	for i := range v {
		x, err := vars.GetIndex(int64(i))
		if err != nil {
			return js.Value{}, err
		}
		v[i] = x
	}
	if _, err := invoke(this, m.k.off, m.str("close"), v[4]); err != nil {
		return js.Value{}, err
	}
	_, err := m.writeGeneric.Invoke(this, v[0], v[1], v[2], v[3])
	return js.Value{}, err
}

func (m *socketMod) writeOnCloseJS(c js.FunctionCall) (js.Value, error) {
	e, err := m.r.New(m.errClosedBeforeConn)
	if err != nil {
		return js.Value{}, err
	}
	_, err = c.Data.Call(js.Value{}, e)
	return js.Value{}, err
}

func (m *socketMod) writevJS(c js.FunctionCall) (js.Value, error) {
	_, err := m.writeGeneric.Invoke(c.This, m.r.Bool(true), c.Argument(0), m.str(""), c.Argument(1))
	return js.Value{}, err
}

func (m *socketMod) writeJS(c js.FunctionCall) (js.Value, error) {
	_, err := m.writeGeneric.Invoke(c.This, m.fls, c.Argument(0), c.Argument(1), c.Argument(2))
	return js.Value{}, err
}

func (m *socketMod) bytesDispatchedGet(c js.FunctionCall) (js.Value, error) {
	h, err := m.handle(c.This)
	if err != nil {
		return js.Value{}, err
	}
	if h.ToBoolean() {
		if h, err = m.handle(c.This); err != nil {
			return js.Value{}, err
		}
		return h.GetProp(m.k.bytesWritten)
	}
	return c.This.GetKey(m.kBytesWritten)
}

// bytesWrittenGet is node's bytesWritten: the bytes dispatched, and those still buffered or
// waiting for the connection.
func (m *socketMod) bytesWrittenGet(c js.FunctionCall) (js.Value, error) {
	r, this := m.r, c.This
	bytes, err := this.GetProp(m.k.bytesDispatched)
	if err != nil {
		return js.Value{}, err
	}
	data, err := this.GetProp(m.k.pendingData)
	if err != nil {
		return js.Value{}, err
	}
	encoding, err := this.GetProp(m.k.pendingEncoding)
	if err != nil {
		return js.Value{}, err
	}
	buffered, err := this.GetProp(m.k.writableBuffer)
	if err != nil {
		return js.Value{}, err
	}
	if !buffered.ToBoolean() {
		return js.Value{}, nil
	}
	add := func(n js.Value) error {
		var err error
		bytes, err = goutil.Add(r, bytes, n)
		return err
	}
	// chunkLength is chunk.length for a Buffer, else Buffer.byteLength(chunk, encoding).
	chunkLength := func(chunk, encoding js.Value, isBuffer bool) (js.Value, error) {
		if isBuffer {
			return chunk.GetProp(m.k.length)
		}
		return m.byteLength.Call(js.Value{}, chunk, encoding)
	}
	n, err := buffered.Length()
	if err != nil {
		return js.Value{}, err
	}
	for i := int64(0); i < n; i++ {
		el, err := buffered.GetIndex(i)
		if err != nil {
			return js.Value{}, err
		}
		chunk, err := el.GetProp(m.k.chunk)
		if err != nil {
			return js.Value{}, err
		}
		isBuffer, err := instanceOf(chunk, m.bufferProto)
		if err != nil {
			return js.Value{}, err
		}
		var enc js.Value
		if !isBuffer {
			if chunk, err = el.GetProp(m.k.chunk); err != nil {
				return js.Value{}, err
			}
			if enc, err = el.GetProp(m.k.encoding); err != nil {
				return js.Value{}, err
			}
		} else if chunk, err = el.GetProp(m.k.chunk); err != nil {
			return js.Value{}, err
		}
		l, err := chunkLength(chunk, enc, isBuffer)
		if err != nil {
			return js.Value{}, err
		}
		if err := add(l); err != nil {
			return js.Value{}, err
		}
	}
	switch {
	case data.IsArray():
		n, err := data.Length()
		if err != nil {
			return js.Value{}, err
		}
		for i := int64(0); i < n; i++ {
			chunk, err := data.GetIndex(i)
			if err != nil {
				return js.Value{}, err
			}
			whole, err := m.truthy(data, m.k.allBuffers)
			if err != nil {
				return js.Value{}, err
			}
			if !whole {
				if whole, err = instanceOf(chunk, m.bufferProto); err != nil {
					return js.Value{}, err
				}
			}
			var l js.Value
			if whole {
				l, err = chunk.GetProp(m.k.length)
			} else {
				var inner, enc js.Value
				if inner, err = chunk.GetProp(m.k.chunk); err == nil {
					if enc, err = chunk.GetProp(m.k.encoding); err == nil {
						l, err = m.byteLength.Call(js.Value{}, inner, enc)
					}
				}
			}
			if err != nil {
				return js.Value{}, err
			}
			if err := add(l); err != nil {
				return js.Value{}, err
			}
		}
	case data.ToBoolean():
		var l js.Value
		if !data.IsString() {
			l, err = data.GetProp(m.k.length)
		} else {
			l, err = m.byteLength.Call(js.Value{}, data, encoding)
		}
		if err != nil {
			return js.Value{}, err
		}
		if err := add(l); err != nil {
			return js.Value{}, err
		}
	}
	return bytes, nil
}
