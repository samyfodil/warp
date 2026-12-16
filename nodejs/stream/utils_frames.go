package stream

import "github.com/samyfodil/warp/js"

// utilsSites are the frames of internal/streams/utils.js's predicates, at node 23.11.1's lines and
// columns: per predicate, the site of each read and call it makes, in the order of its source.
type utilsSites struct {
	nodeStream       [6]js.FrameSite  // obj._readableState, _writableState, write, on, pipe, on
	readableStream   [4]js.FrameSite  // isNodeStream(obj), obj.pipeThrough, getReader, cancel
	writableStream   [3]js.FrameSite  // isNodeStream(obj), obj.getWriter, abort
	transformStream  [3]js.FrameSite  // isNodeStream(obj), obj.readable, writable
	webStream        [3]js.FrameSite  // isReadableStream(obj), isWritableStream(obj), isTransformStream(obj)
	readableNode     [9]js.FrameSite  // pipe, on, pause, resume, _writableState, _readableState, ?.readable, _writableState, _readableState
	writableNode     [5]js.FrameSite  // write, on, _readableState, _writableState, ?.writable
	duplexNode       [4]js.FrameSite  // pipe, _readableState, on, write
	iterable         [4]js.FrameSite  // [asyncIterator], [iterator], then both of the untyped form
	destroyed        [6]js.FrameSite  // isNodeStream(), _writableState, _readableState, destroyed, [kIsDestroyed], ?.destroyed
	writableEnded    [6]js.FrameSite  // isWritableNodeStream(), writableEnded, _writableState, ?.errored, ?.ended, .ended
	writableFinished [8]js.FrameSite  // isWritableNodeStream(), writableFinished, _writableState, ?.errored, ?.finished, .finished, .ended, .length
	readableEnded    [6]js.FrameSite  // isReadableNodeStream(), readableEnded, _readableState, .errored, ?.ended, .ended
	readableFinished [7]js.FrameSite  // isReadableNodeStream(), _readableState, ?.errored, ?.endEmitted, .endEmitted, .ended, .length
	readable         [7]js.FrameSite  // [kIsReadable] twice, ?.readable, isDestroyed(), isReadableNodeStream(), .readable, isReadableFinished()
	writable         [7]js.FrameSite  // [kIsWritable] twice, ?.writable, isDestroyed(), isWritableNodeStream(), .writable, isWritableEnded()
	finished         [6]js.FrameSite  // isNodeStream(), isDestroyed(), opts?.readable, isReadable(), opts?.writable, isWritable()
	writableErrored  [5]js.FrameSite  // isNodeStream(), writableErrored twice, _writableState, ?.errored
	readableErrored  [5]js.FrameSite  // isNodeStream(), readableErrored twice, _readableState, ?.errored
	closed           [12]js.FrameSite // isNodeStream(), closed twice, _writableState, _readableState, w?.closed, r?.closed, w?.closed, r?.closed, _closed, isOutgoingMessage(), _closed
	outgoing         [4]js.FrameSite  // _closed, _defaultKeepAlive, _removedConnection, _removedContLen
	serverResponse   [2]js.FrameSite  // _sent100, isOutgoingMessage()
	serverRequest    [4]js.FrameSite  // _consuming, _dumped, req, ?.upgradeOrConnect
	willEmitClose    [7]js.FrameSite  // isNodeStream(), _writableState, _readableState, isServerResponse(), ?.autoDestroy, .emitClose, .closed
	disturbed        [3]js.FrameSite  // [kIsDisturbed], readableDidRead, readableAborted
	errored          [11]js.FrameSite // [kIsErrored], readableErrored, writableErrored, then each state and its ?.errorEmitted, ?.errored
}

