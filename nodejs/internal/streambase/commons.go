package streambase

import (
	"encoding/binary"
	"errors"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nutil "github.com/samyfodil/warp/nodejs/util"
)

// commons is node's lib/internal/stream_base_commons.js (docs/84): what a JS stream over a stream
// handle does with the handle's reads (onStreamRead, the handle's onread) and writes (writeGeneric,
// writevGeneric), and the stream's setTimeout. A handle that is a Base with LibuvStreamWrap's own
// write methods is written with no call through JS, and streambase hands a read to onStreamRead's
// Go body directly.
type commons struct {
	r   *js.Runtime
	s   *state
	dbg *builtin.Debug

	ownerSymbol, kHandle, kUpdateTimer, kAfterAsyncWrite, kMaybeDestroy js.Value
	kSession, kBoundSession, kBuffer, kBufferCb, kBufferGen, kTimeout   js.Value
	writeWrap, errnoException, bufferFrom, buffer, fastBuffer           js.Value
	isUint8Array, null, fls                                             js.Value
	tm                                                                  *eventloop.Timers

	writeGeneric, writevGeneric, onStreamRead, onWriteComplete, setStreamTimeout js.Value

	// writeReq is the properties createWriteWrap gives a WriteWrap, in node's order.
	writeReq *js.ObjectTemplate

	encNames []encName
	writes   [nWrites]writeMethod
	k        commonsKeys

	// pending is the read streambase hands onStreamRead's Go body (EmitToJS).
	pending pendingRead
	// f is node:internal/stream_base_commons's frames, which onStreamRead runs in; rd is the call
	// readIn, its body, takes and returns through, so a read makes no closure.
	f      *goutil.Frames
	rd     readCall
	readIn func() error

	pub Commons
}

// readCall is an onStreamRead call's receiver and argument, and what it returns.
type readCall struct{ handle, arg, ret js.Value }

type pendingRead struct {
	set   bool
	nread int
	data  []byte
}

type commonsKeys struct {
	handle, oncomplete, async, bytes, buffer, callback, error, destroyed   js.PropKey
	push, read, on, reading, readStop, readableState, endEmitted, timeout  js.PropKey
	onTimeout, bind, once, removeListener, destroy, chunk, encoding, allBs js.PropKey
	length, writev, chunks                                                 js.PropKey
}

// The handle's write methods, by what they write.
const (
	wBuffer = iota
	wLatin1
	wUtf8
	wAscii
	wUcs2
	nWrites
)

type writeMethod struct {
	k    js.PropKey
	orig js.Value // LibuvStreamWrap.prototype's, whose body Go runs directly
	enc  string   // writeData's encoding
}

// An encName is an encoding name handleWriteReq knows, and the method that writes it.
type encName struct {
	name  js.Value
	write int
}

type commonsKey struct{}

func init() {
	builtin.RegisterInternal("internal/stream_base_commons", loadCommons)
}

// commonsOf is the Runtime's commons once internal/stream_base_commons has loaded, or nil.
func commonsOf(r *js.Runtime) *commons {
	c, _ := r.Data(commonsKey{}).(*commons)
	return c
}

// Commons is internal/stream_base_commons for Go code (net's Socket): its symbols and functions,
// and its writes as Go calls.
type Commons struct {
	KHandle, KUpdateTimer, KAfterAsyncWrite, KBuffer, KBufferCb, KBufferGen js.Value
	OnStreamRead, SetStreamTimeout                                          js.Value
	c                                                                       *commons
}

// CommonsOf is the Runtime's Commons, loading internal/stream_base_commons if it has not loaded.
func CommonsOf(r *js.Runtime) (*Commons, error) {
	c := commonsOf(r)
	if c == nil {
		if _, err := builtin.Require(r, "internal/stream_base_commons"); err != nil {
			return nil, err
		}
		if c = commonsOf(r); c == nil {
			return nil, errors.New("streambase: internal/stream_base_commons did not load")
		}
	}
	return &c.pub, nil
}

// WriteGeneric is writeGeneric(self, data, encoding, cb).
func (x *Commons) WriteGeneric(self, data, encoding, cb js.Value) (Written, error) {
	return x.c.writeGenericGo(self, data, encoding, cb)
}

// WritevGeneric is writevGeneric(self, data, cb).
func (x *Commons) WritevGeneric(self, data, cb js.Value) (Written, error) {
	return x.c.writevGenericGo(self, data, cb)
}

