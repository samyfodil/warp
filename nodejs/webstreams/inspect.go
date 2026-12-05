package webstreams

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
)

// defineInspect gives every interface node's util.inspect output for it (lib/internal/webstreams).
func (m *realm) defineInspect() error {
	r := m.r
	fields := func(kv ...any) (js.Value, error) {
		o, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		for i := 0; i+1 < len(kv); i += 2 {
			if err := o.Set(kv[i].(string), kv[i+1]); err != nil {
				return js.Value{}, err
			}
		}
		return o, nil
	}
	readableStates := map[int]string{stateReadable: "readable", stateClosed: "closed", stateErrored: "errored"}
	writableStates := map[int]string{wsWritable: "writable", wsClosed: "closed", wsErroring: "erroring", wsErrored: "errored"}
	defs := []struct {
		c *webidl.Class
		f func(this js.Value) (js.Value, error)
	}{
		{m.readableStream, func(this js.Value) (js.Value, error) {
			s := m.rs(this)
			return fields("locked", m.isLocked(this), "state", readableStates[s.state()], "supportsBYOB", s.bytes())
		}},
		{m.defaultReader, func(this js.Value) (js.Value, error) {
			closed, err := m.closedPromise(this)
			if err != nil {
				return js.Value{}, err
			}
			return fields("stream", field(this, fStream), "readRequests", m.pendingReads(this), "close", closed)
		}},
		{m.byobReader, func(this js.Value) (js.Value, error) {
			closed, err := m.closedPromise(this)
			if err != nil {
				return js.Value{}, err
			}
			return fields("stream", field(this, fStream), "readIntoRequests", m.pendingReads(this), "close", closed)
		}},
		{m.byobRequest, func(this js.Value) (js.Value, error) {
			return fields("view", slot(this, sView), "controller", field(this, fController))
		}},
		{m.defaultController, func(js.Value) (js.Value, error) { return fields() }},
		{m.byteController, func(js.Value) (js.Value, error) { return fields() }},
		{m.writableStream, func(this js.Value) (js.Value, error) {
			s := m.ws(this)
			return fields("locked", m.isWritableLocked(this), "state", writableStates[s.state()])
		}},
		{m.writer, func(this js.Value) (js.Value, error) {
			var desired any
			if !field(this, fStream).IsUndefined() {
				if d, ok := m.writerDesiredSize(this); ok {
					desired = d
				}
			}
			closed, err := m.writerPromise(this, sClosed)
			if err != nil {
				return js.Value{}, err
			}
			ready, err := m.writerPromise(this, sReady)
			if err != nil {
				return js.Value{}, err
			}
			return fields("stream", field(this, fStream), "close", closed, "ready", ready, "desiredSize", desired)
		}},
		{m.writableController, func(this js.Value) (js.Value, error) { return fields("stream", field(this, fStream)) }},
		{m.transformStream, func(this js.Value) (js.Value, error) {
			t := m.ts(this)
			var bp js.Value
			if t.backpressureSet() {
				bp = m.val(t.backpressure())
			}
			return fields("readable", field(this, fReadable), "writable", slot(this, sWritable), "backpressure", bp)
		}},
		{m.transformController, func(this js.Value) (js.Value, error) { return fields("stream", field(this, fStream)) }},
		{m.byteLengthStrategy, func(this js.Value) (js.Value, error) {
			return fields("highWaterMark", field(this, fHWM))
		}},
		{m.countStrategy, func(this js.Value) (js.Value, error) {
			return fields("highWaterMark", field(this, fHWM))
		}},
	}
	for _, d := range defs {
		c, f := d.c, d.f
		if err := webidl.DefineInspect(r, c.Proto, webidl.InspectStream, func(this js.Value) (string, js.Value, error) {
			if !m.isInstance(c, this) {
				return "", js.Value{}, nil
			}
			o, err := f(this)
			return c.Name, o, err
		}); err != nil {
			return err
		}
	}
	return nil
}

// isInstance reports whether v is an instance of c made by the platform: the brand slot of c's
// instances, or the Go data of those that still have it.
func (m *realm) isInstance(c *webidl.Class, v js.Value) bool {
	switch c {
	case m.readableStream:
		return v.HasPrivate(sRSFlags)
	case m.byobReader:
		return m.isBYOBReader(v)
	case m.defaultReader:
		return m.isDefaultReader(v)
	case m.byobRequest:
		return v.HasPrivate(sBYOBBrand)
	case m.defaultController:
		return v.HasPrivate(sDCFlags)
	case m.byteController:
		return v.HasPrivate(sBCFlags)
	case m.writableStream:
		return v.HasPrivate(sWSFlags)
	case m.writer:
		return v.HasPrivate(sWriterBrand)
	case m.writableController:
		return v.HasPrivate(sWCFlags)
	case m.transformStream:
		return v.HasPrivate(sTSFlags)
	case m.transformController:
		return v.HasPrivate(sTCBrand)
	case m.byteLengthStrategy, m.countStrategy:
		return v.HasPrivate(sStrategyBrand)
	}
	return false
}