func newUtilsSites(r *js.Runtime) utilsSites {
	var s utilsSites
	at := func(dst []js.FrameSite, name string, pos ...int) {
		for i := range dst {
			dst[i] = r.FrameSite(name, "node:internal/streams/utils", pos[2*i], pos[2*i+1])
		}
	}
	at(s.nodeStream[:], "isNodeStream", 72, 11, 73, 11, 74, 19, 74, 54, 75, 19, 75, 53)
	at(s.readableStream[:], "isReadableStream", 83, 6, 84, 16, 85, 16, 86, 16)
	at(s.writableStream[:], "isWritableStream", 93, 6, 94, 16, 95, 16)
	at(s.transformStream[:], "isTransformStream", 102, 6, 103, 16, 104, 16)
	at(s.webStream[:], "isWebStream", 109, 10, 109, 35, 109, 60)
	at(s.readableNode[:], "isReadableNodeStream", 39, 16, 40, 16, 43, 19, 43, 54, 45, 11, 45, 33, 45, 47, 46, 11, 46, 33)
	at(s.writableNode[:], "isWritableNodeStream", 53, 16, 54, 16, 55, 11, 55, 33, 55, 47)
	at(s.duplexNode[:], "isDuplexNodeStream", 62, 17, 62, 44, 63, 16, 64, 16)
	at(s.iterable[:], "isIterable", 114, 42, 115, 43, 116, 20, 117, 15)
	at(s.destroyed[:], "isDestroyed", 121, 8, 122, 25, 123, 25, 125, 20, 125, 39, 125, 62)
	at(s.writableEnded[:], "isWritableEnded", 130, 8, 131, 14, 132, 25, 133, 13, 134, 20, 135, 17)
	at(s.writableFinished[:], "isWritableFinished", 140, 8, 141, 14, 142, 25, 143, 13, 144, 20, 146, 12, 147, 33, 147, 58)
	at(s.readableEnded[:], "isReadableEnded", 153, 8, 154, 14, 155, 25, 156, 25, 157, 20, 158, 17)
	at(s.readableFinished[:], "isReadableFinished", 163, 8, 164, 25, 165, 13, 166, 20, 168, 12, 169, 33, 169, 58)
	at(s.readable[:], "isReadable", 174, 23, 174, 59, 175, 20, 176, 7, 177, 10, 178, 12, 179, 6)
	at(s.writable[:], "isWritable", 183, 23, 183, 59, 184, 20, 185, 7, 186, 10, 187, 12, 188, 6)
	at(s.finished[:], "isFinished", 192, 8, 196, 7, 200, 11, 200, 35, 204, 11, 204, 35)
	at(s.writableErrored[:], "isWritableErrored", 212, 8, 216, 14, 217, 19, 220, 17, 220, 31)
	at(s.readableErrored[:], "isReadableErrored", 224, 8, 228, 14, 229, 19, 232, 17, 232, 31)
	at(s.closed[:], "isClosed", 236, 8, 240, 21, 241, 19, 244, 25, 245, 25, 248, 18, 249, 18, 251, 18, 251, 36, 254, 21, 254, 46, 255, 19)
	at(s.outgoing[:], "isOutgoingMessage", 263, 19, 264, 19, 265, 19, 266, 19)
	at(s.serverResponse[:], "isServerResponse", 272, 19, 273, 5)
	at(s.serverRequest[:], "isServerRequest", 279, 19, 280, 19, 281, 12, 281, 15)
	at(s.willEmitClose[:], "willEmitClose", 286, 8, 288, 25, 289, 25, 292, 21, 293, 10, 294, 11, 295, 11)
	at(s.disturbed[:], "isDisturbed", 301, 11, 302, 13, 302, 39)
	at(s.errored[:], "isErrored", 308, 11, 309, 12, 310, 12, 311, 12, 311, 26, 312, 12, 312, 26, 313, 12, 313, 26, 314, 12, 314, 26)
	return s
}

// in runs body in the frame of a utils.js function at site, called on this as callee (the zero
// Values for a call from Go or from another utils.js function); a fault there is the function's
// exception, u.err.
func (u *utils) in(site js.FrameSite, this, callee js.Value, body func()) {
	if u.err != nil {
		return
	}
	err := u.r.InFrameOf(site, this, callee, func() error {
		body()
		return nil
	})
	if err != nil && u.err == nil {
		u.err = err
	}
}

// at moves the running utils.js frame to site, for a call it makes there.
func (u *utils) at(site js.FrameSite) {
	if u.err == nil {
		u.r.MoveFrame(site)
	}
}