func loadCommons(r *js.Runtime, module js.Value) error {
	s, err := getState(r)
	if err != nil {
		return err
	}
	c := &commons{r: r, s: s, dbg: builtin.Debuglog(r, "stream"), f: goutil.NewFrames(r, "node:internal/stream_base_commons")}
	c.readIn = c.onStreamReadIn
	if err := c.init(); err != nil {
		return err
	}
	if err := DirectOncomplete(r, goutil.HostFn{V: c.onWriteComplete, Fn: c.onWriteCompleteJS}); err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, e := range []struct {
		name string
		v    js.Value
	}{
		{"writevGeneric", c.writevGeneric},
		{"writeGeneric", c.writeGeneric},
		{"onStreamRead", c.onStreamRead},
		{"kAfterAsyncWrite", c.kAfterAsyncWrite},
		{"kMaybeDestroy", c.kMaybeDestroy},
		{"kUpdateTimer", c.kUpdateTimer},
		{"kHandle", c.kHandle},
		{"kSession", c.kSession},
		{"setStreamTimeout", c.setStreamTimeout},
		{"kBuffer", c.kBuffer},
		{"kBufferCb", c.kBufferCb},
		{"kBufferGen", c.kBufferGen},
	} {
		if err := exports.Set(e.name, e.v); err != nil {
			return err
		}
	}
	c.pub = Commons{
		KHandle: c.kHandle, KUpdateTimer: c.kUpdateTimer, KAfterAsyncWrite: c.kAfterAsyncWrite,
		KBuffer: c.kBuffer, KBufferCb: c.kBufferCb, KBufferGen: c.kBufferGen,
		OnStreamRead: c.onStreamRead, SetStreamTimeout: c.setStreamTimeout, c: c,
	}
	r.SetData(commonsKey{}, c)
	return module.Set("exports", exports)
}

