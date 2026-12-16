package stream

import "github.com/samyfodil/warp/js"

// utilsSites are the frames of internal/streams/utils.js's stream-kind predicates, at node 23.11.1's
// lines and columns: per predicate, the site of each read and call it makes in order.
type utilsSites struct {
	nodeStream      [6]js.FrameSite // obj._readableState, _writableState, write, on, pipe, on
	readableStream  [4]js.FrameSite // isNodeStream(obj), obj.pipeThrough, getReader, cancel
	writableStream  [3]js.FrameSite // isNodeStream(obj), obj.getWriter, abort
	transformStream [3]js.FrameSite // isNodeStream(obj), obj.readable, writable
	webStream       [3]js.FrameSite // isReadableStream(obj), isWritableStream(obj), isTransformStream(obj)
}

func newUtilsSites(r *js.Runtime) utilsSites {
	var s utilsSites
	at := func(dst []js.FrameSite, name string, pos ...[2]int) {
		for i, p := range pos {
			dst[i] = r.FrameSite(name, "node:internal/streams/utils", p[0], p[1])
		}
	}
	at(s.nodeStream[:], "isNodeStream", [2]int{72, 11}, [2]int{73, 11}, [2]int{74, 19}, [2]int{74, 54},
		[2]int{75, 19}, [2]int{75, 53})
	at(s.readableStream[:], "isReadableStream", [2]int{83, 6}, [2]int{84, 16}, [2]int{85, 16}, [2]int{86, 16})
	at(s.writableStream[:], "isWritableStream", [2]int{93, 6}, [2]int{94, 16}, [2]int{95, 16})
	at(s.transformStream[:], "isTransformStream", [2]int{102, 6}, [2]int{103, 16}, [2]int{104, 16})
	at(s.webStream[:], "isWebStream", [2]int{109, 10}, [2]int{109, 35}, [2]int{109, 60})
	return s
}

// in runs body in the frame of a utils.js function at site, called on this as callee (the zero
// Values for a call from Go); a fault there is the function's exception, u.err.
func (u *utils) in(site js.FrameSite, this, callee js.Value, body func()) {
	err := u.r.InFrameOf(site, this, callee, func() error {
		body()
		return nil
	})
	if err != nil && u.err == nil {
		u.err = err
	}
}

func (u *utils) isNodeStream(obj js.Value) js.Value {
	return u.isNodeStreamOf(js.Value{}, js.Value{}, obj)
}

// isNodeStreamOf is isNodeStream(obj) called on this as callee: the truthy value its || chain stops
// at, or a falsy one.
func (u *utils) isNodeStreamOf(this, callee, obj js.Value) js.Value {
	if !obj.ToBoolean() {
		return obj
	}
	if u.err != nil {
		return js.Value{}
	}
	s := &u.sites.nodeStream
	var out js.Value
	u.in(s[0], this, callee, func() {
		if out = u.get(obj, "_readableState"); out.ToBoolean() {
			return
		}
		u.r.MoveFrame(s[1])
		if out = u.get(obj, "_writableState"); out.ToBoolean() {
			return
		}
		u.r.MoveFrame(s[2])
		if u.isFn(obj, "write") {
			u.r.MoveFrame(s[3])
			if u.isFn(obj, "on") {
				out = u.bool(true)
				return
			}
		}
		u.r.MoveFrame(s[4])
		on := false
		if u.isFn(obj, "pipe") {
			u.r.MoveFrame(s[5])
			on = u.isFn(obj, "on")
		}
		out = u.bool(on)
	})
	return out
}

func (u *utils) isNode(obj js.Value) bool { return u.isNodeStream(obj).ToBoolean() }

// webKind is `!!(obj && !isNodeStream(obj) && test(obj[names[0]]) && ...)`, the body of a web stream
// predicate whose frames are at sites: the isNodeStream call's, then each read's.
func (u *utils) webKind(sites []js.FrameSite, this, callee, obj js.Value, test func(js.Value) bool, names ...string) bool {
	if !obj.ToBoolean() || u.err != nil {
		return false
	}
	out := false
	u.in(sites[0], this, callee, func() {
		if u.isNode(obj) {
			return
		}
		for i, n := range names {
			u.r.MoveFrame(sites[i+1])
			if !test(u.get(obj, n)) {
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
	if u.err != nil {
		return false
	}
	s := &u.sites.webStream
	out := false
	u.in(s[0], this, callee, func() {
		if out = u.isReadableStream(obj); out {
			return
		}
		u.r.MoveFrame(s[1])
		if out = u.isWritableStream(obj); out {
			return
		}
		u.r.MoveFrame(s[2])
		out = u.isTransformStream(obj)
	})
	return out
}