// read is the utils.js read o.name at site, which on undefined or null throws V8's TypeError.
func (u *utils) read(site js.FrameSite, o js.Value, name string) js.Value {
	if u.err != nil {
		return js.Value{}
	}
	u.r.MoveFrame(site)
	if o.IsNullish() {
		u.err = u.r.ThrowTypeError("Cannot read properties of %s (reading '%s')", o.String(), name)
		return js.Value{}
	}
	return u.get(o, name)
}

// sread is read on a stream state, one made here read from its fields.
func (u *utils) sread(site js.FrameSite, st js.Value, name string) js.Value {
	if u.err != nil {
		return js.Value{}
	}
	u.r.MoveFrame(site)
	if st.IsNullish() {
		u.err = u.r.ThrowTypeError("Cannot read properties of %s (reading '%s')", st.String(), name)
		return js.Value{}
	}
	return u.sget(st, name)
}

// opt is the utils.js read o?.name at site.
func (u *utils) opt(site js.FrameSite, o js.Value, name string) js.Value {
	if u.err != nil || o.IsNullish() {
		return js.Value{}
	}
	u.r.MoveFrame(site)
	return u.get(o, name)
}

// sopt is opt on a stream state.
func (u *utils) sopt(site js.FrameSite, st js.Value, name string) js.Value {
	if u.err != nil || st.IsNullish() {
		return js.Value{}
	}
	u.r.MoveFrame(site)
	return u.sget(st, name)
}

// readKey is the utils.js read o[key] at site, o no undefined or null.
func (u *utils) readKey(site js.FrameSite, o, key js.Value) js.Value {
	if u.err != nil {
		return js.Value{}
	}
	u.r.MoveFrame(site)
	return u.getKey(o, key)
}

func isTrue(v js.Value) bool  { return v.IsBool() && v.ToBoolean() }
func isFalse(v js.Value) bool { return v.IsBool() && !v.ToBoolean() }

func (u *utils) isNodeStream(obj js.Value) js.Value {
	return u.isNodeStreamOf(js.Value{}, js.Value{}, obj)
}

// isNodeStreamOf is isNodeStream(obj) called on this as callee: the truthy value its || chain stops
// at, or a falsy one.
func (u *utils) isNodeStreamOf(this, callee, obj js.Value) js.Value {
	if !obj.ToBoolean() {
		return obj
	}
	s := &u.sites.nodeStream
	var out js.Value
	u.in(s[0], this, callee, func() {
		if out = u.read(s[0], obj, "_readableState"); out.ToBoolean() {
			return
		}
		if out = u.read(s[1], obj, "_writableState"); out.ToBoolean() {
			return
		}
		if u.read(s[2], obj, "write").IsFunction() && u.read(s[3], obj, "on").IsFunction() {
			out = u.bool(true)
			return
		}
		out = u.bool(u.read(s[4], obj, "pipe").IsFunction() && u.read(s[5], obj, "on").IsFunction())
	})
	return out
}

func (u *utils) isNode(obj js.Value) bool { return u.isNodeStream(obj).ToBoolean() }

// webKind is `!!(obj && !isNodeStream(obj) && test(obj[names[0]]) && ...)`, the body of a web stream
// predicate whose frames are at sites: the isNodeStream call's, then each read's.
func (u *utils) webKind(sites []js.FrameSite, this, callee, obj js.Value, test func(js.Value) bool, names ...string) bool {
	if !obj.ToBoolean() {
		return false
	}
	out := false
	u.in(sites[0], this, callee, func() {
		if u.isNode(obj) {
			return
		}
		for i, n := range names {
			if !test(u.read(sites[i+1], obj, n)) {
				return
			}
		}
		out = true
	})
	return out
}

func (u *utils) isReadableStream(obj js.Value) bool {
	return u.isReadableStreamOf(js.Value{}, js.Value{}, obj)
}

func (u *utils) isReadableStreamOf(this, callee, obj js.Value) bool {
	return u.webKind(u.sites.readableStream[:], this, callee, obj, js.Value.IsFunction, "pipeThrough", "getReader", "cancel")
}

func (u *utils) isWritableStream(obj js.Value) bool {
	return u.isWritableStreamOf(js.Value{}, js.Value{}, obj)
}