func (c *commons) init() error {
	r := c.r
	for _, s := range []struct {
		dst  *js.Value
		desc string
	}{
		{&c.kMaybeDestroy, "kMaybeDestroy"}, {&c.kUpdateTimer, "kUpdateTimer"},
		{&c.kAfterAsyncWrite, "kAfterAsyncWrite"}, {&c.kHandle, "kHandle"},
		{&c.kBoundSession, "kBoundSession"}, {&c.kSession, "kSession"},
		{&c.kBuffer, "kBuffer"}, {&c.kBufferGen, "kBufferGen"}, {&c.kBufferCb, "kBufferCb"},
	} {
		sym, err := r.NewSymbol(s.desc)
		if err != nil {
			return err
		}
		*s.dst = sym.Keep()
	}
	for _, x := range []struct {
		module, path string
		dst          *js.Value
	}{
		{"internal/errors", "ErrnoException", &c.errnoException},
		{"buffer", "Buffer", &c.buffer},
		{"internal/buffer", "FastBuffer", &c.fastBuffer},
		{"internal/async_hooks", "symbols.owner_symbol", &c.ownerSymbol},
		{"internal/util/types", "isUint8Array", &c.isUint8Array},
	} {
		v, err := builtin.Require(r, x.module)
		if err != nil {
			return err
		}
		for _, name := range splitPath(x.path) {
			if v, err = v.Get(name); err != nil {
				return err
			}
		}
		*x.dst = v.Keep()
	}
	tm, err := eventloop.TimersOf(r)
	if err != nil {
		return err
	}
	c.tm, c.kTimeout = tm, tm.KTimeout()
	from, err := c.buffer.Get("from")
	if err != nil {
		return err
	}
	c.bufferFrom = from.Keep()
	if c.writeWrap, err = c.s.binding.Get("WriteWrap"); err != nil {
		return err
	}
	c.writeWrap = c.writeWrap.Keep()
	if c.null, err = r.ToValue(nil); err != nil {
		return err
	}
	c.fls = r.Bool(false)
	for _, k := range []struct {
		dst  *js.PropKey
		name string
	}{
		{&c.k.handle, "handle"}, {&c.k.oncomplete, "oncomplete"}, {&c.k.async, "async"},
		{&c.k.bytes, "bytes"}, {&c.k.buffer, "buffer"}, {&c.k.callback, "callback"},
		{&c.k.error, "error"}, {&c.k.destroyed, "destroyed"}, {&c.k.push, "push"},
		{&c.k.read, "read"}, {&c.k.on, "on"}, {&c.k.reading, "reading"},
		{&c.k.readStop, "readStop"}, {&c.k.readableState, "_readableState"},
		{&c.k.endEmitted, "endEmitted"}, {&c.k.timeout, "timeout"},
		{&c.k.onTimeout, "_onTimeout"}, {&c.k.bind, "bind"}, {&c.k.once, "once"},
		{&c.k.removeListener, "removeListener"}, {&c.k.destroy, "destroy"},
		{&c.k.chunk, "chunk"}, {&c.k.encoding, "encoding"}, {&c.k.allBs, "allBuffers"},
		{&c.k.length, "length"}, {&c.k.writev, "writev"}, {&c.k.chunks, "_chunks"},
	} {
		if *k.dst, err = r.PropKey(k.name); err != nil {
			return err
		}
	}
	c.writeReq = r.NewObjectTemplate()
	for _, k := range []js.PropKey{c.k.handle, c.k.oncomplete, c.k.async, c.k.bytes, c.k.buffer, c.k.callback} {
		if err := c.writeReq.Set(k.Value(), js.Value{}); err != nil {
			return err
		}
	}
	for i, w := range []struct{ name, enc string }{
		wBuffer: {"writeBuffer", "buffer"}, wLatin1: {"writeLatin1String", "latin1"},
		wUtf8: {"writeUtf8String", "utf8"}, wAscii: {"writeAsciiString", "latin1"},
		wUcs2: {"writeUcs2String", "utf16le"},
	} {
		k, err := r.PropKey(w.name)
		if err != nil {
			return err
		}
		orig, err := c.s.streamProto.GetProp(k)
		if err != nil {
			return err
		}
		c.writes[i] = writeMethod{k: k, orig: orig.Keep(), enc: w.enc}
	}
	for _, e := range []struct {
		name  string
		write int
	}{
		{"buffer", wBuffer}, {"latin1", wLatin1}, {"binary", wLatin1}, {"utf8", wUtf8}, {"utf-8", wUtf8},
		{"ascii", wAscii}, {"ucs2", wUcs2}, {"ucs-2", wUcs2}, {"utf16le", wUcs2}, {"utf-16le", wUcs2},
	} {
		name, err := r.Key(e.name)
		if err != nil {
			return err
		}
		c.encNames = append(c.encNames, encName{name: name.Keep(), write: e.write})
	}
	for _, f := range []struct {
		dst    *js.Value
		name   string
		length int
		fn     js.Func
	}{
		{&c.writeGeneric, "writeGeneric", 4, c.writeGenericJS},
		{&c.writevGeneric, "writevGeneric", 3, c.writevGenericJS},
		{&c.onStreamRead, "onStreamRead", 1, c.onStreamReadJS},
		{&c.onWriteComplete, "onWriteComplete", 1, c.onWriteCompleteJS},
		{&c.setStreamTimeout, "setStreamTimeout", 2, c.setStreamTimeoutJS},
	} {
		v, err := r.NewLentMethod(f.name, f.length, f.fn)
		if err != nil {
			return err
		}
		*f.dst = v.Keep()
	}
	return nil
}

// splitPath is "a.b" as its names.
func splitPath(p string) []string {
	var out []string
	for i := 0; ; {
		j := i
		for j < len(p) && p[j] != '.' {
			j++
		}
		out = append(out, p[i:j])
		if j == len(p) {
			return out
		}
		i = j + 1
	}
}

func (s *state) getState(r *js.Runtime, field int) int32 {
	if b, ok := r.Bytes(s.streamBaseState); ok && len(b) >= 4*(field+1) {
		return int32(binary.NativeEndian.Uint32(b[4*field:]))
	}
	return 0
}

// errno is new ErrnoException(code, syscall, original).
func (c *commons) errno(code js.Value, syscall string, original js.Value) (js.Value, error) {
	return c.r.New(c.errnoException, code, c.str(syscall), original)
}

// isZero is v === 0.
func isZero(v js.Value) bool {
	if !v.IsNumber() {
		return false
	}
	n, err := v.ToNumber()
	return err == nil && n == 0
}

// invoke is o[k](...args).
func invoke(o js.Value, k js.PropKey, args ...js.Value) (js.Value, error) {
	f, err := o.GetProp(k)
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(o, args...)
}