func (u *utils) isWritableStreamOf(this, callee, obj js.Value) bool {
	return u.webKind(u.sites.writableStream[:], this, callee, obj, js.Value.IsFunction, "getWriter", "abort")
}

func isObjectType(v js.Value) bool { return v.IsNull() || v.IsObject() && !v.IsFunction() }

func (u *utils) isTransformStream(obj js.Value) bool {
	return u.isTransformStreamOf(js.Value{}, js.Value{}, obj)
}

func (u *utils) isTransformStreamOf(this, callee, obj js.Value) bool {
	return u.webKind(u.sites.transformStream[:], this, callee, obj, isObjectType, "readable", "writable")
}

func (u *utils) isWebStream(obj js.Value) bool { return u.isWebStreamOf(js.Value{}, js.Value{}, obj) }

// isWebStreamOf is isWebStream(obj) called on this as callee.
func (u *utils) isWebStreamOf(this, callee, obj js.Value) bool {
	s := &u.sites.webStream
	out := false
	u.in(s[0], this, callee, func() {
		if out = u.isReadableStream(obj); out {
			return
		}
		u.at(s[1])
		if out = u.isWritableStream(obj); out {
			return
		}
		u.at(s[2])
		out = u.isTransformStream(obj)
	})
	return out
}

func (u *utils) isReadableNodeStream(obj js.Value, strict bool) bool {
	return u.isReadableNodeStreamOf(js.Value{}, js.Value{}, obj, strict)
}

func (u *utils) isReadableNodeStreamOf(this, callee, obj js.Value, strict bool) bool {
	if !obj.ToBoolean() {
		return false
	}
	s := &u.sites.readableNode
	out := false
	u.in(s[0], this, callee, func() {
		if !u.read(s[0], obj, "pipe").IsFunction() || !u.read(s[1], obj, "on").IsFunction() {
			return
		}
		if strict && (!u.read(s[2], obj, "pause").IsFunction() || !u.read(s[3], obj, "resume").IsFunction()) {
			return
		}
		if u.read(s[4], obj, "_writableState").ToBoolean() && isFalse(u.sopt(s[6], u.read(s[5], obj, "_readableState"), "readable")) {
			return
		}
		out = !u.read(s[7], obj, "_writableState").ToBoolean() || u.read(s[8], obj, "_readableState").ToBoolean()
	})
	return out
}

func (u *utils) isWritableNodeStream(obj js.Value) bool {
	return u.isWritableNodeStreamOf(js.Value{}, js.Value{}, obj)
}

func (u *utils) isWritableNodeStreamOf(this, callee, obj js.Value) bool {
	if !obj.ToBoolean() {
		return false
	}
	s := &u.sites.writableNode
	out := false
	u.in(s[0], this, callee, func() {
		if !u.read(s[0], obj, "write").IsFunction() || !u.read(s[1], obj, "on").IsFunction() {
			return
		}
		out = !u.read(s[2], obj, "_readableState").ToBoolean() ||
			!isFalse(u.sopt(s[4], u.read(s[3], obj, "_writableState"), "writable"))
	})
	return out
}

func (u *utils) isDuplexNodeStream(obj js.Value) bool {
	return u.isDuplexNodeStreamOf(js.Value{}, js.Value{}, obj)
}

func (u *utils) isDuplexNodeStreamOf(this, callee, obj js.Value) bool {
	if !obj.ToBoolean() {
		return false
	}
	s := &u.sites.duplexNode
	out := false
	u.in(s[0], this, callee, func() {
		out = u.read(s[0], obj, "pipe").IsFunction() && u.read(s[1], obj, "_readableState").ToBoolean() &&
			u.read(s[2], obj, "on").IsFunction() && u.read(s[3], obj, "write").IsFunction()
	})
	return out
}

// isIterable is isIterable(obj, isAsync) from Go, with the exception a read threw.
func (u *utils) isIterable(obj, isAsync js.Value) (bool, error) {
	return u.is(func() bool { return u.isIterableOf(js.Value{}, js.Value{}, obj, isAsync) })
}

func (u *utils) isIterableOf(this, callee, obj, isAsync js.Value) bool {
	if obj.IsNullish() {
		return false
	}
	asyncIt, err := u.r.Symbol("asyncIterator")
	if err != nil {
		u.err = err
		return false
	}
	it, err := u.r.Symbol("iterator")
	if err != nil {
		u.err = err
		return false
	}
	s := &u.sites.iterable
	out := false
	u.in(s[0], this, callee, func() {
		switch {
		case isTrue(isAsync):
			out = u.readKey(s[0], obj, asyncIt).IsFunction()
		case isFalse(isAsync):
			out = u.readKey(s[1], obj, it).IsFunction()
		default:
			out = u.readKey(s[2], obj, asyncIt).IsFunction() || u.readKey(s[3], obj, it).IsFunction()
		}
	})
	return out
}

// tri is a JS true / false / null result: ok false is null.
type tri struct{ v, ok bool }

func triOf(v js.Value) tri { return tri{v.ToBoolean(), !v.IsNullish()} }

// isDestroyed is node's: ok false (null) for what is no node stream.
func (u *utils) isDestroyed(stream js.Value) (d, ok bool) {
	t := triOf(u.isDestroyedOf(js.Value{}, js.Value{}, stream))
	return t.v, t.ok
}

func (u *utils) isDestroyedOf(this, callee, stream js.Value) js.Value {
	out := u.null()
	if !stream.ToBoolean() {
		return out
	}
	s := &u.sites.destroyed
	u.in(s[0], this, callee, func() {
		if !u.isNode(stream) {
			return
		}
		state := u.read(s[1], stream, "_writableState")
		if rs := u.read(s[2], stream, "_readableState"); !state.ToBoolean() {
			state = rs
		}
		out = u.bool(u.read(s[3], stream, "destroyed").ToBoolean() || u.readKey(s[4], stream, u.kIsDestroyed).ToBoolean() ||
			u.sopt(s[5], state, "destroyed").ToBoolean())
	})
	return out
}

func (u *utils) isWritableEnded(stream js.Value) tri {
	return triOf(u.isWritableEndedOf(js.Value{}, js.Value{}, stream))
}

func (u *utils) isWritableEndedOf(this, callee, stream js.Value) js.Value {
	out := u.null()
	if !stream.ToBoolean() {
		return out
	}
	s := &u.sites.writableEnded
	u.in(s[0], this, callee, func() {
		if !u.isWritableNodeStream(stream) {
			return
		}
		if isTrue(u.read(s[1], stream, "writableEnded")) {
			out = u.bool(true)
			return
		}
		ws := u.read(s[2], stream, "_writableState")
		if u.sopt(s[3], ws, "errored").ToBoolean() {
			out = u.bool(false)
			return
		}
		if u.sopt(s[4], ws, "ended").IsBool() {
			out = u.sread(s[5], ws, "ended")
		}
	})
	return out
}

func (u *utils) isWritableFinished(stream, strict js.Value) tri {
	return triOf(u.isWritableFinishedOf(js.Value{}, js.Value{}, stream, strict))
}

func (u *utils) isWritableFinishedOf(this, callee, stream, strict js.Value) js.Value {
	out := u.null()
	if !stream.ToBoolean() {
		return out
	}
	s := &u.sites.writableFinished
	u.in(s[0], this, callee, func() {
		if !u.isWritableNodeStream(stream) {
			return
		}
		if isTrue(u.read(s[1], stream, "writableFinished")) {
			out = u.bool(true)
			return
		}
		ws := u.read(s[2], stream, "_writableState")
		if u.sopt(s[3], ws, "errored").ToBoolean() {
			out = u.bool(false)
			return
		}
		if u.sopt(s[4], ws, "finished").IsBool() {
			out = u.bool(u.sread(s[5], ws, "finished").ToBoolean() || u.endedEmpty(s[6], s[7], strict, ws))
		}
	})
	return out
}

// endedEmpty is `strict === false && state.ended === true && state.length === 0`, its reads at ended
// and length.
func (u *utils) endedEmpty(ended, length js.FrameSite, strict, state js.Value) bool {
	if !isFalse(strict) || !isTrue(u.sread(ended, state, "ended")) {
		return false
	}
	l := u.sread(length, state, "length")
	n, _ := l.ToNumber()
	return l.IsNumber() && n == 0
}