// createWriteWrap is node's createWriteWrap: the request object a write hands its handle.
func (c *commons) createWriteWrap(handle, cb js.Value) (js.Value, error) {
	req, err := c.r.New(c.writeWrap)
	if err != nil {
		return js.Value{}, err
	}
	if ok, err := c.writeReq.Configure(req, handle, c.onWriteComplete, c.fls, c.r.Number(0), c.null, cb); err != nil {
		return js.Value{}, err
	} else if ok {
		return req, nil
	}
	for _, p := range []struct {
		k js.PropKey
		v js.Value
	}{
		{c.k.handle, handle}, {c.k.oncomplete, c.onWriteComplete}, {c.k.async, c.fls},
		{c.k.bytes, c.r.Number(0)}, {c.k.buffer, c.null}, {c.k.callback, cb},
	} {
		if err := req.SetProp(p.k, p.v); err != nil {
			return js.Value{}, err
		}
	}
	return req, nil
}

// handleWrite is handle[method](req, data): Go's Write on the handle's Base when the method is
// LibuvStreamWrap's own, else the handle's method as JS would call it.
func (c *commons) handleWrite(handle js.Value, w int, req, data js.Value) (js.Value, error) {
	m := &c.writes[w]
	f, err := handle.GetProp(m.k)
	if err != nil {
		return js.Value{}, err
	}
	if f.StrictEquals(m.orig) {
		if st, ok := BaseOf(c.r, handle); ok {
			n, err := st.Write(req, writeData(c.r, data, m.enc))
			return c.r.Number(float64(n)), err
		}
	}
	return f.Call(handle, req, data)
}

// handleWriteReq is node's handleWriteReq.
func (c *commons) handleWriteReq(req, handle, data, encoding js.Value) (js.Value, error) {
	w := -1
	for _, e := range c.encNames {
		if encoding.StrictEquals(e.name) {
			w = e.write
			break
		}
	}
	if w < 0 {
		b, err := c.bufferFrom.Call(c.buffer, data, encoding)
		if err != nil {
			return js.Value{}, err
		}
		data, w = b, wBuffer
	}
	ret, err := c.handleWrite(handle, w, req, data)
	if err != nil {
		return js.Value{}, err
	}
	if w == wBuffer && c.s.getState(c.r, kLastWriteWasAsync) != 0 {
		if err := req.SetProp(c.k.buffer, data); err != nil {
			return js.Value{}, err
		}
	}
	return ret, nil
}

// afterWriteDispatched is node's afterWriteDispatched.
func (c *commons) afterWriteDispatched(req, code, cb js.Value) (Written, error) {
	r := c.r
	w := Written{Req: req, Async: c.s.getState(r, kLastWriteWasAsync) != 0, Bytes: c.s.getState(r, kBytesWritten)}
	if err := req.SetProp(c.k.bytes, r.Number(float64(w.Bytes))); err != nil {
		return w, err
	}
	if err := req.SetProp(c.k.async, r.Bool(w.Async)); err != nil {
		return w, err
	}
	if !isZero(code) {
		original, err := req.GetProp(c.k.error)
		if err != nil {
			return w, err
		}
		e, err := c.errno(code, "write", original)
		if err != nil {
			return w, err
		}
		_, err = cb.Call(js.Value{}, e)
		return w, err
	}
	if w.Async {
		return w, nil
	}
	callback, err := req.GetProp(c.k.callback)
	if err != nil || !callback.IsFunction() {
		return w, err
	}
	_, err = callback.Call(req)
	return w, err
}

// Written is the request a write made, with its async and bytes as afterWriteDispatched set them.
type Written struct {
	Req   js.Value
	Async bool
	Bytes int32
}

func (c *commons) writeGenericJS(call js.FunctionCall) (js.Value, error) {
	w, err := c.writeGenericGo(call.Argument(0), call.Argument(1), call.Argument(2), call.Argument(3))
	return w.Req, err
}

// writeGenericGo is node's writeGeneric(self, data, encoding, cb).
func (c *commons) writeGenericGo(self, data, encoding, cb js.Value) (Written, error) {
	handle, err := self.GetKey(c.kHandle)
	if err != nil {
		return Written{}, err
	}
	req, err := c.createWriteWrap(handle, cb)
	if err != nil {
		return Written{}, err
	}
	code, err := c.handleWriteReq(req, handle, data, encoding)
	if err != nil {
		return Written{}, err
	}
	return c.afterWriteDispatched(req, code, cb)
}