func (u *utils) isReadableEnded(stream js.Value) tri {
	return triOf(u.isReadableEndedOf(js.Value{}, js.Value{}, stream))
}

func (u *utils) isReadableEndedOf(this, callee, stream js.Value) js.Value {
	out := u.null()
	if !stream.ToBoolean() {
		return out
	}
	s := &u.sites.readableEnded
	u.in(s[0], this, callee, func() {
		if !u.isReadableNodeStream(stream, false) {
			return
		}
		if isTrue(u.read(s[1], stream, "readableEnded")) {
			out = u.bool(true)
			return
		}
		rs := u.read(s[2], stream, "_readableState")
		if !rs.ToBoolean() || u.sread(s[3], rs, "errored").ToBoolean() {
			out = u.bool(false)
			return
		}
		if u.sopt(s[4], rs, "ended").IsBool() {
			out = u.sread(s[5], rs, "ended")
		}
	})
	return out
}

func (u *utils) isReadableFinished(stream, strict js.Value) tri {
	return triOf(u.isReadableFinishedOf(js.Value{}, js.Value{}, stream, strict))
}

func (u *utils) isReadableFinishedOf(this, callee, stream, strict js.Value) js.Value {
	out := u.null()
	if !stream.ToBoolean() {
		return out
	}
	s := &u.sites.readableFinished
	u.in(s[0], this, callee, func() {
		if !u.isReadableNodeStream(stream, false) {
			return
		}
		rs := u.read(s[1], stream, "_readableState")
		if u.sopt(s[2], rs, "errored").ToBoolean() {
			out = u.bool(false)
			return
		}
		if u.sopt(s[3], rs, "endEmitted").IsBool() {
			out = u.bool(u.sread(s[4], rs, "endEmitted").ToBoolean() || u.endedEmpty(s[5], s[6], strict, rs))
		}
	})
	return out
}

// isReadable is node's: stream[kIsReadable] when set, else true / false / null.
func (u *utils) isReadable(stream js.Value) js.Value {
	return u.isReadableOf(js.Value{}, js.Value{}, stream)
}

func (u *utils) isReadableOf(this, callee, stream js.Value) js.Value {
	out := u.null()
	if stream.IsNullish() {
		return out
	}
	s := &u.sites.readable
	entry := s[2]
	if stream.ToBoolean() {
		entry = s[0]
	}
	u.in(entry, this, callee, func() {
		if stream.ToBoolean() && !u.readKey(s[0], stream, u.kIsReadable).IsNullish() {
			out = u.readKey(s[1], stream, u.kIsReadable)
			return
		}
		if !u.opt(s[2], stream, "readable").IsBool() {
			return
		}
		u.at(s[3])
		if u.isDestroyedOf(js.Value{}, js.Value{}, stream).ToBoolean() {
			out = u.bool(false)
			return
		}
		u.at(s[4])
		if !u.isReadableNodeStream(stream, false) {
			out = u.bool(false)
			return
		}
		if out = u.read(s[5], stream, "readable"); !out.ToBoolean() {
			return
		}
		u.at(s[6])
		out = u.bool(!u.isReadableFinishedOf(js.Value{}, js.Value{}, stream, js.Value{}).ToBoolean())
	})
	return out
}

// isWritable is node's: stream[kIsWritable] when set, else true / false / null.
func (u *utils) isWritable(stream js.Value) js.Value {
	return u.isWritableOf(js.Value{}, js.Value{}, stream)
}

func (u *utils) isWritableOf(this, callee, stream js.Value) js.Value {
	out := u.null()
	if stream.IsNullish() {
		return out
	}
	s := &u.sites.writable
	entry := s[2]
	if stream.ToBoolean() {
		entry = s[0]
	}
	u.in(entry, this, callee, func() {
		if stream.ToBoolean() && !u.readKey(s[0], stream, u.kIsWritable).IsNullish() {
			out = u.readKey(s[1], stream, u.kIsWritable)
			return
		}
		if !u.opt(s[2], stream, "writable").IsBool() {
			return
		}
		u.at(s[3])
		if u.isDestroyedOf(js.Value{}, js.Value{}, stream).ToBoolean() {
			out = u.bool(false)
			return
		}
		u.at(s[4])
		if !u.isWritableNodeStream(stream) {
			out = u.bool(false)
			return
		}
		if out = u.read(s[5], stream, "writable"); !out.ToBoolean() {
			return
		}
		u.at(s[6])
		out = u.bool(!u.isWritableEndedOf(js.Value{}, js.Value{}, stream).ToBoolean())
	})
	return out
}