func (c *commons) writevGenericJS(call js.FunctionCall) (js.Value, error) {
	w, err := c.writevGenericGo(call.Argument(0), call.Argument(1), call.Argument(2))
	return w.Req, err
}

// writevGenericGo is node's writevGeneric(self, data, cb).
func (c *commons) writevGenericGo(self, data, cb js.Value) (Written, error) {
	r := c.r
	handle, err := self.GetKey(c.kHandle)
	if err != nil {
		return Written{}, err
	}
	req, err := c.createWriteWrap(handle, cb)
	if err != nil {
		return Written{}, err
	}
	allBuffers, err := data.GetProp(c.k.allBs)
	if err != nil {
		return Written{}, err
	}
	n, err := data.Length()
	if err != nil {
		return Written{}, err
	}
	chunks := data
	if allBuffers.ToBoolean() {
		for i := int64(0); i < n; i++ {
			entry, err := data.GetIndex(i)
			if err != nil {
				return Written{}, err
			}
			chunk, err := entry.GetProp(c.k.chunk)
			if err != nil {
				return Written{}, err
			}
			if err := data.SetIndex(i, chunk); err != nil {
				return Written{}, err
			}
		}
	} else {
		if chunks, err = r.NewArrayLength(float64(2 * n)); err != nil {
			return Written{}, err
		}
		for i := int64(0); i < n; i++ {
			entry, err := data.GetIndex(i)
			if err != nil {
				return Written{}, err
			}
			chunk, err := entry.GetProp(c.k.chunk)
			if err != nil {
				return Written{}, err
			}
			encoding, err := entry.GetProp(c.k.encoding)
			if err != nil {
				return Written{}, err
			}
			if err := chunks.SetIndex(2*i, chunk); err != nil {
				return Written{}, err
			}
			if err := chunks.SetIndex(2*i+1, encoding); err != nil {
				return Written{}, err
			}
		}
	}
	code, err := invoke(handle, c.k.writev, req, chunks, allBuffers)
	if err != nil {
		return Written{}, err
	}
	if isZero(code) {
		if err := req.SetProp(c.k.chunks, chunks); err != nil {
			return Written{}, err
		}
	}
	return c.afterWriteDispatched(req, code, cb)
}

// onWriteCompleteJS is node's onWriteComplete(status), this the write request.
func (c *commons) onWriteCompleteJS(call js.FunctionCall) (js.Value, error) {
	req, status := call.This, call.Argument(0)
	if c.dbg.On() {
		e, err := req.GetProp(c.k.error)
		if err != nil {
			return js.Value{}, err
		}
		if err := c.dbg.Log(c.str("onWriteComplete"), status, e); err != nil {
			return js.Value{}, err
		}
	}
	handle, err := req.GetProp(c.k.handle)
	if err != nil {
		return js.Value{}, err
	}
	stream, err := handle.GetKey(c.ownerSymbol)
	if err != nil {
		return js.Value{}, err
	}
	callback := func(arg js.Value) (js.Value, error) {
		cb, err := req.GetProp(c.k.callback)
		if err != nil || !cb.IsFunction() {
			return js.Value{}, err
		}
		_, err = cb.Call(req, arg)
		return js.Value{}, err
	}
	if s, _ := status.ToNumber(); s < 0 {
		original, err := req.GetProp(c.k.error)
		if err != nil {
			return js.Value{}, err
		}
		e, err := c.errno(status, "write", original)
		if err != nil {
			return js.Value{}, err
		}
		cb, err := req.GetProp(c.k.callback)
		if err != nil {
			return js.Value{}, err
		}
		if cb.IsFunction() {
			return cb.Call(req, e)
		}
		return invoke(stream, c.k.destroy, e)
	}
	destroyed, err := stream.GetProp(c.k.destroyed)
	if err != nil {
		return js.Value{}, err
	}
	if destroyed.ToBoolean() {
		return callback(c.null)
	}
	if err := c.updateTimer(stream); err != nil {
		return js.Value{}, err
	}
	after, err := stream.GetKey(c.kAfterAsyncWrite)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := after.Call(stream, req); err != nil {
		return js.Value{}, err
	}
	return callback(c.null)
}

// updateTimer is stream[kUpdateTimer]().
func (c *commons) updateTimer(stream js.Value) error {
	f, err := stream.GetKey(c.kUpdateTimer)
	if err != nil {
		return err
	}
	_, err = f.Call(stream)
	return err
}