func (u *utils) isFinished(stream, opts js.Value) js.Value {
	return u.isFinishedOf(js.Value{}, js.Value{}, stream, opts)
}

func (u *utils) isFinishedOf(this, callee, stream, opts js.Value) js.Value {
	out := u.null()
	if !stream.ToBoolean() {
		return out
	}
	s := &u.sites.finished
	u.in(s[0], this, callee, func() {
		if !u.isNode(stream) {
			return
		}
		u.at(s[1])
		if u.isDestroyedOf(js.Value{}, js.Value{}, stream).ToBoolean() {
			out = u.bool(true)
			return
		}
		if !isFalse(u.opt(s[2], opts, "readable")) {
			u.at(s[3])
			if u.isReadableOf(js.Value{}, js.Value{}, stream).ToBoolean() {
				out = u.bool(false)
				return
			}
		}
		if !isFalse(u.opt(s[4], opts, "writable")) {
			u.at(s[5])
			if u.isWritableOf(js.Value{}, js.Value{}, stream).ToBoolean() {
				out = u.bool(false)
				return
			}
		}
		out = u.bool(true)
	})
	return out
}

func (u *utils) isWritableErrored(stream js.Value) js.Value {
	return u.erroredOf(u.sites.writableErrored[:], js.Value{}, js.Value{}, stream, "writableErrored", "_writableState")
}

func (u *utils) isReadableErrored(stream js.Value) js.Value {
	return u.erroredOf(u.sites.readableErrored[:], js.Value{}, js.Value{}, stream, "readableErrored", "_readableState")
}

// erroredOf is the body of isWritableErrored and isReadableErrored, whose frames are at s: the
// stream's own error own when it has one, else its state's, else null.
func (u *utils) erroredOf(s []js.FrameSite, this, callee, stream js.Value, own, state string) js.Value {
	out := u.null()
	if !stream.ToBoolean() {
		return out
	}
	u.in(s[0], this, callee, func() {
		if !u.isNode(stream) {
			return
		}
		if u.read(s[1], stream, own).ToBoolean() {
			out = u.read(s[2], stream, own)
			return
		}
		if e := u.sopt(s[4], u.read(s[3], stream, state), "errored"); !e.IsNullish() {
			out = e
		}
	})
	return out
}

func (u *utils) isClosed(stream js.Value) js.Value {
	return u.isClosedOf(js.Value{}, js.Value{}, stream)
}

func (u *utils) isClosedOf(this, callee, stream js.Value) js.Value {
	out := u.null()
	if !stream.ToBoolean() {
		return out
	}
	s := &u.sites.closed
	u.in(s[0], this, callee, func() {
		if !u.isNode(stream) {
			return
		}
		if u.read(s[1], stream, "closed").IsBool() {
			out = u.read(s[2], stream, "closed")
			return
		}
		ws := u.read(s[3], stream, "_writableState")
		rs := u.read(s[4], stream, "_readableState")
		if u.sopt(s[5], ws, "closed").IsBool() || u.sopt(s[6], rs, "closed").IsBool() {
			if out = u.sopt(s[7], ws, "closed"); !out.ToBoolean() {
				out = u.sopt(s[8], rs, "closed")
			}
			return
		}
		if u.read(s[9], stream, "_closed").IsBool() {
			u.at(s[10])
			if u.isOutgoingMessage(stream) {
				out = u.read(s[11], stream, "_closed")
			}
		}
	})
	return out
}

func (u *utils) isOutgoingMessage(stream js.Value) bool {
	s := &u.sites.outgoing
	out := false
	u.in(s[0], js.Value{}, js.Value{}, func() {
		out = u.read(s[0], stream, "_closed").IsBool() && u.read(s[1], stream, "_defaultKeepAlive").IsBool() &&
			u.read(s[2], stream, "_removedConnection").IsBool() && u.read(s[3], stream, "_removedContLen").IsBool()
	})
	return out
}