func (c *commons) str(s string) js.Value {
	v, err := c.r.Key(s)
	if err != nil {
		v, _ = c.r.ToValue(s)
	}
	return v
}

// onStreamReadJS is node's onStreamRead(arrayBuffer), this the handle: the read's size (or its
// error, or the end) is streamBaseState's kReadBytesOrError, its bytes the arrayBuffer from
// kArrayBufferOffset; streambase's own reads come with both in pending. It runs in node's frame,
// moved to each of its calls that can run JavaScript, so a 'data' listener's stack shows it.
func (c *commons) onStreamReadJS(call js.FunctionCall) (js.Value, error) {
	c.rd = readCall{handle: call.This, arg: call.Argument(0)}
	if err := c.f.Method("onStreamRead", 172, 23, call.This, c.onStreamRead, c.readIn); err != nil {
		return js.Value{}, err
	}
	ret := c.rd.ret
	c.rd = readCall{}
	return ret, nil
}

// onStreamReadIn is onStreamRead's body: it takes its call from rd before anything it calls can
// read another stream, and leaves what it returns there.
func (c *commons) onStreamReadIn() error {
	ret, err := c.onStreamReadBody(c.rd.handle, c.rd.arg)
	c.rd.ret = ret
	return err
}

func (c *commons) onStreamReadBody(handle, arrayBuffer js.Value) (js.Value, error) {
	const fn = "onStreamRead"
	r := c.r
	nread := int(c.s.getState(r, kReadBytesOrError))
	var data []byte
	direct := c.pending.set
	if direct {
		nread, data = c.pending.nread, c.pending.data
		c.pending = pendingRead{}
	}
	stream, err := handle.GetKey(c.ownerSymbol)
	if err != nil {
		return js.Value{}, err
	}
	if err := c.updateTimer(stream); err != nil {
		return js.Value{}, err
	}
	// A read on a destroyed stream falls to the error path below, as in node.
	gone := false
	if nread > 0 {
		c.f.At(fn, 174, 28)
		d, err := stream.GetProp(c.k.destroyed)
		if err != nil {
			return js.Value{}, err
		}
		gone = d.ToBoolean()
	}
	if nread > 0 && !gone {
		var ret js.Value
		var result bool
		userBuf, err := stream.GetKey(c.kBuffer)
		if err != nil {
			return js.Value{}, err
		}
		if userBuf.ToBoolean() {
			cb, err := stream.GetKey(c.kBufferCb)
			if err != nil {
				return js.Value{}, err
			}
			c.f.At(fn, 179, 34)
			res, err := cb.Call(stream, r.Number(float64(nread)), userBuf)
			if err != nil {
				return js.Value{}, err
			}
			result = !(res.IsBool() && !res.ToBoolean())
			bufGen, err := stream.GetKey(c.kBufferGen)
			if err != nil {
				return js.Value{}, err
			}
			if !bufGen.IsNull() {
				c.f.At(fn, 182, 23)
				next, err := bufGen.Call(js.Value{})
				if err != nil {
					return js.Value{}, err
				}
				c.f.At(fn, 183, 13)
				is, err := c.isUint8Array.Call(js.Value{}, next)
				if err != nil {
					return js.Value{}, err
				}
				if is.ToBoolean() {
					if err := stream.SetKeyValue(c.kBuffer, next); err != nil {
						return js.Value{}, err
					}
					ret = next
				}
			}
		} else {
			var buf js.Value
			if direct {
				buf, err = buffer.New(r, data)
			} else {
				offset := c.s.getState(r, kArrayBufferOffset)
				c.f.At(fn, 188, 19)
				buf, err = r.New(c.fastBuffer, arrayBuffer, r.Number(float64(offset)), r.Number(float64(nread)))
			}
			if err != nil {
				return js.Value{}, err
			}
			c.f.At(fn, 189, 23)
			res, err := invoke(stream, c.k.push, buf)
			if err != nil {
				return js.Value{}, err
			}
			result = res.ToBoolean()
		}
		if !result {
			if err := handle.SetProp(c.k.reading, c.fls); err != nil {
				return js.Value{}, err
			}
			c.f.At(fn, 193, 19)
			d, err := stream.GetProp(c.k.destroyed)
			if err != nil {
				return js.Value{}, err
			}
			if !d.ToBoolean() {
				c.f.At(fn, 194, 28)
				code, err := invoke(handle, c.k.readStop)
				if err != nil {
					return js.Value{}, err
				}
				if code.ToBoolean() {
					c.f.At(fn, 196, 24)
					e, err := c.errno(code, "read", js.Value{})
					if err != nil {
						return js.Value{}, err
					}
					c.f.At(fn, 196, 16)
					if _, err := invoke(stream, c.k.destroy, e); err != nil {
						return js.Value{}, err
					}
				}
			}
		}
		return ret, nil
	}
	if nread == 0 {
		return js.Value{}, nil
	}
	if nread != uvErr("EOF") {
		c.f.At(fn, 216, 20)
		e, err := c.errno(r.Number(float64(nread)), "read", js.Value{})
		if err != nil {
			return js.Value{}, err
		}
		c.f.At(fn, 216, 12)
		_, err = invoke(stream, c.k.destroy, e)
		return js.Value{}, err
	}
	rs, err := stream.GetProp(c.k.readableState)
	if err != nil {
		return js.Value{}, err
	}
	endEmitted, err := rs.GetProp(c.k.endEmitted)
	if err != nil {
		return js.Value{}, err
	}
	maybeDestroy, err := stream.GetKey(c.kMaybeDestroy)
	if err != nil {
		return js.Value{}, err
	}
	if endEmitted.ToBoolean() {
		if maybeDestroy.ToBoolean() {
			c.f.At(fn, 223, 28)
			_, err = maybeDestroy.Call(stream)
		}
		return js.Value{}, err
	}
	if maybeDestroy.ToBoolean() {
		c.f.At(fn, 226, 14)
		if _, err := invoke(stream, c.k.on, c.str("end"), maybeDestroy); err != nil {
			return js.Value{}, err
		}
	}
	c.f.At(fn, 231, 12)
	if _, err := invoke(stream, c.k.push, c.null); err != nil {
		return js.Value{}, err
	}
	c.f.At(fn, 232, 12)
	_, err = invoke(stream, c.k.read, r.Number(0))
	return js.Value{}, err
}