func (u *utils) isServerResponse(stream js.Value) bool {
	return u.isServerResponseOf(js.Value{}, js.Value{}, stream)
}

func (u *utils) isServerResponseOf(this, callee, stream js.Value) bool {
	s := &u.sites.serverResponse
	out := false
	u.in(s[0], this, callee, func() {
		if u.read(s[0], stream, "_sent100").IsBool() {
			u.at(s[1])
			out = u.isOutgoingMessage(stream)
		}
	})
	return out
}

func (u *utils) isServerRequest(stream js.Value) bool {
	return u.isServerRequestOf(js.Value{}, js.Value{}, stream)
}

func (u *utils) isServerRequestOf(this, callee, stream js.Value) bool {
	s := &u.sites.serverRequest
	out := false
	u.in(s[0], this, callee, func() {
		out = u.read(s[0], stream, "_consuming").IsBool() && u.read(s[1], stream, "_dumped").IsBool() &&
			u.opt(s[3], u.read(s[2], stream, "req"), "upgradeOrConnect").IsUndefined()
	})
	return out
}

func (u *utils) willEmitClose(stream js.Value) js.Value {
	return u.willEmitCloseOf(js.Value{}, js.Value{}, stream)
}

func (u *utils) willEmitCloseOf(this, callee, stream js.Value) js.Value {
	out := u.null()
	if !stream.ToBoolean() {
		return out
	}
	s := &u.sites.willEmitClose
	u.in(s[0], this, callee, func() {
		if !u.isNode(stream) {
			return
		}
		state := u.read(s[1], stream, "_writableState")
		if rs := u.read(s[2], stream, "_readableState"); !state.ToBoolean() {
			state = rs
		}
		if !state.ToBoolean() {
			u.at(s[3])
			if u.isServerResponse(stream) {
				out = u.bool(true)
				return
			}
		}
		out = u.bool(u.sopt(s[4], state, "autoDestroy").ToBoolean() && u.sread(s[5], state, "emitClose").ToBoolean() &&
			isFalse(u.sread(s[6], state, "closed")))
	})
	return out
}

func (u *utils) isDisturbed(stream js.Value) bool {
	return u.isDisturbedOf(js.Value{}, js.Value{}, stream)
}

func (u *utils) isDisturbedOf(this, callee, stream js.Value) bool {
	if !stream.ToBoolean() {
		return false
	}
	s := &u.sites.disturbed
	out := false
	u.in(s[0], this, callee, func() {
		v := u.readKey(s[0], stream, u.kIsDisturbed)
		if v.IsNullish() {
			if v = u.read(s[1], stream, "readableDidRead"); !v.ToBoolean() {
				v = u.read(s[2], stream, "readableAborted")
			}
		}
		out = v.ToBoolean()
	})
	return out
}

func (u *utils) isErrored(stream js.Value) bool { return u.isErroredOf(js.Value{}, js.Value{}, stream) }

func (u *utils) isErroredOf(this, callee, stream js.Value) bool {
	if !stream.ToBoolean() {
		return false
	}
	s := &u.sites.errored
	out := false
	u.in(s[0], this, callee, func() {
		v := u.readKey(s[0], stream, u.kIsErrored)
		if v.IsNullish() {
			v = u.read(s[1], stream, "readableErrored")
		}
		if v.IsNullish() {
			v = u.read(s[2], stream, "writableErrored")
		}
		if v.IsNullish() {
			v = u.sopt(s[4], u.read(s[3], stream, "_readableState"), "errorEmitted")
		}
		if v.IsNullish() {
			v = u.sopt(s[6], u.read(s[5], stream, "_writableState"), "errorEmitted")
		}
		if v.IsNullish() {
			v = u.sopt(s[8], u.read(s[7], stream, "_readableState"), "errored")
		}
		if v.IsNullish() {
			v = u.sopt(s[10], u.read(s[9], stream, "_writableState"), "errored")
		}
		out = v.ToBoolean()
	})
	return out
}