// setStreamTimeoutJS is node's setStreamTimeout(msecs, callback), this the stream.
func (c *commons) setStreamTimeoutJS(call js.FunctionCall) (js.Value, error) {
	this := call.This
	msecs, callback := call.Argument(0), call.Argument(1)
	destroyed, err := this.GetProp(c.k.destroyed)
	if err != nil {
		return js.Value{}, err
	}
	if destroyed.ToBoolean() {
		return this, nil
	}
	if err := this.SetProp(c.k.timeout, msecs); err != nil {
		return js.Value{}, err
	}
	if msecs, err = c.tm.TimerDuration(msecs, "msecs"); err != nil {
		return js.Value{}, err
	}
	timer, err := this.GetKey(c.kTimeout)
	if err != nil {
		return js.Value{}, err
	}
	if err := c.tm.ClearTimeout(timer); err != nil {
		return js.Value{}, err
	}
	if n, _ := msecs.ToNumber(); n == 0 {
		if !callback.IsUndefined() {
			if _, err := nutil.Validate(c.r, nutil.ValidateFunction, callback, c.str("callback")); err != nil {
				return js.Value{}, err
			}
			if _, err := invoke(this, c.k.removeListener, c.str("timeout"), callback); err != nil {
				return js.Value{}, err
			}
		}
		return this, nil
	}
	onTimeout, err := this.GetProp(c.k.onTimeout)
	if err != nil {
		return js.Value{}, err
	}
	bound, err := invoke(onTimeout, c.k.bind, this)
	if err != nil {
		return js.Value{}, err
	}
	t, err := c.tm.SetUnrefTimeout(bound, msecs)
	if err != nil {
		return js.Value{}, err
	}
	if err := this.SetKeyValue(c.kTimeout, t); err != nil {
		return js.Value{}, err
	}
	for _, k := range []js.Value{c.kSession, c.kBoundSession} {
		s, err := this.GetKey(k)
		if err != nil {
			return js.Value{}, err
		}
		if s.ToBoolean() {
			if err := c.updateTimer(s); err != nil {
				return js.Value{}, err
			}
		}
	}
	if !callback.IsUndefined() {
		if _, err := nutil.Validate(c.r, nutil.ValidateFunction, callback, c.str("callback")); err != nil {
			return js.Value{}, err
		}
		if _, err := invoke(this, c.k.once, c.str("timeout"), callback); err != nil {
			return js.Value{}, err
		}
	}
	return this, nil
}
